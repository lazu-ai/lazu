package api

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/oklog/ulid/v2"
	"gorm.io/gorm"
)

func TestShutdownDrainsDiagnosticsBeforeStoppingWriters(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "diagnostics.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Log{}); err != nil {
		t.Fatal(err)
	}
	oldDB, oldRedis := model.ConfiguredTelemetryDB(), common.RedisEnabled
	model.SetTelemetryDB(db)
	common.RedisEnabled = false
	t.Cleanup(func() { model.SetTelemetryDB(oldDB); common.RedisEnabled = oldRedis; raw, _ := db.DB(); raw.Close() })
	// The diagnostics update matches request_ts to the time in the id, so take
	// it from the id: a separate time.Now() can land a millisecond later.
	requestID := common.GenerateRequestID()
	id, err := ulid.ParseStrict(strings.TrimPrefix(requestID, common.RequestIDPrefix))
	if err != nil {
		t.Fatal(err)
	}
	row := model.Log{RequestID: requestID, Type: model.LogTypeConsume, RequestTS: int64(id.Time()), Other: "{}"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set(common.RequestIdKey, row.RequestID)
	model.MarkRequestLogTarget(c, row.RequestID)
	service.RecordRelayTimingDiagnostics(c, map[string]interface{}{"gateway_post_ms": 12})
	drainAPIWriters(func() {
		var result model.Log
		if err := db.First(&result, row.Id).Error; err != nil {
			t.Fatal(err)
		}
		if result.Other == "{}" {
			t.Fatal("stopped writers before queued diagnostics committed")
		}
	})
}

// Use a real signal and a real in-flight response. Isolate the process
// because shutdown permanently closes submission admission.
func TestSIGTERMDrainsInFlightResponse(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix signal semantics")
	}
	if addr := os.Getenv("LAZU_TEST_SIGNAL_ADDR"); addr != "" {
		t.Setenv("SHUTDOWN_DRAIN_DELAY_SECONDS", "1")
		t.Setenv("SHUTDOWN_TIMEOUT_SECONDS", "8")
		t.Setenv("LAZU_BIND_HOST", "127.0.0.1")
		h := newRuntimeHealth()
		h.dependenciesOK = true
		h.dependenciesChecked = time.Now()
		h.snapshotMaxAge = time.Minute
		engine := gin.New()
		engine.GET("/readyz", h.readyz)
		engine.GET("/work", func(c *gin.Context) {
			_, _ = io.WriteString(c.Writer, "start")
			c.Writer.Flush()
			select {
			case <-c.Request.Context().Done():
				return
			case <-time.After(1600 * time.Millisecond):
				_, _ = io.WriteString(c.Writer, "finish")
			}
		})
		srv := newHTTPServer("0", engine)
		srv.BaseContext = func(l net.Listener) context.Context {
			if err := os.WriteFile(addr, []byte(l.Addr().String()), 0600); err != nil {
				t.Error(err)
			}
			return context.Background()
		}
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
		defer stop()
		if err := serveHTTP(ctx, srv, h); err != nil {
			t.Fatal(err)
		}
		return
	}
	addr := filepath.Join(t.TempDir(), "addr")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	proc := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSIGTERMDrainsInFlightResponse$")
	proc.Env = append(os.Environ(), "LAZU_TEST_SIGNAL_ADDR="+addr)
	var out bytes.Buffer
	proc.Stdout = &out
	proc.Stderr = &out
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if proc.ProcessState == nil {
			_ = proc.Process.Kill()
			_ = proc.Wait()
		}
	}()
	var url string
	for url == "" {
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		if data, err := os.ReadFile(addr); err == nil && len(data) > 0 {
			url = "http://" + string(data)
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	client := http.Client{Timeout: 10 * time.Second}
	ready := func() int {
		resp, err := client.Get(url + "/readyz")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if ready() != 200 {
		t.Fatal("was not ready")
	}
	work, err := client.Get(url + "/work")
	if err != nil {
		t.Fatal(err)
	}
	defer work.Body.Close()
	if err = proc.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	for ready() != 503 {
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if data, err := io.ReadAll(work.Body); err != nil || string(data) != "startfinish" {
		t.Fatalf("truncated at shutdown: %q %v", data, err)
	}
	if err = proc.Wait(); err != nil {
		t.Fatalf("unclean shutdown: %v %s", err, out.String())
	}
}
