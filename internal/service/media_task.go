package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lazu-ai/lazu/internal/capture"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	geminicodec "github.com/lazu-ai/lazu/internal/protocol/textgen/codec/gemini"
	usagepkg "github.com/lazu-ai/lazu/internal/usage"
	"github.com/lazu-ai/lazu/pkg/billing"
	"github.com/tidwall/gjson"
	_ "golang.org/x/image/webp"
)

const maxTaskResultBytes = 64 << 20

var (
	ErrMediaReceiptUnknown      = errors.New("generation receipt unavailable")
	ErrMediaCanceled            = errors.New("upstream confirmed cancellation")
	ErrMediaGenerationFailed    = errors.New("generation failed")
	ErrMediaPromptBlocked       = fmt.Errorf("%w: prompt blocked", ErrMediaGenerationFailed)
	ErrMediaArtifactInvalid     = errors.New("no verified media artifacts")
	ErrMediaArtifactUnavailable = errors.New("media artifact not yet available")
)

type mediaTaskOutput struct {
	model.ImageDetails
	Size  string          `json:"size"`
	URL   string          `json:"url"`
	Data  string          `json:"b64_json"`
	Error json.RawMessage `json:"error"`
}
type mediaTaskResult struct {
	native, blocked bool
	Created         json.RawMessage   `json:"created"`
	ID              string            `json:"id"`
	TaskID          string            `json:"task_id"`
	Status          string            `json:"status"`
	Error           json.RawMessage   `json:"error"`
	Data            []mediaTaskOutput `json:"data"`
	URL             string            `json:"artifact_url"`
	Usage           *dto.Usage        `json:"usage"`
}

// Only a protocol selected during conversion can supply native images.
// Keep the original receipt, status and purchase evidence for the common
// checks below, including when the response came from a recovery GET.
func (r *mediaTaskResult) decode(raw []byte, op *model.MediaOperation) error {
	var data []dto.ImageData
	switch op.ImageProtocol {
	case model.MediaImageGemini:
		var reply struct {
			*mediaTaskResult
			dto.GeminiChatResponse
		}
		reply.mediaTaskResult = r
		if json.Unmarshal(raw, &reply) != nil {
			return ErrMediaReceiptUnknown
		}
		if reply.Candidates == nil && reply.PromptFeedback == nil {
			return nil
		}
		data, r.Usage = geminicodec.ContentImages(&reply.GeminiChatResponse, op.InputTokens)
		_, r.blocked = geminicodec.ImageBlockReason(&reply.GeminiChatResponse)
	case model.MediaImageImagen:
		var reply struct {
			*mediaTaskResult
			dto.GeminiImageResponse
		}
		reply.mediaTaskResult = r
		if json.Unmarshal(raw, &reply) != nil {
			return ErrMediaReceiptUnknown
		}
		if reply.Predictions == nil {
			return nil
		}
		data, r.Usage = geminicodec.PredictedImages(&reply.GeminiImageResponse)
	default:
		if json.Unmarshal(raw, r) != nil {
			return ErrMediaReceiptUnknown
		}
		return nil
	}
	if len(r.Data) > 0 || r.URL != "" {
		return ErrMediaReceiptUnknown
	}
	for _, image := range data {
		r.Data = append(r.Data, mediaTaskOutput{Data: image.B64Json})
	}
	r.native = true
	return nil
}

// A rule names the provider's cumulative debit and (optionally) credit.
// Never derive either from our own reservation, a 2xx or a task status.
// The caller has already checked the source, task identity and JSON envelope.
func observeMediaPurchase(op *model.MediaOperation, raw []byte) bool {
	if op.DebitUSDPath == "" || op.Dispatch == nil || !dto.ValidReceiptPaths(op.DebitUSDPath, op.RefundUSDPath) {
		return false
	}
	amount := func(path string) (float64, bool) {
		n := gjson.GetBytes(raw, path)
		return n.Num, n.Type == gjson.Number && n.Num >= 0 && n.Num < 1e9
	}
	debit, valid := amount(op.DebitUSDPath)
	var refund float64
	if valid && op.RefundUSDPath != "" {
		refund, valid = amount(op.RefundUSDPath)
	}
	if !valid || refund > debit {
		common.IncrementOperationalCounter("media.receipt.invalid_cost")
		return false
	}
	d := op.Dispatch
	if d.DebitUSD != nil {
		if *d.DebitUSD != debit || d.RefundUSD != nil && *d.RefundUSD > refund {
			common.IncrementOperationalCounter("media.receipt.conflicting_cost")
			return false
		}
		if d.RefundUSD == nil && refund == 0 || d.RefundUSD != nil && *d.RefundUSD == refund {
			return false
		}
	}
	net := (billing.USD(debit) - billing.USD(refund)).Dollars()
	d.CostUSD, d.DebitUSD, d.CostState = &net, &debit, "reported"
	if op.RefundUSDPath != "" {
		d.RefundUSD = &refund
	}
	return true
}

func readTaskBytes(body io.Reader, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, ErrMediaArtifactInvalid
	}
	raw, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, ErrMediaArtifactUnavailable
	}
	if len(raw) == 0 || int64(len(raw)) > limit {
		return nil, ErrMediaArtifactInvalid
	}
	return raw, nil
}

func taskBytesFromURL(ctx context.Context, src string, limit int64) ([]byte, error) {
	u, err := url.Parse(src)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return nil, ErrMediaArtifactInvalid
	}
	resp, err := DownloadWithContext(ctx, src, "media result")
	if err != nil {
		return nil, ErrMediaArtifactUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		drainTaskError(resp)
		return nil, ErrMediaArtifactUnavailable
	}
	return readTaskBytes(resp.Body, limit)
}

// Cap decoded rasters independently of compressed file size. Only one
// large raster may occupy a process at a time. Smaller images share two
// slots. Waiting must respect client cancellation and worker shutdown.
var imageDecoders = make(chan struct{}, 2)
var largeImages = make(chan struct{}, 1)

func boundedRaster(w, h int) bool {
	return w > 0 && h > 0 && w <= 16384 && h <= 16384 && int64(w)*int64(h) <= 32<<20
}

// IsAVIF recognizes the major and compatible brands of a bounded ftyp box.
// A brand is only a hint. It never by itself validates a generation.
func IsAVIF(data []byte) bool {
	if len(data) < 16 || string(data[4:8]) != "ftyp" {
		return false
	}
	n := int(binary.BigEndian.Uint32(data[:4]))
	if n < 16 || n > len(data) || n > 4096 || n%4 != 0 {
		return false
	}
	for i := 8; i+4 <= n; i += 4 {
		if i != 12 && (string(data[i:i+4]) == "avif" || string(data[i:i+4]) == "avis") {
			return true
		}
	}
	return false
}

func decodeAVIF(ctx context.Context, data []byte) (int, int, error) {
	bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(bounded, "ffprobe", "-v", "error", "-protocol_whitelist", "pipe", "-max_alloc", "100663296", "-max_pixels", "33554432", "-threads", "1", "-f", "mov", "-select_streams", "v:0", "-count_frames", "-show_entries", "stream=codec_name,width,height,nb_read_frames", "-of", "json", "-i", "pipe:0")
	cmd.Stdin = bytes.NewReader(data)
	raw, err := cmd.Output()
	if bounded.Err() != nil || errors.Is(err, exec.ErrNotFound) {
		return 0, 0, ErrMediaArtifactUnavailable
	}
	var result struct {
		Streams []struct {
			Codec         string `json:"codec_name"`
			Width, Height int
			Frames        string `json:"nb_read_frames"`
		}
	}
	if err != nil || json.Unmarshal(raw, &result) != nil || len(result.Streams) != 1 {
		return 0, 0, ErrMediaArtifactInvalid
	}
	s := result.Streams[0]
	frames, _ := strconv.Atoi(s.Frames)
	if s.Codec != "av1" || frames < 1 || !boundedRaster(s.Width, s.Height) {
		return 0, 0, ErrMediaArtifactInvalid
	}
	return s.Width, s.Height, nil
}

// VerifyImageArtifact verifies an actual decoded image, independent of the
// advertised Content-Type, extension and reported pixel count.
func VerifyImageArtifact(ctx context.Context, data []byte) (out model.MediaOutput, err error) {
	if len(data) < 12 || len(data) > maxTaskResultBytes {
		return out, ErrMediaArtifactInvalid
	}
	avif := IsAVIF(data)
	if !avif {
		cfg, format, e := image.DecodeConfig(bytes.NewReader(data))
		if e != nil || !boundedRaster(cfg.Width, cfg.Height) {
			return out, ErrMediaArtifactInvalid
		}
		out.Width, out.Height, out.MIME = cfg.Width, cfg.Height, "image/"+format
		if !IsSupportedMediaArtifactMIME(model.MediaJobKindImage, out.MIME) {
			return out, ErrMediaArtifactInvalid
		}
	}
	if avif || out.Width*out.Height > 8<<20 {
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case largeImages <- struct{}{}:
			defer func() { <-largeImages }()
		}
	}
	select {
	case <-ctx.Done():
		return out, ctx.Err()
	case imageDecoders <- struct{}{}:
		defer func() { <-imageDecoders }()
	}
	if avif {
		out.MIME = "image/avif"
		out.Width, out.Height, err = decodeAVIF(ctx, data)
		if err != nil {
			return out, err
		}
	} else if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return out, ErrMediaArtifactInvalid
	}
	digest := sha256.Sum256(data)
	out.SHA256 = hex.EncodeToString(digest[:])
	out.Bytes = int64(len(data))
	return out, nil
}

func decodeMediaBytes(value string, limit int64) ([]byte, error) {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "data:") {
		header, encoded, ok := strings.Cut(value, ",")
		if !ok || !strings.HasSuffix(header, ";base64") {
			return nil, ErrMediaArtifactInvalid
		}
		value = encoded
	}
	encoding := base64.StdEncoding
	if len(value)%4 != 0 {
		encoding = base64.RawStdEncoding
	}
	if value == "" || int64(encoding.DecodedLen(len(value))) > limit+2 {
		return nil, ErrMediaArtifactInvalid
	}
	data, err := encoding.DecodeString(value)
	if err != nil || int64(len(data)) > limit {
		return nil, ErrMediaArtifactInvalid
	}
	return data, nil
}

// DecodeInlineImage uses the same validation for immediate and deferred images.
func DecodeInlineImage(ctx context.Context, value string) ([]byte, model.MediaOutput, error) {
	data, err := decodeMediaBytes(value, maxTaskResultBytes)
	if err != nil {
		return nil, model.MediaOutput{}, err
	}
	out, err := VerifyImageArtifact(ctx, data)
	if err != nil {
		return nil, model.MediaOutput{}, err
	}
	return data, out, nil
}

func verifyTaskOutput(ctx context.Context, kind string, data []byte) (out model.MediaOutput, seconds int64, err error) {
	out.Bytes = int64(len(data))
	if len(data) < 12 {
		return out, 0, ErrMediaArtifactInvalid
	}
	out.MIME = http.DetectContentType(data)
	switch kind {
	case model.MediaJobKindImage:
		out, err = VerifyImageArtifact(ctx, data)
		return out, 0, err
	case model.MediaJobKindAudio:
		digest := sha256.Sum256(data)
		out.SHA256 = hex.EncodeToString(digest[:])
		switch {
		case bytes.HasPrefix(data, []byte("fLaC")):
			out.MIME = "audio/flac"
		case bytes.HasPrefix(data, []byte("OggS")):
			out.MIME = "audio/ogg"
		case data[0] == 0xff && data[1]&0xf6 == 0xf0:
			out.MIME = "audio/aac"
		case data[0] == 0xff && data[1]&0xe0 == 0xe0:
			out.MIME = "audio/mpeg"
		case string(data[4:8]) == "ftyp":
			out.MIME = "audio/mp4"
		case out.MIME == "video/webm":
			out.MIME = "audio/webm"
		}
		if !IsSupportedMediaArtifactMIME(kind, out.MIME) {
			return out, 0, ErrMediaArtifactInvalid
		}
		file, err := os.CreateTemp("", "lazu-audio-*")
		if err != nil {
			return out, 0, ErrMediaArtifactUnavailable
		}
		defer os.Remove(file.Name())
		_, err = file.Write(data)
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			return out, 0, ErrMediaArtifactUnavailable
		}
		_, _, seconds, err = ProbeTaskMedia(ctx, file.Name(), out.MIME)
		if err != nil {
			return out, 0, err
		}
	default:
		return out, 0, ErrMediaArtifactInvalid
	}
	return out, seconds, nil
}

// AcceptMediaResult handles both the first reply and a later GET. It never
// submits a generation, and checkpoints each stored file before settlement.
// A missing receipt is recoverable only by the original provider's lookup.
func AcceptMediaResult(ctx context.Context, job *model.MediaJob, resp *http.Response, submit bool) error {
	defer resp.Body.Close()
	op := job.OperationInfo()
	if op == nil {
		return model.ErrMediaOperationConflict
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		drainTaskError(resp)
		if submit && (resp.StatusCode == 400 || resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 422 || resp.StatusCode == 429) {
			return ErrMediaGenerationFailed
		}
		return ErrMediaReceiptUnknown
	}
	raw, err := readTaskBytes(resp.Body, maxTaskResultBytes)
	if err != nil {
		return ErrMediaReceiptUnknown
	}
	if submit && op.Dispatch != nil {
		op.Dispatch.CompleteMS = max(1, time.Since(op.Dispatch.Started).Milliseconds())
	}
	var result mediaTaskResult
	// An initial lookup by our operation key needs a provider receipt to
	// bind it. An id-less error or blob cannot settle an unknown submission.
	lookup := !submit && job.UpstreamJobID == ""
	var binary []byte
	if job.Kind == model.MediaJobKindAudio && !strings.Contains(resp.Header.Get("Content-Type"), "json") && !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		if lookup || resp.StatusCode == http.StatusAccepted {
			return ErrMediaReceiptUnknown
		}
		binary = raw
		result.Data = []mediaTaskOutput{{}}
	} else {
		if op.ImageProtocol == model.MediaImageNested || op.ImageProtocol == model.MediaImageFixed {
			if err := result.nested(raw, op.ImageProtocol == model.MediaImageFixed, submit); err != nil {
				return err
			}
		} else if err := result.decode(raw, op); err != nil {
			return err
		}
		if result.ID == "" {
			result.ID = result.TaskID
		} else if result.TaskID != "" && result.ID != result.TaskID {
			return ErrMediaReceiptUnknown
		}
		if op.StatusPath != "" && result.ID != "" && job.UpstreamJobID != "" && result.ID != job.UpstreamJobID {
			return ErrMediaReceiptUnknown
		}
		if lookup && result.ID == "" {
			return ErrMediaReceiptUnknown
		}
		hasError := len(result.Error) > 0 && string(result.Error) != "null"
		hasOutput := len(result.Data) > 0 || result.URL != ""
		pending, terminal := false, false
		result.Status = strings.ToLower(strings.TrimSpace(result.Status))
		switch result.Status {
		case "running", "queued", "pending", "processing", "in_progress", "starting", "submitted", "accepted":
			if hasError {
				return ErrMediaReceiptUnknown
			}
			pending = true
		case "completed", "succeeded", "success", "done", "ok", "partial", "partially_succeeded":
			if hasError {
				return ErrMediaReceiptUnknown
			}
			terminal = true
		case "canceled", "cancelled", "failed", "error", "rejected":
			if hasOutput {
				return ErrMediaReceiptUnknown
			}
			terminal = true
		case "":
			if hasOutput && hasError {
				return ErrMediaReceiptUnknown
			}
			terminal = hasOutput || hasError || (result.native && result.ID == "" && resp.StatusCode != http.StatusAccepted)
		default:
			return ErrMediaReceiptUnknown
		}
		if !submit && result.ID != "" {
			op.ConfirmReceipt()
		}
		// Bind financial evidence only to this submission or a matching
		// receipt, before a terminal failure can release the customer hold.
		if terminal && (submit || result.ID != "") && observeMediaPurchase(op, raw) {
			if err := job.OperationCheckpoint(op, "", false); err != nil {
				return err
			}
		}
		if result.Status == "cancelled" || result.Status == "canceled" {
			return ErrMediaCanceled
		}
		if hasError || result.Status == "failed" || result.Status == "error" || result.Status == "rejected" {
			return ErrMediaGenerationFailed
		}
		if result.URL != "" && len(result.Data) == 0 {
			result.Data = []mediaTaskOutput{{URL: result.URL}}
		}
		if pending || len(result.Data) == 0 {
			if op.Phase == "storing" {
				return ErrMediaArtifactUnavailable
			}
			if terminal {
				if result.blocked {
					return ErrMediaPromptBlocked
				}
				return ErrMediaArtifactInvalid
			}
			if op.StatusPath == "" || (job.UpstreamJobID == "" && result.ID == "") {
				return ErrMediaReceiptUnknown
			}
			op.Phase = "accepted"
			return job.OperationCheckpoint(op, result.ID, submit)
		}
	}
	if len(result.Data) > 17 || op.RequestedCount > 0 && len(result.Data) > op.RequestedCount {
		return ErrMediaArtifactInvalid
	}
	if job.Kind == model.MediaJobKindImage && op.Created == 0 && len(result.Created) > 0 {
		var created int64
		if json.Unmarshal(result.Created, &created) == nil && created > 0 {
			op.Created = created
		}
	}
	if result.Usage != nil {
		result.Usage.MarkProviderUsage()
		if job.Kind == model.MediaJobKindImage {
			result.Usage.Cost = nil
			result.Usage.GeneratedImages = nil
			usagepkg.NormalizeDTOUsageFields(result.Usage)
			op.ImageUsage = result.Usage
		}
		if op.Dispatch != nil {
			src := result.Usage.Measurement()
			op.Dispatch.UsageSource = &src
			op.Dispatch.HasUsage = true
			op.Dispatch.Input = max(result.Usage.InputTokens, result.Usage.PromptTokens)
			op.Dispatch.Output = max(result.Usage.OutputTokens, result.Usage.CompletionTokens)
		}
		if count := result.Usage.InputImages; count != nil && (op.ReferenceImages > 0 || dto.IsSeedream(job.ModelName)) {
			if *count < 0 || *count > op.ReferenceImages {
				return ErrMediaArtifactInvalid
			}
			op.ReferenceImages = *count
		}
		if n := max(result.Usage.InputTokens, result.Usage.PromptTokens); n > 0 {
			op.InputTokens = n
		}
		op.OutputTokens = max(result.Usage.OutputTokens, result.Usage.CompletionTokens)
	}
	if op.StatusPath != "" && job.UpstreamJobID == "" && result.ID != "" {
		op.Phase = "accepted"
		if err := job.OperationCheckpoint(op, result.ID, false); err != nil {
			return err
		}
	}
	remaining := int64(maxTaskResultBytes)
	for _, file := range op.Files {
		remaining -= file.Bytes
		if file.Index < 0 || file.Index >= len(result.Data) || remaining < 0 {
			return ErrMediaReceiptUnknown
		}
	}
	unavailable := false
	for index, item := range result.Data {
		if err := ctx.Err(); err != nil {
			return err
		}
		// A URL can expire between polls. The checkpoint, not a second
		// download of the same output, is authoritative.
		if slices.ContainsFunc(op.Files, func(f model.MediaOutput) bool { return f.Index == index }) {
			continue
		}
		if len(item.Error) > 0 && string(item.Error) != "null" {
			continue
		}
		var data []byte
		var err error
		switch {
		case binary != nil:
			data = binary
		case item.Data != "":
			data, err = decodeMediaBytes(item.Data, remaining)
		case item.URL != "":
			data, err = taskBytesFromURL(ctx, item.URL, remaining)
		default:
			continue
		}
		if err != nil {
			unavailable = unavailable || errors.Is(err, ErrMediaArtifactUnavailable)
			continue
		}
		remaining -= int64(len(data))
		if remaining < 0 {
			return ErrMediaArtifactInvalid
		}
		out, seconds, err := verifyTaskOutput(ctx, job.Kind, data)
		if err != nil {
			unavailable = unavailable || errors.Is(err, ErrMediaArtifactUnavailable)
			continue
		}

		out.Index = index
		var stored *model.File
		for attempt := 0; attempt < 3; attempt++ {
			if err = job.Renew(time.Now(), time.Minute); err != nil {
				return err
			}
			stored, err = StoreMediaJobArtifact(ctx, *job, data, out.MIME, "", time.Now())
			if err == nil {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt+1) * 150 * time.Millisecond):
			}
		}
		if err != nil {
			unavailable = true
			continue
		}
		out.FileID = stored.ID
		if job.Kind == model.MediaJobKindImage {
			out.Inline = item.Data != ""
			out.HasSize = item.Size != "" || dto.IsSeedream(job.ModelName)
			// An optional annotation must never lose an already stored image.
			if err := out.SealDetails(*stored, item.ImageDetails); err != nil {
				common.IncrementOperationalCounter("media.image_details.unavailable")
			}
		}
		if submit {
			rememberInline(ctx, out.FileID, data)
		}
		capture.RecordFile(ctx, index, out.FileID, out.MIME, out.SHA256, out.Bytes, out.Width, out.Height, stored.ExpiresAt)
		op.Files = append(op.Files, out)
		slices.SortFunc(op.Files, func(a, b model.MediaOutput) int { return a.Index - b.Index })
		op.OutputCount = len(op.Files)
		op.Seconds = seconds
		op.Phase = "storing"
		if err = job.OperationCheckpoint(op, "", false); err != nil {
			if !errors.Is(err, model.ErrMediaJobLeaseLost) {
				common.IncrementOperationalCounter("media.checkpoint.failed")
			}
			return err
		}
	}
	if len(op.Files) == 0 {
		if unavailable {
			return ErrMediaArtifactUnavailable
		}
		return ErrMediaArtifactInvalid
	}
	if unavailable && op.StatusPath != "" && (job.UpstreamJobID != "" || op.LookupPath != "") && job.Attempts < 5 {
		return ErrMediaArtifactUnavailable
	}
	if job.Kind == model.MediaJobKindImage && op.ImageProtocol == "" && !dto.IsSeedream(job.ModelName) {
		if op.ImageUsage == nil {
			op.ImageUsage = &dto.Usage{}
		}
		usagepkg.NormalizeImageUsage(op.ImageUsage, len(op.Files))
		op.InputTokens = op.ImageUsage.PromptTokens
		op.OutputTokens = op.ImageUsage.CompletionTokens
	}
	op.Phase = "stored"
	if unavailable || len(op.Files) < op.RequestedCount {
		common.IncrementOperationalCounter("media.partial")
	}
	return job.OperationCheckpoint(op, "", submit)
}

// MediaTaskEndpoint never permits a status response to name a new origin
// or a provider id to alter the authority or path structure.
func MediaTaskEndpoint(op *model.MediaOperation, id, publicID string) (string, error) {
	path := op.StatusPath
	if id == "" {
		id = publicID
		path = op.LookupPath
	}
	if !dto.ValidMediaTaskPath(path) || id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\?#%") {
		return "", ErrMediaReceiptUnknown
	}
	origin, err := url.Parse(op.BoundOrigin)
	if err != nil || origin.Host == "" || origin.User != nil || origin.Scheme != "https" && origin.Scheme != "http" || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
		return "", ErrMediaReceiptUnknown
	}
	return fmt.Sprintf("%s%s", op.BoundOrigin, strings.Replace(path, "{id}", url.PathEscape(id), 1)), nil
}

// ProbeTaskMedia reads a bounded local file with a fixed demuxer and stream
// type. A MIME header, a playlist or an MP4 containing audio only must not
// establish video success. No network protocols or external input formats.
func ProbeTaskMedia(ctx context.Context, name, mimeType string) (width, height int, seconds int64, err error) {
	var demux string
	switch mimeType {
	case "audio/wave", "audio/wav", "audio/x-wav":
		demux = "wav"
	case "audio/mpeg":
		demux = "mp3"
	case "audio/aac":
		demux = "aac"
	case "audio/flac":
		demux = "flac"
	case "audio/mp4", "video/mp4", "video/quicktime":
		demux = "mov"
	case "audio/ogg", "video/ogg":
		demux = "ogg"
	case "audio/webm", "video/webm":
		demux = "matroska"
	default:
		return 0, 0, 0, ErrMediaArtifactInvalid
	}
	video := strings.HasPrefix(mimeType, "video/")
	selector := "a:0"
	if video {
		selector = "V:0"
	}
	bounded, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(bounded, "ffprobe", "-v", "error", "-max_alloc", "100663296", "-protocol_whitelist", "file", "-f", demux, "-select_streams", selector, "-count_packets", "-show_entries", "stream=codec_name,width,height,nb_read_packets,nb_frames,duration:format=duration", "-of", "json", name)
	raw, err := cmd.Output()
	if err != nil {
		if bounded.Err() != nil || errors.Is(err, exec.ErrNotFound) {
			return 0, 0, 0, ErrMediaArtifactUnavailable
		}
		return 0, 0, 0, ErrMediaArtifactInvalid
	}
	var report struct {
		Streams []struct {
			Codec         string `json:"codec_name"`
			Width, Height int
			Frames        string `json:"nb_frames"`
			Read          string `json:"nb_read_packets"`
			Duration      string
		}
		Format struct{ Duration string }
	}
	if json.Unmarshal(raw, &report) != nil || len(report.Streams) != 1 {
		return 0, 0, 0, ErrMediaArtifactInvalid
	}
	s := report.Streams[0]
	packets, _ := strconv.ParseInt(s.Read, 10, 64)
	expected, _ := strconv.ParseInt(s.Frames, 10, 64)
	if packets <= 0 || s.Codec == "" || video && (s.Width < 1 || s.Height < 1 || s.Width > 16384 || s.Height > 16384 || packets < expected) {
		return 0, 0, 0, ErrMediaArtifactInvalid
	}
	duration, parseErr := strconv.ParseFloat(s.Duration, 64)
	if parseErr != nil {
		duration, parseErr = strconv.ParseFloat(report.Format.Duration, 64)
	}
	if parseErr != nil || math.IsNaN(duration) || duration <= 0 || duration > 86400 {
		return 0, 0, 0, ErrMediaArtifactInvalid
	}
	return s.Width, s.Height, int64(math.Ceil(duration)), nil
}

// Drain small error entities through the capture reader. An unbounded or
// truncated error remains an explicitly incomplete upstream response.
func drainTaskError(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, (2<<20)+1))
}

// A synchronous caller can reuse the just-stored bytes after the normal
// ownership, completion and expiry checks. No process-wide result cache.
type inlineDeliveryKey struct{}
type inlineDelivery struct {
	sync.Mutex
	remaining int
	files     map[string][]byte
}

func WithInlineDelivery(ctx context.Context) (context.Context, func()) {
	d := &inlineDelivery{remaining: 16 << 20, files: make(map[string][]byte)}
	return context.WithValue(ctx, inlineDeliveryKey{}, d), func() { d.Lock(); defer d.Unlock(); d.files = nil }
}
func rememberInline(ctx context.Context, id string, data []byte) {
	d, _ := ctx.Value(inlineDeliveryKey{}).(*inlineDelivery)
	if d == nil {
		return
	}
	d.Lock()
	defer d.Unlock()
	if d.files == nil || len(data) == 0 || cap(data) > d.remaining {
		return
	}
	d.files[id] = data
	d.remaining -= cap(data)
}
func TakeInlineDelivery(ctx context.Context, id string) []byte {
	d, _ := ctx.Value(inlineDeliveryKey{}).(*inlineDelivery)
	if d == nil {
		return nil
	}
	d.Lock()
	defer d.Unlock()
	raw := d.files[id]
	delete(d.files, id)
	return raw
}
