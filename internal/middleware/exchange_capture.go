package middleware

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/capture"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/types"
)

// CaptureExchange follows authentication and decompression, but precedes
// request parsing, file expansion and model mapping. No response headers or
// bytes are written by the observer itself.
func CaptureExchange(c *gin.Context) {
	j := capture.Current()
	if !capture.Enabled() || c.Request.Method != http.MethodPost || strings.HasPrefix(c.Request.URL.Path, "/v1/files") || strings.HasPrefix(c.Request.URL.Path, "/v1/media/jobs/") {
		c.Next()
		return
	}
	actor := common.GetContextKeyInt(c, constant.ContextKeyActorUserID)
	if actor <= 0 {
		actor = c.GetInt("id")
	}
	ref := capture.Ref{ID: c.GetString(common.RequestIdKey), Project: common.GetContextKeyInt(c, constant.ContextKeyProjectID), Actor: actor, Token: common.GetContextKeyInt(c, constant.ContextKeyTokenId), Started: time.Now().Unix()}
	s, err := j.Start(ref)
	if s == nil {
		if err != nil {
			common.IncrementOperationalCounter("capture.admission_failed")
			if j.Durable() {
				c.Header("Retry-After", "2")
				abortWithCode(c, types.ErrorCodeGatewayOverloaded)
				return
			}
		}
		c.Next()
		return
	}
	defer s.End()
	switch strings.TrimSuffix(c.Request.URL.Path, "/") {
	case "/v1/images/generations", "/v1/images/edits", "/v1/audio/speech", "/v1/audio/music", "/v1/videos", "/v1/media/jobs":
		s.MediaResults()
	}
	c.Request = c.Request.WithContext(capture.WithSession(c.Request.Context(), s))
	b := s.Begin(capture.ClientRequest, 0, 0)
	data, readErr := common.ReadRequestBodyWithPartial(c)
	_ = b.Observe(data)
	if readErr != nil {
		b.Finish(0, "read_error")
	} else {
		b.Finish(0, "")
		c.Request.Body = io.NopCloser(bytes.NewReader(data))
	}
	if j.Durable() && s.Missing() {
		abortWithCode(c, types.ErrorCodeGatewayOverloaded)
		return
	}
	w := &observedWriter{ResponseWriter: c.Writer, b: s.Begin(capture.ClientResponse, 0, 0)}
	c.Writer = w
	defer func() {
		if w.reason == "" && c.Request.Context().Err() != nil {
			w.reason = "client_canceled"
		}
		if strings.HasPrefix(strings.ToLower(w.Header().Get("Content-Type")), "text/event-stream") {
			w.b.EventStream()
		}
		w.b.Finish(w.Status(), w.reason)
		c.Writer = w.ResponseWriter
	}()
	c.Next()
}

type observedWriter struct {
	gin.ResponseWriter
	b      *capture.Stream
	reason string
}

func (w *observedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *observedWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	if err != nil || n != len(p) {
		w.reason = "short_write"
	}
	if n > 0 && n <= len(p) {
		if e := w.b.Observe(p[:n]); e != nil && !errors.Is(e, io.ErrClosedPipe) {
			w.reason = "storage"
		}
	}
	return n, err
}
func (w *observedWriter) WriteString(v string) (int, error) { return w.Write([]byte(v)) }
