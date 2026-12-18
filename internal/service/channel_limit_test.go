package service

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestChannelCapacityAdmissionAtomicAcrossScopes(t *testing.T) {
	store := channelLimitStore{scopes: make(map[string]*localChannelLimit)}
	now := time.Now()
	group := channelLimitScope{key: "group", rps: 1, inFlight: 1}
	release, err := store.acquire([]channelLimitScope{group}, "busy", time.Minute, now)
	if err != nil {
		t.Fatal(err)
	}
	channel := channelLimitScope{key: "channel", rps: 1, inFlight: 2}
	if _, err = store.acquire([]channelLimitScope{channel, group}, "rejected", time.Minute, now); err == nil {
		t.Fatal("group admitted too many requests")
	}
	if store.scopes["channel"].tokens != 1 || len(store.scopes["channel"].leases) != 0 {
		t.Fatal("rejected group admission consumed channel capacity")
	}
	release()
	release()
	first, err := store.acquire([]channelLimitScope{channel, group}, "next", time.Minute, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	first()
	first()
}

func TestChannelCapacityLeaseExpirationAndLateRelease(t *testing.T) {
	store := channelLimitStore{scopes: make(map[string]*localChannelLimit)}
	scope := []channelLimitScope{{key: "channel", inFlight: 1}}
	now := time.Now()
	old, err := store.acquire(scope, "old", time.Second, now)
	if err != nil {
		t.Fatal(err)
	}
	next, err := store.acquire(scope, "next", time.Minute, now.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	old()
	if _, err = store.acquire(scope, "third", time.Minute, now.Add(3*time.Second)); err == nil {
		t.Fatal("late release freed another lease")
	}
	next()
}

func TestChannelCapacityConcurrentAdmission(t *testing.T) {
	store := channelLimitStore{scopes: make(map[string]*localChannelLimit)}
	scopes := []channelLimitScope{{key: "channel", inFlight: 4}, {key: "group", inFlight: 3}}
	var wg sync.WaitGroup
	var lock sync.Mutex
	var releases []func()
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			release, err := store.acquire(scopes, time.Unix(int64(i), 0).String(), time.Minute, time.Now())
			if err == nil {
				lock.Lock()
				releases = append(releases, release)
				lock.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if len(releases) != 3 {
		t.Fatalf("admitted %d, expected shared ceiling 3", len(releases))
	}
	for _, release := range releases {
		release()
	}
}

func TestChannelCapacityRedisSharedAtomicAndExpiry(t *testing.T) {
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
	old := common.RDB
	common.RDB = client
	defer func() { common.RDB = old }()
	ctx := context.Background()
	prefix := "fixture:" + common.GenerateRequestID()
	channelScope := channelLimitScope{key: prefix + ":channel", rps: 10, inFlight: 10}
	groupScope := channelLimitScope{key: prefix + ":group", rps: 2, inFlight: 1}
	defer client.Del(ctx, channelScope.key+":rate", channelScope.key+":leases", groupScope.key+":rate", groupScope.key+":leases")
	first, err := acquireRedisChannelCapacity(ctx, []channelLimitScope{channelScope, groupScope}, "old", 300*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = acquireRedisChannelCapacity(ctx, []channelLimitScope{channelScope, groupScope}, "rejected", time.Second); err == nil {
		t.Fatal("shared admission exceeded")
	}
	// Rejection must not consume the per-channel rate token.
	tokens, err := client.HGet(ctx, channelScope.key+":rate", "tokens").Float64()
	if err != nil || tokens < 9 {
		t.Fatalf("partial scope admission tokens=%f err=%v", tokens, err)
	}
	// The old lease outlives the rejection checks on a loaded runner; Redis
	// TIME then expires it before the next admission.
	time.Sleep(400 * time.Millisecond)
	second, err := acquireRedisChannelCapacity(ctx, []channelLimitScope{channelScope, groupScope}, "new", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	first()
	first()
	if _, err = acquireRedisChannelCapacity(ctx, []channelLimitScope{channelScope, groupScope}, "third", time.Second); err == nil {
		t.Fatal("expired release freed current lease")
	}
	second()
	second()
}

func requireChannelRejection(t *testing.T, err error, reason string) {
	t.Helper()
	var capacity *ChannelCapacityError
	if !errors.As(err, &capacity) || capacity.Trigger != reason || capacity.RetryAfter <= 0 {
		t.Fatalf("expected %s capacity rejection, got %#v", reason, err)
	}
}

func TestChannelCapacityThreeDimensionsAndReconciliation(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 5, 0, time.UTC)
	store := channelLimitStore{scopes: make(map[string]*localChannelLimit)}
	scopes := []channelLimitScope{{key: "channel-a", inFlight: 1, rpm: 2}, {key: "group", rpm: 2}}
	first, err := store.admission(scopes, "first", time.Minute, EstimateChannelInputTokens(13), now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.admission(scopes, "", 0, 1, now)
	requireChannelRejection(t, err, CapacityConcurrency)
	first.ReconcileTPM(10)
	first.ReconcileTPM(3)
	first.Release()

	peer := []channelLimitScope{{key: "channel-b"}, scopes[1]}
	// TPM is tracked for telemetry only and never rejects admission.
	if _, err := store.admission(peer, "", 0, 999999, now); err != nil {
		t.Fatalf("unexpected TPM rejection: %v", err)
	}
	second, err := store.admission(peer, "second", time.Minute, 2, now)
	if err != nil {
		t.Fatal(err)
	}
	second.ReconcileTPM(1)
	second.Release()
	_, err = store.admission(peer, "", 0, 1, now)
	requireChannelRejection(t, err, CapacityRPM)
	third, err := store.admission(peer, "third", time.Minute, 11, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("minute failed to reset: %v", err)
	}
	defer third.Release()
	if got := store.scopes["group"].minutes[now.Unix()/60].tokens; got != 11 {
		t.Fatalf("reconciled tokens=%d, want 11", got)
	}
}

func TestChannelCapacityTrickleSpacingAcrossSharedGroup(t *testing.T) {
	now := time.Now()
	store := channelLimitStore{scopes: make(map[string]*localChannelLimit)}
	group := channelLimitScope{key: "group", intervalMS: 20000}
	one := []channelLimitScope{{key: "channel-a"}, group}
	two := []channelLimitScope{{key: "channel-b"}, group}
	first, err := store.admission(one, "first", time.Minute, 2, now)
	if err != nil {
		t.Fatal(err)
	}
	first.Release()
	_, err = store.admission(two, "", 0, 2, now.Add(19*time.Second))
	requireChannelRejection(t, err, CapacityQuotaPacing)
	_, err = store.admission(two, "", 0, 2, now.Add(20*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.admission(two, "second", time.Minute, 2, now.Add(20*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer second.Release()
}

func TestChannelCapacityRedisTPMAndRuntime(t *testing.T) {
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
	fixtureID, err := client.IncrBy(ctx, "fixture:channel-quota:id", 3).Result()
	if err != nil {
		t.Fatal(err)
	}
	channelID := 775007 + int(fixtureID)
	group := "fixture-" + common.GenerateRequestID()
	setting := dto.ChannelSettings{SharedLimitGroup: group, SharedMaxRPM: 2, SharedMaxTPM: 12, SharedMaxInFlight: 1}
	ch := &model.Channel{Id: channelID, Name: "Example channel"}
	ch.SetSetting(setting)
	first, err := ReserveChannelCapacity(ctx, channelID, setting, nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	_, err = CheckChannelCapacity(ctx, channelID+1, setting, nil, 3)
	requireChannelRejection(t, err, CapacityConcurrency)
	first.ReconcileTPM(10)
	first.Release()
	if _, err := CheckChannelCapacity(ctx, channelID+1, setting, nil, 999999); err != nil {
		t.Fatalf("unexpected TPM rejection in redis: %v", err)
	}
	second, err := ReserveChannelCapacity(ctx, channelID+1, setting, nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Release()
	_, err = CheckChannelCapacity(ctx, channelID, setting, nil, 1)
	// Both limits bind. A free slot cannot help until the minute resets.
	requireChannelRejection(t, err, CapacityRPM)
	second.Release()
	_, err = CheckChannelCapacity(ctx, channelID, setting, nil, 1)
	requireChannelRejection(t, err, CapacityRPM)

	RecordQuotaFallbacks([]QuotaFallbackSource{{ChannelID: channelID, SharedLimitGroup: group, Trigger: CapacityRPM}}, "example-model", "agent", &model.Channel{Id: channelID + 2, Name: "Fallback"})
	deadline := time.Now().Add(time.Second)
	for {
		monitor, err := ChannelQuotaMonitor(ctx, ch, "1h")
		if err != nil {
			t.Fatal(err)
		}
		if monitor.FallbackTotal == 1 {
			if monitor.Runtime.CurrentTPM != 12 || monitor.Runtime.CurrentRPM != 2 || monitor.Runtime.InFlight != 0 ||
				monitor.Runtime.FallbackCount24h != 1 || monitor.PeakInFlight != 1 || monitor.P95TPM != 10 ||
				len(monitor.RecentEvents) != 1 || monitor.RecentEvents[0].Trigger != CapacityRPM || monitor.RecentEvents[0].SwitchMS != 0 {
				t.Fatalf("unexpected monitor: %+v", monitor)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fallback telemetry did not reach Redis")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestCapacityWait(t *testing.T) {
	for _, backend := range []string{"local", "redis"} {
		t.Run(backend, func(t *testing.T) {
			old, on := common.RDB, common.RedisEnabled
			defer func() { common.RDB, common.RedisEnabled = old, on }()
			common.RedisEnabled = false
			if backend == "redis" {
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
				if err := client.Ping(context.Background()).Err(); err != nil {
					t.Fatal(err)
				}
				common.RDB, common.RedisEnabled = client, true
			}
			id := 10000000 + common.GetRandomInt(100000000)
			key := common.GenerateRequestID()
			settings := dto.ChannelSettings{SharedLimitGroup: key, SharedMaxInFlight: 1}
			ctx := context.Background()
			held, err := ReserveChannelCapacity(ctx, id+1, settings, nil, 1)
			if err != nil {
				t.Fatal(err)
			}
			defer held.Release()
			wait := func(ctx context.Context, id int) error {
				r, e := WaitForChannelCapacity(ctx, id, settings, nil, 1)
				if r != nil {
					r.Release()
				}
				return e
			}
			depth := func() int {
				scope := sharedScope(key)
				if common.RedisEnabled {
					return int(common.RDB.ZCard(ctx, scope+":wait").Val())
				}
				channelLimits.mu.Lock()
				defer channelLimits.mu.Unlock()
				return len(channelLimits.scopes[scope].waiters)
			}
			until := func(n int) {
				t.Helper()
				until := time.Now().Add(450 * time.Millisecond)
				for depth() != n {
					if time.Now().After(until) {
						t.Fatalf("depth %d want %d", depth(), n)
					}
					time.Sleep(time.Millisecond)
				}
			}
			shared := WithCapacityWaitBudget(ctx, 70*time.Millisecond)
			start := time.Now()
			if err = wait(shared, id+2); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("limited wait: %v", err)
			}
			var capacityErr *ChannelCapacityError
			if err = wait(shared, id+2); !errors.As(err, &capacityErr) || time.Since(start) > 500*time.Millisecond {
				t.Fatalf("second attempt reset the wait budget: %v after %s", err, time.Since(start))
			}
			until(0)
			first := make(chan error, 1)
			cancelCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			go func() { first <- wait(cancelCtx, id) }()
			until(1)
			second := make(chan error, 1)
			go func() { second <- wait(ctx, id) }()
			until(2)
			if err = wait(ctx, id); !errors.Is(err, errQueueFull) {
				t.Fatalf("full: %v", err)
			}
			cancel()
			if err = <-first; !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel: %v", err)
			}
			until(1)
			held.Release()
			if err = <-second; err != nil {
				t.Fatal(err)
			}
			until(0)
			// Drive polls in reverse order while a slot is open.
			testFIFOAdmission(t)
			settings.SharedMaxRPM = 1
			if _, err = ReserveChannelCapacity(ctx, id+1, settings, nil, 1); err == nil {
				t.Fatal("queue admission failed to consume RPM")
			}
			settings.SharedLimitGroup = common.GenerateRequestID()
			busy, err := ReserveChannelCapacity(ctx, id+1, settings, nil, 1)
			if err != nil {
				t.Fatal(err)
			}
			defer busy.Release()
			_, err = CheckChannelCapacity(ctx, id+1, settings, nil, 1)
			var reason *ChannelCapacityError
			if !errors.As(err, &reason) || reason.Trigger != CapacityRPM {
				t.Fatalf("expected RPM to take precedence: %#v", err)
			}
			settings.SharedMaxRPM = 0
			start = time.Now()
			if err = wait(ctx, id); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("timeout: %v", err)
			}
			if time.Since(start) < 790*time.Millisecond || time.Since(start) > 1200*time.Millisecond {
				t.Fatalf("unexpected wait %v", time.Since(start))
			}
			ch := &model.Channel{Id: id}
			ch.SetSetting(settings)
			deadline := time.Now().Add(time.Second)
			for {
				report, err := ChannelQuotaMonitor(ctx, ch, "1h")
				if err != nil {
					t.Fatal(err)
				}
				w := report.Wait
				if w.Total == 3 && w.Admitted == 1 && w.TimedOut == 1 && w.Canceled == 1 && w.Full == 1 && w.P95MS == 800 && w.AverageMS >= 260 && w.SuccessPct > 33 && w.SuccessPct < 34 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("incorrect wait history: %+v", w)
				}
				time.Sleep(5 * time.Millisecond)
			}

		})
	}
}

func testFIFOAdmission(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	scope := channelLimitScope{key: sharedScope(common.GenerateRequestID()), inFlight: 1}
	reserve := func(ticket *capacityTicket) (*ChannelReservation, error) {
		scope.wait = ticket
		lease := common.GenerateRequestID()
		if ticket != nil {
			lease = ticket.id
		}
		return channelAdmission(ctx, []channelLimitScope{scope}, lease, time.Minute, 1)
	}
	mustReserve := func(ticket *capacityTicket) *ChannelReservation {
		r, err := reserve(ticket)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	blocked := func(ticket *capacityTicket) {
		r, err := reserve(ticket)
		if r != nil {
			r.Release()
		}
		requireChannelRejection(t, err, CapacityConcurrency)
	}
	held := mustReserve(nil)
	first := &capacityTicket{id: common.GenerateRequestID(), expires: time.Now().Add(capacityWaitBudget)}
	second := &capacityTicket{id: common.GenerateRequestID(), expires: first.expires}
	blocked(first)
	blocked(second)
	held.Release()
	blocked(nil)
	blocked(second)
	mustReserve(first).Release()
	mustReserve(second).Release()
	mustReserve(nil).Release()
}

func TestPoolThresholds(t *testing.T) {
	now := time.Unix(1000000, 0)
	p := &dto.PoolPolicy{Enabled: true, Borrow: true}
	for i, f := range []float64{100, 87.5, 75, 50} {
		p.Tiers[i] = dto.PoolTier{Flight: f, RPM: []float64{100, 85, 65, 40}[i], Models: []string{string(rune('a' + i))}}
	}
	cfg := dto.QuotaPacingConfig{Enabled: true, StatusURL: "https://example.org/status", SyncUpstreamLimits: true, Pool: p}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if p.Rank("a") != 1 || p.Rank("d") != 4 || p.Rank("other") != 0 {
		t.Fatal("rank")
	}
	v := quotaView{quotaRecord: quotaRecord{State: QuotaNormal, quotaSnapshot: quotaSnapshot{MaxRPM: 100, MaxInFlight: 16}}}
	s := channelLimitScope{inFlight: 16, rpm: 100}
	low := makeTier(4, s, p, v, now)
	if low.flight != 8 || low.rpm != 40 || low.block {
		t.Fatal(low)
	}
	for _, c := range []struct {
		f, h     int
		idle, ms int64
		want     string
	}{
		{7, 39, 0, 0, "normal"}, {8, 0, 29999, 0, "protected"}, {11, 0, 30000, 0, "borrow"}, {12, 0, 30000, 0, "protected"}, {15, 0, 60000, 0, "borrow"},
		{0, 40, 60000, 0, "protected"}, {0, 69, 60000, 30000, "borrow"}, {0, 70, 60000, 30000, "protected"},
	} {
		if got := low.check(s, c.f, c.h, c.idle, c.ms); got != c.want {
			t.Fatalf("%+v: %s", c, got)
		}
	}
	s.inFlight = 20
	if makeTier(2, s, p, v, now).flight != 17 {
		t.Fatal("resize")
	}
	v.Windows = []quotaWindow{{80, now.Unix() + 600000, 604800}, {4, now.Unix() + 500000, 604800}}
	if !makeTier(3, s, p, v, now).block || makeTier(1, s, p, v, now).block {
		t.Fatal("window protection")
	}
	v.Windows[0].Reset = now.Unix() + 100
	if !makeTier(4, s, p, v, now).borrow {
		t.Fatal("near reset")
	}
	v.statusStale = true
	if !makeTier(1, s, p, v, now).block {
		t.Fatal("stale")
	}
	p.Tiers[1].Models = []string{"a"}
	if cfg.Validate() == nil {
		t.Fatal("duplicate model")
	}
	p.Enabled = false
	if p.Rank("a") != 0 {
		t.Fatal("kill switch")
	}
}

func TestPoolBorrowAndReclaim(t *testing.T) {
	for _, shared := range []bool{false, true} {
		ctx := context.Background()
		key := "fixture:" + common.GenerateRequestID()
		store := channelLimitStore{scopes: map[string]*localChannelLimit{}}
		var client *redis.Client
		if shared {
			raw := os.Getenv("TEST_REDIS_URL")
			if raw == "" {
				continue
			}
			opts, e := redis.ParseURL(raw)
			if e != nil {
				t.Fatal(e)
			}
			client = redis.NewClient(opts)
			defer client.Close()
		}
		admit := func(rank int, lease string) (*ChannelReservation, error) {
			tier := poolTier{rank: rank, flight: 2, rpm: 100, borrow: true}
			if rank == 1 {
				tier.flight = 4
			}
			scopes := []channelLimitScope{{key: key + ":channel", track: true}, {key: key + ":group", inFlight: 4, rpm: 100, tier: tier}}
			if shared {
				return redisChannelAdmission(ctx, client, scopes, lease, time.Minute, 1)
			}
			return store.admission(scopes, lease, time.Minute, 1, time.Now())
		}
		for _, id := range []string{"a", "b", "borrow"} {
			r, e := admit(4, id)
			if e != nil {
				t.Fatal(e)
			}
			defer r.Release()
		}
		if _, e := admit(1, ""); e != nil {
			t.Fatal(e)
		}
		_, e := admit(4, "protected")
		requireChannelRejection(t, e, CapacityQuotaPacing)
		r, e := admit(1, "highest")
		if e != nil {
			t.Fatal(e)
		}
		_, e = admit(1, "overflow")
		requireChannelRejection(t, e, CapacityConcurrency)
		r.Release()
		if shared {
			h := quotaHourKey(key+":channel", time.Now().Unix()/3600)
			fields, e := client.HGetAll(ctx, h).Result()
			if e != nil {
				t.Fatal(e)
			}
			var n int
			for k, v := range fields {
				if (strings.HasSuffix(k, ":tier4_borrow") || strings.HasSuffix(k, ":tier4_protected")) && v == "1" {
					n++
				}
			}
			if n != 2 {
				t.Fatal(fields)
			}
		}
	}
}

func TestPoolRevision(t *testing.T) {
	edit := func(p *dto.PoolPolicy, old string) string {
		b, _ := json.Marshal(dto.ChannelOtherSettings{QuotaPacing: &dto.QuotaPacingConfig{Pool: p}})
		out, err := model.VersionPoolEdit(string(b), old)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	first := edit(&dto.PoolPolicy{Enabled: true}, "")
	second := edit(&dto.PoolPolicy{Enabled: true, Revision: 1, Trial: &dto.PoolTrial{Percent: 5}}, first)
	if _, e := model.VersionPoolEdit(first, second); e == nil {
		t.Fatal("stale policy accepted")
	}
	view := (&model.Channel{OtherSettings: second}).QuotaPacingView().Pool
	var prior dto.PoolPolicy
	if view.Revision != 2 || json.Unmarshal(view.Previous, &prior) != nil || prior.Trial != nil || prior.Revision != 1 {
		t.Fatal(second)
	}
	prior.Revision = view.Revision
	restored := edit(&prior, second)
	view = (&model.Channel{OtherSettings: restored}).QuotaPacingView().Pool
	if view.Trial != nil || view.Revision != 3 || strings.Contains(string(view.Previous), "previous") {
		t.Fatal(restored)
	}
	if edit(view, restored) != restored {
		t.Fatal("unrelated edit advanced revision")
	}
}

func TestPoolTrialStages(t *testing.T) {
	cfg := dto.QuotaPacingConfig{Enabled: true, StatusURL: "https://example.org/status", SyncUpstreamLimits: true, Pool: &dto.PoolPolicy{Enabled: true, Trial: &dto.PoolTrial{Flight: [4]float64{100, 80, 70, 40}, RPM: [4]float64{100, 90, 80, 70}}}}
	for i := range cfg.Pool.Tiers {
		cfg.Pool.Tiers[i] = dto.PoolTier{Models: []string{strconv.Itoa(i)}, Flight: 100, RPM: 100}
	}
	for _, stage := range []int{0, 1, 5, 25, 100, 7} {
		cfg.Pool.Trial.Percent = stage
		if (cfg.Validate() != nil) != (stage == 7) {
			t.Fatal(stage)
		}
	}
	cfg.Pool.Trial.Percent = 0
	cfg.Pool.Trial.RPM[2] = 99
	if cfg.Validate() == nil {
		t.Fatal("increasing RPM")
	}
	for n := 0; n < 1000; n++ {
		ctx := context.WithValue(context.Background(), common.RequestIdKey, strconv.Itoa(n))
		selected := false
		for _, pct := range []int{0, 1, 5, 25, 100} {
			hit := trialSelected(ctx, pct)
			if (selected || pct == 100) && !hit || pct == 0 && hit {
				t.Fatal(n, pct)
			}
			selected = hit
		}
	}
}

func TestPoolTrialAdmission(t *testing.T) {
	ctx := context.Background()
	for _, remote := range []bool{false, true} {
		key := "trial:" + common.GenerateRequestID()
		store := channelLimitStore{scopes: map[string]*localChannelLimit{}}
		var client *redis.Client
		if remote {
			raw := os.Getenv("TEST_REDIS_URL")
			if raw == "" {
				continue
			}
			opt, e := redis.ParseURL(raw)
			if e != nil {
				t.Fatal(e)
			}
			client = redis.NewClient(opt)
			defer client.Close()
		}
		admit := func(selected bool, id string) (*ChannelReservation, error) {
			base := poolTier{rank: 3, flight: 1, rpm: 100}
			trial := base.trial(channelLimitScope{inFlight: 2, rpm: 100}, &dto.PoolTrial{Flight: [4]float64{100, 100, 100, 50}, RPM: [4]float64{100, 100, 100, 50}}, quotaView{}, time.Now())
			scopes := []channelLimitScope{{key: key, track: true}, {key: key + ":pool", inFlight: 2, rpm: 100, tier: base, trial: &trial, useTrial: selected}}
			if remote {
				return redisChannelAdmission(ctx, client, scopes, id, time.Minute, 1)
			}
			return store.admission(scopes, id, time.Minute, 1, time.Now())
		}
		a, e := admit(false, "a")
		if e != nil {
			t.Fatal(e)
		}
		defer a.Release()
		_, e = admit(false, "")
		requireChannelRejection(t, e, CapacityQuotaPacing)
		if _, e = admit(true, ""); e != nil {
			t.Fatal(e)
		}
		b, e := admit(true, "b")
		if e != nil {
			t.Fatal(e)
		}
		defer b.Release()
		_, e = admit(true, "c")
		requireChannelRejection(t, e, CapacityConcurrency)
		if remote {
			fields, e := client.HGetAll(ctx, quotaHourKey(key, time.Now().Unix()/3600)).Result()
			if e != nil {
				t.Fatal(e)
			}
			totals := map[string]int{}
			for k, v := range fields {
				n, _ := strconv.Atoi(v)
				_, metric, _ := strings.Cut(k, ":")
				totals[metric] += n
			}
			if totals["tier_gain"] != 2 || totals["tier_compare"] != 2 || totals["h"] != 2 {
				t.Fatal(fields)
			}
		}
	}
}

// Two independent clients contend for the same shared leases while the
// upstream ceiling falls and recovers. Neither cohort has its own capacity.
func TestPoolTrialSharedPressure(t *testing.T) {
	raw := os.Getenv("TEST_REDIS_URL")
	if raw == "" {
		t.Skip("TEST_REDIS_URL not configured")
	}
	opts, e := redis.ParseURL(raw)
	if e != nil {
		t.Fatal(e)
	}
	clients := []*redis.Client{redis.NewClient(opts), redis.NewClient(opts)}
	for _, c := range clients {
		defer c.Close()
	}
	key := "pressure:" + common.GenerateRequestID()
	ctx := context.Background()
	scopes := func(i, cap int) []channelLimitScope {
		tier := poolTier{rank: 1, flight: cap, rpm: 1000}
		return []channelLimitScope{{key: key + strconv.Itoa(i%2), track: true}, {key: key, inFlight: cap, rpm: 1000, tier: tier, trial: &tier, useTrial: i%2 == 1}}
	}
	var held []*ChannelReservation
	defer func() {
		for _, r := range held {
			r.Release()
		}
	}()
	burst := func(cap, want int) {
		t.Helper()
		results := make(chan *ChannelReservation, 100)
		start := make(chan struct{})
		for i := 0; i < 100; i++ {
			go func() {
				<-start
				r, err := redisChannelAdmission(ctx, clients[i%2], scopes(i, cap), common.GenerateRequestID(), time.Minute, 1)
				var rejected *ChannelCapacityError
				if err != nil && (!errors.As(err, &rejected) || rejected.Trigger != CapacityConcurrency) {
					t.Errorf("unexpected rejection %v", err)
				}
				results <- r
			}()
		}
		close(start)
		for i := 0; i < 100; i++ {
			if r := <-results; r != nil {
				held = append(held, r)
			}
		}
		if len(held) != want {
			t.Fatalf("limit %d got %d want %d", cap, len(held), want)
		}
	}
	burst(16, 16)
	burst(8, 16) // already sent work drains naturally
	for _, r := range held[6:] {
		r.Release()
	}
	held = held[:6]
	burst(8, 8)
	burst(16, 16)
	old, on := common.RDB, common.RedisEnabled
	defer func() { common.RDB, common.RedisEnabled = old, on }()
	clients[0].Close()
	common.RDB, common.RedisEnabled = clients[0], true
	_, err := channelAdmission(ctx, scopes(0, 16), "outage", time.Minute, 1)
	requireChannelRejection(t, err, CapacityQuotaPacing)
}

func TestChannelObservationDrainsAndKeepsActualUsage(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	id := int(time.Now().UnixNano())
	scope := channelScope(id)
	defer func() {
		hour := time.Now().Unix() / 3600
		client.Del(context.Background(), scope+":leases", scope+":rate", quotaHourKey(scope, hour), quotaHourKey(scope, hour-1))
	}()
	var calls []*ChannelReservation
	for range 16 {
		r, err := ReserveChannelCapacity(ctx, id, dto.ChannelSettings{}, nil, 2)
		if err != nil {
			t.Fatal(err)
		}
		calls = append(calls, r)
	}
	if err := DrainRelayDiagnosticWork(ctx); err != nil {
		t.Fatal(err)
	}
	if n := client.ZCard(ctx, scope+":leases").Val(); n != 16 {
		t.Fatalf("missing observations: %d", n)
	}
	for _, r := range calls {
		r.Release()
		r.ReconcileTPM(7)
		r.Release()
		r.ReconcileTPM(13)
	}
	if err := DrainRelayDiagnosticWork(ctx); err != nil {
		t.Fatal(err)
	}
	history := quotaHistoryFor(ctx, scope, time.Now(), 2, true)
	if history.flight != 0 || history.hits24h != 16 {
		t.Fatalf("flight=%d hits=%d", history.flight, history.hits24h)
	}
	var tokens int64
	for _, m := range history.minutes {
		tokens += m.tokens
	}
	if tokens != 16*7 {
		t.Fatalf("wrong token correction: %d", tokens)
	}
}

func TestChannelLeaseCoversFirstOutputWait(t *testing.T) {
	ctx := context.Background()
	wait := 20 * time.Minute
	stream := WithFirstOutputWait(ctx, wait)
	store := channelLimitStore{scopes: make(map[string]*localChannelLimit)}
	scope := []channelLimitScope{{key: "stream", inFlight: 1}}
	now := time.Now()
	release, err := store.acquire(scope, "slow", channelLeaseTTL(stream), now)
	if err != nil {
		t.Fatal(err)
	}
	later := now.Add(wait + time.Minute)
	if _, err = store.acquire(scope, "extra", time.Minute, later); err == nil {
		t.Fatal("slot reused during stream")
	}
	release()
	next, err := store.acquire(scope, "next", time.Minute, later)
	if err != nil {
		t.Fatal(err)
	}
	next()
	bounded, cancel := context.WithTimeout(stream, time.Minute)
	defer cancel()
	if channelLeaseTTL(bounded) > 2*time.Minute {
		t.Fatal("lease ignored request deadline")
	}
}
