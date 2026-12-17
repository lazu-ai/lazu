package capture

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/lazu-ai/lazu/internal/common"
)

type contextKey struct{}

func WithSession(ctx context.Context, s *Session) context.Context {
	return context.WithValue(ctx, contextKey{}, s)
}
func From(ctx context.Context) *Session {
	if ctx == nil {
		return nil
	}
	s, _ := ctx.Value(contextKey{}).(*Session)
	return s
}

// Do observes the real entity on each side of the transport, after all
// conversions and overrides, before any sniff, parser or stream aggregation.
// HTTP framing and credentials are never copied into the manifest.
func Do(client *http.Client, req *http.Request) (*http.Response, error) {
	s := From(req.Context())
	if s == nil {
		return client.Do(req)
	}
	send := s.NextSend()
	out := s.Begin(UpstreamRequest, send, 0)
	if req.Body != nil && req.Body != http.NoBody {
		req.Body = observeReader(req.Body, req.ContentLength, out)
	} else {
		out.Finish(0, "")
	}
	resp, err := client.Do(req)
	if err != nil || resp == nil {
		s.Begin(UpstreamResponse, send, 0).Finish(0, "no_receipt")
		return resp, err
	}
	in := s.Begin(UpstreamResponse, send, resp.StatusCode)
	if strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		in.EventStream()
	}
	if resp.Body == nil || resp.Body == http.NoBody {
		in.Finish(0, "")
	} else {
		resp.Body = observeReader(resp.Body, resp.ContentLength, in)
	}
	return resp, nil
}

type observedReader struct {
	io.ReadCloser
	b        *Stream
	expected int64
	n        atomic.Int64
	once     sync.Once
	done     func()
}

func observeReader(r io.ReadCloser, n int64, b *Stream) io.ReadCloser {
	if b == nil {
		return r
	}
	return &observedReader{ReadCloser: r, b: b, expected: n, done: b.s.Hold()}
}
func (r *observedReader) finish(reason string) {
	r.once.Do(func() {
		if r.expected > 0 && r.n.Load() != r.expected && reason == "" {
			reason = "short_read"
		}
		r.b.Finish(0, reason)
		r.done()
	})
}
func (r *observedReader) Read(buf []byte) (int, error) {
	n, err := r.ReadCloser.Read(buf)
	if n > 0 {
		r.n.Add(int64(n))
		if e := r.b.Observe(buf[:n]); e != nil && r.b.s.j.cfg.Durable {
			r.finish("storage")
			return 0, e
		}
	}
	if err != nil {
		if errors.Is(err, io.EOF) {
			r.finish("")
		} else {
			r.finish("read_error")
		}
	}
	return n, err
}
func (r *observedReader) Close() error {
	err := r.ReadCloser.Close()
	reason := "closed_early"
	if r.expected >= 0 && r.n.Load() == r.expected {
		reason = ""
	}
	r.finish(reason)
	return err
}

// RecordFile stores verified file metadata only. The delivery store owns the bytes.
func RecordFile(ctx context.Context, index int, id, mime, digest string, size int64, width, height int, expiresAt *int64) {
	s := From(ctx)
	b := s.Begin(Artifact, index, 0)
	if b == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b.meta.Representation = "media_metadata"
	b.meta.FileID = id
	b.meta.ExpiresAt = expiresAt
	b.meta.MIME = mime
	b.meta.Width = width
	b.meta.Height = height
	b.meta.ObservedDigest = digest
	b.meta.Received = size
	b.meta.Complete = true
	b.closed = true
}

var configured atomic.Pointer[Journal]

func Current() *Journal { return configured.Load() }

// Install is called once during startup, before request producers.
func Install(j *Journal) func() {
	old := configured.Swap(j)
	return func() { configured.CompareAndSwap(j, old) }
}
func Enabled() bool { return common.ModelLogEnabled && Current() != nil }
