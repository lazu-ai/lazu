package router

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/middleware"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/setting"
	"github.com/lazu-ai/lazu/pkg/billing"
)

// Simulate a separate gateway cooling the source after a reservation and
// wallet admission. No request should reach that source or be charged twice.
type dispatchCommitRace struct {
	holds atomic.Int32
	armed atomic.Bool
	lose  atomic.Int32
	other *redis.Client
	key   string
}

func (h *dispatchCommitRace) BeforeProcess(ctx context.Context, cmd redis.Cmder) (context.Context, error) {
	if h.armed.Load() && (cmd.Name() == "evalsha" || cmd.Name() == "eval") {
		for _, arg := range cmd.Args()[3:] {
			if name, ok := arg.(string); ok && name == "commit" && h.armed.CompareAndSwap(true, false) {
				return ctx, h.other.Set(ctx, h.key, time.Now().Add(time.Minute).Unix(), time.Minute).Err()
			}
		}
	}
	return ctx, nil
}
func (h *dispatchCommitRace) AfterProcess(_ context.Context, cmd redis.Cmder) error {
	if cmd.Err() == nil && (cmd.Name() == "evalsha" || cmd.Name() == "eval") && len(cmd.Args()) > 15 {
		for _, arg := range cmd.Args()[3:] {
			if arg == "hold" {
				h.holds.Add(1)
				break
			}
		}
	}
	if h.lose.Load() > 0 && cmd.Err() == nil && (cmd.Name() == "evalsha" || cmd.Name() == "eval") && len(cmd.Args()) > 15 {
		for _, arg := range cmd.Args()[3:] {
			if name, ok := arg.(string); ok && (name == "hold" && h.lose.CompareAndSwap(2, 1) || name == "commit" && h.lose.CompareAndSwap(1, 0)) {
				return io.ErrUnexpectedEOF
			}
		}
	}
	return nil
}
func (*dispatchCommitRace) BeforeProcessPipeline(ctx context.Context, _ []redis.Cmder) (context.Context, error) {
	return ctx, nil
}
func (*dispatchCommitRace) AfterProcessPipeline(context.Context, []redis.Cmder) error { return nil }

func TestDispatchGateway(t *testing.T) {
	raw := os.Getenv("TEST_REDIS_URL")
	if raw == "" {
		t.Skip("TEST_REDIS_URL not configured")
	}
	options, err := redis.ParseURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	redisClient := redis.NewClient(options)
	defer redisClient.Close()
	prevStream, prevConsumer, prevQueue := common.RelayEventStream, common.RelayEventConsumerEnabled, common.RelayEventQueueEnabled
	common.RelayEventStream, common.RelayEventConsumerEnabled, common.RelayEventQueueEnabled = "test:"+common.GenerateRequestID(), true, true
	defer func() {
		redisClient.Del(context.Background(), common.RelayEventStream)
		common.RelayEventStream, common.RelayEventConsumerEnabled, common.RelayEventQueueEnabled = prevStream, prevConsumer, prevQueue
	}()
	gin.SetMode(gin.TestMode)
	defer setupModelCatalogRouteTestDB(t)()
	oldEnabled := common.RedisEnabled
	oldRedis, oldDB, oldSQLite, oldMemory := common.RDB, model.ConfiguredTelemetryDB(), common.UsingSQLite, common.MemoryCacheEnabled
	model.SetTelemetryDB(model.CoreDB())
	common.UsingSQLite, common.MemoryCacheEnabled = true, false
	common.RDB, common.RedisEnabled = redisClient, true
	defer func() {
		drainRelayDiagnosticFixture(t)
		model.SetTelemetryDB(oldDB)
		common.UsingSQLite, common.MemoryCacheEnabled = oldSQLite, oldMemory
		common.RDB, common.RedisEnabled = oldRedis, oldEnabled
		service.InvalidateSharedChannelLimits()
	}()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db := model.CoreDB()
	must(db.AutoMigrate(model.TelemetrySchemaModels()...))
	must(db.AutoMigrate(&model.Log{}, &model.WalletLedger{}, &model.TelemetryEventReceipt{}, &model.RouteHealthState{}))
	const name = "dispatch-native-fixture"
	pool := "local-" + common.GenerateRequestID()
	user := &model.User{Id: 11913, Username: "dispatch", Status: common.UserStatusEnabled, Role: common.RoleCommonUser, Quota: billing.USD(5)}
	must(db.Create(user).Error)
	must(db.Create(&model.Model{ModelName: name, Status: 1, LifecycleStatus: model.ModelLifecycleActive, NameRule: model.NameRuleExact}).Error)
	keys := map[string]*model.Token{}
	for i, lane := range []string{"stable", "agent"} {
		key := &model.Token{Id: 11913 + i, UserId: user.Id, Key: common.GenerateRequestID(), Group: "stable", Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: billing.USD(2), ModelLanes: model.TokenModelLaneMap{name: lane}}
		must(key.Insert())
		keys[lane] = key
		input, output := float64(i+1), 10.0
		must(db.Create(&model.ModelSellPrice{ModelName: name, ChannelGroup: lane, InputPerMtok: &input, OutputPerMtok: &output, Active: true, PricingVersion: 1}).Error)
	}
	model.RefreshPricing()
	var primary, backup, refusal atomic.Int32
	mock := func(fallback bool) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if fallback {
				backup.Add(1)
			} else {
				primary.Add(1)
				if status := refusal.Load(); status != 0 {
					if status == http.StatusOK {
						w.Header().Set("Content-Type", "text/event-stream")
						io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\n")
						w.(http.Flusher).Flush()
						return // abrupt end after real output, no completion
					}
					if status == http.StatusGatewayTimeout {
						w.WriteHeader(int(status))
						io.WriteString(w, "timeout")
						return
					}
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Retry-After", "327")
					w.WriteHeader(int(status))
					io.WriteString(w, `{"error":{"type":"rate_limit_error","code":"rate_limit_exceeded","message":"rate limit exceeded"}}`)
					return
				}
			}
			if strings.HasSuffix(r.URL.Path, "/responses") {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\n")
				io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_test\",\"usage\":{\"input_tokens\":40,\"output_tokens\":6}}}\n\n")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"resp_test","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":40,"completion_tokens":6,"total_tokens":46}}`)
		}))
	}
	first, other := mock(false), mock(true)
	defer first.Close()
	defer other.Close()
	allowLocalRelayUpstream(t, first.URL)
	allowLocalRelayUpstream(t, other.URL)
	var chs []*model.Channel
	fixture, err := redisClient.IncrBy(context.Background(), "fixture:dispatch:http", 3).Result()
	must(err)
	for i, lane := range []string{"stable", "agent", "stable"} {
		noBan := 0
		ch := &model.Channel{Id: 90000000 + int(fixture) + i, Type: constant.ChannelTypeOpenAI, Key: "fixture", Name: fmt.Sprintf("test-%d", i), Group: lane, Status: common.ChannelStatusEnabled, Models: name, BaseURL: &first.URL, AutoBan: &noBan, SourceType: model.ChannelSourceAccountPool, OtherSettings: `{"protocol_dialect":"openai"}`}
		role := model.AbilityRoleBackup
		if i == 2 {
			ch.BaseURL = &other.URL
			role = model.AbilityRolePrimary
			ch.SourceType = model.ChannelSourceOfficial
		} else {
			ch.SetSetting(dto.ChannelSettings{SharedLimitGroup: pool, SharedMaxInFlight: 2})
		}
		must(db.Create(ch).Error)
		must(db.Create(&model.Ability{ChannelId: ch.Id, Group: lane, Model: name, Enabled: true, Weight: 10, Role: role}).Error)
		chs = append(chs, ch)
	}
	service.InvalidateSharedChannelLimits()
	config := setting.DispatchConfig{Pools: []setting.DispatchPool{{Name: pool, Channels: []string{chs[0].PublicID, chs[1].PublicID}, MaxInFlight: 2, MaxRPM: 100}},
		Policies: []setting.DispatchPolicy{
			{Name: "overflow", Preferred: []string{pool}, Backups: []string{chs[2].PublicID}, SoftConcurrency: 90, WaitMS: 350, RetryPercent: 100},
			{Name: "local", Preferred: []string{pool}, WaitMS: 1200},
		}, Bindings: []setting.DispatchBinding{
			{Model: name, Lane: "stable", Policy: "overflow", Mode: "active", Percent: 100},
			{Model: name, Lane: "agent", Policy: "local", Mode: "active", Percent: 100},
		}}
	rev := int64(0)
	if current := setting.CurrentDispatch(); current != nil {
		rev = current.Revision
	}
	publish := func(config setting.DispatchConfig) {
		rev++
		config.Revision = rev
		data, err := json.Marshal(config)
		must(err)
		must(setting.InstallDispatchConfig(string(data)))
	}
	defer func() { publish(setting.DispatchConfig{}) }()
	competing := redis.NewClient(options)
	defer competing.Close()
	hook := &dispatchCommitRace{other: competing, key: fmt.Sprintf("chlimit:{admission}:channel:%d:cooldown", chs[0].Id)}
	redisClient.AddHook(hook)
	engine := gin.New()
	engine.Use(middleware.RequestId())
	SetRelayRouter(engine)
	gateway := httptest.NewServer(engine)
	defer gateway.Close()
	request := func(lane string, stream bool) *http.Request {
		t.Helper()
		path, body := "/chat/completions", `{"model":"dispatch-native-fixture","messages":[{"role":"user","content":"hello"}]}`
		if stream {
			path, body = "/responses", `{"model":"dispatch-native-fixture","input":"hello","store":false,"stream":true}`
		}
		req, err := http.NewRequest(http.MethodPost, gateway.URL+"/v1"+path, strings.NewReader(body))
		must(err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer sk-"+keys[lane].Key)
		req.Header.Set("X-Session-Id", "test-"+pool)
		return req
	}
	call := func(lane string, stream bool, want int) {
		t.Helper()
		req := request(lane, stream)
		resp, err := gateway.Client().Do(req)
		must(err)
		payload, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		must(err)
		if resp.StatusCode != want || resp.Header.Get("X-Lazu-Lane") != lane {
			t.Fatalf("status=%v lane=%s want %d %s: %s", resp.StatusCode, resp.Header.Get("X-Lazu-Lane"), want, lane, payload)
		}
		if want == 200 && (!strings.Contains(string(payload), "ok") || resp.Header.Get("Retry-After") != "") {
			t.Fatalf("unexpected success %s %v", payload, resp.Header)
		}
		if want == 429 && resp.Header.Get("Retry-After") == "" {
			t.Fatal("missing retry-after")
		}
	}
	// Legacy priority prefers the commercial source in this fixture.
	call("stable", false, 200)
	config.Bindings[0].Mode = "shadow"
	publish(config)
	call("stable", false, 200)
	if primary.Load() != 0 || backup.Load() != 2 {
		t.Fatalf("shadow changed routing %d/%d", primary.Load(), backup.Load())
	}
	config.Bindings[0].Mode = "active"
	publish(config)
	call("stable", true, 200)
	if primary.Load() != 1 {
		t.Fatal("old session bypassed preference")
	}
	reserve := func() *service.ChannelReservation {
		r, err := service.ReserveChannelCapacity(context.Background(), chs[0].Id, chs[0].GetSetting(), nil, 1)
		must(err)
		return r
	}
	one := reserve()
	defer one.Release()
	call("stable", false, 200)
	if backup.Load() != 3 {
		t.Fatal("soft limit did not overflow")
	}
	two := reserve()
	defer two.Release()
	call("agent", true, 429)
	if primary.Load() != 1 || backup.Load() != 3 {
		t.Fatal("timed-out request reached upstream")
	}
	// A disconnected waiter and a policy rollback both retire the ticket.
	// No wallet debit, upstream attempt or premature SSE header is allowed.
	poolKey := fmt.Sprintf("chlimit:{admission}:group:%x", sha256.Sum256([]byte(pool)))
	for _, rollback := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		req := request("agent", true).WithContext(ctx)
		rec := httptest.NewRecorder()
		done := make(chan struct{})
		go func() {
			defer close(done)
			engine.ServeHTTP(rec, req)
		}()
		deadline := time.Now().Add(2 * time.Second)
		for competing.ZCard(ctx, poolKey+":line").Val() != 1 {
			select {
			case <-done:
				cancel()
				t.Fatalf("did not queue: %d %s", rec.Code, rec.Body.String())
			default:
			}
			if time.Now().After(deadline) {
				cancel()
				<-done
				t.Fatal("never observed waiting ticket")
			}
			time.Sleep(time.Millisecond)
		}
		if rollback {
			config.Bindings[1].Mode = "off"
			publish(config)
		} else {
			cancel()
		}
		<-done
		cancel()
		if rollback && rec.Code != 503 || rec.Flushed || competing.ZCard(context.Background(), poolKey+":line").Val() != 0 || primary.Load() != 1 || backup.Load() != 3 {
			t.Fatalf("waiter rollback=%t status=%d body=%q", rollback, rec.Code, rec.Body.String())
		}
	}
	config.Bindings[1].Mode = "active"
	publish(config)
	timer := time.AfterFunc(600*time.Millisecond, two.Release)
	defer timer.Stop()
	call("agent", true, 200)
	if primary.Load() != 2 || backup.Load() != 3 {
		t.Fatal("wrong channel after dequeue")
	}
	one.Release()
	hook.armed.Store(true)
	call("stable", false, 200)
	if hook.armed.Load() || primary.Load() != 2 || backup.Load() != 4 {
		t.Fatalf("pre-send race: %d/%d", primary.Load(), backup.Load())
	}
	must(competing.Del(context.Background(), hook.key).Err())
	hook.lose.Store(2)
	call("stable", false, 200)
	if hook.lose.Load() != 0 || primary.Load() != 3 || backup.Load() != 4 {
		t.Fatalf("lost Redis acknowledgements caused another attempt %d/%d", primary.Load(), backup.Load())
	}
	// If the alternate cannot serve, use the last safe slot. A soft
	// threshold is never a reason to refuse service or start a queue.
	one = reserve()
	defer one.Release()
	blocked := fmt.Sprintf("chlimit:{admission}:channel:%d:cooldown", chs[2].Id)
	must(competing.Set(context.Background(), blocked, time.Now().Add(time.Minute).Unix(), time.Minute).Err())
	call("stable", false, 200)
	if primary.Load() != 4 || backup.Load() != 4 {
		t.Fatalf("hard limit retry chose %d/%d", primary.Load(), backup.Load())
	}
	one.Release()
	must(competing.Del(context.Background(), blocked).Err())
	// Fail wallet admission after the hold, before a single HTTP send.
	empty := &model.User{Id: 11918, Username: "dispatch-empty", Status: common.UserStatusEnabled, Role: common.RoleCommonUser}
	must(db.Create(empty).Error)
	noFunds := &model.Token{Id: 11918, UserId: empty.Id, Key: common.GenerateRequestID(), Group: "stable", Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: billing.USD(1), ModelLanes: model.TokenModelLaneMap{name: "agent"}}
	must(noFunds.Insert())
	req := request("agent", false)
	req.Header.Set("Authorization", "Bearer sk-"+noFunds.Key)
	rec := httptest.NewRecorder()
	before := hook.holds.Load()
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "insufficient_quota") || hook.holds.Load() == before ||
		competing.ZCard(context.Background(), poolKey+":holds").Val() != 0 || competing.ZCard(context.Background(), poolKey+":leases").Val() != 0 || primary.Load() != 4 || backup.Load() != 4 {
		t.Fatalf("wallet rejection: status=%d, holds=%d, body=%s", rec.Code, hook.holds.Load()-before, rec.Body.String())
	}

	// Neither an ambiguous timeout nor an incomplete stream can be replayed.
	refusal.Store(http.StatusGatewayTimeout)
	call("stable", false, 504)
	refusal.Store(http.StatusOK)
	call("stable", true, 200)
	if primary.Load() != 6 || backup.Load() != 4 {
		t.Fatalf("unexpected replay after ambiguous outcome: %d/%d", primary.Load(), backup.Load())
	}
	refusal.Store(429)
	call("stable", false, 200)
	if primary.Load() != 7 || backup.Load() != 5 {
		t.Fatalf("expected exactly one safe replay, got %d/%d", primary.Load(), backup.Load())
	}
	call("agent", false, 429)
	if primary.Load() != 8 || backup.Load() != 5 {
		t.Fatal("unexpected agent replay")
	}
	drainRelayDiagnosticFixture(t)
	_, drainErr := model.DrainRelayEvents(context.Background(), "test-worker", 64)
	must(drainErr)
	var logs []model.Log
	must(model.TelemetryDB().Where("type = ?", model.LogTypeConsume).Find(&logs).Error)
	// Existing stream settlement charges the actual single emitted token
	// even when a provider disconnects before its completion event.
	if len(logs) != 10 {
		t.Fatalf("expected 9 completions and 1 partial, got %d: %s", len(logs), formatLogRows(logs))
	}
	partials := 0
	seenIDs := map[string]bool{}
	for _, l := range logs {
		if l.RequestID == "" || seenIDs[l.RequestID] {
			t.Fatal("missing or duplicate settlement", l.RequestID)
		}
		seenIDs[l.RequestID] = true
		want := int64(100)
		if l.ChannelId == chs[0].Id && l.PromptTokens == 0 && l.CompletionTokens == 1 {
			partials++
			want = 10
		}
		if l.ChannelId == chs[1].Id {
			want = 140
		}
		if int64(l.AmountMicrousd) != want {
			t.Fatal("wrong price", l.ChannelId, l.AmountMicrousd)
		}
	}
	if partials != 1 {
		t.Fatal("partial settlements", partials)
	}
}
