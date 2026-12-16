package middleware

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/gin-gonic/gin"
	"github.com/klauspost/compress/zstd"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
)

func TestRelayRequestBodyLimitRejectsOversizedJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	called := false
	router := gin.New()
	router.Use(relayRequestBodyLimit(8, 16))
	router.POST("/v1/chat/completions", func(c *gin.Context) {
		called = true
		c.Status(http.StatusOK)
	})

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("123456789"))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d", recorder.Code)
	}
	if called {
		t.Fatal("handler should not be called for an oversized request")
	}
	if !strings.Contains(recorder.Body.String(), "request_body_too_large") {
		t.Fatalf("expected canonical request_body_too_large error, got %s", recorder.Body.String())
	}
}

func TestRelayBodyLimitAcrossReadersAndCompression(t *testing.T) {
	for _, path := range []string{"/v1/chat/completions", "/v1/responses", "/v1/images/generations", "/v1/messages", "/v1/videos"} {
		for _, mode := range []string{"known", "unknown", "gzip", "br", "zstd"} {
			t.Run(path+"/"+mode, func(t *testing.T) {
				payload := []byte(`{"model":"m","input":"` + strings.Repeat("x", 256) + `"}`)
				var encoded bytes.Buffer
				if mode == "gzip" || mode == "br" || mode == "zstd" {
					var writer io.WriteCloser
					switch mode {
					case "gzip":
						writer = gzip.NewWriter(&encoded)
					case "br":
						writer = brotli.NewWriter(&encoded)
					case "zstd":
						writer, _ = zstd.NewWriter(&encoded)
					}
					if _, err := writer.Write(payload); err != nil {
						t.Fatal(err)
					}
					if err := writer.Close(); err != nil {
						t.Fatal(err)
					}
					payload = encoded.Bytes()
				}
				called := false
				router := gin.New()
				router.Use(func(c *gin.Context) { c.Set(common.RequestIdKey, "req_limit"); c.Next() }, DecompressRequestMiddleware(), relayRequestBodyLimit(128, 256))
				switch path {
				case "/v1/chat/completions":
					router.Use(TextgenParse(textgen.ProtocolOpenAIChat))
				case "/v1/responses":
					router.Use(TextgenParse(textgen.ProtocolOpenAIResponses))
				default:
					router.Use(func(c *gin.Context) {
						_, _, err := getModelRequest(c)
						if err != nil {
							abortRequestBodyError(c, err)
							return
						}
						c.Next()
					})
				}
				router.POST(path, func(c *gin.Context) { called = true; c.Status(200) })
				req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(payload))
				req.Header.Set("Content-Type", "application/json")
				if mode == "unknown" {
					req.ContentLength = -1
				}
				if mode == "gzip" || mode == "br" || mode == "zstd" {
					req.Header.Set("Content-Encoding", mode)
				}
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, req)
				var body struct {
					Type      string
					RequestID string `json:"request_id"`
					Error     struct {
						Code, Type string
						RequestID  string `json:"request_id"`
					}
				}
				if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				wantType, requestID := "invalid_request_error", body.Error.RequestID
				if path == "/v1/messages" {
					wantType, requestID = "request_too_large", body.RequestID
					if body.Type != "error" {
						t.Fatalf("missing Anthropic envelope: %s", recorder.Body)
					}
				}
				if called || recorder.Code != 413 || body.Error.Code != "request_body_too_large" || body.Error.Type != wantType || requestID != "req_limit" {
					t.Fatalf("inconsistent body limit: %d %s called=%v", recorder.Code, recorder.Body, called)
				}
			})
		}
	}
}

func TestBodyReadErrorSurvivesRepeatedReads(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader("123456789"))
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8)
	_, first := common.GetRequestBody(c)
	_, second := common.GetRequestBody(c)
	if first == nil || second != first {
		t.Fatalf("body error lost on reread: %v / %v", first, second)
	}
}

func TestMultipartLimitDoesNotBecomeMissingModel(t *testing.T) {
	for _, path := range []string{"/v1/audio/transcriptions", "/v1/images/edits"} {
		t.Run(path, func(t *testing.T) {
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			if err := form.WriteField("model", "m"); err != nil {
				t.Fatal(err)
			}
			file, err := form.CreateFormFile("file", "fixture.txt")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.Write([]byte(strings.Repeat("x", 1024))); err != nil {
				t.Fatal(err)
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			router := gin.New()
			router.Use(relayRequestBodyLimit(128, 512))
			router.POST(path, func(c *gin.Context) {
				_, _, err := getModelRequest(c)
				if err != nil {
					abortRequestBodyError(c, err)
					return
				}
				c.Status(200)
			})
			req := httptest.NewRequest(http.MethodPost, path, &body)
			req.ContentLength = -1
			req.Header.Set("Content-Type", form.FormDataContentType())
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			if req.MultipartForm != nil {
				_ = req.MultipartForm.RemoveAll()
			}
			if recorder.Code != 413 || !strings.Contains(recorder.Body.String(), "request_body_too_large") {
				t.Fatalf("multipart limit was swallowed: %d %s", recorder.Code, recorder.Body)
			}
		})
	}
}

func TestMultipartRoutingPreservesModelAndFileForAdaptor(t *testing.T) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("model", "whisper-1"); err != nil {
		t.Fatal(err)
	}
	file, err := form.CreateFormFile("file", "audio.wav")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("audio fixture")); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(relayRequestBodyLimit(128, 2048))
	router.POST("/v1/audio/transcriptions", func(c *gin.Context) {
		request, _, err := getModelRequest(c)
		if err != nil || request.Model != "whisper-1" {
			t.Errorf("model unavailable after routing: %v %+v", err, request)
			c.Status(500)
			return
		}
		file, _, err := c.Request.FormFile("file")
		if err != nil {
			t.Error(err)
			c.Status(500)
			return
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil || string(data) != "audio fixture" {
			t.Errorf("adaptor lost upload: %s %v", data, err)
			c.Status(500)
			return
		}
		c.Status(200)
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", &body)
	req.ContentLength = -1
	req.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if req.MultipartForm != nil {
		_ = req.MultipartForm.RemoveAll()
	}
	if w.Code != 200 {
		t.Fatalf("valid upload failed: %d", w.Code)
	}
}

func TestDefaultRelayRequestBodyLimitIs64MiB(t *testing.T) {
	const want = int64(64 << 20)
	if DefaultRelayRequestBodyLimitBytes != want {
		t.Fatalf("default relay request body limit = %d, want %d", DefaultRelayRequestBodyLimitBytes, want)
	}
}

func TestRelayRequestBodyLimitUsesMultipartLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(relayRequestBodyLimit(8, 16))
	router.POST("/v1/files", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/files", strings.NewReader("123456789"))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=test")
	router.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected multipart request to use larger limit, got %d", recorder.Code)
	}
}

func TestIngressTimingAndBodyReuse(t *testing.T) {
	old := common.HotPathMetricsEnabled
	defer func() { common.HotPathMetricsEnabled = old }()
	data := bytes.Repeat([]byte("abcd"), 1024)
	for _, encoding := range []string{"identity", "gzip", "br", "zstd", "disabled"} {
		t.Run(encoding, func(t *testing.T) {
			common.HotPathMetricsEnabled = encoding != "disabled"
			var buf bytes.Buffer
			var writer io.WriteCloser
			switch encoding {
			case "gzip":
				writer = gzip.NewWriter(&buf)
			case "zstd":
				writer, _ = zstd.NewWriter(&buf)
			case "br":
				writer = brotli.NewWriter(&buf)
			default:
				buf.Write(data)
			}
			if writer != nil {
				if _, err := writer.Write(data); err != nil {
					t.Fatal(err)
				}
				if err := writer.Close(); err != nil {
					t.Fatal(err)
				}
			}
			wire := buf.Len()
			var result map[string]interface{}
			r := gin.New()
			r.Use(common.TrackRelayTiming(func(_ *gin.Context, fields map[string]interface{}) { result = fields }), DecompressRequestMiddleware())
			r.POST("/v1/responses", func(c *gin.Context) {
				for range 2 {
					body, err := common.GetRequestBody(c)
					if err != nil || !bytes.Equal(body, data) {
						t.Fatalf("read failed: %v", err)
					}
				}
				c.Status(http.StatusOK)
			})
			req := httptest.NewRequest("POST", "/v1/responses", &buf)
			if encoding != "identity" && encoding != "disabled" {
				req.Header.Set("Content-Encoding", encoding)
			}
			rr := httptest.NewRecorder()
			r.ServeHTTP(rr, req)
			if rr.Code != 200 {
				t.Fatal(rr.Code)
			}
			if encoding == "disabled" {
				if _, ok := result["gateway_wire_bytes"]; ok {
					t.Fatal(result)
				}
				return
			}
			if result["gateway_compression_ratio"] != float64(len(data))/float64(wire) || result["gateway_wire_bytes"] != int64(wire) || result["gateway_decoded_bytes"] != int64(len(data)) || result["gateway_content_encoding"] != encoding || result["gateway_wire_read_ms"] == nil || result["gateway_decompress_ms"] == nil {
				t.Fatal(result)
			}
		})
	}
}

func TestCompressedIngressGuards(t *testing.T) {
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer encoder.Close()
	text := []byte(`{"input":"hello"}`)
	good := encoder.EncodeAll(text, nil)
	bomb := encoder.EncodeAll(bytes.Repeat([]byte{'A'}, 2<<20), nil)
	r := gin.New()
	r.Use(DecompressRequestMiddleware(), RelayRequestBodyLimit())
	r.POST("/v1/responses", func(c *gin.Context) {
		if c.Request.Header.Get("Content-Encoding") != "" || c.Request.Header.Get("Content-Length") != "" || c.Request.ContentLength != -1 {
			t.Fatal("stale headers")
		}
		b, err := common.GetRequestBody(c)
		if err != nil {
			abortRequestBodyError(c, err)
			return
		}
		if !bytes.Equal(b, text) {
			t.Fatal("altered payload")
		}
		if decoding.Load() != 0 {
			t.Fatal("slot held during response")
		}
		c.Status(200)
	})
	for _, tc := range []struct {
		name   string
		enc    []string
		data   []byte
		status int
	}{
		{"mixed case", []string{" ZsTd "}, good, 200},
		{"truncated", []string{"zstd"}, good[:len(good)-1], 400},
		{"corrupt", []string{"gzip"}, text, 400},
		{"bomb", []string{"zstd"}, bomb, 413},
		{"multiple", []string{"gzip", "br"}, text, 415},
		{"stacked", []string{"gzip, br"}, text, 415},
		{"unknown", []string{"unsupported"}, text, 415},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/v1/responses", bytes.NewReader(tc.data))
			req.Header["Content-Encoding"] = tc.enc
			req.Header.Set("Content-Length", "123")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.status || decoding.Load() != 0 {
				t.Fatalf("status=%d outstanding=%d", w.Code, decoding.Load())
			}
		})
	}
}

func TestDecodeCapacityAndCancellation(t *testing.T) {
	r := gin.New()
	entered, done := make(chan struct{}, 8), make(chan struct{}, 8)
	r.Use(DecompressRequestMiddleware())
	r.POST("/", func(c *gin.Context) {
		if c.GetHeader("X-Test") == "hold" {
			entered <- struct{}{}
			<-c.Request.Context().Done()
		}
		c.Status(200)
	})
	send := func(ctx context.Context, encoding, mode string) int {
		req := httptest.NewRequest("POST", "/", strings.NewReader("payload")).WithContext(ctx)
		req.Header.Set("Content-Encoding", encoding)
		req.ContentLength = -1
		req.Header.Set("X-Test", mode)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for range 8 {
		go func() { send(ctx, "br", "hold"); done <- struct{}{} }()
	}
	for range 8 {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("slot allocation failed")
		}
	}
	if send(ctx, "br", "") != 503 || send(ctx, "", "") != 200 {
		t.Error("budget affected ordinary traffic or allowed excess")
	}
	cancel()
	for range 8 {
		<-done
	}
	if decoding.Load() != 0 {
		t.Fatal("leaked decoder capacity")
	}
}
