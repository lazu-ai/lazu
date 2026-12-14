package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/setting"
)

const (
	CapacityConcurrency = "concurrency"
	CapacityRPM         = "rpm"
	CapacityTPM         = "tpm"
	CapacityQuotaPacing = "quota_pacing"
	CapacityUpstream429 = "upstream_429"
)

type channelLimitScope struct {
	pool                  *setting.DispatchPool
	trackRolling          bool
	revision              int64
	freshKey              string
	freshUntil            int64
	freshState            QuotaPacingState
	freshFlight, freshRPM int
	key                   string
	rps, inFlight, rpm    int
	intervalMS            int64
	track                 bool
	cooldown              bool
	pacingRejected        bool
}

func (s channelLimitScope) active() bool {
	return s.track || s.limited()
}

func (s channelLimitScope) limited() bool {
	return s.rps > 0 || s.inFlight > 0 || s.rpm > 0 || s.intervalMS > 0
}

type localChannelLimit struct {
	tokens        float64
	updated       time.Time
	leases        map[string]time.Time
	last          time.Time
	minutes       map[int64]*quotaMinute
	events        []QuotaFallbackEvent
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
	until    time.Time
	dispatch *setting.DispatchConfig
	groups   map[string]sharedQuotaGroup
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

func sharedChannelLimit(ctx context.Context, name string, settings dto.ChannelSettings) (sharedQuotaGroup, error) {
	result := sharedQuotaGroup{limit: channelLimitScope{
		key: sharedScope(name), rps: settings.SharedMaxRPS, inFlight: settings.SharedMaxInFlight,
		rpm: settings.SharedMaxRPM, track: true,
	}}
	if model.CoreDB() == nil {
		return result, nil
	}
	sharedLimitsCache.Lock()
	defer sharedLimitsCache.Unlock()
	dispatch := setting.CurrentDispatch()
	if time.Now().After(sharedLimitsCache.until) || sharedLimitsCache.dispatch != dispatch {
		rows := model.CachedChannelSettings()
		if rows == nil {
			if err := model.CoreDB().WithContext(ctx).Select("id", "public_id", "status", "setting", "settings").Find(&rows).Error; err != nil {
				return result, err
			}
		}
		groups := make(map[string]sharedQuotaGroup)
		for _, row := range rows {
			s, other, parseErr := row.ReadRoutingSettings()
			if parseErr != nil {
				continue
			}
			name := strings.TrimSpace(s.SharedLimitGroup)
			if name == "" {
				continue
			}
			g := groups[name]
			g.limit.rps = minPositive(g.limit.rps, s.SharedMaxRPS)
			g.limit.inFlight = minPositive(g.limit.inFlight, s.SharedMaxInFlight)
			g.limit.rpm = minPositive(g.limit.rpm, s.SharedMaxRPM)
			g.members = append(g.members, row.Id)
			// Only a designated provider may define the shared source. A
			// sibling with a separate window can never redefine the pool.
			p := dispatch.ActivePool(name)
			eligible := p == nil || !p.RequireFresh || slices.Contains(p.Channels, row.PublicID)
			if eligible && row.Status == common.ChannelStatusEnabled && (g.owner == 0 || row.Id < g.owner) {
				if cfg := other.QuotaPacing; cfg != nil && cfg.Enabled {
					g.config, g.owner = cfg, row.Id
				}
			}
			groups[name] = g
		}
		sharedLimitsCache.groups = groups
		sharedLimitsCache.dispatch = dispatch
		sharedLimitsCache.until = time.Now().Add(5 * time.Second)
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
	scopes     []channelLimitScope
	target     quotaTarget
	quota      quotaView
	group      string
	member     quotaTarget
	memberView quotaView
}

func channelCapacity(ctx context.Context, id int, setting dto.ChannelSettings, config *dto.QuotaPacingConfig) (channelCapacityPlan, error) {
	var g sharedQuotaGroup
	if group := strings.TrimSpace(setting.SharedLimitGroup); group != "" {
		var err error
		g, err = sharedChannelLimit(ctx, group, setting)
		if err != nil {
			return channelCapacityPlan{}, err
		}
	}
	return buildCapacityPlan(ctx, id, setting, config, g, false), nil
}

func buildCapacityPlan(ctx context.Context, id int, settings dto.ChannelSettings, config *dto.QuotaPacingConfig, g sharedQuotaGroup, shadow bool) channelCapacityPlan {
	scope := channelLimitScope{key: channelScope(id), rps: settings.MaxRPS, inFlight: settings.MaxInFlight, rpm: settings.MaxRPM}
	plan := channelCapacityPlan{group: strings.TrimSpace(settings.SharedLimitGroup)}
	member := config
	dispatch := setting.CurrentDispatch()
	pool := dispatch.ActivePool(plan.group)
	configScope := scope.key
	members := []int{id}
	var shared channelLimitScope
	if plan.group != "" {
		shared, configScope = g.limit, g.limit.key
		shared.trackRolling = dispatch.TracksRollingRPM(plan.group)
		if len(g.members) > 0 {
			members = g.members
		}
		if g.config != nil || pool != nil && pool.RequireFresh {
			config = g.config
		}
		scope.track = true
	}
	plan.target = newQuotaTarget(configScope, members, config)
	if shadow {
		// Read only already observed state. A shadow request cannot schedule
		// upstream polls, refresh caches, consume quota or create leases.
		quotaCache.Lock()
		entry := quotaCache.entries[plan.target.key]
		quotaCache.Unlock()
		plan.quota = entry.view(plan.target.cfg, time.Now())
	} else {
		plan.quota = resolveQuota(ctx, plan.target)
	}
	scope.cooldown = pool != nil || scope.limited() || shared.limited() || plan.target.key != ""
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
		cfg.SyncUpstreamLimits = false
	}
	scope = effectiveQuotaLimits(scope, cfg, plan.quota.quotaRecord)
	if scope.active() {
		plan.scopes = append(plan.scopes, scope)
	}
	if shared.key != "" {
		plan.scopes = append(plan.scopes, shared)
	}
	now := time.Now()
	plan.guardPool(pool, now)
	// A sibling channel can have its own independent status window in
	// addition to the shared hard limits. It must never feed that window
	// back into the group or count it as extra capacity.
	if !shadow && pool != nil && pool.RequireFresh && member != nil && member.Enabled &&
		member.WithDefaults().Source == dto.QuotaSourceStatusURL && member.StatusURL != plan.target.cfg.StatusURL {
		plan.member = newQuotaTarget(scope.key, []int{id}, member)
		plan.memberView = resolveQuota(ctx, plan.member)
		plan.guardMember(time.Now())
	}
	return plan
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
	modelScope         string
	responseStatus     int
	rejectionConfirmed bool
	commit             func(context.Context) error
	feedback           *poolFeedback
	recovering         bool
	release            func()
	reconcile          func(int)
	quota              quotaTarget
	cooldownScope      string
}

func (r *ChannelReservation) Release() {
	if r != nil && r.release != nil {
		r.release()
	}
}

// Hold the exclusive recovery probe until its whole response has been
// classified. Dispatch.Finish / Release always owns the final release.
func (r *ChannelReservation) CloseResponse() {
	if r != nil && r.commit != nil && r.recovering {
		return
	}
	r.Release()
}

func (r *ChannelReservation) ReconcileTPM(actual int) {
	if r != nil && r.reconcile != nil && actual >= 0 {
		r.reconcile(actual)
	}
}

func ReserveChannelCapacity(ctx context.Context, channelID int, setting dto.ChannelSettings, cfg *dto.QuotaPacingConfig, estimate int) (*ChannelReservation, error) {
	plan, err := channelCapacity(ctx, channelID, setting, cfg)
	if err != nil {
		return nil, err
	}
	unrestricted := len(plan.scopes) == 0
	if unrestricted {
		if channelID <= 0 {
			return &ChannelReservation{}, nil
		}
		// Unrestricted channels still contribute to the detailed monitor.
		// They have no pre-routing Redis check.
		plan.scopes = append(plan.scopes, channelLimitScope{key: channelScope(channelID)})
	}
	ttl := max(15*time.Minute, time.Duration(common.RelayTimeout)*time.Second+time.Minute)
	if deadline, ok := ctx.Deadline(); ok {
		ttl = max(time.Minute, time.Until(deadline)+time.Minute)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if client := quotaRedis(); unrestricted && client != nil {
		if tracker := trackUnrestrictedChannel(client, plan.scopes, ttl, max(1, estimate)); tracker != nil {
			return tracker, nil
		}
	}
	reservation, err := channelAdmission(ctx, plan.scopes, common.GenerateRequestID(), ttl, max(1, estimate))
	if err != nil {
		return nil, err
	}
	reservation.quota = plan.target
	if plan.member.key != "" {
		reservation.quota = plan.member
	}
	if plan.scopes[0].cooldown {
		reservation.cooldownScope = plan.scopes[0].key
	}
	return reservation, nil
}

func activeDispatchPool(group string) *setting.DispatchPool {
	return setting.CurrentDispatch().ActivePool(group)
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
		if err == nil || errors.As(err, &capacity) {
			return reservation, err
		}
		if scopes[len(scopes)-1].pool != nil {
			return nil, &ChannelCapacityError{Trigger: capacityUnavailable, RetryAfter: time.Second}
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
	if scopes[len(scopes)-1].pool != nil {
		return nil, &ChannelCapacityError{Trigger: capacityUnavailable, RetryAfter: time.Second}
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
	windowRetry := time.Unix((minute+1)*60, 0).Sub(now)
	for _, scope := range scopes {
		s := store.scopes[scope.key]
		if s == nil {
			if lease == "" {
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
		if scope.inFlight > 0 && len(s.leases) >= scope.inFlight {
			return nil, &ChannelCapacityError{Trigger: CapacityConcurrency, RetryAfter: time.Second}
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
	if lease == "" {
		return nil, nil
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
