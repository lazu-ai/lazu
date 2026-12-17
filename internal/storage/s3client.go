package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type s3Storage struct {
	client *s3.Client
	bucket string
}

// NewS3 creates an ObjectStorage backed by any S3-compatible service (AWS S3, Cloudflare R2, MinIO, etc.).
func NewS3(cfg S3Config) (ObjectStorage, error) {
	if !cfg.IsConfigured() {
		return nil, fmt.Errorf("s3 config incomplete: bucket, access_key_id and secret_access_key are required")
	}

	region := cfg.Region
	if region == "" {
		region = "auto" // Cloudflare R2 default
	}

	awsCfg := aws.Config{
		Region:      region,
		Credentials: credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
	}

	var s3Opts []func(*s3.Options)
	if cfg.Endpoint != "" {
		s3Opts = append(s3Opts, func(o *s3.Options) {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
			// A plain-http endpoint is a local S3 stand-in (MinIO in tests),
			// which serves buckets by path, not by subdomain. R2 is https.
			o.UsePathStyle = strings.HasPrefix(cfg.Endpoint, "http://")
		})
	}

	client := s3.NewFromConfig(awsCfg, s3Opts...)
	return &s3Storage{client: client, bucket: cfg.Bucket}, nil
}

func (s *s3Storage) Put(ctx context.Context, key string, r io.Reader, contentType string) error {
	input := &s3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
		Body:   r,
	}
	if contentType != "" {
		input.ContentType = aws.String(contentType)
	}
	_, err := s.client.PutObject(ctx, input)
	return err
}

func (s *s3Storage) PutWithCacheControl(ctx context.Context, key string, r io.Reader, contentType string, cacheControl string) error {
	input := &s3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
		Body:   r,
	}
	if contentType != "" {
		input.ContentType = aws.String(contentType)
	}
	if cacheControl != "" {
		input.CacheControl = aws.String(cacheControl)
	}
	_, err := s.client.PutObject(ctx, input)
	return err
}

func (s *s3Storage) PutFromFile(ctx context.Context, key string, filePath string) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	contentType := mime.TypeByExtension(filepath.Ext(key))
	if info.Size() > 4<<30 {
		return s.putMultipartFile(ctx, key, f, info.Size(), contentType)
	}
	input := &s3.PutObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key), Body: f}
	if contentType != "" {
		input.ContentType = aws.String(contentType)
	}
	_, err = s.client.PutObject(ctx, input)
	return err
}

// Upload large on-disk backups in sequential parts. Only the completed
// object is visible to a restore or to backup freshness checks.
func (s *s3Storage) putMultipartFile(ctx context.Context, key string, file *os.File, size int64, contentType string) error {
	bucket, object := aws.String(s.bucket), aws.String(key)
	upload, err := s.client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: bucket, Key: object, ContentType: aws.String(contentType),
	})
	if err != nil {
		return err
	}
	completed := false
	defer func() {
		if !completed {
			cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_, _ = s.client.AbortMultipartUpload(cleanup, &s3.AbortMultipartUploadInput{
				Bucket: bucket, Key: object, UploadId: upload.UploadId,
			})
		}
	}()
	partSize := max(int64(64<<20), (size+9999)/10000)
	parts := make([]s3types.CompletedPart, 0, (size+partSize-1)/partSize)
	for offset := int64(0); offset < size; offset += partSize {
		length := min(partSize, size-offset)
		number := aws.Int32(int32(len(parts) + 1))
		part, err := s.client.UploadPart(ctx, &s3.UploadPartInput{
			Bucket: bucket, Key: object, UploadId: upload.UploadId, PartNumber: number,
			ContentLength: aws.Int64(length), Body: io.NewSectionReader(file, offset, length),
		})
		if err != nil {
			return err
		}
		parts = append(parts, s3types.CompletedPart{PartNumber: number, ETag: part.ETag})
	}
	_, err = s.client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket: bucket, Key: object, UploadId: upload.UploadId,
		MultipartUpload: &s3types.CompletedMultipartUpload{Parts: parts},
	})
	completed = err == nil
	return err
}

func (s *s3Storage) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, err
	}
	return out.Body, nil
}

func (s *s3Storage) GetRange(ctx context.Context, key string, start int64, end int64) (io.ReadCloser, error) {
	if start < 0 || end < start {
		return nil, fmt.Errorf("invalid object range %d-%d", start, end)
	}
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
		Range:  aws.String(fmt.Sprintf("bytes=%d-%d", start, end)),
	})
	if err != nil {
		return nil, err
	}
	return out.Body, nil
}

func (s *s3Storage) PresignGet(ctx context.Context, key string, ttl time.Duration, filename string, contentType string) (string, error) {
	if ttl <= 0 {
		return "", fmt.Errorf("presign ttl must be positive")
	}
	input := &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}
	if filename != "" {
		disposition := "attachment"
		if isSafeInlineContentType(contentType) {
			disposition = "inline"
		}
		input.ResponseContentDisposition = aws.String(mime.FormatMediaType(disposition, map[string]string{"filename": filename}))
	}
	if contentType != "" {
		input.ResponseContentType = aws.String(contentType)
	}
	out, err := s3.NewPresignClient(s.client).PresignGetObject(ctx, input, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", err
	}
	return out.URL, nil
}

func isSafeInlineContentType(contentType string) bool {
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if strings.HasPrefix(mediaType, "video/") || strings.HasPrefix(mediaType, "audio/") {
		return true
	}
	switch mediaType {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

func (s *s3Storage) Head(ctx context.Context, key string) (ObjectMeta, error) {
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		// A network or authorization error does not prove absence. In
		// particular it cannot clear an archive erasure marker.
		var response interface{ HTTPStatusCode() int }
		if errors.As(err, &response) && response.HTTPStatusCode() == 404 {
			return ObjectMeta{}, nil
		}
		return ObjectMeta{}, err
	}
	var contentLength int64
	if out.ContentLength != nil {
		contentLength = *out.ContentLength
	}
	return ObjectMeta{Exists: true, ContentLength: contentLength}, nil
}

func (s *s3Storage) Delete(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	return err
}

func (s *s3Storage) ListByPrefix(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	var out []ObjectInfo
	err := s.VisitPrefix(ctx, prefix, func(info ObjectInfo) error { out = append(out, info); return nil })
	return out, err
}

// VisitPrefix retains one page at a time, even for historical archives.
func (s *s3Storage) VisitPrefix(ctx context.Context, prefix string, visit func(ObjectInfo) error) error {
	return s.VisitPrefixAfter(ctx, prefix, "", visit)
}

// VisitPrefixAfter skips older, still-protected partitions on a retention change.
func (s *s3Storage) VisitPrefixAfter(ctx context.Context, prefix, after string, visit func(ObjectInfo) error) error {
	var start, token *string
	if after != "" {
		if !strings.HasPrefix(after, prefix) {
			return fmt.Errorf("invalid archive cursor")
		}
		start = aws.String(after)
	}
	for {
		page, err := s.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			StartAfter:        start,
			Bucket:            aws.String(s.bucket),
			Prefix:            aws.String(prefix),
			ContinuationToken: token,
		})
		if err != nil {
			return err
		}
		for _, item := range page.Contents {
			info := ObjectInfo{}
			if item.Key != nil {
				info.Key = *item.Key
			}
			if item.Size != nil {
				info.Size = *item.Size
			}
			if item.LastModified != nil {
				info.LastModified = *item.LastModified
			}
			if err := visit(info); err != nil {
				return err
			}
		}
		if page.IsTruncated == nil || !*page.IsTruncated {
			break
		}
		if page.NextContinuationToken == nil || *page.NextContinuationToken == "" || token != nil && *token == *page.NextContinuationToken {
			return fmt.Errorf("storage listing did not advance")
		}
		start = nil
		token = page.NextContinuationToken
	}
	return nil
}

// CreateArchive never replaces an existing capture. Content-MD5 protects the
// single PUT in transit. A signed HEAD ties retries to the original SHA-256.
func (s *s3Storage) CreateArchive(ctx context.Context, key string, body io.ReadSeeker, size int64, digest, md5sum string) error {
	bucket, object := aws.String(s.bucket), aws.String(key)
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: bucket, Key: object, Body: body, ContentLength: aws.Int64(size), ContentMD5: aws.String(md5sum),
		IfNoneMatch: aws.String("*"), Metadata: map[string]string{"sha256": digest},
	})
	if err != nil {
		var response interface{ HTTPStatusCode() int }
		if !errors.As(err, &response) || response.HTTPStatusCode() != 412 {
			return err
		}
	}
	head, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: bucket, Key: object})
	if err != nil {
		return err
	}
	if head.ContentLength == nil || *head.ContentLength != size || head.Metadata["sha256"] != digest {
		return fmt.Errorf("archive verification mismatch for %s", key)
	}
	return nil
}

// DeleteBatch reports partial service errors even when HTTP returns success.
// On failure the next retention run lists and retries the remaining objects.
func (s *s3Storage) DeleteBatch(ctx context.Context, keys []string) error {
	if len(keys) == 0 || len(keys) > 1000 {
		return fmt.Errorf("invalid deletion batch size")
	}
	ids := make([]s3types.ObjectIdentifier, 0, len(keys))
	for _, key := range keys {
		if key == "" {
			return fmt.Errorf("empty object key")
		}
		ids = append(ids, s3types.ObjectIdentifier{Key: aws.String(key)})
	}
	result, err := s.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
		Bucket: aws.String(s.bucket),
		Delete: &s3types.Delete{Objects: ids, Quiet: aws.Bool(true)},
	})
	if err != nil {
		return err
	}
	if len(result.Errors) > 0 {
		return fmt.Errorf("failed to expire %d objects", len(result.Errors))
	}
	return nil
}
