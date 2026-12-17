package router

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/go-redis/redis/v8"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	"github.com/lazu-ai/lazu/internal/service"
)

func quotaRouteFixture(t *testing.T, lane, name string, id int, settings dto.ChannelSettings, cfg *dto.QuotaPacingConfig) (*model.Channel, *model.Channel) {
	t.Helper()
	primary := &model.Channel{Id: id, Type: constant.ChannelTypeOpenAI, Name: "Primary", Key: "fixture", Status: common.ChannelStatusEnabled, Group: lane, Models: name}
	primary.SetSetting(settings)
	primary.SetOtherSettings(dto.ChannelOtherSettings{QuotaPacing: cfg})
	backup := &model.Channel{Id: id + 1, Type: constant.ChannelTypeOpenAI, Name: "Fallback 1", Key: "fixture", Status: common.ChannelStatusEnabled, Group: lane, Models: name}
	for i, ch := range []*model.Channel{primary, backup} {
		if err := model.CoreDB().Create(ch).Error; err != nil {
			t.Fatal(err)
		}
		role := []string{model.AbilityRolePrimary, model.AbilityRoleBackup}[i]
		if err := model.CoreDB().Create(&model.Ability{
			Group: lane, Model: name, ChannelId: ch.Id, Role: role, Enabled: true, Weight: 10,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	return primary, backup
}

func quotaRoutingRequest(name string) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("fixture prompt"))
	common.SetContextKey(c, constant.ContextKeyTextgenParsed, &textgen.ParsedRequest{
		Client:      textgen.Protocol{Family: textgen.ProtocolOpenAIChat, Dialect: "openai"},
		Semantic:    &textgen.Request{Model: textgen.ModelRef{Canonical: name}},
		InputTokens: 4,
	})
	return c
}

func TestQuotaFallbackSkipsFullPrimaryInBothLanes(t *testing.T) {
	defer setupRouterTestDB(t)()
	if err := model.CoreDB().AutoMigrate(&model.RouteHealthState{}); err != nil {
		t.Fatal(err)
	}
	var id = 776000
	for _, lane := range []string{model.ChannelLaneStable, model.ChannelLaneAgent} {
		for _, test := range []struct {
			reason   string
			settings dto.ChannelSettings
		}{
			{service.CapacityConcurrency, dto.ChannelSettings{MaxInFlight: 1}},
			{service.CapacityRPM, dto.ChannelSettings{MaxRPM: 1}},
			{service.CapacityUpstream429, dto.ChannelSettings{MaxRPM: 10}},
		} {
			t.Run(lane+"/"+test.reason, func(t *testing.T) {
				id += 2
				name := "example-" + lane + "-" + test.reason
				primary, backup := quotaRouteFixture(t, lane, name, id, test.settings, nil)
				ctx := context.Background()
				reservation, err := service.ReserveChannelCapacity(ctx, primary.Id, test.settings, nil, 4)
				if err != nil {
					t.Fatal(err)
				}
				defer reservation.Release()
				if test.reason == service.CapacityUpstream429 {
					reservation.ObserveUpstreamResponse(http.StatusTooManyRequests, nil)
				}
				if test.reason != service.CapacityConcurrency {
					reservation.Release()
				}
				c := quotaRoutingRequest(name)
				decision, err := (&PriorityRouter{}).Select(ctx, &RequestContext{GinContext: c, ResolvedModel: name, DefaultGroup: lane})
				if err != nil || decision.ChannelID != backup.Id || decision.Group != lane {
					t.Fatalf("fallback decision=%+v err=%v", decision, err)
				}
				if common.GetContextKeyBool(c, constant.ContextKeyProviderAttempted) || len(c.GetStringSlice("use_channel")) != 0 {
					t.Fatal("pre-routing skip was recorded as a provider attempt")
				}
				monitor, err := service.ChannelQuotaMonitor(ctx, primary, "1h")
				if err != nil || monitor.FallbackTotal != 1 || len(monitor.RecentEvents) != 1 {
					t.Fatalf("fallback event missing: %+v, %v", monitor, err)
				}
				if test.reason == service.CapacityUpstream429 && monitor.Runtime.CooldownUntil == 0 {
					t.Fatal("cooldown missing from quota monitor")
				}
				matchingReason := false
				for _, reason := range monitor.Reasons {
					matchingReason = matchingReason || reason.Key == test.reason && reason.Count == 1 && reason.Pct == 100
				}
				if !matchingReason {
					t.Fatalf("missing fallback reason %q in %+v", test.reason, monitor.Reasons)
				}
				event := monitor.RecentEvents[0]
				if event.Trigger != test.reason || event.TargetChannelID != backup.Id || event.TargetChannelName != backup.Name ||
					event.SwitchMS != 0 || event.Lane != lane || event.Model != name {
					t.Fatalf("fallback event: %+v", event)
				}
			})
		}
	}
	var healthRows int64
	if err := model.CoreDB().Model(&model.RouteHealthState{}).Count(&healthRows).Error; err != nil || healthRows != 0 {
		t.Fatalf("capacity skips changed route health: count=%d err=%v", healthRows, err)
	}
}

func TestQuotaFallbackSharesTrafficAndKeepsSolePacedChannel(t *testing.T) {
	defer setupRouterTestDB(t)()
	ctx := context.Background()
	lane, name := model.ChannelLaneAgent, "example-share"
	cfg := &dto.QuotaPacingConfig{Enabled: true, Source: dto.QuotaSourceResponseHeader, PacedSharePct: 1}
	settings := dto.ChannelSettings{MaxRPM: 10}
	primary, backup := quotaRouteFixture(t, lane, name, 776100, settings, cfg)
	reservation, err := service.ReserveChannelCapacity(ctx, primary.Id, settings, cfg, 4)
	if err != nil {
		t.Fatal(err)
	}
	reservation.ObserveQuotaHeaders(http.Header{"X-Quota-Used-Percent": {"65"}})
	reservation.Release()
	var routesToBackup int
	for range 40 {
		channel, _, err := SelectProtocolCompatibleChannel(quotaRoutingRequest(name), lane, name, nil)
		if err != nil || channel == nil {
			t.Fatalf("pacing failed the request: %v", err)
		}
		if channel.Id == backup.Id {
			routesToBackup++
		}
	}
	if routesToBackup < 30 {
		t.Fatalf("expected the great majority to use fallback, got %d/40", routesToBackup)
	}
	channel, _, err := SelectProtocolCompatibleChannel(quotaRoutingRequest(name), lane, name, map[int]struct{}{backup.Id: {}})
	if err != nil || channel == nil || channel.Id != primary.Id {
		t.Fatalf("sole paced channel should still serve: %v, %v", channel, err)
	}
	reservation, err = service.ReserveChannelCapacity(ctx, primary.Id, settings, cfg, 4)
	if err != nil {
		t.Fatal(err)
	}
	reservation.ObserveQuotaHeaders(http.Header{"X-Quota-Used-Percent": {"99"}})
	reservation.Release()
	channel, _, err = SelectProtocolCompatibleChannel(quotaRoutingRequest(name), lane, name, map[int]struct{}{backup.Id: {}})
	if err != nil || channel != nil {
		t.Fatalf("paused channel should never be picked: %v, %v", channel, err)
	}
}

func TestOnlyConcurrentTextRequestsCanWaitWithoutBackup(t *testing.T) {
	defer setupRouterTestDB(t)()
	for i, lane := range []string{model.ChannelLaneStable, model.ChannelLaneAgent} {
		name := "busy-" + lane
		settings := dto.ChannelSettings{MaxInFlight: 1}
		ch, backup := quotaRouteFixture(t, lane, name, 777000+i*2, settings, nil)
		if err := model.CoreDB().Where("channel_id = ?", backup.Id).Delete(&model.Ability{}).Error; err != nil {
			t.Fatal(err)
		}
		r, err := service.ReserveChannelCapacity(context.Background(), ch.Id, settings, nil, 1)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Release()
		c := quotaRoutingRequest(name)
		got, _, err := SelectProtocolCompatibleChannel(c, lane, name, nil)
		if err != nil || got == nil || got.Id != ch.Id {
			t.Fatalf("last resort in %s: %v, %v", lane, got, err)
		}
		if got, _, _ := SelectProtocolCompatibleChannel(c, lane, name, map[int]struct{}{backup.Id: {}}); got != nil {
			t.Fatal("retry selected busy channel")
		}
		c.Set("specific_channel_id", ch.Id)
		if got, _, _ := SelectProtocolCompatibleChannel(c, lane, name, nil); got != nil {
			t.Fatal("pinned request allowed to wait")
		}
	}
}

func TestPreferredPoolOverridesRoleAndFailsOver(t *testing.T) {
	defer setupRouterTestDB(t)()
	ctx := context.Background()
	raw := os.Getenv("TEST_REDIS_URL")
	if raw == "" {
		t.Skip("needs Redis")
	}
	opts, e := redis.ParseURL(raw)
	if e != nil {
		t.Fatal(e)
	}
	client := redis.NewClient(opts)
	defer client.Close()
	old, on := common.RDB, common.RedisEnabled
	common.RDB, common.RedisEnabled = client, true
	defer func() { common.RDB, common.RedisEnabled = old, on }()
	name := "sample-pool-model"
	lane := model.ChannelLaneStable
	cfg := &dto.QuotaPacingConfig{Enabled: true, Source: dto.QuotaSourceResponseHeader, SyncUpstreamLimits: true, Pool: &dto.PoolPolicy{Enabled: true}}
	cfg.Pool.Tiers[0] = dto.PoolTier{Models: []string{name}, Flight: 100, RPM: 100}
	s := dto.ChannelSettings{SharedLimitGroup: common.GenerateRequestID()}
	main, other := quotaRouteFixture(t, lane, name, 797710, s, cfg)
	for _, ch := range []*model.Channel{main, other} {
		role := model.AbilityRolePrimary
		if ch == main {
			role = model.AbilityRoleBackup
		}
		if err := model.CoreDB().Model(&model.Ability{}).Where("channel_id = ?", ch.Id).Update("role", role).Error; err != nil {
			t.Fatal(err)
		}
	}
	service.InvalidateSharedChannelLimits()
	defer service.InvalidateSharedChannelLimits()
	normalized := cfg.WithDefaults()
	normalized.Pool = nil
	data, _ := json.Marshal(normalized)
	key := fmt.Sprintf("quota:state:chlimit:{admission}:group:%x:%x", sha256.Sum256([]byte(s.SharedLimitGroup)), sha256.Sum256(data))
	record, _ := json.Marshal(map[string]any{"state": "normal", "max_in_flight": 1, "max_rpm": 10, "used_percent": 5, "observed_at": time.Now()})
	if err := client.Set(ctx, key, record, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	choose := func(want int) {
		t.Helper()
		ch, _, err := SelectProtocolCompatibleChannel(quotaRoutingRequest(name), lane, name, nil)
		if err != nil || ch == nil || ch.Id != want {
			t.Fatalf("want %d got %+v %v", want, ch, err)
		}
	}
	choose(main.Id)
	r, err := service.ReserveChannelCapacity(service.WithPoolModel(ctx, name, model.ChannelLaneStable), main.Id, s, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	choose(other.Id)
}

func TestAgentPoolRestrictionIncludesUngroupedAlternates(t *testing.T) {
	defer setupRouterTestDB(t)()
	name := "pool-guard-example"
	s := dto.ChannelSettings{SharedLimitGroup: common.GenerateRequestID()}
	cfg := &dto.QuotaPacingConfig{Enabled: true, Pool: &dto.PoolPolicy{Enabled: true, AgentOnlyPool: true}}
	cfg.Pool.Tiers[0] = dto.PoolTier{Models: []string{name}, Flight: 100, RPM: 100}
	_, other := quotaRouteFixture(t, model.ChannelLaneAgent, name, 798710, s, cfg)
	service.InvalidateSharedChannelLimits()
	defer service.InvalidateSharedChannelLimits()
	for _, lane := range []string{model.ChannelLaneStable, model.ChannelLaneAgent} {
		ctx := service.WithPoolModel(context.Background(), name, lane)
		_, e := service.CheckChannelCapacity(ctx, other.Id, dto.ChannelSettings{}, nil, 1)
		if (e != nil) != (lane == model.ChannelLaneAgent) {
			t.Fatal(lane, e)
		}
		r, e := service.ReserveChannelCapacity(ctx, other.Id, dto.ChannelSettings{}, nil, 1)
		if r != nil {
			r.Release()
		}
		if (e != nil) != (lane == model.ChannelLaneAgent) {
			t.Fatal(lane, e)
		}
	}
}

func TestCoolingModelBeforeDispatch(t *testing.T) {
	defer setupRouterTestDB(t)()
	name, lane := "cooling-model", model.ChannelLaneStable
	cfg := &dto.QuotaPacingConfig{Enabled: true, Source: dto.QuotaSourceStatusURL, SyncUpstreamLimits: true}
	settings := dto.ChannelSettings{MaxRPM: 30}
	primary, backup := quotaRouteFixture(t, lane, name, 787777, settings, cfg)
	ctx := service.WithPoolModel(context.Background(), name, lane)
	r, err := service.ReserveChannelCapacity(ctx, primary.Id, settings, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	r.ObserveUpstreamResponse(503, http.Header{"Retry-After": {"45"}, "X-Capacity-Reason": {"model_cooldown"}})
	r.Release()
	c := quotaRoutingRequest(name)
	ch, _, err := SelectProtocolCompatibleChannel(c, lane, name, nil)
	if err != nil || ch == nil || ch.Id != backup.Id || common.GetContextKeyBool(c, constant.ContextKeyProviderAttempted) {
		t.Fatalf("selection %+v %v", ch, err)
	}
	_, _, err = SelectProtocolCompatibleChannel(c, lane, name, map[int]struct{}{backup.Id: {}})
	if e, ok := err.(*service.ChannelCapacityError); !ok || e.RetryAfter < 43*time.Second || e.RetryAfter > 45*time.Second {
		t.Fatalf("cooldown %v", err)
	}
	if _, err = service.CheckChannelCapacity(service.WithPoolModel(ctx, "other", lane), primary.Id, settings, cfg, 1); err != nil {
		t.Fatal(err)
	}
}
