package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service/alerting"
)

func TestQuotaRetryAfter(t *testing.T) {
	now := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		header  string
		seconds int
	}{
		{"", 15}, {"invalid", 15}, {"2", 5}, {"0", 5}, {"-1", 5}, {" 18 ", 18},
		{"999", 120}, {"999999999999999999999999", 120},
		{now.Add(30 * time.Second).Format(http.TimeFormat), 30},
		{now.Add(-time.Second).Format(http.TimeFormat), 5},
		{now.Add(time.Hour).Format(http.TimeFormat), 120},
	} {
		t.Run(tc.header, func(t *testing.T) {
			if got := quotaRetryAfter(tc.header, now); got != time.Duration(tc.seconds)*time.Second {
				t.Fatalf("unexpected value: got %v, want %v", got, time.Duration(tc.seconds)*time.Second)
			}
		})
	}
}

func TestRouteLimitCooldown(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	id := int(now.UnixNano())
	const name = "limit-test"
	defer ObserveRouteLimit(name, id, false, now.Add(5*time.Minute))
	observe := func(seconds int, refused bool) {
		ObserveRouteLimit(name, id, refused, now.Add(time.Duration(seconds)*time.Second))
	}
	check := func(seconds int, want bool) {
		t.Helper()
		at := now.Add(time.Duration(seconds) * time.Second)
		if RouteLimitCooling(name, "stable", id, at) != want || RouteLimitCooling(name, "agent", id, at) ||
			RouteLimitCooling("other", "stable", id, at) || RouteLimitCooling(name, "stable", id+1, at) {
			t.Fatalf("unexpected route cooldown at %ds", seconds)
		}
	}
	observe(0, true)
	observe(1, false)
	observe(2, true)
	check(2, false)
	observe(62, true)
	check(62, false)
	observe(63, true)
	check(63, true)
	observe(64, false)
	check(122, true)
	check(123, false)
	observe(124, true)
	check(124, false)
}

func TestQuotaCooldownLocalAndHeaderObservation(t *testing.T) {
	ctx := context.Background()
	id := int(time.Now().UnixNano())
	setting := dto.ChannelSettings{SharedLimitGroup: "quota-cooldown-" + common.GenerateRequestID()}
	cfg := &dto.QuotaPacingConfig{Enabled: true, Source: dto.QuotaSourceResponseHeader}
	lease, err := ReserveChannelCapacity(ctx, id, setting, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	lease.ObserveUpstreamResponse(http.StatusOK, http.Header{"X-Quota-Used-Percent": {"70"}})
	plan, err := channelCapacity(ctx, id, setting, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.quota.State; got != QuotaPaced {
		t.Fatalf("unexpected value: got %v, want %v", got, QuotaPaced)
	}
	lease.ObserveUpstreamResponse(http.StatusTooManyRequests, http.Header{"Retry-After": {"30"}, "X-Quota-Used-Percent": {"100"}})
	lease.ObserveUpstreamResponse(http.StatusTooManyRequests, http.Header{"Retry-After": {"5"}})
	_, err = CheckChannelCapacity(ctx, id, setting, cfg, 1)
	requireChannelRejection(t, err, CapacityUpstream429)
	_, err = ReserveChannelCapacity(ctx, id, setting, cfg, 1)
	requireChannelRejection(t, err, CapacityUpstream429)
	channel := &model.Channel{Id: id}
	channel.SetSetting(setting)
	channel.SetOtherSettings(dto.ChannelOtherSettings{QuotaPacing: cfg})
	view := ChannelQuotaRuntime(ctx, channel)
	if got := view.PacingState; got != QuotaPaused {
		t.Fatalf("unexpected value: got %v, want %v", got, QuotaPaused)
	}
	if got, want := view.CooldownUntil, time.Now().Unix()+29; got < want {
		t.Fatalf("unexpected value: got %v, want at least %v", got, want)
	}
	_, err = CheckChannelCapacity(ctx, id+1, setting, nil, 1)
	if err != nil {
		t.Fatalf("the cooldown is per channel: %v", err)
	}
	_, err = channelLimits.admission([]channelLimitScope{{key: channelScope(id), cooldown: true}}, "", 0, 1, time.Unix(view.CooldownUntil, 0))
	if err != nil {
		t.Fatalf("the cooldown expires at its deadline: %v", err)
	}
	unlimited, err := ReserveChannelCapacity(ctx, id+2, dto.ChannelSettings{}, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer unlimited.Release()
	unlimited.ObserveUpstreamResponse(http.StatusTooManyRequests, nil)
	_, err = CheckChannelCapacity(ctx, id+2, dto.ChannelSettings{MaxRPM: 10}, nil, 1)
	if err != nil {
		t.Fatalf("an unrestricted channel does not record cooldowns: %v", err)
	}
}

func TestQuotaCooldownRedis(t *testing.T) {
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
	id := int(time.Now().UnixNano())
	key := channelScope(id) + ":cooldown"
	defer client.Del(ctx, key)
	setting := dto.ChannelSettings{MaxInFlight: 1}
	lease, err := ReserveChannelCapacity(ctx, id, setting, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	lease.ObserveUpstreamResponse(http.StatusTooManyRequests, http.Header{"Retry-After": {"30"}})
	until, err := client.Get(ctx, key).Int64()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := until, time.Now().Unix()+29; got < want {
		t.Fatalf("unexpected value: got %v, want at least %v", got, want)
	}

	channelLimits.mu.Lock()
	delete(channelLimits.scopes, channelScope(id))
	channelLimits.mu.Unlock()
	_, err = CheckChannelCapacity(ctx, id, setting, nil, 1)
	requireChannelRejection(t, err, CapacityUpstream429)
	_, err = ReserveChannelCapacity(ctx, id, setting, nil, 1)
	requireChannelRejection(t, err, CapacityUpstream429)
	ch := &model.Channel{Id: id}
	ch.SetSetting(setting)
	if got := ChannelQuotaRuntime(ctx, ch).CooldownUntil; got != until {
		t.Fatalf("unexpected value: got %v, want %v", got, until)
	}
	lease.ObserveUpstreamResponse(http.StatusTooManyRequests, http.Header{"Retry-After": {"5"}})
	got, err := client.Get(ctx, key).Int64()
	if err != nil {
		t.Fatal(err)
	}
	if got != until {
		t.Fatalf("unexpected value: got %v, want %v", got, until)
	}
	lease.Release()
}

func TestQuotaCooldownRefreshBypassesPollIntervalAndDebounces(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"used_percent":%d}`, calls.Add(1)*10)
	}))
	defer server.Close()
	old := quotaStatusClient
	quotaStatusClient = server.Client()
	defer func() { quotaStatusClient = old }()
	cfg := &dto.QuotaPacingConfig{Enabled: true, StatusURL: server.URL, PollIntervalSeconds: 300}
	ctx := context.Background()
	lease, err := ReserveChannelCapacity(ctx, int(time.Now().UnixNano()), dto.ChannelSettings{}, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	awaitReading := func(percent float64) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for {
			done := func() bool {
				quotaCache.Lock()
				defer quotaCache.Unlock()
				entry := quotaCache.entries[lease.quota.key]
				return !entry.polling && entry.record.UsedPercent != nil && *entry.record.UsedPercent == percent
			}()
			if done {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("quota poll did not publish %v%%", percent)
			}
			time.Sleep(time.Millisecond)
		}
	}
	awaitReading(10)
	lease.ObserveUpstreamResponse(http.StatusTooManyRequests, nil)
	awaitReading(20)
	for range 10 {
		lease.ObserveUpstreamResponse(http.StatusTooManyRequests, nil)
	}
	quotaCache.Lock()
	entry := quotaCache.entries[lease.quota.key]
	quotaCache.Unlock()
	if entry.polling || entry.refreshPending {
		t.Fatalf("unexpected result: %+v", entry.polling || entry.refreshPending)
	}
	if got := calls.Load(); got != int32(2) {
		t.Fatalf("unexpected value: got %v, want %v", got, int32(2))
	}
	peer := *cfg
	peer.PacedThresholdPct = 55
	_, err = pollQuotaStatus(ctx, peer.WithDefaults(), true)
	if err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != int32(2) {
		t.Fatalf("equivalent status endpoints share the refresh debounce: got %v, want %v", got, int32(2))
	}
}

func TestQuotaAlertStaleAndFreshReading(t *testing.T) {
	now := time.Now()
	target := newQuotaTarget(channelScope(775130), []int{775130}, &dto.QuotaPacingConfig{Enabled: true, StatusURL: "https://example.com/status"})
	entry := quotaCacheEntry{failedSince: now, statusError: "HTTP 502", lastFailure: now}
	if len(entry.alertUpdates(target, now.Add(quotaStaleTolerance-time.Second))) != 0 {
		t.Fatalf("unexpected result: %+v", entry.alertUpdates(target, now.Add(quotaStaleTolerance-time.Second)))
	}
	staleAt := now.Add(quotaStaleTolerance)
	view := entry.view(target.cfg, staleAt)
	if !(view.statusStale) {
		t.Fatalf("unexpected result: %+v", view.statusStale)
	}
	if got := view.statusError; got != "HTTP 502" {
		t.Fatalf("unexpected value: got %v, want %v", got, "HTTP 502")
	}
	plan := channelCapacityPlan{target: target, quota: view}
	if !(plan.runtime(staleAt, quotaHistory{}).StatusStale) {
		t.Fatalf("unexpected result: %+v", plan.runtime(staleAt, quotaHistory{}).StatusStale)
	}
	updates := entry.alertUpdates(target, staleAt)
	if len(updates) != 1 {
		t.Fatalf("unexpected result: %+v", updates)
	}
	if got := updates[0].incident.Key; got != "quota_status_stale:channel:775130" {
		t.Fatalf("unexpected value: got %v, want %v", got, "quota_status_stale:channel:775130")
	}
	if got := updates[0].incident.Fingerprint; got != "HTTP 502" {
		t.Fatalf("unexpected value: got %v, want %v", got, "HTTP 502")
	}
	if got := updates[0].incident.Priority; got != alerting.PriorityHigh {
		t.Fatalf("unexpected value: got %v, want %v", got, alerting.PriorityHigh)
	}
	if len(entry.alertUpdates(target, staleAt.Add(time.Second))) != 0 {
		t.Fatalf("unexpected result: %+v", entry.alertUpdates(target, staleAt.Add(time.Second)))
	}
	entry.statusError = "request failed"
	if len(entry.alertUpdates(target, staleAt.Add(2*time.Second))) != 1 {
		t.Fatalf("unexpected result: %+v", entry.alertUpdates(target, staleAt.Add(2*time.Second)))
	}

	freshAt := staleAt.Add(3 * time.Second)
	entry.acceptReading(quotaRecordFor(quotaRecord{}, quotaSnapshot{UsedPercent: common.GetPointer(20.0)}, target.cfg, freshAt))
	view = entry.view(target.cfg, freshAt)
	if view.statusStale {
		t.Fatalf("unexpected result: %+v", view.statusStale)
	}
	if len(view.statusError) != 0 {
		t.Fatalf("unexpected result: %+v", view.statusError)
	}
	updates = entry.alertUpdates(target, freshAt)
	if got := updates[0].incident.Key; got != "quota_status_stale:channel:775130" {
		t.Fatalf("unexpected value: got %v, want %v", got, "quota_status_stale:channel:775130")
	}
	if !strings.Contains(updates[0].recovery, "recovered") {
		t.Fatalf("unexpected recovery message: %q", updates[0].recovery)
	}
	if len(entry.alertUpdates(target, freshAt.Add(time.Second))) != 0 {
		t.Fatalf("unexpected result: %+v", entry.alertUpdates(target, freshAt.Add(time.Second)))
	}
}

func TestQuotaMonitoringReportsAndResolvesIdleStatusTarget(t *testing.T) {
	db := setupSpendBudgetServiceTestDB(t)
	if err := db.AutoMigrate(&model.Channel{}); err != nil {
		t.Fatal(err)
	}
	var failing atomic.Bool
	failing.Store(true)
	status := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if failing.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		fmt.Fprint(w, `{"used_percent":20,"max_in_flight":0}`)
	}))
	defer status.Close()
	old := quotaStatusClient
	quotaStatusClient = status.Client()
	defer func() { quotaStatusClient = old }()
	messages := make(chan string, 4)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Content struct{ Text string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		messages <- body.Content.Text
		w.WriteHeader(http.StatusOK)
	}))
	defer hook.Close()
	t.Setenv("FEISHU_BOT_WEBHOOK", hook.URL)
	ch := &model.Channel{Id: 775135, Name: "Quota fixture", Key: "fixture", Status: common.ChannelStatusEnabled}
	cfg := &dto.QuotaPacingConfig{Enabled: true, StatusURL: status.URL, SyncUpstreamLimits: true}
	ch.SetOtherSettings(dto.ChannelOtherSettings{QuotaPacing: cfg})
	if err := db.Create(ch).Error; err != nil {
		t.Fatal(err)
	}
	target := newQuotaTarget(channelScope(ch.Id), []int{ch.Id}, cfg)
	ctx := context.Background()
	sweep := func() {
		t.Helper()
		if err := monitorQuotaTargets(ctx); err != nil {
			t.Fatal(err)
		}
	}
	awaitIdle := func() quotaCacheEntry {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			quotaCache.Lock()
			entry := quotaCache.entries[target.key]
			quotaCache.Unlock()
			if !entry.polling && !entry.alerting {
				return entry
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("quota monitor did not finish")
		return quotaCacheEntry{}
	}
	assertAlert := func(want string) {
		t.Helper()
		select {
		case message := <-messages:
			if !strings.Contains(message, want) || strings.Contains(message, status.URL) {
				t.Fatalf("unexpected alert: %s", message)
			}
		default:
			t.Fatalf("missing quota alert %q", want)
		}
	}
	sweep()
	entry := awaitIdle()
	if entry.statusError != "HTTP 502" {
		t.Fatalf("idle target was not polled: %+v", entry)
	}
	entry.failedSince = time.Now().Add(-quotaStaleTolerance)
	quotaCache.Lock()
	quotaCache.entries[target.key] = entry
	quotaCache.Unlock()
	sweep()
	awaitIdle()
	assertAlert("Quota status is stale for channel #775135 (HTTP 502)")

	failing.Store(false)
	refreshQuotaStatus(target, time.Now())
	awaitIdle()
	sweep()
	awaitIdle()
	assertAlert("Quota status recovered for channel #775135")
	view := ChannelQuotaRuntime(ctx, ch)
	if view == nil || view.StatusStale || view.StatusError != "" || view.PacingState != QuotaPaused {
		t.Fatalf("fresh zero-capacity status was not reflected in runtime: %+v", view)
	}
	_, err := CheckChannelCapacity(ctx, ch.Id, dto.ChannelSettings{}, cfg, 1)
	requireChannelRejection(t, err, CapacityQuotaPacing)
}

func TestQuotaAlertSustainedPauseAndZeroCapacity(t *testing.T) {
	for _, byCapacity := range []bool{false, true} {
		t.Run(fmt.Sprintf("upstream_capacity=%t", byCapacity), func(t *testing.T) {
			now := time.Now()
			target := newQuotaTarget(channelScope(775140), []int{775140}, &dto.QuotaPacingConfig{Enabled: true, SyncUpstreamLimits: byCapacity})
			paused := quotaSnapshot{UsedPercent: common.GetPointer(100.0)}
			if byCapacity {
				paused = quotaSnapshot{UsedPercent: common.GetPointer(15.0), MaxInFlightReported: true}
			}
			var entry quotaCacheEntry
			for elapsed := time.Duration(0); elapsed <= quotaPauseTolerance; elapsed += time.Minute {
				at := now.Add(elapsed)
				entry.acceptReading(quotaRecordFor(entry.record, paused, target.cfg, at))
				var pauseUpdates []quotaAlertUpdate
				for _, update := range entry.alertUpdates(target, at) {
					if strings.HasPrefix(update.incident.Key, "quota_paused:") {
						pauseUpdates = append(pauseUpdates, update)
					}
				}
				if elapsed < quotaPauseTolerance {
					if len(pauseUpdates) != 0 {
						t.Fatalf("unexpected result: %+v", pauseUpdates)
					}
					continue
				}
				if len(pauseUpdates) != 1 {
					t.Fatalf("unexpected result: %+v", pauseUpdates)
				}
				if got := pauseUpdates[0].incident.Priority; got != alerting.PriorityMaintenance {
					t.Fatalf("unexpected value: got %v, want %v", got, alerting.PriorityMaintenance)
				}
				if got := pauseUpdates[0].incident.Fingerprint; got != "paused" {
					t.Fatalf("unexpected value: got %v, want %v", got, "paused")
				}
			}
			at := now.Add(quotaPauseTolerance + time.Second)
			if len(entry.alertUpdates(target, at)) != 0 {
				t.Fatalf("unexpected result: %+v", entry.alertUpdates(target, at))
			}
			if byCapacity {
				entry.acceptReading(quotaRecordFor(entry.record, quotaSnapshot{UsedPercent: common.GetPointer(20.0)}, target.cfg, at))
				if len(entry.alertUpdates(target, at)) != 0 {
					t.Fatal("a missing upstream limit cannot confirm recovery from zero capacity")
				}
				at = at.Add(time.Second)
			}
			entry.acceptReading(quotaRecordFor(entry.record, quotaSnapshot{UsedPercent: common.GetPointer(20.0), MaxInFlight: 1, MaxInFlightReported: true}, target.cfg, at))
			updates := entry.alertUpdates(target, at)
			if len(updates) != 1 {
				t.Fatalf("unexpected result: %+v", updates)
			}
			if got := updates[0].incident.Key; got != "quota_paused:channel:775140" {
				t.Fatalf("unexpected value: got %v, want %v", got, "quota_paused:channel:775140")
			}
			if len(updates[0].recovery) == 0 {
				t.Fatalf("unexpected result: %+v", updates[0].recovery)
			}
			entry.acceptReading(quotaRecordFor(entry.record, paused, target.cfg, at.Add(time.Second)))
			if len(entry.alertUpdates(target, at.Add(2*time.Second))) != 0 {
				t.Fatal("a second pause starts a new timer")
			}
		})
	}
}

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
	base := channelLimitScope{inFlight: 8, rpm: 0}
	got := effectiveQuotaLimits(base, cfg, record)
	if got.inFlight != 2 || got.rpm != 10 {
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
	if got.inFlight != 1 || got.rpm != 3 || got.intervalMS != 20000 {
		t.Fatalf("trickle limits = %+v", got)
	}
	record.State = QuotaNormal
	got = effectiveQuotaLimits(base, cfg, record)
	if got.inFlight != 4 || got.rpm != 20 {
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
	first, err := pollQuotaStatus(context.Background(), a, false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := pollQuotaStatus(context.Background(), b, false)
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
	requireChannelRejection(t, err, CapacityQuotaPacing)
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

func TestModelAvailabilityInStatusSnapshot(t *testing.T) {
	now := time.Now()
	cfg := &dto.QuotaPacingConfig{Enabled: true, Source: dto.QuotaSourceStatusURL, SyncUpstreamLimits: true}
	const id = 881117
	target := newQuotaTarget(channelScope(id), []int{id}, cfg)
	ctx := WithPoolModel(context.Background(), "example", "stable")
	used := 1.0
	for i, tc := range []modelAvailability{{1, now.Unix() + 30}, {0, now.Unix() - 1}, {0, now.Unix() + 30}} {
		publishQuota(ctx, target, quotaSnapshot{UsedPercent: &used, ModelAvailability: map[string]modelAvailability{"example": tc}}, now.Add(time.Duration(i)*time.Millisecond))
		_, err := CheckChannelCapacity(ctx, id, dto.ChannelSettings{}, cfg, 1)
		if i == 2 {
			requireChannelRejection(t, err, CapacityModelCooldown)
		} else if err != nil {
			t.Fatal(err)
		}
	}
}
