package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
)

const (
	CapacityConcurrency   = "concurrency"
	CapacityRPM           = "rpm"
	CapacityTPM           = "tpm"
	CapacityQuotaPacing   = "quota_pacing"
	CapacityModelCooldown = "model_cooldown"
	CapacityUpstream429   = "upstream_429"
)

type channelLimitScope struct {
	tier               poolTier
	trial              *poolTier
	useTrial           bool
	key                string
	rps, inFlight, rpm int
	intervalMS         int64
	track              bool
	wait               *capacityTicket
	cooldown           bool
	pacingRejected     bool
}

func (s channelLimitScope) active() bool {
	return s.track || s.limited()
}

func (s channelLimitScope) limited() bool {
	return s.rps > 0 || s.inFlight > 0 || s.rpm > 0 || s.intervalMS > 0
}

type localChannelLimit struct {
	demand        [5]int64
	tokens        float64
	updated       time.Time
	leases        map[string]time.Time
	last          time.Time
	minutes       map[int64]*quotaMinute
	events        []QuotaFallbackEvent
	waiters       []capacityTicket
	rateEnabled   bool
	cooldownUntil int64
}

type channelLimitStore struct {
	mu     sync.Mutex
	scopes map[string]*localChannelLimit
	sweep  time.Time
}

var channelRedisWarningAt atomic.Int64
var channelLimits = channelLimitStore{scopes: make(map[string]*localChannelLimit)}

type ChannelCapacityError struct {
	RetryAfter time.Duration
	Trigger    string
}

func (e *ChannelCapacityError) Error() string { return "upstream capacity is exhausted" }

type sharedQuotaGroup struct {
	limit   channelLimitScope
	config  *dto.QuotaPacingConfig
	owner   int
	members []int
}

var sharedLimitsCache struct {
	sync.Mutex
	until      time.Time
	groups     map[string]sharedQuotaGroup
	agentPools map[string]map[string]bool
}

func InvalidateSharedChannelLimits() {
	sharedLimitsCache.Lock()
	defer sharedLimitsCache.Unlock()
	sharedLimitsCache.until = time.Time{}
}

func channelScope(id int) string {
	return fmt.Sprintf("chlimit:{admission}:channel:%d", id)
}
func sharedScope(group string) string {
	return fmt.Sprintf("chlimit:{admission}:group:%x", sha256.Sum256([]byte(group)))
}

func sharedChannelLimit(ctx context.Context, name string, setting dto.ChannelSettings) (sharedQuotaGroup, error) {
	result := sharedQuotaGroup{limit: channelLimitScope{
		key: sharedScope(name), rps: setting.SharedMaxRPS, inFlight: setting.SharedMaxInFlight,
		rpm: setting.SharedMaxRPM, track: true,
	}}
	if model.CoreDB() == nil {
		return result, nil
	}
	sharedLimitsCache.Lock()
	defer sharedLimitsCache.Unlock()
	if time.Now().After(sharedLimitsCache.until) {
		rows := model.CachedChannelSettings()
		if rows == nil {
			if err := model.CoreDB().WithContext(ctx).Select("id", "status", "setting", "settings").Find(&rows).Error; err != nil {
				return result, err
			}
		}
		groups := make(map[string]sharedQuotaGroup)
		allowed := map[string]map[string]bool{}
		for _, row := range rows {
			s := row.GetSetting()
			name := strings.TrimSpace(s.SharedLimitGroup)
			if name == "" {
				continue
			}
			// Keep the boundary even when a pool is temporarily disabled or empty.
			cfg := row.GetOtherSettings().QuotaPacing
			if cfg != nil && cfg.Enabled && cfg.Pool != nil && cfg.Pool.Enabled && cfg.Pool.AgentOnlyPool {
				for _, tier := range cfg.Pool.Tiers {
					for _, m := range tier.Models {
						if allowed[m] == nil {
							allowed[m] = map[string]bool{}
						}
						allowed[m][name] = true
					}
				}
			}
			g := groups[name]
			g.limit.rps = minPositive(g.limit.rps, s.SharedMaxRPS)
			g.limit.inFlight = minPositive(g.limit.inFlight, s.SharedMaxInFlight)
			g.limit.rpm = minPositive(g.limit.rpm, s.SharedMaxRPM)
			g.members = append(g.members, row.Id)
			if row.Status == common.ChannelStatusEnabled && (g.owner == 0 || row.Id < g.owner) {
				if cfg != nil && cfg.Enabled {
					g.config, g.owner = cfg, row.Id
				}
			}
			groups[name] = g
		}
		sharedLimitsCache.agentPools = allowed
		sharedLimitsCache.groups = groups
		sharedLimitsCache.until = time.Now().Add(5 * time.Second)
	}
	if req, ok := ctx.Value(poolModelKey{}).(poolRequest); ok && req.lane == model.ChannelLaneAgent {
		owner := sharedLimitsCache.groups[name].config
		if groups := sharedLimitsCache.agentPools[req.name]; len(groups) > 0 && (!groups[name] || owner == nil || owner.Pool == nil || !owner.Pool.AgentOnlyPool || owner.Pool.Rank(req.name) == 0) {
			return result, &ChannelCapacityError{Trigger: CapacityQuotaPacing, RetryAfter: time.Second}
		}
	}
	if g, ok := sharedLimitsCache.groups[name]; ok {
		result.config, result.members = g.config, g.members
		result.limit.rps = minPositive(result.limit.rps, g.limit.rps)
		result.limit.inFlight = minPositive(result.limit.inFlight, g.limit.inFlight)
		result.limit.rpm = minPositive(result.limit.rpm, g.limit.rpm)
	}
	return result, nil
}

func minPositive(a, b int) int {
	if a <= 0 {
		return b
	}
	if b <= 0 || a < b {
		return a
	}
	return b
}

type channelCapacityPlan struct {
	scopes []channelLimitScope
	target quotaTarget
	quota  quotaView
	group  string
}

func channelCapacity(ctx context.Context, id int, setting dto.ChannelSettings, config *dto.QuotaPacingConfig) (channelCapacityPlan, error) {
	scope := channelLimitScope{key: channelScope(id), rps: setting.MaxRPS, inFlight: setting.MaxInFlight, rpm: setting.MaxRPM}
	plan := channelCapacityPlan{group: strings.TrimSpace(setting.SharedLimitGroup)}
	configScope := scope.key
	members := []int{id}
	var shared channelLimitScope
	req, _ := ctx.Value(poolModelKey{}).(poolRequest)
	if plan.group == "" && req.lane == model.ChannelLaneAgent {
		if _, err := sharedChannelLimit(ctx, "", setting); err != nil {
			return plan, err
		}
	}
	if plan.group != "" {
		g, err := sharedChannelLimit(ctx, plan.group, setting)
		if err != nil {
			return plan, err
		}
		shared, configScope = g.limit, g.limit.key
		if len(g.members) > 0 {
			members = g.members
		}
		if g.config != nil {
			config = g.config
		}
		scope.track = true
	}
	plan.target = newQuotaTarget(configScope, members, config)
	plan.quota = resolveQuota(ctx, plan.target)
	if req.name != "" && plan.target.cfg.Source == dto.QuotaSourceStatusURL && plan.target.cfg.SyncUpstreamLimits {
		plan.target.modelScope = plan.target.key + ":model:" + req.name
		now := time.Now()
		var wait time.Duration
		if availability, ok := plan.quota.ModelAvailability[req.name]; ok && availability.Available == 0 && availability.RetryAt > now.Unix() {
			wait = min(time.Unix(availability.RetryAt, 0).Sub(now), time.Hour)
		}
		if hit := channelLimits.cooldown(plan.target.modelScope, now); hit != nil {
			wait = max(wait, hit.RetryAfter)
		}
		if wait > 0 {
			return plan, &ChannelCapacityError{Trigger: CapacityModelCooldown, RetryAfter: wait}
		}
	}
	scope.cooldown = scope.limited() || shared.limited() || plan.target.key != ""
	scope.track = scope.active() || plan.target.key != ""
	if plan.quota.paused(plan.target.cfg) {
		plan.quota.State = QuotaPaused
	}
	scope.pacingRejected = plan.quota.State == QuotaPaused || plan.target.cfg.SkipWhenThrottled &&
		(plan.quota.State == QuotaPaced || plan.quota.State == QuotaTrickle)
	// Shared upstream limits apply to the group. Per-channel manual limits
	// still get paced, with the group enforcing the aggregate upstream cap.
	cfg := plan.target.cfg
	if shared.key != "" {
		shared = effectiveQuotaLimits(shared, cfg, plan.quota.quotaRecord)
		name := req.name
		if rank := cfg.Pool.Rank(name); rank > 0 {
			now := time.Now()
			shared.tier = makeTier(rank, shared, cfg.Pool, plan.quota, now)
			if rule := cfg.Pool.Trial; rule != nil {
				trial := shared.tier.trial(shared, rule, plan.quota, now)
				shared.trial = &trial
				shared.useTrial = trialSelected(ctx, rule.Percent)
			}
			scope.pacingRejected = scope.pacingRejected || shared.tier.block
		} else if cfg.Pool != nil && cfg.Pool.Enabled {
			// Unclassified traffic retains its original route and stops lower tiers borrowing.
			shared.tier = poolTier{rank: 1, flight: shared.inFlight, rpm: shared.rpm}
		}
		cfg.SyncUpstreamLimits = false
	}
	scope = effectiveQuotaLimits(scope, cfg, plan.quota.quotaRecord)
	if scope.active() {
		plan.scopes = append(plan.scopes, scope)
	}
	if shared.key != "" {
		plan.scopes = append(plan.scopes, shared)
	}
	return plan, nil
}

// EstimateChannelInputTokens uses retained request bytes when a structured
// estimate is unavailable. It does not consume or decode the request body.
func EstimateChannelInputTokens(bytes int64) int {
	if bytes <= 0 {
		return 1
	}
	return int(1 + (bytes-1)/4)
}

func CheckChannelCapacity(ctx context.Context, id int, setting dto.ChannelSettings, cfg *dto.QuotaPacingConfig, estimate int) (share int, err error) {
	plan, err := channelCapacity(ctx, id, setting, cfg)
	if err != nil {
		return 0, err
	}
	if len(plan.scopes) > 0 {
		if _, err := channelAdmission(ctx, plan.scopes, "", 0, max(1, estimate)); err != nil {
			return 0, err
		}
	}
	switch plan.quota.State {
	case QuotaPaced:
		return plan.target.cfg.PacedSharePct, nil
	case QuotaTrickle:
		return plan.target.cfg.TrickleSharePct, nil
	default:
		return 100, nil
	}
}

// ChannelReservation owns a dispatch lease and the minute charged at admission.
type ChannelReservation struct {
	release       func()
	reconcile     func(int)
	quota         quotaTarget
	cooldownScope string
}

func (r *ChannelReservation) Release() {
	if r != nil && r.release != nil {
		r.release()
	}
}

func (r *ChannelReservation) ReconcileTPM(actual int) {
	if r != nil && r.reconcile != nil && actual >= 0 {
		r.reconcile(actual)
	}
}

type firstOutputWaitKey struct{}

// WithFirstOutputWait reserves the channel through a slow first output.
// Normal completion and cancellation still release the slot immediately.
func WithFirstOutputWait(ctx context.Context, wait time.Duration) context.Context {
	return context.WithValue(ctx, firstOutputWaitKey{}, wait)
}

func channelLeaseTTL(ctx context.Context) time.Duration {
	wait, _ := ctx.Value(firstOutputWaitKey{}).(time.Duration)
	ttl := max(15*time.Minute, time.Duration(common.RelayTimeout)*time.Second+time.Minute) + wait
	if deadline, ok := ctx.Deadline(); ok {
		ttl = max(time.Minute, time.Until(deadline)+time.Minute)
	}
	return ttl
}

func ReserveChannelCapacity(ctx context.Context, channelID int, setting dto.ChannelSettings, cfg *dto.QuotaPacingConfig, estimate int) (*ChannelReservation, error) {
	plan, err := channelCapacity(ctx, channelID, setting, cfg)
	if err != nil {
		return nil, err
	}
	if len(plan.scopes) == 0 {
		if channelID <= 0 {
			return &ChannelReservation{}, nil
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		scope := channelLimitScope{key: channelScope(channelID)}
		if client := quotaRedis(); client != nil {
			if observation := observeChannel(client, scope, channelLeaseTTL(ctx), max(1, estimate)); observation != nil {
				return observation, nil
			}
		}
		plan.scopes = append(plan.scopes, scope)
	}
	ttl := channelLeaseTTL(ctx)
	reservation, err := channelAdmission(ctx, plan.scopes, common.GenerateRequestID(), ttl, max(1, estimate))
	if err != nil {
		return nil, err
	}
	reservation.quota = plan.target
	if plan.scopes[0].cooldown {
		reservation.cooldownScope = plan.scopes[0].key
	}
	return reservation, nil
}

func channelAdmission(ctx context.Context, scopes []channelLimitScope, lease string, ttl time.Duration, estimate int) (*ChannelReservation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if client := quotaRedis(); client != nil {
		// A response may have been observed while Redis was unavailable.
		if scopes[0].cooldown {
			if rejection := channelLimits.cooldown(scopes[0].key, time.Now()); rejection != nil {
				return nil, rejection
			}
		}
		reservation, err := redisChannelAdmission(ctx, client, scopes, lease, ttl, estimate)
		var capacity *ChannelCapacityError
		if err == nil || errors.As(err, &capacity) || scopes[0].wait != nil {
			return reservation, err
		}
		if scopes[len(scopes)-1].tier.rank > 0 {
			// A process-local counter cannot coordinate loans during a shared outage.
			return nil, &ChannelCapacityError{Trigger: CapacityQuotaPacing, RetryAfter: time.Second}
		}
		now := time.Now().Unix()
		previous := channelRedisWarningAt.Load()
		if now-previous >= 60 && channelRedisWarningAt.CompareAndSwap(previous, now) {
			common.SysLog("channel capacity Redis unavailable; using process-local limits")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return channelLimits.admission(scopes, lease, ttl, estimate, time.Time{})
}

func (store *channelLimitStore) acquire(scopes []channelLimitScope, lease string, ttl time.Duration, now time.Time) (func(), error) {
	reservation, err := store.admission(scopes, lease, ttl, 1, now)
	if err != nil {
		return nil, err
	}
	return reservation.Release, nil
}

func (store *channelLimitStore) admission(scopes []channelLimitScope, lease string, ttl time.Duration, estimate int, now time.Time) (*ChannelReservation, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if now.IsZero() {
		now = time.Now()
	}
	store.clean(now)
	if scopes[0].cooldown {
		if rejection := store.cooldownLocked(scopes[0].key, now); rejection != nil {
			return nil, rejection
		}
	}
	if scopes[0].pacingRejected {
		return nil, &ChannelCapacityError{Trigger: CapacityQuotaPacing, RetryAfter: time.Second}
	}
	minute := now.Unix() / 60
	busy := false
	var metric string
	windowRetry := time.Unix((minute+1)*60, 0).Sub(now)
	for _, scope := range scopes {
		s := store.scopes[scope.key]
		if s == nil {
			if lease == "" && scopes[len(scopes)-1].trial == nil {
				continue
			}
			s = &localChannelLimit{updated: now, leases: make(map[string]time.Time)}
			store.scopes[scope.key] = s
		}
		if scope.rps > 0 {
			if s.rateEnabled {
				s.tokens = math.Min(float64(scope.rps), s.tokens+max(0, now.Sub(s.updated).Seconds())*float64(scope.rps))
			} else {
				s.tokens = float64(scope.rps)
				s.rateEnabled = true
			}
		}
		s.updated = now
		for id, end := range s.leases {
			if !end.After(now) {
				delete(s.leases, id)
			}
		}
		m := s.minutes[minute]
		var hits int64
		if m != nil {
			hits = m.hits
		}
		if t := scope.tier; t.rank > 0 {
			ms := now.UnixMilli()
			// Demand includes probes that get routed elsewhere. Never charge a peek.
			s.demand[t.rank] = ms
			var last int64
			for i := 1; i < t.rank; i++ {
				last = max(last, s.demand[i])
			}
			mode := t.check(scope, len(s.leases), int(hits), ms-last, ms%60000)
			if scope.trial != nil {
				other := scope.trial.check(scope, len(s.leases), int(hits), ms-last, ms%60000)
				if lease == "" && len(s.leases) < scope.inFlight && hits < int64(scope.rpm) {
					if a := store.scopes[scopes[0].key]; a != nil {
						m := a.minute(minute)
						m.addWait("tier_compare", 1)
						if mode == "protected" && other != "protected" {
							m.addWait("tier_gain", 1)
						}
						if mode != "protected" && other == "protected" {
							m.addWait("tier_loss", 1)
						}
					}
				}
				if scope.useTrial {
					mode = other
				}
			}
			metric = fmt.Sprintf("tier%d_%s", t.rank, mode)
			if mode == "protected" {
				if scopes[0].wait == nil {
					if a := store.scopes[scopes[0].key]; a != nil {
						a.minute(minute).addWait(metric, 1)
					}
				}
				return nil, &ChannelCapacityError{Trigger: CapacityQuotaPacing, RetryAfter: time.Second}
			}
		}
		if scope.inFlight > 0 && len(s.leases) >= scope.inFlight {
			busy = true
		}
		if scope.rpm > 0 && hits >= int64(scope.rpm) {
			return nil, &ChannelCapacityError{Trigger: CapacityRPM, RetryAfter: windowRetry}
		}
		if scope.rps > 0 && s.tokens < 1 {
			return nil, &ChannelCapacityError{Trigger: CapacityRPM, RetryAfter: time.Duration(math.Ceil((1-s.tokens)/float64(scope.rps)*1000)) * time.Millisecond}
		}
		if left := scope.intervalMS - now.Sub(s.last).Milliseconds(); scope.intervalMS > 0 && left > 0 && !s.last.IsZero() {
			return nil, &ChannelCapacityError{Trigger: CapacityQuotaPacing, RetryAfter: time.Duration(left) * time.Millisecond}
		}
	}
	if q, limit := waitScope(scopes); limit > 0 {
		state := store.scopes[q]
		if state != nil {
			state.pruneWaiters(now)
			ticket := scopes[0].wait
			if len(state.waiters) > 0 && (ticket == nil || state.waiters[0].id != lease) {
				busy = true
			}
			if busy && ticket != nil && !ticket.joined {
				if len(state.waiters) >= limit {
					return nil, errQueueFull
				}
				ticket.joined = true
				state.waiters = append(state.waiters, *ticket)
			}
			if !busy && ticket != nil && ticket.joined {
				state.removeWaiter(lease)
			}
		}
	}
	if busy {
		return nil, &ChannelCapacityError{Trigger: CapacityConcurrency, RetryAfter: time.Second}
	}
	if lease == "" {
		return nil, nil
	}
	if metric != "" {
		store.scopes[scopes[0].key].minute(minute).addWait(metric, 1)
	}
	for _, scope := range scopes {
		s := store.scopes[scope.key]
		if scope.rps > 0 {
			s.tokens--
		}
		s.leases[lease] = now.Add(ttl)
		s.last = now
		sample := s.minute(minute)
		sample.hits++
		sample.tokens += int64(estimate)
		sample.peakFlight = max(sample.peakFlight, int64(len(s.leases)))
	}
	var released, reconciled sync.Once
	return &ChannelReservation{
		release: func() {
			released.Do(func() {
				store.mu.Lock()
				defer store.mu.Unlock()
				for _, scope := range scopes {
					if s := store.scopes[scope.key]; s != nil {
						delete(s.leases, lease)
					}
				}
			})
		},
		reconcile: func(actual int) {
			reconciled.Do(func() {
				store.mu.Lock()
				defer store.mu.Unlock()
				for _, scope := range scopes {
					if s := store.scopes[scope.key]; s != nil && s.minutes[minute] != nil {
						s.minutes[minute].tokens += int64(actual) - int64(estimate)
					}
				}
			})
		},
	}, nil
}
