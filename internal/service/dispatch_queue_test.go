package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/setting"
	"github.com/lazu-ai/lazu/internal/types"
)

func dispatchRedis(t *testing.T) (*redis.Client, string) {
	t.Helper()
	raw := os.Getenv("TEST_REDIS_URL")
	if raw == "" {
		t.Skip("TEST_REDIS_URL not configured")
	}
	opt, err := redis.ParseURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(opt)
	before, on := common.RDB, common.RedisEnabled
	common.RDB, common.RedisEnabled = client, true
	prefix := "fixture:{admission}:" + common.GenerateRequestID()
	t.Cleanup(func() {
		common.RDB, common.RedisEnabled = before, on
		ctx := context.Background()
		it := client.Scan(ctx, 0, prefix+"*", 100).Iterator()
		for it.Next(ctx) {
			client.Del(ctx, it.Val())
		}
		client.Close()
	})
	return client, prefix
}

func TestDispatchPreflightHasNoSpendAndSingleCommit(t *testing.T) {
	client, prefix := dispatchRedis(t)
	ctx := context.Background()
	scopes := []channelLimitScope{{key: prefix + ":source", track: true}, {key: prefix + ":group", inFlight: 2, rpm: 2, pool: &setting.DispatchPool{Name: "test"}}}
	reserve := func(id string, soft int) (*ChannelReservation, error) {
		state := &dispatchAdmission{phase: "hold", softConcurrency: soft}
		return redisChannelAdmission(ctx, client, scopes, id, time.Minute, 25, state)
	}
	lease, err := reserve("a", 90)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = reserve("b", 90); !dispatchRejected(err, capacitySoft) {
		t.Fatal("soft limit", err)
	}
	second, err := reserve("b", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = reserve("c", 0); !dispatchRejected(err, CapacityConcurrency) {
		t.Fatal("hard limit", err)
	}
	if _, err = redisChannelAdmission(ctx, client, scopes, "legacy", time.Minute, 1); !dispatchRejected(err, CapacityConcurrency) {
		t.Fatal("legacy escaped limit", err)
	}
	second.Release()
	if err = lease.commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = lease.commit(ctx); err == nil {
		t.Fatal("duplicate commit")
	}
	lease.Release()
	lease.Release()
	minute := time.Now().Unix() / 60
	for _, scope := range scopes {
		if v := client.ZCard(ctx, scope.key+":leases").Val(); v != 0 {
			t.Fatalf("leaked %d leases", v)
		}
		if v := client.ZCard(ctx, scope.key+":holds").Val(); v != 0 {
			t.Fatalf("leaked %d holds", v)
		}
		if v := client.HGet(ctx, quotaHourKey(scope.key, minute/60), "hits").Val(); v != "1" {
			t.Fatal("charged pending or lost committed", v)
		}
	}
}

func TestDispatchSharedQueueFairnessExpiryAndNoBarging(t *testing.T) {
	client, prefix := dispatchRedis(t)
	ctx := context.Background()
	scopes := []channelLimitScope{{key: prefix + ":source"}, {key: prefix + ":group", inFlight: 2, pool: &setting.DispatchPool{Name: "test"}}}
	keys := []string{scopes[1].key}
	join := func(owner string, ms int) (*dispatchTicket, error) {
		ticket := newDispatchTicket(owner, owner)
		err := ticket.join(ctx, client, []waitTarget{{key: keys[0], limit: 4, perKey: 2, perProject: 2}}, time.Duration(ms)*time.Millisecond)
		return ticket, err
	}
	a, err := join("a", 3000)
	if err != nil {
		t.Fatal(err)
	}
	b, err := join("a", 3000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := join("a", 3000); err == nil {
		t.Fatal("per-key cap")
	}
	c, err := join("c", 3000)
	if err != nil {
		t.Fatal(err)
	}
	claim := func(ticket *dispatchTicket) error {
		r, err := redisChannelAdmission(ctx, client, scopes, common.GenerateRequestID(), time.Minute, 1, &dispatchAdmission{phase: "hold", ticket: ticket})
		if err == nil {
			r.Release()
		}
		return err
	}
	if err := claim(nil); !dispatchRejected(err, capacityQueue) {
		t.Fatal("barged", err)
	}
	if err := claim(a); err != nil {
		t.Fatal(err)
	}
	if err := claim(b); !dispatchRejected(err, capacityQueue) {
		t.Fatal("tenant rotation", err)
	}
	if err := claim(c); err != nil {
		t.Fatal(err)
	}
	b.leave(client)
	if _, err := join("d", 10); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	if err := claim(nil); err != nil {
		t.Fatal("stale ticket blocked admission", err)
	}
}

func TestDispatchPeakSharedAcrossChannels(t *testing.T) {
	client, prefix := dispatchRedis(t)
	ctx := context.Background()
	var granted atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 128; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			scopes := []channelLimitScope{{key: fmt.Sprintf("%s:channel:%d", prefix, i%3)}, {key: prefix + ":group", inFlight: 4, pool: &setting.DispatchPool{Name: "g"}}}
			_, err := redisChannelAdmission(ctx, client, scopes, fmt.Sprint(i), time.Minute, 1, &dispatchAdmission{phase: "hold"})
			var pressure *ChannelCapacityError
			if err == nil {
				granted.Add(1)
			} else if !errors.As(err, &pressure) {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if granted.Load() != 4 {
		t.Fatal("unexpected admitted", granted.Load())
	}
}

func TestDispatchBurstSoftRPMAndMinuteClaims(t *testing.T) {
	client, key := dispatchRedis(t)
	ctx := context.Background()
	pool := &setting.DispatchPool{Name: "a", Burst: 2}
	scope := channelLimitScope{key: key, pool: pool, inFlight: 4, rpm: 24, rps: 1}
	hold := func(id string, pct int) (*ChannelReservation, error) {
		return redisChannelAdmission(ctx, client, []channelLimitScope{scope}, id, time.Minute, 1, &dispatchAdmission{phase: "hold", softRPM: pct})
	}
	for _, minute := range []int64{time.Now().Unix() / 60, time.Now().Unix()/60 + 1} {
		if err := client.HSet(ctx, quotaHourKey(key, minute/60), fmt.Sprintf("%d:h", minute), 21).Err(); err != nil {
			t.Fatal(err)
		}
	}
	a, err := hold("a", 95)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Release()
	if _, err = hold("b", 95); !dispatchRejected(err, capacitySoft) {
		t.Fatalf("23rd request should spill, got %v", err)
	}
	b, err := hold("b", 0)
	if err != nil {
		t.Fatal("could not borrow hard capacity", err)
	}
	defer b.Release()
	if _, err = hold("c", 0); !dispatchRejected(err, CapacityRPM) {
		t.Fatalf("pending burst leaked %v", err)
	}
	if err = a.commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = b.commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = hold("c", 0); !dispatchRejected(err, CapacityRPM) {
		t.Fatalf("burst not consumed %v", err)
	}
}

func TestDispatchLeaseSurvivesStreamAndCannotResurrect(t *testing.T) {
	client, key := dispatchRedis(t)
	ctx := context.Background()
	scopes := []channelLimitScope{{key: key, pool: &setting.DispatchPool{Name: "m"}, inFlight: 1}}
	ttl := 420 * time.Millisecond
	current, err := redisChannelAdmission(ctx, client, scopes, "stream", ttl, 1, &dispatchAdmission{phase: "hold"})
	if err != nil {
		t.Fatal(err)
	}
	defer current.Release()
	if err = current.commit(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(ttl + 100*time.Millisecond)
	if _, err = redisChannelAdmission(ctx, client, scopes, "other", ttl, 1); !dispatchRejected(err, CapacityConcurrency) {
		t.Fatal("active stream lost lease", err)
	}
	current.Release()
	if n, err := renewDispatchLease.Run(ctx, client, []string{key}, "stream", ttl.Milliseconds()).Int(); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	expired, err := redisChannelAdmission(ctx, client, scopes, "expired", ttl, 1, &dispatchAdmission{phase: "hold"})
	if err != nil {
		t.Fatal(err)
	}
	defer expired.Release()
	client.ZRem(ctx, key+":holds", "expired")
	if err = expired.commit(ctx); !dispatchRejected(err, capacityDrain) {
		t.Fatal("expired hold became a send", err)
	}
}

func TestDispatchTicketSkipsBlockedChannelAndClaimsOnce(t *testing.T) {
	client, key := dispatchRedis(t)
	ctx := context.Background()
	one, two := key+":one", key+":two"
	scopes := []channelLimitScope{{key: key + ":busy", inFlight: 1}, {key: one, pool: &setting.DispatchPool{Name: "first"}, inFlight: 3}}
	busy, err := redisChannelAdmission(ctx, client, scopes, "active", time.Minute, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Release()
	targets := []waitTarget{{key: one, limit: 5, perKey: 2, perProject: 2}, {key: two, limit: 5, perKey: 2, perProject: 2}}
	a, b := newDispatchTicket("tenant", "token"), newDispatchTicket("next", "key")
	for _, ticket := range []*dispatchTicket{a, b} {
		if err = ticket.join(ctx, client, targets, time.Second); err != nil {
			t.Fatal(err)
		}
		defer ticket.leave(client)
	}
	hold := func(ticket *dispatchTicket) (*ChannelReservation, error) {
		return redisChannelAdmission(ctx, client, scopes, common.GenerateRequestID(), time.Minute, 1, &dispatchAdmission{phase: "hold", ticket: ticket})
	}
	if _, err = hold(a); !dispatchRejected(err, CapacityConcurrency) {
		t.Fatal("channel blocked", err)
	}
	scopes[0].key = key + ":ready"
	r, err := hold(b)
	if err != nil {
		t.Fatalf("eligible request blocked by unrelated channel %v", err)
	}
	defer r.Release()
	if client.ZScore(ctx, two+":line", b.id).Err() != redis.Nil {
		t.Fatal("other queue index survived claim")
	}
	scopes[1].key = two
	if _, err = hold(b); !dispatchRejected(err, capacityQueue) {
		t.Fatal("duplicate wake granted twice", err)
	}
}

func TestDispatchAdaptiveScopeProbeAndRecovery(t *testing.T) {
	client, key := dispatchRedis(t)
	ctx := context.Background()
	p := &setting.DispatchPool{Name: "adaptive", Adaptive: true, RecoverySeconds: 1}
	scopes := []channelLimitScope{{key: key + ":source", cooldown: true}, {key: key, pool: p, inFlight: 8, rpm: 48}}
	signal := func(source, lease string, event string, shared bool) {
		f := &poolFeedback{client: client, base: key, source: source, lease: lease, pool: p, maxFlight: 8, maxRPM: 48}
		f.observe(event, 5*time.Minute, shared)
	}
	state := key + ":adaptive"
	value := func(field string) int64 { v, _ := client.HGet(ctx, state, field).Int64(); return v }
	signal("a", "one", "concurrency", false)
	signal("a", "one", "concurrency", false)
	if value("until") != 0 || value("limit") != 0 || value("rejections") != 1 {
		t.Fatal("a single channel paused the group or counted twice")
	}
	signal("b", "two", "concurrency", false)
	if value("limit") != 4 || value("rpm") != 0 || value("until") < time.Now().Add(295*time.Second).UnixMilli() {
		t.Fatal("shared protection failed", client.HGetAll(ctx, state).Val())
	}
	hold := func(lease string) (*ChannelReservation, error) {
		return redisChannelAdmission(ctx, client, scopes, lease, time.Minute, 1, &dispatchAdmission{phase: "hold"})
	}
	if _, err := hold("while-cooling"); !dispatchRejected(err, CapacityUpstream429) {
		t.Fatal(err)
	}
	client.HSet(ctx, state, "until", time.Now().UnixMilli()-10)
	probe, err := hold("probe")
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Release()
	if err = probe.commit(ctx); err != nil {
		t.Fatal(err)
	}
	probe.CloseResponse()
	if _, err = hold("competitor"); !dispatchRejected(err, CapacityUpstream429) {
		t.Fatal("second simultaneous probe", err)
	}
	probe.feedback.observe("success", 0, false)
	probe.Release()
	if value("until") != 0 || value("limit") != 4 {
		t.Fatal("probe bypassed recovery window")
	}
	client.HSet(ctx, state, "changed", time.Now().Add(-20*time.Second).UnixMilli())
	p.FreezeRecovery = true
	probe.feedback.observe("success", 0, false)
	if value("limit") != 4 {
		t.Fatal("recovery not frozen")
	}
	p.FreezeRecovery = false
	probe.feedback.observe("success", 0, false)
	if value("limit") != 5 {
		t.Fatal("did not increase by one")
	}
	client.HSet(ctx, state, "changed", time.Now().Add(-20*time.Second).UnixMilli())
	signal("b", "three", "rpm", true)
	signal("b", "four", "rpm", true)
	if value("rpm") != 24 || value("limit") != 5 {
		t.Fatal("rpm feedback cut the wrong resource")
	}
}

func TestDispatchUnrestrictedTrackingFastClose(t *testing.T) {
	client, _ := dispatchRedis(t)
	ctx := context.Background()
	n, err := client.IncrBy(ctx, "fixture:channel-quota:id", 1).Result()
	if err != nil {
		t.Fatal(err)
	}
	id := 80000000 + int(n)
	start := make(chan struct{})
	done := make(chan struct{})
	if !enqueueQuotaWrite(func() { close(start); <-done }) {
		t.Fatal("queue full")
	}
	<-start
	r, err := ReserveChannelCapacity(ctx, id, dto.ChannelSettings{}, nil, 1)
	if err != nil {
		close(done)
		t.Fatal(err)
	}
	r.Release()
	r.ReconcileTPM(34)
	r.ReconcileTPM(98)
	r.Release()
	close(done)
	drained := make(chan struct{})
	if !enqueueQuotaWrite(func() { close(drained) }) {
		t.Fatal("queue full")
	}
	<-drained
	key := channelScope(id)
	if got := client.ZCard(ctx, key+":leases").Val(); got != 0 {
		t.Fatalf("unreleased %d", got)
	}
	history := quotaHistoryFor(ctx, key, time.Now(), 2, true)
	var tokens int64
	for _, minute := range history.minutes {
		tokens += minute.tokens
	}
	if history.hits24h != 1 || tokens != 34 {
		t.Fatalf("invalid monitor hits %+v", history)
	}
}

func TestDispatchUnrestrictedTrackingCompletion(t *testing.T) {
	client, prefix := dispatchRedis(t)
	ctx := context.Background()
	for _, full := range []bool{false, true} {
		t.Run(fmt.Sprintf("queue_full=%t", full), func(t *testing.T) {
			key := fmt.Sprintf("%s:%t", prefix, full)
			scopes := []channelLimitScope{{key: key}}
			r := trackUnrestrictedChannel(client, scopes, time.Minute, 5)
			if r == nil {
				t.Fatal("monitor did not enqueue")
			}
			// Pause after registration. Only saturation should make the
			// HTTP handler perform the two monitoring updates inline.
			started, resume := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(resume) })
			defer unblock()
			if !enqueueQuotaWrite(func() { close(started); <-resume }) {
				t.Fatal("could not pause monitor")
			}
			<-started
			check := func(leases, tokens int64) {
				t.Helper()
				history := quotaHistoryFor(ctx, key, time.Now(), 2, true)
				var gotTokens int64
				for _, m := range history.minutes {
					gotTokens += m.tokens
				}
				if got := client.ZCard(ctx, key+":leases").Val(); got != leases || gotTokens != tokens || history.hits24h != 1 {
					t.Fatalf("got leases=%d tokens=%d hits=%d, want %d, %d, 1", got, gotTokens, history.hits24h, leases, tokens)
				}
			}
			check(1, 5)
			if full {
				for i := 0; i < cap(quotaWrites); i++ {
					if !enqueueQuotaWrite(func() {}) {
						t.Fatal("queue unexpectedly occupied")
					}
				}
				if trackUnrestrictedChannel(client, scopes, time.Minute, 5) != nil {
					t.Fatal("saturated admission must fall back")
				}
			}
			r.ReconcileTPM(37)
			r.ReconcileTPM(99)
			r.Release()
			r.Release()
			if full {
				check(0, 37)
			} else {
				check(1, 5)
			}
			unblock()
			drain, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if err := DrainRelayDiagnosticWork(drain); err != nil {
				t.Fatal(err)
			}
			check(0, 37)
		})
	}
}

func TestDispatchCapacityRequiresDistinctFreshSamples(t *testing.T) {
	now := time.Unix(1735000000, 0)
	cfg := (dto.QuotaPacingConfig{Enabled: true, Source: dto.QuotaSourceStatusURL, SyncUpstreamLimits: true, PollIntervalSeconds: 15}).WithDefaults()
	p := &setting.DispatchPool{Name: "pool", RequireFresh: true, MaxInFlight: 40, MaxRPM: 1000}
	var q quotaRecord
	observe := func(delta time.Duration, n int, same bool) {
		now = now.Add(delta)
		reading := &PoolReading{ObservedAt: now.Unix(), Available: n}
		if same {
			reading.ObservedAt = q.Pool.ObservedAt
		}
		s := quotaSnapshot{Pool: reading, UsedPercent: common.GetPointer(10.0), MaxInFlightReported: true, MaxInFlight: n * 4, MaxRPM: n * 24}
		q = quotaRecordFor(q, s, cfg, now)
	}
	guard := func(want int) {
		t.Helper()
		plan := channelCapacityPlan{quota: quotaView{quotaRecord: q}, target: quotaTarget{cfg: cfg}, scopes: []channelLimitScope{{key: "ch"}, {key: "pool", inFlight: q.MaxInFlight, rpm: q.MaxRPM}}}
		plan.guardPool(p, now)
		got := plan.scopes[1].inFlight
		if plan.scopes[0].pacingRejected {
			got = 0
		}
		if got != want {
			t.Fatalf("step=%d got %d want %d", q.RecoverySample, got, want)
		}
	}
	observe(0, 0, false)
	guard(0)
	observe(time.Second, 4, false)
	guard(0)
	observe(time.Second, 4, true)
	guard(0)
	for _, want := range []int{4, 8, 12, 16} {
		observe(15*time.Second, 4, false)
		guard(want)
	}
	now = now.Add(30*time.Second + 200*time.Millisecond)
	guard(16) // two poll intervals plus sub-second sampling skew
	now = now.Add(quotaStatusTimeout)
	guard(4)
	now = now.Add(quotaStaleTolerance)
	guard(0)
	observe(time.Second, 4, false)
	guard(0)
	observe(time.Second, 4, false)
	guard(4)
	observe(time.Second, 0, false)
	guard(0)
	observe(time.Second, 4, true)
	guard(0)
	for _, r := range []*PoolReading{
		{ObservedAt: now.Unix() + 31}, {ObservedAt: now.Unix(), Unknown: -1},
		{ObservedAt: now.Unix(), Available: 1, Primary: &PoolWindow{Samples: 2}},
		{ObservedAt: now.Unix(), Available: 1, Secondary: &PoolWindow{Samples: 1, UsedPercent: 101}},
		{ObservedAt: now.Unix(), Available: 1, Primary: &PoolWindow{Samples: 1, ResetAt: now.Unix() - 1}},
	} {
		if r.valid(now) {
			t.Fatalf("accepted malformed reading %+v", r)
		}
	}
	// Old aggregate reports are already pool totals, with no multiplier.
	q.Pool = nil
	q.RecoverySample = 0
	guard(16)
	q.ResetAt = now.Unix() + 1
	now = now.Add(2 * time.Second)
	old := q
	q = q.effective(now, cfg.Source)
	if q.State != QuotaNormal || q.ResetAt != 0 {
		t.Fatal("legacy pacing changed")
	}
	guard(0)
	q = old
	observe(time.Second, 4, false)
	guard(0)
	observe(15*time.Second, 4, false)
	guard(4)
}

func TestDispatchRejectionRequiresExplicitErrorOnly(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		ok     bool
	}{
		{429, `{"error":{"type":"rate_limit_error","code":"rate_limit_exceeded","message":"limited"}}`, true},
		{429, `{"error":{"type":"rate_limit_error","message":"limited"}}`, false},
		{429, `{"error":{"type":"rate_limit_error","code":"insufficient_quota","message":"limited"}}`, false},
		{429, `{"error":{"type":"rate_limit_error","code":"rate_limit_exceeded","message":"limited"},"usage":{}}`, false},
		{429, `{"error":{"type":"rate_limit_error","code":"rate_limit_exceeded","message":"limited","usage":{}}}`, false},
		{503, `{"error":{"type":"overloaded_error","code":"overloaded","message":"busy"}}`, true},
		{529, `{"error":{"type":"overloaded_error","code":"server_overloaded","message":"busy"}}`, true},
		{503, `{"message":"overloaded"}`, false},
		{502, `{"error":{"type":"overloaded_error","code":"overloaded","message":"busy"}}`, false},
		{504, `{"error":{"type":"overloaded_error","code":"overloaded","message":"busy"}}`, false},
		{200, `{"error":{"type":"overloaded_error","code":"overloaded","message":"busy"}}`, false},
	} {
		var env struct{ Error types.OpenAIError }
		if err := json.Unmarshal([]byte(tc.body), &env); err != nil {
			t.Fatal(err)
		}
		if explicitCapacityRejection(tc.status, []byte(tc.body), env.Error) != tc.ok {
			t.Errorf("status=%d body=%s", tc.status, tc.body)
		}
	}
}

func TestDispatchNarrowCooldownAndCorrelatedFailures(t *testing.T) {
	client, key := dispatchRedis(t)
	ctx := context.Background()
	p := &setting.DispatchPool{Name: "adaptive", Adaptive: true}
	scopes := []channelLimitScope{{key: key + ":ch", cooldown: true}, {key: key, pool: p, inFlight: 8, rpm: 48}}
	a, b := key+":one", key+":two"
	signal := func(source, lease string, status int, scope, kind string) {
		r := ChannelReservation{cooldownScope: source, modelScope: a, feedback: &poolFeedback{client: client, base: key, source: source, lease: lease, pool: p, maxFlight: 8, maxRPM: 48}}
		h := http.Header{}
		h.Set("X-RateLimit-Scope", scope)
		h.Set("X-RateLimit-Type", kind)
		h.Set("Retry-After", "7201")
		r.ObserveUpstreamResponse(status, h)
	}
	signal(scopes[0].key, "model", 429, "model", "concurrency")
	if ttl := client.TTL(ctx, a+":cooldown").Val(); ttl < 7199*time.Second {
		t.Fatal("long cooldown truncated", ttl)
	}
	check := func(scope string) error {
		_, err := redisChannelAdmission(ctx, client, scopes, "", 0, 1, &dispatchAdmission{phase: "shadow", modelScope: scope})
		return err
	}
	if !dispatchRejected(check(a), CapacityUpstream429) || check(b) != nil {
		t.Fatal("model cooldown leaked to another model or was ignored")
	}
	signal(key+":z", "z", 529, "", "")
	signal(key+":x", "x", 429, "", "")
	signal(key+":y", "y", 429, "", "rpm")
	signal(key+":w", "w", 429, "", "concurrency")
	signal(key+":w", "w2", 429, "", "concurrency")
	if e := check(b); e != nil || client.HExists(ctx, key+":adaptive", "limit").Val() {
		t.Fatal("unrelated signals paused the group", e)
	}
	signal(key+":q", "q", 429, "", "concurrency")
	if !dispatchRejected(check(b), CapacityUpstream429) {
		t.Fatal("did not protect the whole group")
	}
}

func TestDispatchCommitSeesCrossReplicaCapacityLoss(t *testing.T) {
	client, key := dispatchRedis(t)
	ctx := context.Background()
	scopes := []channelLimitScope{{key: key, pool: &setting.DispatchPool{Name: "p", RequireFresh: true}, inFlight: 4, rpm: 24, freshKey: key + ":reading", freshUntil: time.Now().Add(time.Minute).UnixMilli()}}
	write := func(n int) {
		s := quotaRecord{quotaSnapshot: quotaSnapshot{MaxInFlightReported: true, MaxInFlight: n, MaxRPM: 24}}
		raw, _ := json.Marshal(s)
		if err := client.Set(ctx, scopes[0].freshKey, raw, time.Minute).Err(); err != nil {
			t.Fatal(err)
		}
	}
	write(4)
	r, err := redisChannelAdmission(ctx, client, scopes, "loser", time.Minute, 1, &dispatchAdmission{phase: "hold"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	write(0)
	if err = r.commit(ctx); !dispatchRejected(err, capacityDrain) {
		t.Fatal("committed after confirmed zero", err)
	}
	r.Release()
	if n := client.ZCard(ctx, key+":holds").Val(); n != 0 {
		t.Fatal("leaked", n)
	}
	write(4)
	r, err = redisChannelAdmission(ctx, client, scopes, "reset", time.Minute, 1, &dispatchAdmission{phase: "hold"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	stale, _ := json.Marshal(quotaRecord{quotaSnapshot: quotaSnapshot{MaxInFlightReported: true, MaxInFlight: 4, MaxRPM: 24, ResetAt: time.Now().Unix() - 1}})
	if err = client.Set(ctx, scopes[0].freshKey, stale, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if err = r.commit(ctx); !dispatchRejected(err, capacityDrain) {
		t.Fatal("committed using previous window", err)
	}
	r.Release()
	write(4)
	r, err = redisChannelAdmission(ctx, client, scopes, "paced", time.Minute, 1, &dispatchAdmission{phase: "hold"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	tighter, _ := json.Marshal(quotaRecord{State: QuotaTrickle, quotaSnapshot: quotaSnapshot{MaxInFlightReported: true, MaxInFlight: 4, MaxRPM: 24}})
	if err = client.Set(ctx, scopes[0].freshKey, tighter, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if err = r.commit(ctx); !dispatchRejected(err, capacityDrain) {
		t.Fatal("committed under obsolete pacing", err)
	}
	r.Release()
	write(4)
	r, err = redisChannelAdmission(ctx, client, scopes, "winner", time.Minute, 1, &dispatchAdmission{phase: "hold"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	if err = r.commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := client.HGet(ctx, quotaHourKey(key, time.Now().Unix()/3600), "hits").Val(); n != "1" {
		t.Fatal("wrong attempts", n)
	}
}

func TestDispatchAlertsRequireSustainedPressureAndDeduplicate(t *testing.T) {
	var state quotaAlertState
	now := time.Now()
	if _, ok := dispatchAlert(&state, "g", now.Add(-time.Minute).UnixMilli(), now); ok {
		t.Fatal("alerted on short cooldown")
	}
	since := now.Add(-3 * time.Minute).UnixMilli()
	active, ok := dispatchAlert(&state, "g", since, now)
	if !ok || active.incident.Fingerprint == "" || active.recovery != "" {
		t.Fatal("missing incident")
	}
	if _, ok = dispatchAlert(&state, "g", since, now.Add(10*time.Second)); ok {
		t.Fatal("duplicate incident")
	}
	resolved, ok := dispatchAlert(&state, "g", 0, now.Add(30*time.Second))
	if !ok || resolved.recovery == "" || resolved.incident.Key != active.incident.Key {
		t.Fatal("missing recovery")
	}
	if _, ok = dispatchAlert(&state, "g", 0, now.Add(time.Minute)); ok {
		t.Fatal("duplicate recovery")
	}
}

func TestDispatchIndependentMemberWindowCannotPauseSharedCapacity(t *testing.T) {
	client, key := dispatchRedis(t)
	ctx := context.Background()
	now := time.Now()
	cfg := (dto.QuotaPacingConfig{Enabled: true, Source: dto.QuotaSourceStatusURL, SyncUpstreamLimits: true, PollIntervalSeconds: 30}).WithDefaults()
	group := quotaTarget{key: key + ":text", cfg: cfg}
	member := quotaTarget{key: key + ":image", cfg: cfg}
	write := func(target quotaTarget, n int) quotaView {
		record := quotaRecord{quotaSnapshot: quotaSnapshot{UsedPercent: common.GetPointer(0.0), MaxInFlightReported: true, MaxInFlight: n, MaxRPM: 24 * n}, ObservedAt: now}
		raw, _ := json.Marshal(record)
		if err := client.Set(ctx, target.key, raw, time.Minute).Err(); err != nil {
			t.Fatal(err)
		}
		return quotaView{quotaRecord: record}
	}
	shared := &setting.DispatchPool{Name: "fixture", RequireFresh: true}
	plan := channelCapacityPlan{quota: write(group, 2), target: group, scopes: []channelLimitScope{{key: key + ":channel"}, {key: key, inFlight: 2, rpm: 48}}}
	plan.guardPool(shared, now)
	plan.member = member
	plan.memberView = write(member, 1)
	plan.guardMember(now)
	if plan.scopes[0].inFlight != 1 || plan.scopes[1].inFlight != 2 || plan.scopes[0].pacingRejected {
		t.Fatal("wrong independent limits")
	}
	r, err := redisChannelAdmission(ctx, client, plan.scopes, "image1", time.Minute, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	if _, err := redisChannelAdmission(ctx, client, plan.scopes, "image2", time.Minute, 1); !dispatchRejected(err, CapacityConcurrency) {
		t.Fatal(err)
	}
	text := []channelLimitScope{{key: key + ":other"}, plan.scopes[1]}
	second, err := redisChannelAdmission(ctx, client, text, "text1", time.Minute, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Release()
	if _, err = redisChannelAdmission(ctx, client, text, "text2", time.Minute, 1); !dispatchRejected(err, CapacityConcurrency) {
		t.Fatal("bypassed shared hard limit", err)
	}
	r.Release()
	plan.memberView = write(member, 0)
	if _, err = redisChannelAdmission(ctx, client, plan.scopes, "image3", time.Minute, 1); !dispatchRejected(err, capacityDrain) {
		t.Fatal("missed fresh zero", err)
	}
	plan.guardMember(now)
	if !plan.scopes[0].pacingRejected {
		t.Fatal("zero window accepted")
	}
	final, err := redisChannelAdmission(ctx, client, text, "text3", time.Minute, 1)
	if err != nil {
		t.Fatal("independent quota froze text", err)
	}
	final.Release()
}

func TestDispatchStaticPoolRespectsRemoteChannelCooldown(t *testing.T) {
	client, key := dispatchRedis(t)
	ctx := context.Background()
	d := Dispatch{Rule: &setting.DispatchRule{Config: &setting.DispatchConfig{Revision: 1}, Policy: &setting.DispatchPolicy{}}, Model: "chat"}
	c := dispatchCandidate{DispatchChoice: DispatchChoice{Channel: &model.Channel{Id: 42}}, plan: channelCapacityPlan{scopes: []channelLimitScope{{key: key + ":channel", track: true}, {key: key}}}}
	c.Pool = &setting.DispatchPool{Name: "static", MaxInFlight: 3}
	c.plan.guardPool(c.Pool, time.Now())
	if err := client.Set(ctx, key+":channel:cooldown", time.Now().Add(time.Minute).Unix(), time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if r, err := d.try(ctx, client, c, nil, 1, false); !dispatchRejected(err, CapacityUpstream429) {
		if r != nil {
			r.Release()
		}
		t.Fatal("remote cooldown ignored", err)
	}
	if !DispatchPollFits(30) || DispatchPollFits(300) {
		t.Fatal("invalid freshness window")
	}
}

func TestDispatchTemporaryRejectionBeforeUnavailable(t *testing.T) {
	for _, order := range [][]string{{capacityDrain, CapacityConcurrency}, {CapacityConcurrency, capacityDrain}} {
		var r dispatchRound
		for _, trigger := range order {
			delay := time.Second
			if trigger == capacityDrain {
				delay = 100 * time.Millisecond
			}
			r.notePressure(&ChannelCapacityError{Trigger: trigger, RetryAfter: delay})
		}
		if r.pressure.Trigger != CapacityConcurrency {
			t.Fatal(r.pressure.Trigger)
		}
	}
}

func TestDispatchMissingRedisCannotMultiplyLimits(t *testing.T) {
	ctx := context.Background()
	rule := &setting.DispatchRule{Config: &setting.DispatchConfig{Revision: 1}, Policy: &setting.DispatchPolicy{}}
	d := &Dispatch{Rule: rule, Model: "chat"}
	ch := &model.Channel{Id: 101}
	scope := channelLimitScope{key: "fixture-" + common.GenerateRequestID(), track: true}
	group := channelLimitScope{key: scope.key + ":group", inFlight: 3, pool: &setting.DispatchPool{Name: "shared", MaxInFlight: 3}}
	for _, tc := range []struct {
		scopes []channelLimitScope
		ticket *dispatchTicket
	}{
		{[]channelLimitScope{scope, group}, nil},
		{[]channelLimitScope{{key: scope.key, rpm: 1}}, nil},
		{[]channelLimitScope{scope}, newDispatchTicket("a", "b")},
	} {
		candidate := dispatchCandidate{DispatchChoice: DispatchChoice{Channel: ch}, plan: channelCapacityPlan{scopes: tc.scopes}}
		if _, err := d.try(ctx, nil, candidate, tc.ticket, 1, false); !dispatchRejected(err, capacityUnavailable) {
			t.Fatal("transferred distributed state to local counters", err)
		}
	}
	candidate := dispatchCandidate{DispatchChoice: DispatchChoice{Channel: ch}, plan: channelCapacityPlan{scopes: []channelLimitScope{scope}}}
	r, err := d.try(ctx, nil, candidate, nil, 1, false)
	if err != nil {
		t.Fatal("independent unlimited route unavailable", err)
	}
	defer r.Release()
	if err = r.commit(ctx); err != nil {
		t.Fatal(err)
	}
	r.Release()
}

func TestDispatchRetryBudgetIsSharedAcrossWorkers(t *testing.T) {
	client, key := dispatchRedis(t)
	ctx := context.Background()
	now, err := client.Time(ctx).Result()
	if err != nil {
		t.Fatal(err)
	}
	for _, minute := range []int64{now.Unix() / 60, now.Unix()/60 + 1} {
		if err := client.HSet(ctx, quotaHourKey(key, minute/60), fmt.Sprintf("%d:h", minute), 19).Err(); err != nil {
			t.Fatal(err)
		}
	}
	// Retry percentage is floored against committed sends, not holds or
	// the number of instances. At most one extra attempt per minute here.
	var n atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := dispatchRetryBudget.Run(ctx, client, []string{key}, 10).Int()
			if err != nil {
				t.Error(err)
			}
			n.Add(int32(v))
		}()
	}
	wg.Wait()
	end, err := client.Time(ctx).Result()
	if err != nil {
		t.Fatal(err)
	}
	if n.Load() < 1 || int64(n.Load()) > 1+end.Unix()/60-now.Unix()/60 {
		t.Fatalf("%d extra attempts", n.Load())
	}
}

func TestDispatchRollingMinuteAndColdHistory(t *testing.T) {
	client, key := dispatchRedis(t)
	ctx := context.Background()
	clock := func() int64 {
		now, err := client.Time(ctx).Result()
		if err != nil {
			t.Fatal(err)
		}
		return now.UnixMilli()
	}
	now := clock()
	// Keep the seeded minute stable while making the claims below.
	if remaining := 60000 - now%60000; remaining < 500 {
		time.Sleep(time.Duration(remaining+1) * time.Millisecond)
		now = clock()
	}
	minute := now / 60000
	previous := minute - 1
	history := quotaHourKey(key, previous/60)
	if err := client.HSet(ctx, history, fmt.Sprintf("%d:h", previous), 2).Err(); err != nil {
		t.Fatal(err)
	}
	pool := &setting.DispatchPool{Name: "pool", RollingRPM: true}
	scope := channelLimitScope{key: key, pool: pool, inFlight: 4, rpm: 2}
	hold := func(id string, soft int) (*ChannelReservation, error) {
		return redisChannelAdmission(ctx, client, []channelLimitScope{scope}, id, time.Minute, 1, &dispatchAdmission{phase: "hold", softRPM: soft})
	}
	// A just-enabled group cannot treat an untracked minute as empty.
	if _, err := hold("initial", 0); !dispatchRejected(err, CapacityRPM) {
		t.Fatalf("untracked sends escaped the cap: %v", err)
	}
	pool.RollingRPM = false
	original, err := hold("original", 0)
	if err != nil {
		t.Fatal(err)
	}
	original.Release()
	pool.RollingRPM = true
	// The first request in the previous minute has left the trailing
	// window. The last request of that minute is still inside it.
	if err := client.ZAdd(ctx, key+":rolling",
		&redis.Z{Score: float64(previous * 60000), Member: "old"},
		&redis.Z{Score: float64(minute*60000 - 1), Member: "recent"}).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err = hold("soft", 50); !dispatchRejected(err, capacitySoft) {
		t.Fatalf("soft threshold: %v", err)
	}
	pending, err := hold("cancel", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = hold("race", 0); !dispatchRejected(err, CapacityRPM) {
		t.Fatalf("pending hold: %v", err)
	}
	pending.Release()
	if client.ZCard(ctx, key+":rolling").Val() != 2 {
		t.Fatal("canceled hold counted as sent")
	}
	send, err := hold("sent", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer send.Release()
	if err = send.commit(ctx); err != nil {
		t.Fatal(err)
	}
	send.Release()
	if client.ZCard(ctx, key+":rolling").Val() != 3 || client.PTTL(ctx, key+":rolling").Val() <= time.Minute {
		t.Fatal("rolling history must survive a release and expire after two buckets")
	}
	if _, err = hold("full", 0); !dispatchRejected(err, CapacityRPM) {
		t.Fatalf("cross-minute burst: %v", err)
	}
	scope.rpm = 1
	// After a decrease the next free minute slot follows the latest send,
	// not the first send that is about to expire.
	_, err = hold("shrink", 0)
	var busy *ChannelCapacityError
	if !errors.As(err, &busy) || busy.Trigger != CapacityRPM || busy.RetryAfter < 59*time.Second || busy.RetryAfter > time.Minute {
		t.Fatalf("wrong retry under reduced capacity: %v", err)
	}
}

func TestDispatchRollingShadowOnlyRecordsRealSends(t *testing.T) {
	client, key := dispatchRedis(t)
	ctx := context.Background()
	real := channelLimitScope{key: key, track: true, trackRolling: true}
	peek := real
	peek.pool = &setting.DispatchPool{Name: "pool", RollingRPM: true}
	peek.rpm = 1
	check := func() error {
		_, err := redisChannelAdmission(ctx, client, []channelLimitScope{peek}, "", time.Minute, 1, &dispatchAdmission{phase: "shadow"})
		return err
	}
	if err := check(); err != nil || client.Exists(ctx, key+":rolling").Val() != 0 {
		t.Fatal("shadow created a sample", err)
	}
	for i := 0; i < 2; i++ {
		r, err := redisChannelAdmission(ctx, client, []channelLimitScope{real}, fmt.Sprint(i), time.Minute, 1)
		if err != nil {
			t.Fatal("shadow blocked a real send", err)
		}
		r.Release()
		if err := check(); !dispatchRejected(err, CapacityRPM) {
			t.Fatal("shadow missed a send", err)
		}
	}
	if client.ZCard(ctx, key+":rolling").Val() != 2 {
		t.Fatal("unexpected number of samples")
	}
}
