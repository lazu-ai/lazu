package router

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/capture"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/controller"
	"github.com/lazu-ai/lazu/internal/middleware"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/fixtures"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/pkg/billing"
	"github.com/tidwall/gjson"
)

type deliveryFixture struct {
	gateway *httptest.Server
	key     string
	sends   atomic.Int32
}

func newDeliveryFixture(t *testing.T, channelType int, settings string, fixed bool, responders ...http.HandlerFunc) *deliveryFixture {
	t.Helper()
	return deliveryFixtureFor(t, "delivery-fixture", channelType, settings, fixed, responders...)
}

func deliveryFixtureFor(t *testing.T, name string, channelType int, settings string, fixed bool, responders ...http.HandlerFunc) *deliveryFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cleanup := setupModelCatalogRouteTestDB(t)
	t.Cleanup(cleanup)
	oldLog, oldSQLite, oldMemory := model.ConfiguredTelemetryDB(), common.UsingSQLite, common.MemoryCacheEnabled
	model.SetTelemetryDB(model.CoreDB())
	common.UsingSQLite = true
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		drainRelayDiagnosticFixture(t)
		model.SetTelemetryDB(oldLog)
		common.UsingSQLite = oldSQLite
		common.MemoryCacheEnabled = oldMemory
	})
	if err := model.CoreDB().AutoMigrate(model.TelemetrySchemaModels()...); err != nil {
		t.Fatal(err)
	}
	if err := model.CoreDB().AutoMigrate(&model.Log{}, &model.WalletLedger{}, &model.RoutingDecision{}, &model.RoutingOutcome{}, &model.RoutingAttemptOutcome{}, &model.TelemetryEventReceipt{}); err != nil {
		t.Fatal(err)
	}

	d := &deliveryFixture{}
	if err := model.CoreDB().Create(&model.User{Id: 991, Username: "stream-accounting", Status: common.UserStatusEnabled, Role: common.RoleCommonUser, Quota: billing.USD(1)}).Error; err != nil {
		t.Fatal(err)
	}
	key := &model.Token{Id: 991, UserId: 991, Key: "stream-accounting-key", Group: model.ChannelLaneStable, Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: billing.USD(1)}
	if err := key.Insert(); err != nil {
		t.Fatal(err)
	}
	for i, respond := range responders {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			d.sends.Add(1)
			respond(w, r)
		}))
		t.Cleanup(upstream.Close)
		url := upstream.URL
		allowLocalRelayUpstream(t, url)
		priority, noBan := int64(10-i*10), 0
		// Independent fixtures reuse channel IDs. Expire their local limit
		// hints just as the fixture database is discarded.
		t.Cleanup(func() { service.ObserveRouteLimit(name, 991+i, false, time.Now().Add(time.Minute)) })
		channel := model.Channel{Id: 991 + i, Type: channelType, Key: "local-upstream", Status: common.ChannelStatusEnabled, Name: fmt.Sprintf("stream-%d", i), Models: name, Group: model.ChannelLaneStable, BaseURL: &url, Priority: &priority, AutoBan: &noBan, OtherSettings: settings}
		if err := model.CoreDB().Create(&channel).Error; err != nil {
			t.Fatal(err)
		}
		if err := model.CoreDB().Create(&model.Ability{ChannelId: channel.Id, Group: model.ChannelLaneStable, Model: name, Enabled: true, Priority: &priority, Weight: 10}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := model.CoreDB().Create(&model.Model{ModelName: name, Status: 1, LifecycleStatus: model.ModelLifecycleActive, NameRule: model.NameRuleExact}).Error; err != nil {
		t.Fatal(err)
	}
	inputPrice, outputPrice, requestPrice := 1.0, 10.0, 0.01
	price := model.ModelSellPrice{ModelName: name, ChannelGroup: model.ChannelLaneStable, InputPerMtok: &inputPrice, OutputPerMtok: &outputPrice, Active: true, PricingVersion: 1}
	if fixed {
		price.InputPerMtok, price.OutputPerMtok, price.RequestUSD = nil, nil, &requestPrice
	}
	if err := model.CoreDB().Create(&price).Error; err != nil {
		t.Fatal(err)
	}
	model.RefreshPricing()
	engine := gin.New()
	engine.Use(middleware.RequestId())
	SetRelayRouter(engine)
	gateway := httptest.NewServer(engine)
	t.Cleanup(gateway.Close)
	d.gateway, d.key = gateway, "sk-"+key.Key
	return d
}
func (f *deliveryFixture) call(t *testing.T, path, body string, headers ...string) (int, http.Header, []byte) {
	t.Helper()
	method := "POST"
	if body == "" {
		method = "GET"
	}
	req, err := http.NewRequest(method, f.gateway.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+f.key)
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := f.gateway.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, raw
}

func (f *deliveryFixture) balance(t *testing.T, charge billing.MicroUSD, sends int32) {
	t.Helper()
	f.ledger(t, charge, sends, 2)
}

func (f *deliveryFixture) ledger(t *testing.T, charge billing.MicroUSD, sends int32, wantEntries int64) {
	t.Helper()
	end := time.Now().Add(4 * time.Second)
	for {
		var u model.User
		var key model.Token
		var net billing.MicroUSD
		var entries int64
		db := model.CoreDB()
		if err := db.First(&u, 991).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.First(&key, 991).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&model.WalletLedger{}).Select("coalesce(sum(delta_microusd),0)").Scan(&net).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&model.WalletLedger{}).Count(&entries).Error; err != nil {
			t.Fatal(err)
		}
		if u.Quota == billing.USD(1)-charge && u.Quota == key.RemainQuota && net == -charge && entries == wantEntries {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("incorrect settlement wallet=%d key=%d net=%d entries=%d want=%d", u.Quota, key.RemainQuota, net, entries, charge)
		}
		time.Sleep(15 * time.Millisecond)
	}
	if f.sends.Load() != sends {
		t.Fatalf("sends=%d, want %d", f.sends.Load(), sends)
	}
}

const syncChatRequest = `{"model":"delivery-fixture","messages":[{"role":"user","content":"hello"}],"stream":false,"max_tokens":100}`
const deliveryChatSettings = `{"protocol_dialect":"openai_chat_compatible"}`

// The second server must be live: a one-channel fixture cannot show whether
// an ambiguous first attempt prevented a second generation.
func TestTwoChannelGenerationEvidence(t *testing.T) {
	const rejected = `{"error":{"code":"rate_limit_exceeded","message":"busy"}}`
	const partial = `data: {"id":"first","choices":[{"index":0,"delta":{"content":"partial"}}]}` + "\n\n"
	const answer = `{"id":"second","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
	for _, tc := range []struct {
		name                  string
		status                int
		first                 string
		failover, rejectAgain bool
	}{
		{"explicit refusal", 429, rejected, true, false},
		{"group limit", 429, `{"type":"api_limit","error":{"type":"system_error","message":"当前分组上游负载已饱和，请稍后再试 (request id: abc123)"}}`, true, false},
		{"overload event", 503, `{"type":"error","sequence_number":3,"error":{"code":"server_is_overloaded","type":"service_unavailable_error","message":"busy","param":null,"headers":{"retry-after":"60","retry-after-ms":"60000"}}}`, true, false},
		{"two refusals", 429, rejected, true, true},
		{"status alone", 429, `{"error":{"message":"busy"}}`, false, false},
		{"partial JSON", 429, `{"error":{"code":"rate_limit_exceeded"},"usag`, false, false},
		{"mixed choices", 429, `{"error":{"code":"rate_limit_exceeded"},"choices":[{"message":{"content":"partial"}}]}`, false, false},
		{"other usage", 503, `{"error":{"code":"overloaded_error"},"usageMetadata":{"candidatesTokenCount":8000}}`, false, false},
		{"nested result", 429, `{"error":{"code":"rate_limit_exceeded"},"response":{"output":[{"type":"message"}],"usage":{"output_tokens":8000}}}`, false, false},
		{"usage after output", 200, partial + `data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":8000,"total_tokens":8010}}` + "\n\n", false, false},
		{"no usage after output", 200, partial, false, false},
		{"mixed stream error", 200, `data: {"error":{"code":"rate_limit_exceeded","message":"busy","usage":{"output_tokens":8000}}}` + "\n\n", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var backup atomic.Int32
			f := newDeliveryFixture(t, constant.ChannelTypeOpenAI, deliveryChatSettings, false, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if tc.status == http.StatusOK {
					w.Header().Set("Content-Type", "text/event-stream")
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.first)
			}, func(w http.ResponseWriter, _ *http.Request) {
				backup.Add(1)
				w.Header().Set("Content-Type", "application/json")
				if tc.rejectAgain {
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = io.WriteString(w, rejected)
					return
				}
				_, _ = io.WriteString(w, answer)
			})
			status, h, b := f.call(t, "/v1/chat/completions", syncChatRequest)
			var extra int32
			if tc.failover {
				extra = 1
			}
			if backup.Load() != extra || strings.Contains(h.Get("Content-Type"), "event-stream") {
				t.Fatalf("backup sends=%d, want %d, status=%d", backup.Load(), extra, status)
			}
			if tc.failover && !tc.rejectAgain {
				if status != http.StatusOK || gjson.GetBytes(b, "choices.0.message.content").String() != "ok" {
					t.Fatalf("backup result %d %.80s", status, b)
				}
				f.balance(t, 60, 2)
				return
			}
			if status < 400 || bytes.Contains(b, []byte("partial")) {
				t.Fatalf("unexpected delivery %d %.80s", status, b)
			}
			f.balance(t, 0, 1+extra)
		})
	}
}

const groupCapacityRefusal = `{"error":{"code":"api_limit","message":"当前分组上游负载已饱和，请稍后再试 (request id: abc123)","type":"system_error"}}`

func TestGroupCapacityWithoutBackup(t *testing.T) {
	f := newDeliveryFixture(t, constant.ChannelTypeOpenAI, deliveryChatSettings, false, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, groupCapacityRefusal)
	})
	status, _, _ := f.call(t, "/v1/chat/completions", syncChatRequest)
	if status != http.StatusTooManyRequests {
		t.Fatalf("expected a single 429, got %d", status)
	}
	f.balance(t, 0, 1)
}

func TestResponsesGroupCapacityFailover(t *testing.T) {
	const body = `{"model":"delivery-fixture","input":"hello","stream":true,"store":false,"max_output_tokens":100}`
	var primary, backup atomic.Int32
	f := newDeliveryFixture(t, constant.ChannelTypeOpenAI, `{"protocol_dialect":"openai"}`, false, func(w http.ResponseWriter, r *http.Request) {
		primary.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, groupCapacityRefusal)
	}, func(w http.ResponseWriter, r *http.Request) {
		backup.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_fixture\",\"status\":\"completed\",\"usage\":{\"input_tokens\":10,\"output_tokens\":5}}}\n\n")
	})
	if err := model.CoreDB().Model(&model.Ability{}).Where("channel_id = ?", 992).Update("role", model.AbilityRoleBackup).Error; err != nil {
		t.Fatal(err)
	}
	for i := int32(1); i <= 3; i++ {
		status, headers, raw := f.call(t, "/v1/responses", body)
		if status != 200 || headers.Get("Retry-After") != "" || !bytes.Contains(raw, []byte("response.completed")) || bytes.Contains(raw, []byte("api_limit")) {
			t.Fatalf("call %d: %d %s", i, status, raw)
		}
		if primary.Load() != min(i, 2) || backup.Load() != i {
			t.Fatalf("call %d: primary %d backup %d", i, primary.Load(), backup.Load())
		}
	}
	f.ledger(t, 180, 5, 6)
}

func TestSyncDeliveryAndSettlement(t *testing.T) {
	const partial = "data: {\"id\":\"chat_fixture\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hello\"}}]}\n\n"
	const stop = "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15}}\n\ndata: [DONE]\n\n"
	for _, tc := range []struct {
		name, body, mime string
		success          bool
	}{
		{"complete", partial + stop, "text/event-stream", true},
		{"unexpected mime", partial + stop, "application/json", true},
		{"native JSON", `{"id":"chat_fixture","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`, "text/event-stream", true},
		{"cut", partial, "text/event-stream", false},
		{"late refusal", partial + "data: {\"error\":{\"code\":\"upstream_overloaded\",\"message\":\"busy\"}}\n\n", "text/event-stream", false},
		{"empty", ": heartbeat\n\n", "text/event-stream", false},
		{"invalid", "<html>failure</html>", "text/html", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDeliveryFixture(t, constant.ChannelTypeOpenAI, deliveryChatSettings, false, func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				if !gjson.GetBytes(body, "stream").Bool() || !gjson.GetBytes(body, "stream_options.include_usage").Bool() || r.Header.Get("Accept") != "text/event-stream" {
					t.Errorf("incorrect upstream request %s", body)
				}
				w.Header().Set("Content-Type", tc.mime)
				w.Header().Set("ETag", "secret")
				w.Header().Set("Set-Cookie", "private=x")
				w.Header().Set("Connection", "X-Remove")
				w.Header().Set("X-Remove", "private")
				w.Header().Set("X-Lazu-Channel-Id", "999")
				_, _ = io.WriteString(w, tc.body)
			})
			status, h, raw := f.call(t, "/v1/chat/completions", syncChatRequest)
			if h.Get("X-Remove") != "" || h.Get("X-Lazu-Channel-Id") != "" || strings.Contains(h.Get("Content-Type"), "event-stream") || h.Get("Set-Cookie") != "" || h.Get("ETag") != "" || strings.Contains(string(raw), "data:") {
				t.Fatalf("wrong representation: %v %s", h, raw)
			}
			if !tc.success {
				if status < 400 || strings.Contains(string(raw), "hello") {
					t.Fatalf("partial delivered: %d %s", status, raw)
				}
				f.balance(t, 0, 1)
				return
			}
			if status != 200 || gjson.GetBytes(raw, "choices.0.message.content").String() != "hello" || gjson.GetBytes(raw, "usage.total_tokens").Int() != 15 {
				t.Fatalf("%d %s", status, raw)
			}
			f.balance(t, 60, 1)
			var row model.Log
			if err := model.CoreDB().Where("type = ?", model.LogTypeConsume).First(&row).Error; err != nil {
				t.Fatal(err)
			}
			for _, field := range []string{"headers_written", "body_written", "reused", "first_byte_us", "route_us", "connect_us", "write_us", "delivery", "client_status"} {
				if !gjson.Get(row.Other, "admin_info.dispatches.0."+field).Exists() {
					t.Errorf("missing %s in %s", field, row.Other)
				}
			}
			if row.IsStream || !gjson.Get(row.Other, "admin_info.dispatches.0.complete").Bool() || !gjson.Get(row.Other, "admin_info.dispatches.0.planned_stream").Bool() {
				t.Errorf("wrong customer stream state or missing evidence: %s", row.Other)
			}
		})
	}
}

func TestNativeProtocolAggregatedRoutes(t *testing.T) {
	type protocol struct {
		channel                                                            int
		dialect, family, path, request, recording, answer, usage, expected string
		input, output                                                      int64
	}
	chat := protocol{constant.ChannelTypeOpenAI, "openai_chat_compatible", "openai_chat", "/v1/chat/completions", syncChatRequest, "deepseek/chat_text.sse", "choices.0.message.content", "usage.total_tokens", "Hello there, how are you?", 36, 93}
	messages := protocol{constant.ChannelTypeAnthropic, "anthropic", "anthropic_messages", "/v1/messages", `{"model":"delivery-fixture","max_tokens":128,"messages":[{"role":"user","content":"hello"}]}`, "anthropic/text.sse", "content.#(type==\"text\").text", "usage.input_tokens", "Hello there, friend. How are you?", 16, 14}
	gemini := protocol{constant.ChannelTypeGemini, "gemini", "gemini_generate", "/v1beta/models/delivery-fixture:generateContent", `{"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`, "gemini/text.sse", "candidates.0.content.parts", "usageMetadata.totalTokenCount", "Hello, nice to meet you.", 6, 343}
	responses := protocol{constant.ChannelTypeOpenAI, "openai", "openai_responses", "/v1/responses", `{"model":"delivery-fixture","input":"hello","store":false}`, "deepseek/responses_text.sse", "output.#(type==\"message\").content.0.text", "usage.total_tokens", "Hello, nice to meet you.", 36, 90}
	protocols := []protocol{chat, responses, messages, gemini}
	for _, client := range protocols {
		for _, upstream := range protocols {
			t.Run(client.family+"_via_"+upstream.family, func(t *testing.T) {
				stream := fixtures.Raw(t, upstream.recording)
				capabilities := "{}"
				if upstream == responses {
					// Force a Responses-only route, including for clients that normally prefer Chat.
					capabilities = `{"supports_chat_completions":false,"supports_responses":true}`
				}
				settings := fmt.Sprintf(`{"capabilities":%s,"protocol_dialect":%q}`, capabilities, upstream.dialect)
				f := newDeliveryFixture(t, upstream.channel, settings, false, func(w http.ResponseWriter, r *http.Request) {
					body, _ := io.ReadAll(r.Body)
					if upstream == gemini {
						if !strings.HasSuffix(r.URL.Path, ":streamGenerateContent") || r.URL.Query().Get("alt") != "sse" || gjson.GetBytes(body, "stream").Exists() {
							t.Errorf("wrong Gemini protocol %s %s", r.URL.Path, body)
						}
					} else if !strings.HasSuffix(r.URL.Path, upstream.path) || !gjson.GetBytes(body, "stream").Bool() {
						t.Errorf("unexpected upstream request %s %.180s", r.URL.Path, body)
					}
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, stream)
				})
				status, h, raw := f.call(t, client.path, client.request)
				reply := gjson.GetBytes(raw, client.answer)
				answer := reply.String()
				if client == gemini {
					var output strings.Builder
					for _, part := range reply.Array() {
						if !part.Get("thought").Bool() {
							output.WriteString(part.Get("text").String())
						}
					}
					answer = output.String()
				}
				total := gjson.GetBytes(raw, client.usage).Int()
				if client == messages {
					total += gjson.GetBytes(raw, "usage.output_tokens").Int()
				}
				if status != 200 || answer != upstream.expected || total != upstream.input+upstream.output || strings.Contains(h.Get("Content-Type"), "event-stream") {
					t.Fatalf("status=%d sends=%d answer=%q tokens=%d body=%.280s", status, f.sends.Load(), answer, total, raw)
				}
				// The fixture price is one microdollar per input token and ten
				// per output token. A bridge must not charge for another call.
				f.balance(t, billing.MicroUSD(upstream.input+10*upstream.output), 1)
			})
		}
	}
}

func journalFixture(t *testing.T, available bool) *capture.Journal {
	t.Helper()
	old := common.ModelLogEnabled
	common.ModelLogEnabled = true
	t.Cleanup(func() { common.ModelLogEnabled = old })
	j, err := capture.New(capture.Config{Key: bytes.Repeat([]byte("j"), 32), Dir: t.TempDir() + "/capture", Durable: !available, KeepDays: 3, MaxBytes: 4 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(capture.Install(j))
	return j
}

func awaitJournal(t *testing.T, j *capture.Journal) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := j.Drain(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureExactWireAndBilling(t *testing.T) {
	for _, durable := range []bool{false, true} {
		t.Run(fmt.Sprint(durable), func(t *testing.T) {
			j := journalFixture(t, !durable)
			requests := make(chan []byte, 1)
			wire := ": heartbeat\r\n\r\ndata: {\"id\":\"upstream\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"中文\"}}]}\r\n\r\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\r\n\r\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15}}\r\n\r\ndata: [DONE]\r\n\r\n"
			f := newDeliveryFixture(t, constant.ChannelTypeOpenAI, deliveryChatSettings, false, func(w http.ResponseWriter, r *http.Request) {
				payload, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				requests <- payload
				w.Header().Set("Content-Type", "text/event-stream")
				for i := range len(wire) {
					w.Write([]byte{wire[i]})
					if i%9 == 0 {
						w.(http.Flusher).Flush()
					}
				}
			})
			status, h, raw := f.call(t, "/v1/chat/completions", syncChatRequest)
			if status != 200 || gjson.GetBytes(raw, "choices.0.message.content").String() != "中文" {
				t.Fatalf("response %d %s", status, raw)
			}
			f.balance(t, 60, 1)
			awaitJournal(t, j)
			ref := capture.Ref{ID: h.Get("X-Request-Id"), Actor: 991, Token: 991}
			var row model.Log
			if err := model.CoreDB().Where("request_id = ? AND type = ?", ref.ID, model.LogTypeConsume).First(&row).Error; err != nil {
				t.Fatal(err)
			}
			ref.Project = row.ProjectID
			m, err := j.Inspect(t.Context(), ref)
			if err != nil || m.State != "local" || len(m.Bodies) != 4 || m.Missing {
				t.Fatalf("manifest %v %+v", err, m)
			}
			expected := map[string][]byte{capture.ClientRequest: []byte(syncChatRequest), capture.UpstreamRequest: <-requests, capture.UpstreamResponse: []byte(wire), capture.ClientResponse: raw}
			if !gjson.GetBytes(expected[capture.UpstreamRequest], "stream").Bool() {
				t.Fatal("outbound copy did not change")
			}
			for i, b := range m.Bodies {
				body, ok := expected[b.Side]
				delete(expected, b.Side)
				hash := sha256.Sum256(body)
				var actual bytes.Buffer
				if err := j.Export(t.Context(), ref, i, &actual); err != nil {
					t.Fatal(err)
				}
				if !ok || !b.Complete || b.Digest != hex.EncodeToString(hash[:]) || !bytes.Equal(actual.Bytes(), body) {
					t.Fatalf("wire mismatch %s %+v expected=%d actual=%d", b.Side, b, len(body), actual.Len())
				}
			}
		})
	}
}

func TestCaptureAdminRequiresRootAndAudit(t *testing.T) {
	j := journalFixture(t, true)
	f := newDeliveryFixture(t, constant.ChannelTypeOpenAI, deliveryChatSettings, false, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"answer","choices":[{"index":0,"message":{"role":"assistant","content":"private response"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`)
	})
	status, h, raw := f.call(t, "/v1/chat/completions", syncChatRequest)
	if status != 200 {
		t.Fatalf("response %d %s", status, raw)
	}
	f.balance(t, 60, 1)
	awaitJournal(t, j)
	id := h.Get("X-Request-Id")
	call := func(role int, method, index string) *httptest.ResponseRecorder {
		resp := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(resp)
		c.Request = httptest.NewRequest(method, "/api/log/capture/"+id, nil)
		c.Set("id", 124)
		c.Set("role", role)
		c.Params = gin.Params{{Key: "request_id", Value: id}, {Key: "index", Value: index}}
		controller.AdminExchange(c)
		c.Writer.WriteHeaderNow()
		return resp
	}
	for _, method := range []string{"GET", "POST", "DELETE"} {
		if w := call(common.RoleCommonUser, method, "0"); w.Code != 403 || w.Body.Len() != 0 {
			t.Fatalf("unauthorized %s %d", method, w.Code)
		}
	}
	db := model.CoreDB()
	if err := db.AutoMigrate(&model.AdminAuditLog{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TRIGGER reject_audit BEFORE INSERT ON admin_audit_logs BEGIN SELECT RAISE(FAIL,'audit offline'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if w := call(common.RoleRootUser, "POST", "0"); w.Code < 500 || bytes.Contains(w.Body.Bytes(), []byte("hello")) {
		t.Fatalf("export without audit %d %s", w.Code, w.Body.String())
	}
	if err := db.Exec("DROP TRIGGER reject_audit").Error; err != nil {
		t.Fatal(err)
	}
	if w := call(common.RoleRootUser, "GET", ""); w.Code != 200 || gjson.Get(w.Body.String(), "bodies.#").Int() != 4 || strings.Contains(w.Body.String(), "private response") || strings.Contains(w.Body.String(), "hello") {
		t.Fatalf("unredacted or missing metadata %d %.300s", w.Code, w.Body.String())
	}
	if w := call(common.RoleRootUser, "POST", "0"); w.Code != 200 || w.Body.String() != syncChatRequest || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("export failed %d %.220s", w.Code, w.Body.String())
	}
	if w := call(common.RoleRootUser, "DELETE", ""); w.Code != 204 && w.Result().StatusCode != 204 {
		t.Fatalf("delete failed %d", w.Code)
	}
	if w := call(common.RoleRootUser, "GET", ""); gjson.Get(w.Body.String(), "state").String() != "deleted" {
		t.Fatalf("deleted object %s", w.Body.String())
	}
	var audits []model.AdminAuditLog
	if err := db.Find(&audits, "target_id = ?", id).Error; err != nil || len(audits) != 4 || audits[1].Action != "capture.export" || audits[2].Action != "capture.delete" {
		t.Fatalf("audit %v %+v", err, audits)
	}
}

func TestStreamingCustomerGetsOneDeliveryFromActualFormat(t *testing.T) {
	const object = `{"id":"chat_ok","object":"chat.completion","model":"delivery-fixture","choices":[{"index":0,"message":{"role":"assistant","content":"one answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
	const stream = "data: {\"id\":\"chat_ok\",\"object\":\"chat.completion.chunk\",\"model\":\"delivery-fixture\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"one answer\"},\"finish_reason\":\"stop\"}]}\n\ndata: {\"id\":\"chat_ok\",\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15}}\n\ndata: [DONE]\n\n"
	for _, tc := range []struct{ name, body, mime string }{
		{"stream", stream, "text/event-stream"}, {"stream_wrong_mime", stream, "application/json"},
		{"json", object, "application/json"}, {"json_wrong_mime", object, "text/event-stream"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDeliveryFixture(t, constant.ChannelTypeOpenAI, deliveryChatSettings, false, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.mime)
				w.Header().Set("Connection", "X-Transient")
				w.Header().Set("X-Transient", "remove")
				w.Header().Set("Set-Cookie", "secret")
				io.WriteString(w, tc.body)
			})
			status, h, raw := f.call(t, "/v1/chat/completions", strings.Replace(syncChatRequest, "false", "true", 1))
			if status != 200 || !strings.Contains(h.Get("Content-Type"), "text/event-stream") || bytes.Count(raw, []byte("one answer")) != 1 || bytes.Count(raw, []byte("[DONE]")) != 1 || h.Get("X-Transient") != "" || h.Get("Set-Cookie") != "" {
				t.Fatalf("delivery %d %s %.420s", status, h.Get("Content-Type"), raw)
			}
			f.balance(t, 60, 1)
			if tc.body == object {
				var row model.Log
				if err := model.CoreDB().Where("type = ?", model.LogTypeConsume).First(&row).Error; err != nil {
					t.Fatal(err)
				}
				if gjson.Get(row.Other, "ttft_ms").Exists() || gjson.Get(row.Other, "admin_info.dispatches.0.first_output_ms").Exists() {
					t.Fatal("client formatting created upstream token timing")
				}
			}
		})
	}
}

func TestBoundedTextFailover(t *testing.T) {
	for _, tc := range []struct {
		name   string
		unsafe bool
		stream bool
		limit  bool
	}{
		{name: "chat"},
		{name: "responses", stream: true},
		{name: "ambiguous", unsafe: true},
		{name: "bounded", limit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var order atomic.Int32
			var servers []http.HandlerFunc
			for n := 1; n <= 5; n++ {
				servers = append(servers, func(w http.ResponseWriter, r *http.Request) {
					if got := order.Add(1); int(got) != n {
						t.Errorf("attempt %d reached server %d", got, n)
					}
					w.Header().Set("Content-Type", "application/json")
					if n == 2 || n == 3 {
						body, _ := io.ReadAll(r.Body)
						pin := fmt.Sprintf("source-%d", n)
						if gjson.GetBytes(body, "provider.only.0").String() != pin || gjson.GetBytes(body, "provider.allow_fallbacks").Raw != "false" || gjson.GetBytes(body, "model").String() != "lab/text" {
							t.Errorf("lost route settings: %s", body)
						}
					}
					if n < 4 || tc.limit {
						w.WriteHeader(429)
						if n == 2 && tc.unsafe {
							io.WriteString(w, `{"error":{"code":"rate_limit_exceeded"},"usage":{"input_tokens":3}}`)
							return
						}
						io.WriteString(w, `{"error":{"code":"rate_limit_exceeded","message":"busy"}}`)
						return
					}
					if tc.stream {
						w.Header().Set("Content-Type", "text/event-stream")
						io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_fixture\",\"status\":\"completed\",\"usage\":{\"input_tokens\":10,\"output_tokens\":5}}}\n\n")
						return
					}
					io.WriteString(w, `{"id":"final","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`)
				})
			}
			f := newDeliveryFixture(t, constant.ChannelTypeOpenAI, `{"protocol_dialect":"openai"}`, false, servers...)
			db := model.CoreDB()
			if err := db.Model(&model.Ability{}).Where("channel_id > ?", 991).Update("role", model.AbilityRoleBackup).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.Channel{}).Where("id IN ?", []int{992, 993, 994}).Update("settings", `{"protocol_dialect":"openai","continue_failover":true}`).Error; err != nil {
				t.Fatal(err)
			}
			for i := 2; i <= 3; i++ {
				pin := fmt.Sprintf("source-%d", i)
				params := fmt.Sprintf(`{"provider":{"order":[%q],"only":[%q],"allow_fallbacks":false}}`, pin, pin)
				if err := db.Model(&model.Channel{}).Where("id = ?", 990+i).Updates(map[string]any{"settings": `{"protocol_dialect":"openrouter","continue_failover":true}`, "param_override": params, "model_mapping": `{"delivery-fixture":"lab/text"}`}).Error; err != nil {
					t.Fatal(err)
				}
			}
			path, body := "/v1/chat/completions", syncChatRequest
			if tc.stream {
				path, body = "/v1/responses", `{"model":"delivery-fixture","input":"hello","stream":true,"max_output_tokens":100}`
			}
			status, _, raw := f.call(t, path, body)
			if tc.unsafe || tc.limit {
				want := int32(4)
				if tc.unsafe {
					want = 2
				}
				f.balance(t, 0, want)
				if status == 200 {
					t.Fatalf("status %d sends %d %s", status, f.sends.Load(), raw)
				}
				return
			}
			if status != 200 || !bytes.Contains(raw, []byte("ok")) {
				t.Fatalf("status %d sends %d %s", status, f.sends.Load(), raw)
			}
			f.balance(t, 60, 4)
		})
	}
}
