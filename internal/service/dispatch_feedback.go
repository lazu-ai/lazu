package service

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/setting"
)

// The status endpoint can supply anonymous pool health. Unknown observations
// must not turn into a positive ceiling, including on cache expiry.
type PoolWindow struct {
	Samples     int     `json:"samples"`
	UsedPercent float64 `json:"used_percent"`
	ResetAt     int64   `json:"reset_at"`
}
type PoolReading struct {
	MixedWindows bool        `json:"mixed_windows,omitempty"`
	ObservedAt   int64       `json:"observed_at"`
	Available    int         `json:"available"`
	Unknown      int         `json:"unknown"`
	Exhausted    int         `json:"exhausted"`
	Unavailable  int         `json:"unavailable"`
	Primary      *PoolWindow `json:"primary,omitempty"`
	Secondary    *PoolWindow `json:"secondary,omitempty"`
}

// Pool fields are optional for legacy aggregate sources. Once supplied,
// inconsistent counts and windows must never be interpreted as spare capacity.
func (p *PoolReading) valid(at time.Time) bool {
	if p == nil {
		return true
	}
	if p.ObservedAt <= 0 || p.ObservedAt > at.Unix()+30 || p.ObservedAt <= at.Add(-quotaStaleTolerance).Unix() {
		return false
	}
	for _, n := range []int{p.Available, p.Exhausted, p.Unavailable, p.Unknown} {
		if n < 0 || n > 10000000 {
			return false
		}
	}
	for _, w := range []*PoolWindow{p.Primary, p.Secondary} {
		if w != nil && (w.Samples <= 0 || w.Samples > p.Available+p.Exhausted || !(w.UsedPercent >= 0 && w.UsedPercent <= 100) ||
			w.ResetAt < 0 || w.ResetAt != 0 && w.ResetAt <= p.ObservedAt) {
			return false
		}
	}
	return true
}

func (s quotaSnapshot) credibleCapacity(at time.Time) bool {
	return s.MaxInFlightReported && s.MaxInFlight > 0 && s.MaxRPM > 0 && s.Pool.valid(at) &&
		(s.Pool == nil || s.Pool.Available > 0) && (s.ResetAt == 0 || s.ResetAt > at.Unix())
}

// Zero or stale readings are sticky. The first positive sample confirms
// availability, then each distinct fresh sample restores one quarter of the
// reported capacity. Only pools requiring fresh data use this extra guard.
func capacityRecovery(previous quotaRecord, next quotaSnapshot, at time.Time) int {
	if !next.credibleCapacity(at) {
		return -1
	}
	if previous.ObservedAt.IsZero() {
		return 1
	}
	step := previous.RecoverySample
	if at.Sub(previous.ObservedAt) >= quotaStaleTolerance || !previous.credibleCapacity(at) || step < 0 {
		step = -1
	}
	if next.Pool != nil && previous.Pool != nil && next.Pool.ObservedAt <= previous.Pool.ObservedAt {
		return step
	}
	switch step {
	case -1:
		return 1
	case 1, 2, 3:
		return step + 1
	default:
		return 0
	}
}

func capByPercent(limit, pct int) int {
	if limit <= 0 || pct <= 0 || pct >= 100 {
		return limit
	}
	return max(1, limit/100*pct+limit%100*pct/100)
}

func (plan *channelCapacityPlan) guardPool(p *setting.DispatchPool, now time.Time) {
	if p == nil || len(plan.scopes) == 0 {
		return
	}
	shared := &plan.scopes[len(plan.scopes)-1]
	if shared.pool != nil {
		return
	}
	shared.pool = p
	if cfg := setting.CurrentDispatch(); cfg != nil && cfg.ActivePool(p.Name) == p {
		shared.revision = cfg.Revision
	}
	shared.inFlight = minPositive(shared.inFlight, p.MaxInFlight)
	shared.rpm = minPositive(shared.rpm, p.MaxRPM)
	shared.rps = minPositive(shared.rps, p.MaxRPS)
	scale := p.CapacityPercent
	reject := p.Drain || shared.inFlight <= 0
	if p.RequireFresh {
		var ok bool
		scale, ok = guardFreshScope(shared, plan.quota, plan.target, scale, now)
		reject = reject || !ok
	}
	if reject {
		plan.scopes[0].pacingRejected = true
	}
	shared.inFlight = capByPercent(shared.inFlight, scale)
	shared.rpm = capByPercent(shared.rpm, scale)
	shared.rps = capByPercent(shared.rps, scale)
}

// DispatchPollFits reserves the poll timeout plus a second for the
// collector's timestamp granularity before the hard freshness deadline.
func DispatchPollFits(seconds int) bool {
	return time.Duration(seconds+1)*time.Second+quotaStatusTimeout < quotaStaleTolerance
}

func guardFreshScope(scope *channelLimitScope, q quotaView, target quotaTarget, scale int, now time.Time) (int, bool) {
	cfg := target.cfg
	age := now.Sub(q.ObservedAt)
	if q.Pool != nil {
		age = max(age, now.Sub(time.Unix(q.Pool.ObservedAt, 0)))
	}
	reject := cfg.Source != dto.QuotaSourceStatusURL || !cfg.SyncUpstreamLimits ||
		q.ObservedAt.IsZero() || q.statusStale || !q.credibleCapacity(now) || age >= quotaStaleTolerance ||
		q.RecoverySample < 0 || q.RecoverySample == 1
	if q.RecoverySample > 1 {
		scale = minPositive(scale, 25*(q.RecoverySample-1))
	}
	scope.freshKey = target.key
	scope.freshState, scope.freshFlight, scope.freshRPM = q.State, q.MaxInFlight, q.MaxRPM
	scope.freshUntil = now.Add(quotaStaleTolerance - age).UnixMilli()
	if q.ResetAt > 0 && q.ResetAt <= scope.freshUntil/1000 {
		scope.freshUntil = q.ResetAt * 1000
	}
	// The collector timestamp is second-granularity. Allow an in-progress
	// poll to finish at the boundary. A real poll failure still tightens
	// admission immediately and hard expiry above never gets a grace period.
	if q.statusError != "" || age > time.Duration(2*cfg.PollIntervalSeconds)*time.Second+quotaStatusTimeout {
		scale = minPositive(scale, 25)
	}
	return scale, !reject
}

func (plan *channelCapacityPlan) guardMember(now time.Time) {
	cfg, q := plan.member.cfg, plan.memberView
	scope := effectiveQuotaLimits(plan.scopes[0], cfg, q.quotaRecord)
	scale, ok := guardFreshScope(&scope, q, plan.member, 100, now)
	scope.pacingRejected = scope.pacingRejected || !ok || q.paused(cfg) ||
		cfg.SkipWhenThrottled && (q.State == QuotaPaced || q.State == QuotaTrickle)
	scope.inFlight = capByPercent(scope.inFlight, scale)
	scope.rpm = capByPercent(scope.rpm, scale)
	plan.scopes[0] = scope
}

type poolFeedback struct {
	client              *redis.Client
	base, source, lease string
	pool                *setting.DispatchPool
	maxFlight, maxRPM   int
}

// A provider can reject one credential without invalidating the entire
// resource. Expand the cooldown only for a trusted scope signal or correlated
// refusals on different channels. Cut once per observation window.
var feedbackScript = redis.NewScript(`
local clock=redis.call('TIME')
local now=tonumber(clock[1])*1000+math.floor(tonumber(clock[2])/1000)
local state=KEYS[1]..':adaptive'
local source=ARGV[1]
local event=ARGV[2]
local ceiling=tonumber(ARGV[3])
local rpm=tonumber(ARGV[4])
local cooldown=tonumber(ARGV[5])
local recovery=tonumber(ARGV[6])
local raw=redis.call('HMGET',state,'until','limit','rpm','probe','last','source','changed','cause')
local untilMS=tonumber(raw[1]) or 0
local flight=tonumber(raw[2]) or ceiling
local rate=tonumber(raw[3]) or rpm
local changed=tonumber(raw[7]) or 0
if event=='success' then
 if untilMS>now or (untilMS>0 and raw[4]~=ARGV[7]) then return 0 end
 if untilMS>0 then
  redis.call('HDEL',state,'until','probe')
  redis.call('HSET',state,'changed',now)
 elseif ARGV[8]~='1' and now-changed>=recovery and ARGV[10]=='1' then
  local function increase(field,current,step,cap)
   if current+step>=cap then redis.call('HDEL',state,field)
   else redis.call('HSET',state,field,current+step) end
   redis.call('HSET',state,'changed',now)
  end
  if raw[2] then increase('limit',flight,1,ceiling) end
  if raw[3] then increase('rpm',rate,math.max(1,math.floor(rpm/10)),rpm) end
 end
 if ARGV[10]=='0' or (redis.call('HEXISTS',state,'limit')==0 and redis.call('HEXISTS',state,'rpm')==0) then
  redis.call('HDEL',state,'pressure_since')
 end
 if redis.call('EXISTS',state)==1 then redis.call('EXPIRE',state,86400) end
 return 0
end
if event=='probe_failure' and raw[4]~=ARGV[7] then return 0 end
if not redis.call('SET',state..':seen:'..ARGV[7],1,'NX','EX',60) then return 0 end
local repeated=(event=='concurrency' or event=='rpm') and event==raw[8] and now-(tonumber(raw[5]) or 0)<60000
local global=ARGV[9]=='1' or (repeated and raw[6]~=source) or raw[4]==ARGV[7]
redis.call('HSET',state,'last',now,'source',source,'cause',event)
redis.call('HINCRBY',state,'rejections',1)
if global then
 redis.call('HSETNX',state,'pressure_since',now)
 redis.call('HSET',state,'until',math.max(untilMS,now+cooldown))
 redis.call('HDEL',state,'probe')
end
if global and repeated and ARGV[10]=='1' and now-changed>=10000 then
 if event=='concurrency' and flight>1 then
  redis.call('HSET',state,'limit',math.max(1,math.floor(flight/2)),'changed',now)
 elseif event=='rpm' and rate>1 then
  redis.call('HSET',state,'rpm',math.max(1,math.floor(rate/2)),'changed',now)
 end
end
redis.call('PEXPIRE',state,math.max(86400000,math.max(untilMS-now,cooldown)+60000))
return 1
`)

func (f *poolFeedback) observe(event string, delay time.Duration, shared bool) {
	if f == nil {
		return
	}
	seconds := f.pool.RecoverySeconds
	if seconds == 0 {
		seconds = 30
	}
	ctx, cancel := context.WithTimeout(context.Background(), quotaRedisTimeout)
	defer cancel()
	_ = feedbackScript.Run(ctx, f.client, []string{f.base}, f.source, event, f.maxFlight, f.maxRPM, delay.Milliseconds(), seconds*1000, f.lease, f.pool.FreezeRecovery, shared, f.pool.Adaptive).Err()
}

// The adaptive path respects longer Retry-After values. The legacy path has
// its own historical ceiling. Never overflow time.Duration with an untrusted
// delta or let an older, shorter cooldown shorten a newer one.
func dispatchRetryAfter(raw string, now time.Time) time.Duration {
	raw = strings.TrimSpace(raw)
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
		return time.Duration(min(n, int64((1<<63-1)/time.Second))) * time.Second
	}
	if t, err := http.ParseTime(raw); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return quotaRetryAfter(raw, now)
}

func (r *ChannelReservation) observeDispatchHeaders(status int, headers http.Header, now time.Time) time.Duration {
	if r.feedback == nil && r.commit == nil {
		return 0
	}
	switch status {
	case http.StatusTooManyRequests, 529:
	case http.StatusServiceUnavailable:
		if headers.Get("Retry-After") == "" && headers.Get("X-RateLimit-Type") == "" {
			return 0
		}
	default:
		return 0
	}
	delay := dispatchRetryAfter(headers.Get("Retry-After"), now)
	kind := strings.ToLower(strings.TrimSpace(headers.Get("X-RateLimit-Type")))
	switch kind {
	case "requests", "rpm":
		kind = "rpm"
	case "concurrency":
	default:
		kind = "unknown"
	}
	scope := strings.ToLower(strings.TrimSpace(headers.Get("X-RateLimit-Scope")))
	if scope != "model" {
		r.feedback.observe(kind, delay, scope == "pool" || scope == "group" || scope == "upstream")
	}
	return delay
}
