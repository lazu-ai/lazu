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
