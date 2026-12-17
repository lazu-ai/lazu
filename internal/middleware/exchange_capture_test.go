package middleware

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/iotest"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/capture"
	"github.com/lazu-ai/lazu/internal/common"
)

type captureShortWriter struct{ gin.ResponseWriter }

func (w captureShortWriter) Write(b []byte) (int, error) {
	n, _ := w.ResponseWriter.Write(b[:3])
	return n, io.ErrClosedPipe
}

func TestCaptureShortWriteDoesNotClaimUnwrittenBytes(t *testing.T) {
	j, err := capture.New(capture.Config{Dir: t.TempDir() + "/capture", Key: bytes.Repeat([]byte("k"), 32), KeepDays: 7})
	if err != nil {
		t.Fatal(err)
	}
	defer capture.Install(j)()
	old := common.ModelLogEnabled
	common.ModelLogEnabled = true
	defer func() { common.ModelLogEnabled = old }()
	g := gin.New()
	g.Use(RequestId(), func(c *gin.Context) { c.Set("id", 1); c.Writer = captureShortWriter{c.Writer}; c.Next() }, CaptureExchange)
	g.POST("/v1/test", func(c *gin.Context) { _, _ = c.Writer.Write([]byte("partial")) })
	w := httptest.NewRecorder()
	g.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/test", bytes.NewReader([]byte("{}"))))
	if err := j.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	ref := capture.Ref{ID: w.Header().Get("X-Request-Id"), Actor: 1}
	m, err := j.Inspect(t.Context(), ref)
	if err != nil || len(m.Bodies) != 2 || m.Bodies[1].Complete || m.Bodies[1].Reason != "short_write" || m.Bodies[1].Bytes != 3 || w.Body.String() != "par" {
		t.Fatalf("write %v %+v", err, m)
	}
}

func TestCaptureIncompleteRequestCannotBecomeReplayable(t *testing.T) {
	j, err := capture.New(capture.Config{Dir: t.TempDir() + "/capture", Key: bytes.Repeat([]byte("k"), 32), KeepDays: 7})
	if err != nil {
		t.Fatal(err)
	}
	defer capture.Install(j)()
	old := common.ModelLogEnabled
	common.ModelLogEnabled = true
	defer func() { common.ModelLogEnabled = old }()
	g := gin.New()
	g.Use(RequestId(), func(c *gin.Context) { c.Set("id", 1); c.Next() }, CaptureExchange)
	g.POST("/v1/test", func(c *gin.Context) {
		for range 2 {
			if body, err := common.GetRequestBody(c); err != io.ErrUnexpectedEOF || body != nil {
				t.Fatalf("invalid relay read %v %q", err, body)
			}
		}
		c.String(http.StatusBadRequest, "rejected")
	})
	w := httptest.NewRecorder()
	// Even a syntactically valid prefix may be followed by a read error.
	r := httptest.NewRequest(http.MethodPost, "/v1/test", io.MultiReader(bytes.NewBufferString("{}"), iotest.ErrReader(io.ErrUnexpectedEOF)))
	g.ServeHTTP(w, r)
	if err := j.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	ref := capture.Ref{ID: w.Header().Get("X-Request-Id"), Actor: 1}
	m, err := j.Inspect(t.Context(), ref)
	if err != nil || len(m.Bodies) != 2 || m.Bodies[0].Complete || m.Bodies[0].Reason != "read_error" || m.Bodies[0].Received != 2 || m.Bodies[1].Status != 400 || w.Code != 400 {
		t.Fatalf("partial read %v %+v", err, m)
	}
	var b bytes.Buffer
	if err := j.Export(t.Context(), ref, 0, &b); err != nil || b.String() != "{}" {
		t.Fatalf("partial bytes %v %q", err, b.String())
	}
}

func TestMediaCaptureKeepsInputWithoutCopyingResponse(t *testing.T) {
	j, err := capture.New(capture.Config{Dir: t.TempDir() + "/capture", Key: bytes.Repeat([]byte("k"), 32), KeepDays: 7})
	if err != nil {
		t.Fatal(err)
	}
	defer capture.Install(j)()
	old := common.ModelLogEnabled
	common.ModelLogEnabled = true
	defer func() { common.ModelLogEnabled = old }()
	g := gin.New()
	g.Use(RequestId(), func(c *gin.Context) { c.Set("id", 1); c.Next() }, CaptureExchange)
	reply := []byte(`{"data":[{"b64_json":"cHJpdmF0ZQ==","url":"https://example.invalid/?sig=private"}]}`)
	input := []byte(`{"prompt":"hello"}`)
	var refs []capture.Ref
	for _, route := range []string{"/v1/images/generations", "/v1/images/edits", "/v1/videos", "/v1/audio/music", "/v1/audio/speech", "/v1/media/jobs"} {
		g.POST(route, func(c *gin.Context) { c.Data(200, "application/json", reply) })
		w := httptest.NewRecorder()
		g.ServeHTTP(w, httptest.NewRequest(http.MethodPost, route, bytes.NewReader(input)))
		if !bytes.Equal(w.Body.Bytes(), reply) {
			t.Fatal("delivery changed")
		}
		refs = append(refs, capture.Ref{ID: w.Header().Get("X-Request-Id"), Actor: 1})
	}
	if err := j.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		m, err := j.Inspect(t.Context(), ref)
		if err != nil || m.Missing || len(m.Bodies) != 2 || m.Bodies[0].Bytes != int64(len(input)) || m.Bodies[1].Bytes != 0 || m.Bodies[1].ObservedDigest == "" || m.Bodies[1].Received != int64(len(reply)) {
			t.Fatal(err, m)
		}
	}
}
