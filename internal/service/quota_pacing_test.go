package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
)

func TestQuotaPacingHysteresisAndReset(t *testing.T) {
	cfg := (dto.QuotaPacingConfig{Enabled: true}).WithDefaults()
	var previous quotaRecord
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, step := range []struct {
		used float64
		want QuotaPacingState
	}{
		{19, QuotaNormal}, {60, QuotaPaced}, {90, QuotaTrickle}, {99, QuotaPaused},
		{94, QuotaPaused}, {93.9, QuotaTrickle}, {85, QuotaTrickle},
		{84.9, QuotaPaced}, {55, QuotaPaced}, {54.9, QuotaNormal}, {100, QuotaPaused},
	} {
		previous = quotaRecordFor(previous, quotaSnapshot{UsedPercent: &step.used, ResetAt: now.Add(time.Minute).Unix()}, cfg, now)
		if previous.State != step.want {
			t.Fatalf("used=%v state=%s want=%s", step.used, previous.State, step.want)
		}
		now = now.Add(time.Second)
	}
	reset := previous.effective(time.Unix(previous.ResetAt+1, 0), cfg.Source)
	if reset.State != QuotaNormal || reset.UsedPercent == nil || *reset.UsedPercent != 0 {
		t.Fatalf("did not recover at reset: %+v", reset)
	}
	late := quotaRecordFor(previous, quotaSnapshot{UsedPercent: common.GetPointer(100.0), ResetAt: previous.ResetAt}, cfg, time.Unix(previous.ResetAt+1, 0))
	if late.State != QuotaNormal {
		t.Fatalf("expired sample paused the channel: %+v", late)
	}
}

func TestQuotaPacingStaleStatusAndEffectiveLimits(t *testing.T) {
	var failing atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-status-token" {
			t.Errorf("missing status authorization")
		}
		if failing.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, `{"used_percent":61,"max_in_flight":4,"max_rpm":20,"max_tpm":300000}`)
	}))
	defer server.Close()
	cfg := (dto.QuotaPacingConfig{
		Enabled: true, StatusURL: server.URL, StatusToken: "fixture-status-token", SyncUpstreamLimits: true,
	}).WithDefaults()
	snapshot, err := fetchQuotaStatus(context.Background(), cfg, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	record := quotaRecordFor(quotaRecord{}, snapshot, cfg, now)
	base := channelLimitScope{inFlight: 8, rpm: 0, tpm: 100000}
	got := effectiveQuotaLimits(base, cfg, record)
	if got.inFlight != 2 || got.rpm != 10 || got.tpm != 50000 {
		t.Fatalf("paced upstream/manual limits = %+v", got)
	}
	failing.Store(true)
	if _, err := fetchQuotaStatus(context.Background(), cfg, server.Client()); err == nil {
		t.Fatal("expected status outage")
	}
	if kept := record.effective(now.Add(299*time.Second), cfg.Source); kept.State != QuotaPaced || kept.MaxRPM != 20 {
		t.Fatalf("transient failure lost the last snapshot: %+v", kept)
	}
	stale := record.effective(now.Add(300*time.Second), cfg.Source)
	if stale.State != QuotaNormal || stale.UsedPercent != nil || effectiveQuotaLimits(base, cfg, stale) != base {
		t.Fatalf("stale snapshot did not return to manual limits: %+v", stale)
	}
	record.State = QuotaTrickle
	got = effectiveQuotaLimits(base, cfg, record)
	if got.inFlight != 1 || got.rpm != 3 || got.tpm != 20000 || got.intervalMS != 20000 {
		t.Fatalf("trickle limits = %+v", got)
	}
	record.State = QuotaNormal
	got = effectiveQuotaLimits(base, cfg, record)
	if got.inFlight != 4 || got.rpm != 20 || got.tpm != 100000 {
		t.Fatalf("normal upstream/manual limits = %+v", got)
	}
	cfg.SyncUpstreamLimits = false
	if got := effectiveQuotaLimits(base, cfg, record); got != base {
		t.Fatalf("changed manual limits with sync disabled: %+v", got)
	}
}

func TestQuotaPacingResponseHeaders(t *testing.T) {
	cfg := &dto.QuotaPacingConfig{
		Enabled: true, Source: dto.QuotaSourceResponseHeader,
		HeaderUsedPercent: "X-Example-Used", HeaderResetAt: "X-Example-Reset",
	}
	setting := dto.ChannelSettings{MaxRPM: 10}
	now := time.Now().UTC()
	for _, resetAt := range []string{now.Add(time.Hour).Format(time.RFC3339), fmt.Sprint(now.Add(time.Hour).Unix())} {
		channelID := 775001
		reservation, err := ReserveChannelCapacity(context.Background(), channelID, setting, cfg, 1)
		if err != nil {
			t.Fatal(err)
		}
		reservation.ObserveQuotaHeaders(http.Header{"X-Example-Used": {"90"}, "X-Example-Reset": {resetAt}})
		plan, err := channelCapacity(context.Background(), channelID, setting, cfg)
		if err != nil || plan.quota.State != QuotaTrickle || plan.quota.ResetAt != now.Add(time.Hour).Unix() {
			t.Fatalf("unexpected header pacing %+v, %v", plan.quota, err)
		}
		reservation.ObserveQuotaHeaders(http.Header{"X-Example-Used": {"0"}})
		reservation.Release()
	}
}

func TestQuotaPacingStatusPollDeduplicatesAcrossConfigurations(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, `{"used_percent":20,"max_rpm":30}`)
	}))
	defer server.Close()
	old := quotaStatusClient
	quotaStatusClient = server.Client()
	defer func() { quotaStatusClient = old }()
	a := (dto.QuotaPacingConfig{Enabled: true, StatusURL: server.URL}).WithDefaults()
	b := a
	b.PacedThresholdPct = 50
	first, err := pollQuotaStatus(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	second, err := pollQuotaStatus(context.Background(), b)
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 1 || first.observedAt.IsZero() || !first.observedAt.Equal(second.observedAt) {
		t.Fatalf("status polling duplicated a fetch or refreshed a cached timestamp: %d, %s, %s",
			requests.Load(), first.observedAt, second.observedAt)
	}
}

func TestQuotaPacingBudgetUsesRollingUpstreamSpend(t *testing.T) {
	db := setupSpendBudgetServiceTestDB(t)
	if err := db.AutoMigrate(&model.RoutingOutcome{}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)
	for i, fixture := range []struct {
		channel int
		age     time.Duration
		cost    float64
	}{
		{1, time.Hour, 10}, {2, 4 * time.Hour, 3}, {1, 8 * 24 * time.Hour, 27}, {3, time.Hour, 100},
	} {
		requestID := fmt.Sprintf("quota-cost-%d", i)
		at := now.Add(-fixture.age)
		if err := db.Create(&model.Log{
			RequestID: requestID, ChannelId: fixture.channel, CreatedAt: at.Unix(), Type: model.LogTypeConsume,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.RoutingOutcome{
			RequestID: requestID, ChannelID: &fixture.channel, OutcomeAt: at, UpstreamCostUSD: &fixture.cost,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	target := quotaTarget{
		cfg: dto.QuotaPacingConfig{BudgetWindowDays: 7, BudgetLimitUSD: 20}, channels: []int{1, 2},
	}
	snapshot, err := fetchQuotaBudget(context.Background(), target, now)
	if err != nil || snapshot.UsedPercent == nil || *snapshot.UsedPercent != 65 {
		t.Fatalf("rolling spend snapshot %+v: %v", snapshot, err)
	}
}

func TestQuotaPacingSharedGroupUsesOneStateAndCeiling(t *testing.T) {
	db := setupSpendBudgetServiceTestDB(t)
	if err := db.AutoMigrate(&model.Channel{}); err != nil {
		t.Fatal(err)
	}
	InvalidateSharedChannelLimits()
	defer InvalidateSharedChannelLimits()
	ctx := context.Background()
	settings := dto.ChannelSettings{SharedLimitGroup: "example-shared-pacing", SharedMaxRPM: 20}
	cfg := &dto.QuotaPacingConfig{Enabled: true, Source: dto.QuotaSourceResponseHeader}
	primary := &model.Channel{Id: 775011, Name: "Primary", Status: common.ChannelStatusEnabled, Key: "fixture"}
	primary.SetSetting(settings)
	primary.SetOtherSettings(dto.ChannelOtherSettings{QuotaPacing: cfg})
	peer := &model.Channel{Id: 775012, Name: "Peer", Status: common.ChannelStatusEnabled, Key: "fixture"}
	peerSettings := dto.ChannelSettings{SharedLimitGroup: settings.SharedLimitGroup}
	peer.SetSetting(peerSettings)
	if err := db.Create([]*model.Channel{primary, peer}).Error; err != nil {
		t.Fatal(err)
	}
	lease, err := ReserveChannelCapacity(ctx, primary.Id, settings, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	lease.ObserveQuotaHeaders(http.Header{"X-Quota-Used-Percent": {"90"}})
	primaryView, peerView := ChannelQuotaRuntime(ctx, primary), ChannelQuotaRuntime(ctx, peer)
	if primaryView == nil || peerView == nil || primaryView.PacingState != QuotaTrickle ||
		peerView.PacingState != QuotaTrickle || peerView.EffectiveMaxRPM != 3 || peerView.CurrentRPM != 1 {
		t.Fatalf("group state not shared: %+v, %+v", primaryView, peerView)
	}
	_, err = CheckChannelCapacity(ctx, peer.Id, peerSettings, nil, 1)
	requireChannelRejection(t, err, CapacityConcurrency)
	lease.Release()
	_, err = CheckChannelCapacity(ctx, peer.Id, peerSettings, nil, 1)
	requireChannelRejection(t, err, CapacityQuotaPacing)
	lease.ObserveQuotaHeaders(http.Header{"X-Quota-Used-Percent": {"100"}})
	_, err = ReserveChannelCapacity(ctx, peer.Id, peerSettings, nil, 1)
	requireChannelRejection(t, err, CapacityQuotaPacing)
}

func TestQuotaPacingRedisReadsSharedHysteresisAfterLocalCacheMiss(t *testing.T) {
	raw := os.Getenv("TEST_REDIS_URL")
	if raw == "" {
		t.Skip("TEST_REDIS_URL not configured")
	}
	opts, err := redis.ParseURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(opts)
	defer client.Close()
	old, enabled := common.RDB, common.RedisEnabled
	common.RDB, common.RedisEnabled = client, true
	defer func() { common.RDB, common.RedisEnabled = old, enabled }()
	ctx := context.Background()
	group := sharedScope("fixture-" + common.GenerateRequestID())
	cfg := &dto.QuotaPacingConfig{Enabled: true, Source: dto.QuotaSourceResponseHeader}
	target := newQuotaTarget(group, []int{1, 2}, cfg)
	defer client.Del(ctx, target.key)
	now := time.Now()
	publishQuota(ctx, target, quotaSnapshot{UsedPercent: common.GetPointer(100.0)}, now.Add(-time.Second))
	quotaCache.Lock()
	delete(quotaCache.entries, target.key)
	quotaCache.Unlock()
	publishQuota(ctx, target, quotaSnapshot{UsedPercent: common.GetPointer(95.0)}, now)
	quotaCache.Lock()
	delete(quotaCache.entries, target.key)
	quotaCache.Unlock()
	got := resolveQuota(ctx, target)
	if got.State != QuotaPaused || got.UsedPercent == nil || *got.UsedPercent != 95 {
		t.Fatalf("lost shared hysteresis after local cache eviction: %+v", got)
	}
}
