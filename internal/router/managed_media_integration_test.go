package router

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	gormsqlite "github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"github.com/lazu-ai/lazu/internal/capture"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/middleware"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/storage"
	"github.com/lazu-ai/lazu/internal/worker"
	"github.com/lazu-ai/lazu/pkg/billing"
	"github.com/tidwall/gjson"
)

type taskStorage struct {
	storage.ObjectStorage
	sync.Map
}

func (s *taskStorage) Put(_ context.Context, key string, r io.Reader, _ string) error {
	data, err := io.ReadAll(r)
	s.Store(key, data)
	return err
}
func (s *taskStorage) Get(_ context.Context, key string) (io.ReadCloser, error) {
	value, ok := s.Load(key)
	if !ok {
		return nil, fmt.Errorf("missing object")
	}
	return io.NopCloser(bytes.NewReader(value.([]byte))), nil
}
func (s *taskStorage) Delete(_ context.Context, key string) error { s.Map.Delete(key); return nil }

func taskFixture(t *testing.T, settings string, handler http.HandlerFunc) *deliveryFixture {
	t.Helper()
	return mediaFixtureFor(t, "delivery-fixture", constant.ChannelTypeOpenAI, settings, handler)
}

func mediaFixtureFor(t *testing.T, name string, channelType int, settings string, handler http.HandlerFunc) *deliveryFixture {
	t.Helper()
	before := common.CryptoSecret
	common.CryptoSecret = rand.Text()
	t.Cleanup(func() { common.CryptoSecret = before })
	t.Cleanup(service.SetUserFileStorageClientForTest(&taskStorage{}))
	f := deliveryFixtureFor(t, name, channelType, settings, true, handler)
	if err := model.CoreDB().AutoMigrate(&model.File{}, &model.ProviderCostPrice{}, &model.LedgerLegacySettlementWaiver{}); err != nil {
		t.Fatal(err)
	}
	return f
}

func sampleImage(t *testing.T) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func sampleWAV() []byte { return sampleWAVSeconds(1) }
func sampleWAVSeconds(seconds int) []byte {
	data := make([]byte, 44+16000*seconds)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	for _, p := range [][2]int{{16, 16}, {20, 65537}, {24, 8000}, {28, 16000}, {32, 16<<16 | 2}, {40, len(data) - 44}} {
		binary.LittleEndian.PutUint32(data[p[0]:], uint32(p[1]))
	}
	copy(data[36:], "data")
	return data
}
func runMediaWorker(t *testing.T, id string, want string) model.MediaJob {
	t.Helper()
	end := time.Now().Add(6 * time.Second)
	for {
		var job model.MediaJob
		if err := model.CoreDB().Where("public_id = ?", id).First(&job).Error; err != nil {
			t.Fatal(err)
		}
		if job.Status == want {
			return job
		}
		if job.Status == model.MediaJobStatusFailed || time.Now().After(end) {
			t.Fatalf("job status=%s reason=%s stage=%+v", job.Status, job.ErrorCode, job.OperationInfo())
		}
		if job.LockedAt == 0 && job.Status != model.MediaJobStatusFailed {
			jobs, err := model.ClaimRunnableMediaJobs(time.Now().Add(5*time.Minute), 2, 5*time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			for _, claimed := range jobs {
				if err := worker.ProcessMediaJob(context.Background(), claimed); err != nil {
					t.Fatal(err)
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
}

const managedImageBody = `{"model":"delivery-fixture","prompt":"first","response_format":"b64_json","n":2}`

func TestManagedImageIdempotencyAndPartial(t *testing.T) {
	sample := sampleImage(t)
	f := taskFixture(t, `{"media_tasks":[{"model":"delivery-fixture","endpoint":"image","debit_usd_path":"billing.debit","refund_usd_path":"billing.refund"}]}`, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/images/generations" {
			t.Errorf("unexpected upstream %s", r.URL.Path)
		}
		fmt.Fprintf(w, `{"billing":{"debit":0.027,"refund":0.007},"data":[{"b64_json":"%s"},{"b64_json":"YmFk"}]}`, base64.StdEncoding.EncodeToString(sample))
	})
	status, h, raw := f.call(t, "/v1/images/generations", managedImageBody, "Prefer", "respond-async", "Idempotency-Key", "same-job")
	if status != 202 {
		t.Fatalf("submit=%d %s", status, raw)
	}
	id := gjson.GetBytes(raw, "id").String()
	if id == "" || h.Get("Location") != "/v1/media/jobs/"+id {
		t.Fatalf("missing task: %v %s", h, raw)
	}
	job := runMediaWorker(t, id, model.MediaJobStatusSucceeded)
	if op := job.OperationInfo(); op == nil || len(op.Files) != 1 || op.Files[0].Width != 2 {
		t.Fatalf("invalid partial result: %+v", op)
	}
	if op := job.OperationInfo(); op.Dispatch == nil || op.Dispatch.HTTPStatus != 200 || !op.Dispatch.Sent() || !model.MediaJobProviderExecuted(job) {
		t.Fatalf("missing generation evidence: %+v", op.Dispatch)
	}
	var log model.Log
	if err := model.TelemetryDB().Where("request_id = ? AND type = ?", job.RequestID, model.LogTypeConsume).First(&log).Error; err != nil || log.AmountMicrousd != 10000 || gjson.Get(log.Other, "pending").Exists() || gjson.Get(log.Other, "admin_info.dispatches.0.http_status").Int() != 200 || !gjson.Get(log.Other, "admin_info.dispatches.0.generated").Bool() {
		t.Fatalf("missing log evidence %v %s", err, log.Other)
	}
	evidence := gjson.Get(log.Other, "admin_info.dispatches.0")
	if evidence.Get("cost_state").String() != "reported" || evidence.Get("debit_usd").Float() != .027 || evidence.Get("refund_usd").Float() != .007 || evidence.Get("cost_usd").Float() != .02 || gjson.Get(log.UsageFact, "provider_cost_usd").Float() != .02 {
		t.Fatalf("receipt or net provider cost missing %s %s", evidence, log.UsageFact)
	}
	status, h, raw = f.call(t, "/v1/images/generations", managedImageBody, "Idempotency-Key", "same-job")
	if gjson.GetBytes(raw, "usage.cost").Float() != .01 || gjson.GetBytes(raw, "usage.generated_images").Int() != 1 || strings.Contains(string(raw), "debit") || strings.Contains(string(raw), "refund") {
		t.Fatal("provider receipt leaked to client")
	}
	if status != 200 || h.Get("Idempotency-Replayed") != "true" || gjson.GetBytes(raw, "data.0.b64_json").String() != base64.StdEncoding.EncodeToString(sample) {
		t.Fatalf("replay=%d %s", status, raw)
	}
	status, _, raw = f.call(t, "/v1/images/generations", strings.Replace(managedImageBody, "first", "second", 1), "Idempotency-Key", "same-job")
	if status != 409 {
		t.Fatalf("conflict=%d %s", status, raw)
	}
	status, _, raw = f.call(t, "/v1/media/jobs/"+id+"/content", "")
	if status != 200 || !bytes.Equal(sample, raw) {
		t.Fatalf("content=%d %s", status, raw)
	}
	status, _, raw = f.call(t, "/v1/media/jobs/"+id+"/events", "")
	if status != 200 || !bytes.Contains(raw, []byte("event: done")) {
		t.Fatalf("events=%d %s", status, raw)
	}
	f.ledger(t, 10000, 1, 1)
	drainRelayDiagnosticFixture(t)
	var charges []model.Log
	if err := model.TelemetryDB().Where("type = ?", model.LogTypeConsume).Find(&charges).Error; err != nil || len(charges) != 1 || charges[0].AmountMicrousd != 10000 {
		t.Fatalf("replaying delivery created another usage row: err=%v count=%d", err, len(charges))
	}
}

func TestManagedAudioResult(t *testing.T) {
	data := sampleWAV()
	f := taskFixture(t, "{}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(data)
	})
	status, _, raw := f.call(t, "/v1/audio/speech", `{"model":"delivery-fixture","input":"hello","voice":"sample","response_format":"wav"}`, "Prefer", "respond-async")
	if status != 202 {
		t.Fatalf("submit=%d %s", status, raw)
	}
	id := gjson.GetBytes(raw, "id").String()
	job := runMediaWorker(t, id, model.MediaJobStatusSucceeded)
	if job.OperationInfo().Seconds != 1 {
		t.Fatalf("unverified audio duration")
	}
	status, _, raw = f.call(t, "/v1/media/jobs/"+id+"/result", "")
	if status != 200 || !bytes.Equal(raw, data) {
		t.Fatalf("wrong audio result %d %.160s", status, raw)
	}
	// The single audio artifact costs exactly the hold. No adjustment is due.
	f.ledger(t, 10000, 1, 1)
}

func TestManagedLongSpeechUsesVerifiedDuration(t *testing.T) {
	data := sampleWAVSeconds(61)
	f := taskFixture(t, `{"media_tasks":[{"model":"delivery-fixture","endpoint":"audio","max_seconds":120}]}`, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(data)
	})
	rate := .001
	if err := model.UpsertActiveModelSellPrice(model.ModelSellPrice{ModelName: "delivery-fixture", ChannelGroup: model.ChannelLaneStable, SecondUSD: &rate, Active: true}); err != nil {
		t.Fatal(err)
	}
	model.RefreshPricing()
	body := `{"model":"delivery-fixture","input":"read this aloud","voice":"sample","response_format":"wav"}`
	status, h, raw := f.call(t, "/v1/audio/speech", body, "Prefer", "respond-async", "Idempotency-Key", "long-speech")
	if status != 202 {
		t.Fatalf("submit=%d %.200s", status, raw)
	}
	job := runMediaWorker(t, gjson.GetBytes(raw, "id").String(), model.MediaJobStatusSucceeded)
	if job.OperationInfo().Seconds != 61 {
		t.Fatal("wrong verified duration")
	}
	status, h, raw = f.call(t, h.Get("Location")+"/result", "")
	if status != 200 || !bytes.Equal(data, raw) || h.Get("X-Lazu-Cost-USD") != "0.061000" {
		t.Fatalf("delivery=%d cost=%s bytes=%d", status, h.Get("X-Lazu-Cost-USD"), len(raw))
	}
	status, h, raw = f.call(t, "/v1/audio/speech", body, "Idempotency-Key", "long-speech")
	if status != 200 || !bytes.Equal(data, raw) || h.Get("Idempotency-Replayed") != "true" {
		t.Fatal("lost original audio")
	}
	f.balance(t, 61000, 1)
}

func TestManagedReceiptRecoveryNeverReposts(t *testing.T) {
	j := journalFixture(t, true)
	sample := base64.StdEncoding.EncodeToString(sampleImage(t))
	var posts atomic.Int32
	var key atomic.Value
	f := taskFixture(t, `{"media_tasks":[{"model":"delivery-fixture","endpoint":"image","status_path":"/tasks/{id}","lookup_path":"/receipts/{id}"}]}`, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			posts.Add(1)
			key.Store(r.Header.Get("Idempotency-Key"))
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
			return
		}
		if r.Header.Get("Authorization") != "Bearer local-upstream" {
			t.Error("lost bound credential")
		}
		switch r.URL.Path {
		case "/receipts/" + key.Load().(string):
			io.WriteString(w, `{"status":"running","id":"original"}`)
		case "/tasks/original":
			fmt.Fprintf(w, `{"id":"original","status":"succeeded","data":[{"b64_json":%q}]}`, sample)
		default:
			t.Errorf("unexpected lookup %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	status, _, raw := f.call(t, "/v1/images/generations", managedImageBody, "Prefer", "respond-async", "Idempotency-Key", "lost")
	if status != 202 {
		t.Fatalf("submit=%d %s", status, raw)
	}
	id := gjson.GetBytes(raw, "id").String()
	job := runMediaWorker(t, id, model.MediaJobStatusSucceeded)
	if posts.Load() != 1 || key.Load() != id || job.UpstreamJobID != "original" {
		t.Fatalf("recovery posts=%d key=%s task=%s", posts.Load(), key.Load(), job.UpstreamJobID)
	}
	f.ledger(t, 10000, 3, 1)
	awaitJournal(t, j)
	for part := 0; part <= job.Attempts; part++ {
		ref := capture.Ref{ID: job.RequestID, Actor: job.ActorID(), Project: job.ProjectID, Token: *job.TokenID, Part: part}
		m, err := j.Inspect(t.Context(), ref)
		if err != nil || m.State != "local" || len(m.Bodies) == 0 {
			t.Fatalf("missing recovery capture %d: %v %+v", part, err, m)
		}
		if part == 0 && len(m.Bodies) != 4 {
			t.Fatalf("detached submission not recorded: %+v", m.Bodies)
		}
		if part == job.Attempts {
			last := m.Bodies[len(m.Bodies)-1]
			if last.Side != capture.Artifact || last.ObservedDigest != job.OperationInfo().Files[0].SHA256 || last.Bytes != 0 || last.FileID != job.OperationInfo().Files[0].FileID {
				t.Fatal("artifact did not match")
			}
		}
	}
}

func TestManagedEditResolvesEveryFileOnce(t *testing.T) {
	first := sampleImage(t)
	var second bytes.Buffer
	if err := png.Encode(&second, image.NewGray(image.Rect(0, 0, 5, 6))); err != nil {
		t.Fatal(err)
	}
	f := mediaFixtureFor(t, "gpt-image-2", constant.ChannelTypeOpenAI, "{}", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/edits" || r.FormValue("model") != "gpt-image-2" || r.FormValue("n") != "2" {
			t.Errorf("unexpected edit %s %v", r.URL.Path, r.Form)
		}
		image, _, err := r.FormFile("image")
		if err != nil {
			t.Error(err)
			return
		}
		defer image.Close()
		b, _ := io.ReadAll(image)
		if !bytes.Equal(b, first) {
			t.Error("reference changed")
		}
		fmt.Fprintf(w, `{"data":[{"b64_json":%q},{"b64_json":%q}]}`, base64.StdEncoding.EncodeToString(first), base64.StdEncoding.EncodeToString(second.Bytes()))
	})
	edit := func() (int, http.Header, []byte) {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		for k, v := range map[string]string{"model": "gpt-image-2", "prompt": "edit", "response_format": "b64_json", "n": "2"} {
			if err := form.WriteField(k, v); err != nil {
				t.Fatal(err)
			}
		}
		part, err := form.CreateFormFile("image", "test.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(first); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		return f.call(t, "/v1/images/edits", body.String(), "Content-Type", form.FormDataContentType(), "Idempotency-Key", "edit", "Prefer", "respond-async")
	}
	status, _, raw := edit()
	if status != 202 {
		t.Fatalf("edit=%d %.200s", status, raw)
	}
	id := gjson.GetBytes(raw, "id").String()
	job := runMediaWorker(t, id, model.MediaJobStatusSucceeded)
	if len(job.OperationInfo().Files) != 2 {
		t.Fatal("missing output")
	}
	status, h, raw := edit()
	if status != 202 || h.Get("Idempotency-Replayed") != "true" || gjson.GetBytes(raw, "id").String() != id {
		t.Fatalf("boundary changed digest: %d %.250s", status, raw)
	}
	for path, expected := range map[string][]byte{"/content?index=0": first, "/content?index=1": second.Bytes()} {
		status, _, raw = f.call(t, "/v1/media/jobs/"+id+path, "")
		if status != 200 || !bytes.Equal(raw, expected) {
			t.Fatalf("file %s %d %.160s", path, status, raw)
		}
	}
	status, _, raw = f.call(t, "/v1/media/jobs/"+id+"/result", "")
	if status != 200 || gjson.GetBytes(raw, "usage.cost").Float() != .01 || gjson.GetBytes(raw, "data.1.b64_json").String() != base64.StdEncoding.EncodeToString(second.Bytes()) {
		t.Fatalf("image result=%d %.200s", status, raw)
	}
	f.ledger(t, 10000, 1, 1)
}

func TestManagedWaitRecoveryAndCancellation(t *testing.T) {
	data := sampleWAV()
	var posts atomic.Int32
	f := taskFixture(t, `{"media_tasks":[{"model":"delivery-fixture","endpoint":"music","status_path":"/tasks/{id}"}]}`, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			posts.Add(1)
			if r.URL.Path != "/v1/audio/music" || r.Header.Get("Prefer") != "respond-async" {
				t.Errorf("music path %q, prefer %q", r.URL.Path, r.Header.Get("Prefer"))
			}
			w.WriteHeader(202)
			io.WriteString(w, `{"id":"original","status":"queued"}`)
			return
		}
		if r.URL.Path != "/tasks/original" {
			t.Errorf("wrong task %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(data)
	})
	status, h, raw := f.call(t, "/v1/audio/music", `{"model":"delivery-fixture","input":"instrumental","response_format":"wav"}`, "Prefer", "wait=1")
	loc := h.Get("Location")
	id := h.Get("X-Lazu-Media-Job-Id")
	if status != 504 || id == "" || loc != "/v1/media/jobs/"+id {
		t.Fatalf("timeout=%d %s %.250s", status, loc, raw)
	}
	status, _, raw = f.call(t, loc+"/cancel", "{}")
	if status != 200 || !gjson.GetBytes(raw, "cancel_requested").Bool() || gjson.GetBytes(raw, "status").String() == "failed" {
		t.Fatalf("cancellation %d %.250s", status, raw)
	}
	runMediaWorker(t, id, model.MediaJobStatusSucceeded)
	status, h, raw = f.call(t, loc+"/result", "")
	if status != 200 || h.Get("X-Lazu-Cost-USD") != "0.010000" || !bytes.Equal(data, raw) || posts.Load() != 1 {
		t.Fatalf("late result=%d posts=%d %.120s", status, posts.Load(), raw)
	}
	f.ledger(t, 10000, 2, 1)
	if err := model.CoreDB().Model(&model.Token{}).Where("id = ?", 991).Update("status", common.TokenStatusDisabled).Error; err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "/events", "/result", "/content"} {
		status, _, raw = f.call(t, loc+suffix, "")
		if status < 400 || status >= 500 || bytes.Contains(raw, data) {
			t.Fatalf("revoked %q returned %d", suffix, status)
		}
	}
}

func TestManagedImageKeepsQuotedRateAfterPriceChange(t *testing.T) {
	sample := base64.StdEncoding.EncodeToString(sampleImage(t))
	f := taskFixture(t, "{}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data":[{"b64_json":%q}]}`, sample)
	})
	status, _, raw := f.call(t, "/v1/images/generations", managedImageBody, "Prefer", "respond-async")
	if status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	if err := model.CoreDB().Model(&model.ModelSellPrice{}).Where("model_name = ?", "delivery-fixture").Updates(map[string]any{"request_usd": 1, "pricing_version": 2}).Error; err != nil {
		t.Fatal(err)
	}
	model.RefreshPricing()
	job := runMediaWorker(t, gjson.GetBytes(raw, "id").String(), model.MediaJobStatusSucceeded)
	status, h, result := f.call(t, "/v1/media/jobs/"+job.PublicID+"/result", "")
	if status != 200 || h.Get("X-Lazu-Cost-USD") != "0.010000" || gjson.GetBytes(result, "usage.cost").Float() != .01 {
		t.Fatalf("replay repriced %d %.500s", status, result)
	}
	if job.OperationInfo().Rates == nil {
		t.Fatal("lost admission rates")
	}
	f.ledger(t, 10000, 1, 1)
}

func TestManagedImageWithoutSignerCanRecoverAuthorizedContent(t *testing.T) {
	sample := sampleImage(t)
	f := taskFixture(t, "{}", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"data":[{"b64_json":"%s"}]}`, base64.StdEncoding.EncodeToString(sample))
	})
	status, h, body := f.call(t, "/v1/images/generations", `{"model":"delivery-fixture","prompt":"first","response_format":"url","n":1}`, "Prefer", "respond-async")
	if status != 202 {
		t.Fatalf("status=%d %s", status, body)
	}
	id := gjson.GetBytes(body, "id").String()
	runMediaWorker(t, id, model.MediaJobStatusSucceeded)
	status, _, raw := f.call(t, h.Get("Location")+"/result", "")
	link := gjson.GetBytes(raw, "data.0.url").String()
	if status != 200 || link != "/v1/media/jobs/"+id+"/content?index=0" {
		t.Fatalf("invalid recovery link %d %s", status, raw)
	}
	code, _, result := f.call(t, link, "")
	if code != 200 || !bytes.Equal(result, sample) {
		t.Fatalf("not readable: %d", code)
	}
	code, _, _ = f.call(t, link, "", "Authorization", "Bearer invalid")
	if code < 400 {
		t.Fatalf("missing authorization: %d", code)
	}
	f.ledger(t, 10000, 1, 1)
}

func TestNativeImageDeliveryAndNetSettlement(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		success    bool
	}{
		{"empty", `{"data":[]}`, false},
		{"in band failure", `{"error":{"message":"secret-prompt-echo"},"data":[{"url":"https://example.org/ignored"}]}`, false},
		{"receipt only", `{"data":[{"task_id":"pending"}]}`, false},
		{"partial", `{"data":[{"url":"https://example.org/a"},{"error":{"message":"failed"}}]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := taskFixture(t, "{}", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, tc.body)
			})
			status, h, raw := f.call(t, "/v1/images/generations", managedImageBody)
			if !tc.success {
				if status < 400 || h.Get("x-should-retry") != "false" || bytes.Contains(raw, []byte("secret-prompt-echo")) {
					t.Fatalf("invalid result: %d %v %s", status, h, raw)
				}
				f.balance(t, 0, 1)
				return
			}
			if status != 200 || gjson.GetBytes(raw, "data.0.url").String() == "" {
				t.Fatalf("lost valid output %d %s", status, raw)
			}
			f.ledger(t, 10000, 1, 1)
		})
	}
}

func TestNativeTTSBrokenBodyDeliveryAndLedger(t *testing.T) {
	for _, encoding := range []string{"Content-Length: 100", "Transfer-Encoding: chunked"} {
		t.Run(encoding, func(t *testing.T) {
			f := taskFixture(t, "{}", func(w http.ResponseWriter, r *http.Request) {
				conn, buf, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				defer conn.Close()
				fmt.Fprintf(buf, "HTTP/1.1 200 OK\r\nContent-Type: audio/mpeg\r\n%s\r\n\r\n", encoding)
				if strings.HasPrefix(encoding, "Transfer") {
					fmt.Fprint(buf, "3\r\nmp3\r\n")
				} else {
					fmt.Fprint(buf, "mp3")
				}
				buf.Flush()
			})
			req, err := http.NewRequest(http.MethodPost, f.gateway.URL+"/v1/audio/speech", strings.NewReader(`{"model":"delivery-fixture","input":"hello","voice":"sample","response_format":"mp3"}`))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+f.key)
			resp, err := f.gateway.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			raw, readErr := io.ReadAll(resp.Body)
			if resp.StatusCode != 200 || string(raw) != "mp3" || strings.HasPrefix(encoding, "Content") && readErr == nil {
				t.Fatalf("invalid partial body: %d %q %v", resp.StatusCode, raw, readErr)
			}
			// The legacy endpoint bills the input at the configured flat
			// rate even after a partial delivery. Never mark it complete.
			f.ledger(t, 10000, 1, 1)
			var row model.Log
			if err := model.CoreDB().Where("type = ?", model.LogTypeConsume).First(&row).Error; err != nil {
				t.Fatal(err)
			}
			d := gjson.Get(row.Other, "admin_info.dispatches.0")
			if d.Get("delivery").String() != "interrupted" || d.Get("complete").Bool() || d.Get("error_code").String() == "" {
				t.Errorf("missing delivery failure: %s", row.Other)
			}
		})
	}
}

func TestManagedCancelRequiresTerminalConfirmation(t *testing.T) {
	for _, confirmed := range []bool{true, false} {
		t.Run(fmt.Sprint(confirmed), func(t *testing.T) {
			var posts, cancels, polls atomic.Int32
			sample := base64.StdEncoding.EncodeToString(sampleImage(t))
			f := taskFixture(t, `{"media_tasks":[{"model":"delivery-fixture","endpoint":"image","status_path":"/tasks/{id}","cancel_path":"/cancel/{id}"}]}`, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "POST /v1/images/generations":
					posts.Add(1)
					w.WriteHeader(202)
					io.WriteString(w, `{"id":"original","status":"queued"}`)
				case "DELETE /cancel/original":
					cancels.Add(1)
					w.WriteHeader(202)
					io.WriteString(w, `{"accepted":true}`)
				case "GET /tasks/original":
					if polls.Add(1) == 1 {
						io.WriteString(w, `{"id":"original","status":"running"}`)
						return
					}
					if confirmed {
						io.WriteString(w, `{"id":"original","status":"cancelled"}`)
						return
					}
					fmt.Fprintf(w, `{"id":"original","status":"completed","data":[{"b64_json":"%s"}]}`, sample)
				default:
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
				}
			})
			status, _, raw := f.call(t, "/v1/images/generations", managedImageBody, "Prefer", "respond-async")
			id := gjson.GetBytes(raw, "id").String()
			if status != 202 || id == "" {
				t.Fatalf("submit=%d %s", status, raw)
			}
			for i := 0; i < 2; i++ {
				status, _, body := f.call(t, "/v1/media/jobs/"+id+"/cancel", "{}")
				if status != 200 || !gjson.GetBytes(body, "cancel_requested").Bool() || gjson.GetBytes(body, "status").String() == "failed" {
					t.Fatalf("cancel=%d %s", status, body)
				}
			}
			if confirmed {
				job := runMediaWorker(t, id, model.MediaJobStatusFailed)
				if job.ErrorCode != "generation_canceled" {
					t.Fatalf("not confirmed: %s", job.ErrorCode)
				}
				f.balance(t, 0, 4)
			} else {
				runMediaWorker(t, id, model.MediaJobStatusSucceeded)
				f.ledger(t, 10000, 4, 1)
			}
			if posts.Load() != 1 || cancels.Load() != 1 || polls.Load() != 2 {
				t.Fatalf("POST=%d DELETE=%d GET=%d", posts.Load(), cancels.Load(), polls.Load())
			}
		})
	}
}

// Keep the upstream and the file contents outside each killed process.
// Each restart opens the same SQLite file with no surviving Go state.
type crashStorage struct {
	taskStorage
	path string
}

func (s *crashStorage) Put(_ context.Context, _ string, r io.Reader, _ string) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, b, 0600)
}
func (s *crashStorage) Get(_ context.Context, _ string) (io.ReadCloser, error) {
	return os.Open(s.path)
}

func TestManagedMediaProcessRecovery(t *testing.T) {
	const route = "/v1/images/generations"
	dir := os.Getenv("LAZU_TEST_KILL_MEDIA")
	if os.Getenv("LAZU_TEST_MEDIA_STAGE") == "" {
		dir = t.TempDir()
	}
	file := filepath.Join(dir, "operation.db")
	open := func() *gorm.DB {
		t.Helper()
		db, err := gorm.Open(gormsqlite.Open(file), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		sql, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		sql.SetMaxOpenConns(1)
		old, log := model.CoreDB(), model.ConfiguredTelemetryDB()
		model.SetCoreDB(db)
		model.SetTelemetryDB(db)
		model.EnsureColumnNamesInitialized()
		model.RefreshPricing()
		t.Cleanup(service.SetUserFileStorageClientForTest(&crashStorage{path: filepath.Join(dir, "artifact")}))
		t.Cleanup(func() {
			drainRelayDiagnosticFixture(t)
			model.SetCoreDB(old)
			model.SetTelemetryDB(log)
			_ = sql.Close()
		})
		return db
	}
	claim := func(hours int) model.MediaJob {
		t.Helper()
		rows, err := model.ClaimRunnableMediaJobs(time.Now().Add(time.Duration(hours)*time.Hour), 1, time.Minute)
		if err != nil || len(rows) != 1 {
			t.Fatalf("expected one reclaimable operation, got %d, err=%v", len(rows), err)
		}
		return rows[0]
	}
	if phase := os.Getenv("LAZU_TEST_MEDIA_STAGE"); phase != "" {
		common.UsingSQLite = true
		common.RedisEnabled = false
		common.MemoryCacheEnabled = false
		common.CryptoSecret = os.Getenv("LAZU_TEST_MEDIA_CRYPTO")
		if common.CryptoSecret == "" || os.Getenv("LAZU_TEST_KILL_MEDIA") == "" {
			t.Fatal("missing process recovery fixture")
		}
		db := open()
		var ch model.Channel
		if err := db.First(&ch, 991).Error; err != nil || ch.BaseURL == nil {
			t.Fatal(err)
		}
		allowLocalRelayUpstream(t, *ch.BaseURL)
		crash := func() {
			if err := os.WriteFile(filepath.Join(dir, phase), []byte("interrupted"), 0600); err != nil {
				panic(err)
			}
			p, err := os.FindProcess(os.Getpid())
			if err != nil {
				panic(err)
			}
			if err = p.Kill(); err != nil {
				panic(err)
			}
		}
		switch phase {
		case "submission":
			gin.SetMode(gin.TestMode)
			engine := gin.New()
			engine.Use(middleware.RequestId())
			SetRelayRouter(engine)
			f := deliveryFixture{gateway: httptest.NewServer(engine), key: "sk-stream-accounting-key"}
			status, _, body := f.call(t, route, managedImageBody, "Idempotency-Key", "crash", "Prefer", "respond-async")
			if status != 202 {
				t.Fatalf("submit failed: %d %.180s", status, body)
			}
			end := time.Now().Add(5 * time.Second)
			for time.Now().Before(end) {
				if _, err := os.Stat(filepath.Join(dir, "received")); err == nil {
					crash()
				}
				time.Sleep(10 * time.Millisecond)
			}
		case "receipt":
			if err := worker.ProcessMediaJob(t.Context(), claim(1)); err != nil {
				t.Fatal(err)
			}
			crash()
		case "files":
			if err := db.Callback().Update().After("gorm:commit_or_rollback_transaction").Register("test:after-storage", func(tx *gorm.DB) {
				patch, _ := tx.Statement.Dest.(map[string]any)
				if op, ok := patch["operation"].(model.JSONValue); ok && gjson.GetBytes(op, "phase").String() == "stored" && tx.Error == nil && tx.RowsAffected == 1 {
					crash()
				}
			}); err != nil {
				t.Fatal(err)
			}
			if err := worker.ProcessMediaJob(t.Context(), claim(2)); err != nil {
				t.Fatal(err)
			}
		case "settlement":
			job := claim(3)
			job.ArtifactFileID = job.OperationInfo().Files[0].FileID
			if _, err := model.SettleMediaJobBilling(job, time.Now()); err != nil {
				t.Fatal(err)
			}
			crash()
		}
		t.Fatal("did not reach requested crash point")
	}

	var posts, reads atomic.Int32
	sample := sampleImage(t)
	f := taskFixture(t, `{"media_tasks":[{"model":"delivery-fixture","endpoint":"image","status_path":"/tasks/{id}","lookup_path":"/receipts/{id}","debit_usd_path":"invoice.total"}]}`, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			posts.Add(1)
			_, _ = io.Copy(io.Discard, r.Body)
			if err := os.WriteFile(filepath.Join(dir, "received"), []byte(r.Header.Get("Idempotency-Key")), 0600); err != nil {
				t.Error(err)
			}
			select {
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
				t.Error("lost process did not close connection")
			}
		case strings.HasPrefix(r.URL.Path, "/receipts/"):
			reads.Add(1)
			key, _ := os.ReadFile(filepath.Join(dir, "received"))
			if len(key) == 0 || r.URL.Path != "/receipts/"+string(key) {
				t.Error("lookup did not use the original operation")
			}
			_, _ = io.WriteString(w, `{"status":"running","id":"original"}`)
		case r.URL.Path == "/tasks/original":
			reads.Add(1)
			_, _ = fmt.Fprintf(w, `{"id":"original","status":"succeeded","invoice":{"total":0.011},"data":[{"b64_json":%q}]}`, base64.StdEncoding.EncodeToString(sample))
		default:
			t.Errorf("unexpected call %s", r.URL.Path)
		}
	})
	if err := model.CoreDB().Exec("VACUUM INTO ?", file).Error; err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"submission", "receipt", "files", "settlement"} {
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		proc := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestManagedMediaProcessRecovery$")
		proc.Env = append(os.Environ(), "LAZU_TEST_KILL_MEDIA="+dir, "LAZU_TEST_MEDIA_STAGE="+phase, "LAZU_TEST_MEDIA_CRYPTO="+common.CryptoSecret)
		data, err := proc.CombinedOutput()
		cancel()
		if _, markerErr := os.Stat(filepath.Join(dir, phase)); markerErr != nil || err == nil {
			t.Fatalf("missed %s: %v %v %s", phase, err, markerErr, data)
		}
	}
	db := open()
	last := claim(4)
	if last.UpstreamJobID != "original" || last.BillingSettledAt == 0 || last.OperationInfo().Phase != "stored" {
		t.Fatalf("lost checkpoint: attempts=%d", last.Attempts)
	}
	if err := worker.ProcessMediaJob(t.Context(), last); err != nil {
		t.Fatal(err)
	}
	status, h, body := f.call(t, route, managedImageBody, "Idempotency-Key", "crash")
	if status != 200 || h.Get("Idempotency-Replayed") != "true" || gjson.GetBytes(body, "data.0.b64_json").String() != base64.StdEncoding.EncodeToString(sample) {
		t.Fatalf("wrong replay %d %.160s", status, body)
	}
	if posts.Load() != 1 || reads.Load() != 2 {
		t.Fatalf("unexpected work: posts=%d reads=%d", posts.Load(), reads.Load())
	}
	var rows []model.Log
	if err := db.Where("request_id = ? AND type = ?", last.RequestID, model.LogTypeConsume).Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].AmountMicrousd != 10000 {
		t.Fatalf("lost or duplicated settlement: rows=%d err=%v", len(rows), err)
	}
	proof := gjson.Get(rows[0].Other, "admin_info.dispatches.0")
	if proof.Get("cost_usd").Float() != .011 || proof.Get("cost_state").String() != "reported" || !proof.Get("receipt_confirmed").Bool() || proof.Get("headers_written").Bool() || proof.Get("http_status").Int() != 0 {
		t.Fatalf("receipt recovery lost evidence or invented HTTP state %s", rows[0].Other)
	}
	f.ledger(t, 10000, 3, 1)
}

func TestFailedMediaPurchaseIsIndependentOfHoldRefund(t *testing.T) {
	for _, credit := range []string{"0", "0.027"} {
		t.Run("credit_"+credit, func(t *testing.T) {
			f := taskFixture(t, `{"media_tasks":[{"model":"delivery-fixture","endpoint":"image","debit_usd_path":"billing.debit","refund_usd_path":"billing.credit"}]}`, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"status":"failed","error":{"message":"no output"},"billing":{"debit":0.027,"credit":%s}}`, credit)
			})
			status, _, raw := f.call(t, "/v1/images/generations", managedImageBody, "Prefer", "respond-async", "Idempotency-Key", "no-output")
			if status != 202 {
				t.Fatalf("submit %d %s", status, raw)
			}
			job := runMediaWorker(t, gjson.GetBytes(raw, "id").String(), model.MediaJobStatusFailed)
			f.balance(t, 0, 1)
			deadline := time.Now().Add(3 * time.Second)
			var row model.Log
			for {
				var rows []model.Log
				if err := model.TelemetryDB().Where("request_id = ? AND type = ?", job.RequestID, model.LogTypeError).Find(&rows).Error; err != nil {
					t.Fatal(err)
				}
				if len(rows) == 1 {
					row = rows[0]
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("expected one terminal failure row, got %d", len(rows))
				}
				time.Sleep(10 * time.Millisecond)
			}
			d := gjson.Get(row.Other, "admin_info.dispatches.0")
			if row.AmountMicrousd != 0 || !gjson.Get(row.Other, "refunded").Bool() || d.Get("cost_state").String() != "reported" || d.Get("debit_usd").Float() != .027 || d.Get("refund_usd").Raw != credit || d.Get("cost_usd").Float() != .027-gjson.Parse(credit).Float() {
				t.Fatalf("customer and provider refunds conflated %s", row.Other)
			}
		})
	}
}

func TestImageDeliveryParity(t *testing.T) {
	for _, mode := range []string{"direct", "async", "managed-sync"} {
		t.Run(mode, func(t *testing.T) {
			sample := base64.StdEncoding.EncodeToString(sampleImage(t))

			settings := "{}"
			if mode == "managed-sync" {
				settings = `{"media_tasks":[{"model":"gpt-image-2","endpoint":"image"}]}`
			}
			f := mediaFixtureFor(t, "gpt-image-2", constant.ChannelTypeOpenAI, settings, func(w http.ResponseWriter, r *http.Request) {

				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"created":1700000000,"data":[{"b64_json":"%s","revised_prompt":"private-revision"}],"usage":{"input_tokens":5,"output_tokens":6,"output_tokens_details":{"image_tokens":6},"total_tokens":11,"cost":0.95137}}`, sample)
			})
			hdr := []string{}
			if mode == "async" {
				hdr = []string{"Prefer", "respond-async", "Idempotency-Key", "abc"}
			}
			if mode == "managed-sync" {
				done := make(chan struct{})
				stopped := make(chan struct{})
				defer func() { close(done); <-stopped }()
				go func() {
					defer close(stopped)
					for {
						select {
						case <-done:
							return
						case <-time.After(30 * time.Millisecond):
							jobs, _ := model.ClaimRunnableMediaJobs(time.Now(), 2, 5*time.Minute)
							for _, j := range jobs {
								_ = worker.ProcessMediaJob(context.Background(), j)
							}
						}
					}
				}()
			}
			status, h, raw := f.call(t, "/v1/images/generations", `{"model":"gpt-image-2","prompt":"first","n":1}`, hdr...)
			if mode == "async" {
				if status != 202 {
					t.Fatalf("initial %d %.250s", status, raw)
				}
				job := runMediaWorker(t, gjson.GetBytes(raw, "id").String(), model.MediaJobStatusSucceeded)
				for _, secret := range []string{"private-revision", sample, "0.95137"} {
					if bytes.Contains(job.Operation, []byte(secret)) {
						t.Fatal("private contents in operation")
					}
				}
				status, _, raw = f.call(t, h.Get("Location")+"/result", "")
			}
			result := gjson.ParseBytes(raw)
			if status != 200 || result.Get("data.0.b64_json").String() != sample ||
				result.Get("data.0.revised_prompt").String() != "private-revision" || result.Get("created").Int() != 1700000000 ||
				result.Get("usage.cost").Float() != 0.01 || result.Get("usage.total_tokens").Int() != 11 || result.Get("usage.output_tokens_details.image_tokens").Int() != 6 {
				t.Fatalf("delivery status=%d body=%.700s", status, raw)
			}
			f.ledger(t, 10000, 1, 1)
		})
	}
}

func TestNativeImageDeliveryParity(t *testing.T) {
	sample := base64.StdEncoding.EncodeToString(sampleImage(t))
	for _, test := range []struct {
		name, reply   string
		input, output int64
	}{
		{"gemini-2.5-flash-image", fmt.Sprintf(`{"candidates":[{"content":{"parts":[{"text":"ignore"},{"inlineData":{"mimeType":"image/png","data":%q}}]}}],"usageMetadata":{"promptTokenCount":20}}`, sample), 20, 258},
		{"imagen-4.0-generate-001", fmt.Sprintf(`{"predictions":[{"raiFilteredReason":"blocked"},{"bytesBase64Encoded":%q}]}`, sample), 258, 0},
		{"gemini-3.1-flash-image", `{"promptFeedback":{"blockReason":"SAFETY"}}`, 0, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, test.reply)
			}
			body := fmt.Sprintf(`{"model":%q,"prompt":"a tree"}`, test.name)
			if test.input > 0 {
				t.Run("direct", func(t *testing.T) {
					f := mediaFixtureFor(t, test.name, constant.ChannelTypeGemini, "{}", handler)
					status, _, raw := f.call(t, "/v1/images/generations", body)
					r := gjson.ParseBytes(raw)
					if status != 200 || r.Get("data.0.b64_json").String() != sample || r.Get("usage.total_tokens").Int() != test.input+test.output || r.Get("usage.cost").Float() != .01 {
						t.Fatalf("direct=%d %.800s", status, raw)
					}
					f.ledger(t, 10000, 1, 1)
				})
			}
			f := mediaFixtureFor(t, test.name, constant.ChannelTypeGemini, "{}", handler)
			status, h, raw := f.call(t, "/v1/images/generations", body, "Prefer", "respond-async")
			if status != 202 {
				t.Fatalf("submit=%d %.400s", status, raw)
			}
			id := gjson.GetBytes(raw, "id").String()
			if test.input == 0 {
				job := runMediaWorker(t, id, model.MediaJobStatusFailed)
				if job.ErrorCode != "prompt_blocked" {
					t.Fatalf("block=%s", job.ErrorCode)
				}
				f.balance(t, 0, 1)
				return
			}
			runMediaWorker(t, id, model.MediaJobStatusSucceeded)
			status, _, raw = f.call(t, h.Get("Location")+"/result", "")
			res := gjson.ParseBytes(raw)
			if status != 200 || res.Get("data.0.b64_json").String() != sample || res.Get("usage.input_tokens").Int() != test.input || res.Get("usage.output_tokens").Int() != test.output || res.Get("usage.cost").Float() != .01 {
				t.Fatalf("delivery=%d %.800s", status, raw)
			}
			f.ledger(t, 10000, 1, 1)
		})
	}
}

func TestManagedSeedreamLayers(t *testing.T) {
	const name = "seedream-5.0-pro"
	sample := base64.StdEncoding.EncodeToString(sampleImage(t))
	f := mediaFixtureFor(t, name, constant.ChannelTypeOpenAI, "{}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data":[{"b64_json":%q,"size":"4096x4096","name":"tree","z_index":0,"description":"green","bounding_box":{"x":10}},{"error":{"code":"blocked"}},{"b64_json":%q,"z_index":2}],"usage":{"input_images":1,"generated_images":3,"cost":50}}`, sample, sample)
	})
	layer, high, ref := .01, .02, .003
	prices := &billing.ImagePrices{OutputUSD: .01, PixelThreshold: 2610000, HighResolutionOutputUSD: &high, LayerUSD: &layer, HighResolutionLayerUSD: &high, ReferenceUSD: &ref}
	if err := model.UpsertActiveModelSellPrice(model.ModelSellPrice{ModelName: name, ChannelGroup: model.ChannelLaneStable, RequestUSD: &prices.OutputUSD, ImagePricing: prices, Active: true}); err != nil {
		t.Fatal(err)
	}
	model.RefreshPricing()
	status, h, raw := f.call(t, "/v1/images/generations", fmt.Sprintf(`{"model":%q,"prompt":"layers","image":"data:image/png;base64,%s","layer_decomposition":true}`, name, sample), "Prefer", "respond-async")
	if status != 202 {
		t.Fatalf("submit=%d %.400s", status, raw)
	}
	runMediaWorker(t, gjson.GetBytes(raw, "id").String(), model.MediaJobStatusSucceeded)
	status, _, raw = f.call(t, h.Get("Location")+"/result", "")
	res := gjson.ParseBytes(raw)
	for path, want := range map[string]string{"data.0.size": "2x2", "data.0.name": "tree", "data.0.z_index": "0", "data.0.description": "green", "data.0.bounding_box.x": "10", "data.1.z_index": "2", "usage.input_images": "1", "usage.generated_images": "2", "usage.cost": "0.023"} {
		if status != 200 || res.Get(path).String() != want {
			t.Fatalf("%s=%s want %s status=%d %.700s", path, res.Get(path), want, status, raw)
		}
	}
	f.balance(t, 23000, 1)
}

func TestImageFixedRequestPriceIsIndependentOfDelivery(t *testing.T) {
	for _, mode := range []string{"direct", "async"} {
		t.Run(mode, func(t *testing.T) {
			sample := base64.StdEncoding.EncodeToString(sampleImage(t))
			f := taskFixture(t, "{}", func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"data":[{"b64_json":%q},{"b64_json":%q}]}`, sample, sample)
			})
			var headers []string
			if mode == "async" {
				headers = []string{"Prefer", "respond-async"}
			}
			status, h, raw := f.call(t, "/v1/images/generations", managedImageBody, headers...)
			if mode == "async" {
				if status != 202 {
					t.Fatalf("submit %d %s", status, raw)
				}
				runMediaWorker(t, gjson.GetBytes(raw, "id").String(), model.MediaJobStatusSucceeded)
				status, h, raw = f.call(t, h.Get("Location")+"/result", "")
			}
			if status != 200 || gjson.GetBytes(raw, "usage.generated_images").Int() != 2 || gjson.GetBytes(raw, "usage.total_tokens").Int() != 2 || gjson.GetBytes(raw, "usage.cost").Float() != .01 || h.Get("X-Lazu-Cost-USD") != "0.010000" {
				t.Fatalf("cost=%q body=%.740s", h.Get("X-Lazu-Cost-USD"), raw)
			}
			f.ledger(t, 10000, 1, 1)
		})
	}
}

func TestManagedStreamingRequestRejectedBeforeCharge(t *testing.T) {
	f := taskFixture(t, "{}", func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected upstream request") })
	status, _, raw := f.call(t, "/v1/audio/speech", `{"model":"delivery-fixture","input":"test","voice":"sample","stream_format":"sse"}`, "Prefer", "respond-async")
	if status != 400 || !bytes.Contains(raw, []byte("stream")) {
		t.Fatalf("stream: %d %.250s", status, raw)
	}
	f.ledger(t, 0, 0, 0)
}

func TestManagedSlotsRejectBeforeCharging(t *testing.T) {
	ready := make(chan struct{}, 4)
	release := make(chan struct{})
	sample := base64.StdEncoding.EncodeToString(sampleImage(t))
	f := taskFixture(t, "{}", func(w http.ResponseWriter, r *http.Request) {
		ready <- struct{}{}
		<-release
		fmt.Fprintf(w, `{"data":[{"b64_json":%q}]}`, sample)
	})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var jobIDs []string
	for i := range 4 {
		code, _, raw := f.call(t, "/v1/images/generations", managedImageBody, "Prefer", "respond-async")
		if code != 202 {
			t.Fatalf("slot %d = %d %.240s", i, code, raw)
		}
		jobIDs = append(jobIDs, gjson.GetBytes(raw, "id").String())
		select {
		case <-ready:
		case <-time.After(2 * time.Second):
			t.Fatal("submission did not start")
		}
	}
	code, _, raw := f.call(t, "/v1/images/generations", managedImageBody, "Prefer", "respond-async")
	unblock()
	for _, id := range jobIDs {
		runMediaWorker(t, id, model.MediaJobStatusSucceeded)
	}
	if code < 400 || !strings.Contains(string(raw), "gateway_overloaded") {
		t.Fatalf("overflow =%d %.240s", code, raw)
	}
	f.ledger(t, 40000, 4, 4)
}

func TestManagedMixedImageReplayAndExpiry(t *testing.T) {
	sample := sampleImage(t)
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(sample)
	}))
	t.Cleanup(files.Close)
	allowLocalRelayUpstream(t, files.URL)
	f := taskFixture(t, "{}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data":[{"url":%q},{"b64_json":%q,"revised_prompt":"revised"}]}`, files.URL+"/abc?temporary=secret", base64.StdEncoding.EncodeToString(sample))
	})
	const request = `{"model":"delivery-fixture","prompt":"private","n":2}`
	status, h, body := f.call(t, "/v1/images/generations", request, "Prefer", "respond-async", "Idempotency-Key", "mixed")
	if status != 202 {
		t.Fatalf("submit %d %s", status, body)
	}
	job := runMediaWorker(t, gjson.GetBytes(body, "id").String(), model.MediaJobStatusSucceeded)
	if bytes.Contains(job.Operation, []byte("temporary=secret")) {
		t.Fatal("stored temporary URL")
	}
	files.Close()
	path := h.Get("Location") + "/result"
	status, _, body = f.call(t, path, "")
	if status != 200 || gjson.GetBytes(body, "data.0.url").String() != h.Get("Location")+"/content?index=0" || gjson.GetBytes(body, "data.1.b64_json").String() != base64.StdEncoding.EncodeToString(sample) {
		t.Fatalf("mixed result %d %.500s", status, body)
	}
	status, headers, replay := f.call(t, "/v1/images/generations", request, "Idempotency-Key", "mixed")
	if status != 200 || headers.Get("Idempotency-Replayed") != "true" || !bytes.Equal(body, replay) {
		t.Fatal("changed delivery on replay")
	}
	if err := model.CoreDB().Model(&model.File{}).Where("id = ?", job.OperationInfo().Files[1].FileID).Update("expires_at", time.Now().Unix()-1).Error; err != nil {
		t.Fatal(err)
	}
	status, _, body = f.call(t, path, "")
	if status < 400 || bytes.Contains(body, []byte("revised")) || bytes.Contains(body, []byte("b64_json")) {
		t.Fatalf("expired result %d %.240s", status, body)
	}
	f.ledger(t, 10000, 1, 1)
}

func TestManagedDiscountPinnedAtAdmission(t *testing.T) {
	sample := base64.StdEncoding.EncodeToString(sampleImage(t))
	f := taskFixture(t, "{}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data":[{"b64_json":%q}]}`, sample)
	})
	db := model.CoreDB()
	if err := db.AutoMigrate(&model.PricePlan{}, &model.PricePlanRule{}); err != nil {
		t.Fatal(err)
	}
	pct := 25.0
	plan := model.PricePlan{Name: "fixture", Active: true, DefaultPct: &pct}
	if err := db.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.User{}).Where("id = ?", 991).Update("price_plan_id", plan.ID).Error; err != nil {
		t.Fatal(err)
	}
	model.InvalidatePricePlanCache()
	t.Cleanup(model.InvalidatePricePlanCache)
	status, h, raw := f.call(t, "/v1/images/generations", managedImageBody, "Prefer", "respond-async")
	if status != 202 {
		t.Fatalf("submit %d %s", status, raw)
	}
	if err := db.Model(&plan).Update("default_pct", 50).Error; err != nil {
		t.Fatal(err)
	}
	model.InvalidatePricePlanCache()
	runMediaWorker(t, gjson.GetBytes(raw, "id").String(), model.MediaJobStatusSucceeded)
	status, _, raw = f.call(t, h.Get("Location")+"/result", "")
	if status != 200 || gjson.GetBytes(raw, "usage.cost").Float() != .0075 {
		t.Fatalf("discount was not pinned %d %.750s", status, raw)
	}
	f.ledger(t, 7500, 1, 1)
}

func TestResponsesVideoDelivery(t *testing.T) {
	t.Cleanup(service.SetUserFileStorageClientForTest(&taskStorage{}))
	oldLogging := constant.ErrorLogEnabled
	constant.ErrorLogEnabled = true
	t.Cleanup(func() { constant.ErrorLogEnabled = oldLogging })
	for _, scenario := range []string{"success", "busy", "retry", "twice"} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("LAZU_VIDEO_REQUEST_TIMEOUT_SECONDS", "120")
			var inferences atomic.Int32
			f := newDeliveryFixture(t, constant.ChannelTypeOpenAI, `{"protocol_dialect":"openai","capabilities":{"video_max_bytes":1024}}`, false,
				func(w http.ResponseWriter, r *http.Request) {
					t.Error("route without video received a request")
					w.WriteHeader(500)
				},
				func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					switch r.Method + " " + r.URL.Path {
					case "POST /v1/files":
						io.Copy(io.Discard, r.Body)
						if scenario == "busy" {
							w.WriteHeader(503)
							return
						}
						io.WriteString(w, `{"id":"file-staged"}`)
					case "POST /v1/responses":
						body, _ := io.ReadAll(r.Body)
						if gjson.GetBytes(body, "input.0.content.0.file_id").Str != "file-staged" || gjson.GetBytes(body, "stream").Bool() {
							t.Error("invalid request to video channel")
						}
						if scenario == "twice" || (scenario == "retry" && inferences.Add(1) == 1) {
							w.WriteHeader(422)
							io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"invalid video read or sample limit exceeded"}}`)
							return
						}
						io.WriteString(w, `{"id":"resp_test","model":"delivery-fixture","object":"response","status":"completed","output":[{"type":"video_read_call","call_id":"a"},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"OK"}]}],"usage":{"input_tokens":12,"output_tokens":2,"total_tokens":14}}`)
					case "DELETE /v1/files/file-staged":
						w.WriteHeader(204)
					default:
						t.Error("unexpected upstream operation")
					}
				})
			db := model.CoreDB()
			if err := db.AutoMigrate(&model.File{}); err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.Model{}).Where("model_name = ?", "delivery-fixture").Update("capabilities", model.ModelCapabilities{SupportsVideoInput: true}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.Channel{}).Where("priority = 0").Update("status_code_mapping", `{"422":"500","503":"500"}`).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.Channel{}).Where("priority > 0").Update("settings", `{"protocol_dialect":"openai"}`).Error; err != nil {
				t.Fatal(err)
			}
			model.RefreshPricing()
			var buf bytes.Buffer
			writer := multipart.NewWriter(&buf)
			writer.WriteField("purpose", "user_data")
			part, err := writer.CreateFormFile("file", "sample.mp4")
			if err != nil {
				t.Fatal(err)
			}
			io.WriteString(part, "\x00\x00\x00\x14ftypisom\x00\x00\x00\x00mp42")
			writer.Close()
			code, _, raw := f.call(t, "/v1/files", buf.String(), "Content-Type", writer.FormDataContentType())
			if code != 201 {
				t.Fatalf("upload %d %s", code, raw)
			}
			request := fmt.Sprintf(`{"model":"delivery-fixture","tools":[{"type":"video_read","execution":"server"}],"input":[{"role":"user","content":[{"type":"input_video_reference","execution":"server","file_id":%q},{"type":"input_text","text":"Describe it"}]}]}`, gjson.GetBytes(raw, "id").Str)
			code, h, raw := f.call(t, "/v1/responses", request)
			if scenario == "busy" {
				if code != 503 || h.Get("Retry-After") == "" || !strings.Contains(string(raw), "video_staging_failed") {
					t.Fatalf("busy %d %s", code, raw)
				}
				f.balance(t, 0, 1)
				drainRelayDiagnosticFixture(t)
				var rows []model.Log
				if err := model.TelemetryDB().Where("type = ?", model.LogTypeError).Find(&rows).Error; err != nil {
					t.Fatal(err)
				}
				if len(rows) != 1 || rows[0].RejectionReason != "video_staging_failed" || rows[0].RequestID != h.Get("X-Request-Id") {
					t.Fatalf("expected one staging error row, got %d", len(rows))
				}
				o := rows[0].RoutingOutcome
				if o.ProviderAttempted == nil || *o.ProviderAttempted || o.HealthEligible == nil || *o.HealthEligible || o.HealthFailed == nil || *o.HealthFailed {
					t.Fatalf("staging affected route health: %+v", o)
				}
				return
			}
			if scenario == "twice" {
				if code != 422 || gjson.GetBytes(raw, "error.type").Str != "invalid_request_error" {
					t.Fatalf("final upstream failure %d %s", code, raw)
				}
				f.balance(t, 0, 4)
				return
			}
			if code != 200 || gjson.GetBytes(raw, "output.0.type").Str != "video_read_call" || gjson.GetBytes(raw, "usage.total_tokens").Int() != 14 {
				t.Fatalf("inference %d %s", code, raw)
			}
			if scenario == "retry" {
				f.balance(t, 32, 4)
			} else {
				f.balance(t, 32, 3)
			}
		})
	}
}
