package storage

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConditionalCapture(t *testing.T) {
	for _, tc := range []struct {
		put    int
		digest string
		ok     bool
	}{{200, "abc", true}, {412, "abc", true}, {412, "other", false}, {403, "abc", false}, {200, "other", false}} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case "PUT":
				body, _ := io.ReadAll(r.Body)
				if string(body) != "abc" || r.Header.Get("If-None-Match") != "*" || r.Header.Get("Content-MD5") == "" || r.Header.Get("X-Amz-Meta-Sha256") != "abc" {
					t.Error("invalid conditional PUT")
				}
				w.WriteHeader(tc.put)
			case "HEAD":
				w.Header().Set("Content-Length", "3")
				w.Header().Set("X-Amz-Meta-Sha256", tc.digest)
			default:
				t.Error(r.Method)
			}
		}))
		client, err := NewS3(S3Config{Bucket: "test", Endpoint: server.URL, AccessKeyID: "test", SecretAccessKey: "test"})
		if err != nil {
			t.Fatal(err)
		}
		err = client.(*s3Storage).CreateArchive(context.Background(), "object", strings.NewReader("abc"), 3, "abc", "kAFQmDzST7DWlj99KOF/cg==")
		server.Close()
		if (err == nil) != tc.ok {
			t.Fatal(tc, err)
		}
	}
}

func TestArchiveRangeAndPartialDelete(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "application/xml")
		if r.Method == "GET" {
			if q.Get("prefix") != "archive/" {
				t.Error("missing prefix")
			}
			if q.Get("continuation-token") == "" {
				if q.Get("start-after") != "archive/start/" {
					t.Error("missing date cursor")
				}
				_, _ = io.WriteString(w, `<ListBucketResult><IsTruncated>true</IsTruncated><NextContinuationToken>next</NextContinuationToken><Contents><Key>archive/a</Key></Contents></ListBucketResult>`)
			} else {
				if q.Get("continuation-token") != "next" || q.Has("start-after") {
					t.Error("bad pagination")
				}
				_, _ = io.WriteString(w, `<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>archive/b</Key></Contents></ListBucketResult>`)
			}
			return
		}
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || !q.Has("delete") || !strings.Contains(string(body), "<Key>archive/a</Key>") {
			t.Error("bad batch")
		}
		_, _ = io.WriteString(w, `<DeleteResult><Error><Key>archive/a</Key><Code>AccessDenied</Code></Error></DeleteResult>`)
	}))
	defer server.Close()
	dst, err := NewS3(S3Config{Bucket: "test", Endpoint: server.URL, AccessKeyID: "test", SecretAccessKey: "test"})
	if err != nil {
		t.Fatal(err)
	}
	s := dst.(*s3Storage)
	var keys []string
	err = s.VisitPrefixAfter(t.Context(), "archive/", "archive/start/", func(o ObjectInfo) error { keys = append(keys, o.Key); return nil })
	if err != nil || strings.Join(keys, ",") != "archive/a,archive/b" {
		t.Fatal(err, keys)
	}
	if err = s.DeleteBatch(t.Context(), keys); err == nil || !strings.Contains(err.Error(), "failed to expire") {
		t.Fatal("missed partial failure", err)
	}
}
