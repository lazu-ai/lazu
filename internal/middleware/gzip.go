package middleware

import (
	"compress/gzip"
	"io"
	"net/http"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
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

func DecompressRequestMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body == nil || c.Request.Method == http.MethodGet {
			c.Next()
			return
		}
		encoding := c.GetHeader("Content-Encoding")
		var wire, decoded *ingressMeter
		var initDuration time.Duration
		if timing := common.RelayTimingFromContext(c); common.HotPathMetricsEnabled && timing != nil && c.Request.Body != http.NoBody {
			wire = &ingressMeter{ReadCloser: c.Request.Body}
			c.Request.Body = wire
			defer func() {
				switch encoding {
				case "":
					encoding = "identity"
				case "gzip", "br":
				default:
					encoding = "other"
				}
				size, decode := wire.bytes, time.Duration(0)
				if decoded != nil {
					size = decoded.bytes
					decode = max(0, initDuration+decoded.elapsed-wire.elapsed)
				}
				timing.RecordIngress(encoding, wire.bytes, size, wire.elapsed, decode)
			}()
		}
		switch encoding {
		case "gzip":
			start := time.Now()
			gzipReader, err := gzip.NewReader(c.Request.Body)
			initDuration = time.Since(start)
			if err != nil {
				c.AbortWithStatus(http.StatusBadRequest)
				return
			}
			defer gzipReader.Close()

			// Replace the request body with the decompressed data
			c.Request.Body = io.NopCloser(gzipReader)
			c.Request.ContentLength = -1
			c.Request.Header.Del("Content-Encoding")
		case "br":
			reader := brotli.NewReader(c.Request.Body)
			c.Request.Body = io.NopCloser(reader)
			c.Request.ContentLength = -1
			c.Request.Header.Del("Content-Encoding")
		}

		if wire != nil && (encoding == "gzip" || encoding == "br") {
			decoded = &ingressMeter{ReadCloser: c.Request.Body}
			c.Request.Body = decoded
		}
		// Continue processing the request
		c.Next()
	}
}
