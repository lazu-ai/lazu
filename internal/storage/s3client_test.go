package storage

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"sync"
	"testing"
)

func TestMultipartFileCompletesOrAborts(t *testing.T) {
	for _, failPart := range []bool{false, true} {
		name := "complete"
		if failPart {
			name = "abort"
		}
		t.Run(name, func(t *testing.T) {
			var calls []string
			var callsMu sync.Mutex
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				callsMu.Lock()
				calls = append(calls, r.Method)
				callsMu.Unlock()
				query := r.URL.Query()
				switch {
				case query.Has("uploads"):
					_, _ = io.WriteString(w, "<InitiateMultipartUploadResult><UploadId>test-upload</UploadId></InitiateMultipartUploadResult>")
				case query.Has("partNumber"):
					if failPart {
						w.WriteHeader(http.StatusBadRequest)
						_, _ = io.WriteString(w, "<Error><Code>BadRequest</Code></Error>")
						return
					}
					body, _ := io.ReadAll(r.Body)
					if string(body) != "backup contents" {
						t.Errorf("wrong uploaded bytes: %q", body)
					}
					w.Header().Set("ETag", `"fixture-etag"`)
				case r.Method == http.MethodPost:
					_, _ = io.WriteString(w, "<CompleteMultipartUploadResult><ETag>final-etag</ETag></CompleteMultipartUploadResult>")
				case r.Method == http.MethodDelete:
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Errorf("unexpected request: %s", r.Method)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			store, err := NewS3(S3Config{
				Endpoint: server.URL, Bucket: "backup-fixture",
				AccessKeyID: "fixture", SecretAccessKey: "fixture",
			})
			if err != nil {
				t.Fatal(err)
			}
			file, err := os.CreateTemp(t.TempDir(), "backup.*.sql.gz")
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			const content = "backup contents"
			if _, err := file.WriteString(content); err != nil {
				t.Fatal(err)
			}
			err = store.(*s3Storage).putMultipartFile(t.Context(), "transfer.sql.gz", file, int64(len(content)), "application/gzip")
			if (err != nil) != failPart {
				t.Fatalf("unexpected multipart result: %v", err)
			}
			want := []string{http.MethodPost, http.MethodPut, http.MethodPost}
			if failPart {
				want[2] = http.MethodDelete
			}
			callsMu.Lock()
			defer callsMu.Unlock()
			if !reflect.DeepEqual(calls, want) {
				t.Fatalf("requests = %v, want %v", calls, want)
			}
		})
	}
}
