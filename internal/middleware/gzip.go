package middleware

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/gin-gonic/gin"
	"github.com/klauspost/compress/zstd"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/types"
)

type ingressMeter struct {
	io.ReadCloser
	elapsed time.Duration
	bytes   int64
}

func (r *ingressMeter) Read(p []byte) (int, error) {
	start := time.Now()
	n, err := r.ReadCloser.Read(p)
	r.elapsed += time.Since(start)
	r.bytes += int64(n)
	return n, err
}

// Bound active decoding, not the lifetime of the response. For a known
// length, the expansion guard can give a tighter bound than the route.
// Keep a minimum charge for decoder state even for tiny compressed inputs.
const (
	decodeBudget     = 8 * DefaultRelayRequestBodyLimitBytes
	maxExpansion     = 200
	expansionFloor   = 1 << 20
	minDecoderCharge = 16 << 20
)

var decoding atomic.Int64

type decodedBody struct {
	reader  io.Reader
	wire    *ingressMeter
	read    int64
	release func()
}

func (b *decodedBody) Read(p []byte) (int, error) {
	if b.reader == nil {
		return 0, io.EOF
	}
	n, err := b.reader.Read(p)
	b.read += int64(n)
	// Tolerate small repetitive inputs and decoder read-ahead boundaries.
	if limit := max(expansionFloor, maxExpansion*b.wire.bytes); b.read > limit {
		n, err = 0, &http.MaxBytesError{Limit: limit}
	}
	if err != nil {
		b.reader = nil
		b.release()
	}
	return n, err
}

func (b *decodedBody) Close() error {
	return b.wire.Close()
}

func DecompressRequestMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		req := c.Request
		if req.Body == nil || req.Method == http.MethodGet {
			c.Next()
			return
		}
		encoding := strings.ToLower(strings.TrimSpace(c.GetHeader("Content-Encoding")))
		if encoding == "" {
			encoding = "identity"
		}
		if len(req.Header.Values("Content-Encoding")) > 1 {
			c.AbortWithStatus(http.StatusUnsupportedMediaType)
			return
		}
		timing := common.RelayTimingFromContext(c)
		measure := common.HotPathMetricsEnabled && timing != nil && req.Body != http.NoBody
		if encoding == "identity" && !measure {
			c.Next()
			return
		}
		wire := &ingressMeter{ReadCloser: req.Body}
		req.Body = wire
		var decoded *ingressMeter
		var initDuration time.Duration
		if measure {
			defer func() {
				size, decode := wire.bytes, time.Duration(0)
				if decoded != nil {
					size = decoded.bytes
					decode = max(0, initDuration+decoded.elapsed-wire.elapsed)
				}
				timing.RecordIngress(encoding, wire.bytes, size, wire.elapsed, decode)
			}()
		}
		switch encoding {
		case "identity":
			c.Next()
			return
		case "gzip", "br", "zstd":
		default:
			encoding = "other"
			c.AbortWithStatus(http.StatusUnsupportedMediaType)
			return
		}
		limit := relayBodyLimitForContentType(req.Header.Get("Content-Type"), DefaultRelayRequestBodyLimitBytes, common.MaxMultipartMemory)
		if req.ContentLength > limit {
			abortWithCode(c, types.ErrorCodeRequestBodyTooLarge)
			return
		}
		charge := limit
		if req.ContentLength > 0 {
			charge = min(limit, max(minDecoderCharge, maxExpansion*req.ContentLength))
		}
		if decoding.Add(charge) > decodeBudget {
			decoding.Add(-charge)
			abortWithCode(c, types.ErrorCodeGatewayOverloaded)
			return
		}
		var closeDecoder func()
		release := sync.OnceFunc(func() {
			if closeDecoder != nil {
				closeDecoder()
			}
			decoding.Add(-charge)
		})
		defer release()
		start := time.Now()
		wire.ReadCloser = http.MaxBytesReader(c.Writer, wire.ReadCloser, limit)
		body := &decodedBody{wire: wire, release: release}
		switch encoding {
		case "gzip":
			r, err := gzip.NewReader(wire)
			if err != nil {
				abortRequestBodyError(c, err)
				return
			}
			body.reader = r
			closeDecoder = func() { _ = r.Close() }
		case "br":
			body.reader = brotli.NewReader(wire)
		case "zstd":
			r, err := zstd.NewReader(wire,
				zstd.WithDecoderMaxWindow(8<<20),
				zstd.WithDecoderMaxMemory(uint64(limit)),
				zstd.WithDecoderConcurrency(1),
				zstd.WithDecoderLowmem(true),
			)
			if err != nil {
				abortRequestBodyError(c, err)
				return
			}
			body.reader = r
			closeDecoder = r.Close
		}
		initDuration = time.Since(start)
		req.Header.Del("Content-Encoding")
		req.Header.Del("Content-Length")
		req.ContentLength = -1
		req.GetBody = nil
		req.Body = http.MaxBytesReader(c.Writer, body, limit)
		if measure {
			decoded = &ingressMeter{ReadCloser: req.Body}
			req.Body = decoded
		}
		c.Next()
	}
}
