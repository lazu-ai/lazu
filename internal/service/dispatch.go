package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/setting"
)

const dispatchKey = "dispatch_plan"

type DispatchChoice struct {
	Channel   *model.Channel
	Pool      *setting.DispatchPool
	CanReplay bool
}

// Dispatch is local to a single HTTP request. The original payload and all
// context references stay in the handling goroutine. Only tickets are shared.
type Dispatch struct {
	Rule        *setting.DispatchRule
	Model, Lane string
	Choices     []DispatchChoice
	Selected    func(*model.Channel, string)
	Record      func()
	reselected  bool
	verify      func(*model.Channel) bool
	queueResult string
	current     *model.Channel
	pending     *ChannelReservation
	wait        time.Duration
	result      string
	sent        bool
	sentAt      time.Time
	firstResult string
}

func SetDispatch(c *gin.Context, d *Dispatch) { c.Set(dispatchKey, d) }
func RequestDispatch(c *gin.Context) *Dispatch {
	if c == nil {
		return nil
	}
	value, _ := c.Get(dispatchKey)
	d, _ := value.(*Dispatch)
	return d
}

func (d *Dispatch) Waited() bool { return d != nil && d.wait > 0 }
func (d *Dispatch) Active() bool { return d != nil && !d.Rule.Shadow }
func (d *Dispatch) unchanged() bool {
	return setting.CurrentDispatch() == d.Rule.Config
}

func (d *Dispatch) Release() {
	if d != nil && d.pending != nil {
		d.pending.Release()
		d.pending = nil
	}
}

// Commit links an existing claim to the first network send. No fallback to
// legacy admission is allowed on a mismatch, expiry or indeterminate write.
func (d *Dispatch) Commit(ctx context.Context, id int) (*ChannelReservation, error) {
	if !d.unchanged() || d.current == nil || d.current.Id != id || d.sent || d.pending == nil {
		return nil, &ChannelCapacityError{Trigger: capacityUnavailable, RetryAfter: time.Second}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if d.verify != nil && !d.verify(d.current) {
		return nil, &ChannelCapacityError{Trigger: capacityUnavailable, RetryAfter: time.Second}
	}
	if d.pending.commit != nil {
		if err := d.pending.commit(ctx); err != nil {
			var pressure *ChannelCapacityError
			if !errors.As(err, &pressure) && ctx.Err() == nil {
				return nil, &ChannelCapacityError{Trigger: capacityUnavailable, RetryAfter: time.Second}
			}
			return nil, err
		}
	}
	d.sent = true
	d.sentAt = time.Now()
	if d.firstResult == "" {
		d.firstResult = d.result
	}
	if d.Record != nil {
		d.Record()
		d.Record = nil
	}
	return d.pending, nil
}

func (d *Dispatch) Finish(ok bool, started, output time.Time) {
	if d == nil {
		return
	}
	fields := make([]string, 0, 4)
	if ok {
		fields = append(fields, "ok")
	} else {
		fields = append(fields, "failed")
	}
	if d.firstResult != "" {
		fields = append(fields, d.firstResult)
	}
	if d.sent && d.result == "replay" {
		fields = append(fields, "replay")
	}
	if d.reselected && d.sent {
		fields = append(fields, "reselected")
	}
	if d.wait > 0 && d.sent {
		fields = append(fields, "granted")
	}
	if d.wait > 0 && !d.sent {
		fields = append(fields, "not_sent")
	}
	if d.queueResult != "" {
		fields = append(fields, d.queueResult)
	}
	if d.wait > 0 && ok && d.sent {
		fields = append(fields, "queued_ok")
	}
	if ok && d.sent && !started.IsZero() && output.After(d.sentAt) {
		fields = append(fields, "ttft_samples", dispatchTimeBucket("end", output.Sub(started)), dispatchTimeBucket("attempt", output.Sub(d.sentAt)))
	}
	dispatchStats(quotaRedis(), d.Rule, d.wait, fields...)
	if d.sent && d.pending != nil && d.pending.recovering {
		if ok {
			d.pending.feedback.observe("success", 0, false)
		} else {
			d.pending.feedback.observe("probe_failure", 15*time.Second, false)
		}
	}
	d.Release()
}

var waitingRequests, waitingBytes atomic.Int64

// Capacity is a separate limit from how much backpressure an instance can
// absorb. Never retain an unbounded number of large request bodies.
func reserveWaitingMemory(c *gin.Context) (func(), bool) {
	n := max(c.Request.ContentLength, 1)
	if value, ok := c.Get(common.KeyRequestBody); ok {
		if body, ok := value.([]byte); ok {
			n = max(n, int64(len(body)))
		}
	}
	count := waitingRequests.Add(1)
	size := waitingBytes.Add(n)
	release := func() { waitingRequests.Add(-1); waitingBytes.Add(-n) }
	if count > 512 || size > 128<<20 {
		release()
		return nil, false
	}
	return release, true
}

type dispatchCandidate struct {
	DispatchChoice
	plan     channelCapacityPlan
	skipSoft bool
}

func (d *Dispatch) prepare(ctx context.Context, allowed func(*model.Channel) bool, retry bool) ([]dispatchCandidate, error) {
	choices := make([]dispatchCandidate, 0, len(d.Choices))
	for _, choice := range d.Choices {
		ch := choice.Channel
		if retry && (!choice.CanReplay || choice.Pool != nil) {
			continue
		}
		if !allowed(ch) || (!d.Rule.Shadow && model.RouteIsRetreating(d.Model, d.Lane, ch.Id, time.Now())) {
			continue
		}
		s, other, parseErr := ch.ReadRoutingSettings()
		if parseErr != nil {
			continue
		}
		var plan channelCapacityPlan
		if d.Rule.Shadow {
			name := strings.TrimSpace(s.SharedLimitGroup)
			sharedLimitsCache.Lock()
			g := sharedLimitsCache.groups[name]
			sharedLimitsCache.Unlock()
			if name != "" {
				g.limit.key = sharedScope(name)
				g.limit.inFlight = minPositive(g.limit.inFlight, s.SharedMaxInFlight)
				g.limit.rpm = minPositive(g.limit.rpm, s.SharedMaxRPM)
				g.limit.rps = minPositive(g.limit.rps, s.SharedMaxRPS)
			}
			plan = buildCapacityPlan(ctx, ch.Id, s, other.QuotaPacing, g, true)
		} else {
			var err error
			plan, err = channelCapacity(ctx, ch.Id, s, other.QuotaPacing)
			if err != nil {
				return nil, err
			}
		}
		if len(plan.scopes) == 0 {
			plan.scopes = []channelLimitScope{{key: channelScope(ch.Id), track: true, cooldown: true}}
		}
		if choice.Pool != nil {
			if plan.group != choice.Pool.Name {
				continue
			}
			plan.guardPool(choice.Pool, time.Now())
		}
		share := 100
		switch plan.quota.State {
		case QuotaPaced:
			share = plan.target.cfg.PacedSharePct
		case QuotaTrickle:
			share = plan.target.cfg.TrickleSharePct
		}
		skipSoft := share < 100 && rand.IntN(100) >= share
		choices = append(choices, dispatchCandidate{DispatchChoice: choice, plan: plan, skipSoft: skipSoft})
	}
	return choices, nil
}

func dispatchTarget(candidate dispatchCandidate) *waitTarget {
	scopes := candidate.plan.scopes
	scope := scopes[len(scopes)-1]
	if scope.inFlight <= 0 || candidate.plan.scopes[0].pacingRejected {
		return nil
	}
	factor, perKey, perProject := 2, 5, 10
	if p := scope.pool; p != nil {
		if p.QueueFactor > 0 {
			factor = p.QueueFactor
		}
		if p.PerKey > 0 {
			perKey = p.PerKey
		}
		if p.PerProject > 0 {
			perProject = p.PerProject
		}
	}
	return &waitTarget{key: scope.key, limit: min(128, scope.inFlight*factor), perKey: perKey, perProject: perProject}
}

func (d *Dispatch) try(ctx context.Context, client *redis.Client, candidate dispatchCandidate, ticket *dispatchTicket, estimate int, soft bool) (*ChannelReservation, error) {
	plan := candidate.plan
	// A static group (or a backup with no manual limits) can still have
	// a channel-level rejection from another replica.
	plan.scopes[0].cooldown = true
	plan.scopes[len(plan.scopes)-1].revision = d.Rule.Config.Revision
	ch := candidate.Channel
	if plan.scopes[0].pacingRejected {
		trigger := CapacityQuotaPacing
		if choice := candidate.Pool; choice != nil && (choice.Drain || choice.RequireFresh && (plan.quota.ObservedAt.IsZero() || plan.quota.statusStale)) {
			trigger = capacityDrain
		}
		return nil, &ChannelCapacityError{Trigger: trigger, RetryAfter: time.Second}
	}
	if rejection := channelLimits.cooldown(plan.scopes[0].key, time.Now()); rejection != nil {
		return nil, rejection
	}
	modelScope := fmt.Sprintf("%s:model:%x", plan.scopes[0].key, sha256.Sum256([]byte(d.Model)))
	if rejection := channelLimits.cooldown(modelScope, time.Now()); rejection != nil {
		return nil, rejection
	}
	if client == nil {
		// A lost Redis reply may already have created a hold. Leave it to
		// expire, never reissue it locally. Only a different explicitly
		// permitted channel without ANY distributed limit can continue.
		if d.Rule.Shadow || candidate.Pool != nil || plan.group != "" || len(plan.scopes) != 1 || plan.scopes[0].limited() || plan.target.key != "" || ticket != nil {
			return nil, &ChannelCapacityError{Trigger: capacityUnavailable, RetryAfter: time.Second}
		}
		r := &ChannelReservation{cooldownScope: plan.scopes[0].key, modelScope: modelScope}
		r.commit = func(ctx context.Context) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			local, err := channelLimits.admission(plan.scopes, common.GenerateRequestID(), 15*time.Minute, estimate, time.Time{})
			if err != nil {
				return err
			}
			r.release, r.reconcile = local.release, local.reconcile
			return nil
		}
		return r, nil
	}
	state := &dispatchAdmission{phase: "hold", ticket: ticket, modelScope: modelScope}
	id := common.GenerateRequestID()
	if d.Rule.Shadow {
		state.phase = "shadow"
		id = ""
	}
	if soft {
		state.softConcurrency = d.Rule.Policy.SoftConcurrency
		state.softRPM = d.Rule.Policy.SoftRPM
	}
	ttl := max(15*time.Minute, time.Duration(common.RelayTimeout)*time.Second+time.Minute)
	r, err := redisChannelAdmission(ctx, client, plan.scopes, id, ttl, estimate, state)
	if err != nil {
		return nil, err
	}
	if r != nil {
		r.cooldownScope = channelScope(ch.Id)
		r.modelScope = modelScope
		r.quota = plan.target
	}
	return r, nil
}

type dispatchRound struct {
	winner      *model.Channel
	reservation *ChannelReservation
	targets     []waitTarget
	pressure    *ChannelCapacityError
	skipped     []QuotaFallbackSource
	backup      bool
}

// A temporary rejection on a usable route takes precedence over a
// permanently unavailable sibling, even if its Retry-After is longer.
func (r *dispatchRound) notePressure(p *ChannelCapacityError) {
	prev := r.pressure
	if prev == nil || p.IsTemporary() && !prev.IsTemporary() ||
		p.IsTemporary() == prev.IsTemporary() && p.RetryAfter < prev.RetryAfter {
		r.pressure = p
	}
}

// Try every permitted immediate option before joining a queue. Soft
// deferrals are revisited under hard limits if all alternatives reject.
func (d *Dispatch) round(ctx context.Context, client *redis.Client, choices []dispatchCandidate, ticket *dispatchTicket, estimate int, remaining time.Duration) (dispatchRound, error) {
	var result dispatchRound
	var deferred []dispatchCandidate
	for pass := 0; pass < 2; pass++ {
		if pass == 1 {
			choices = deferred
		}
		for _, choice := range choices {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			if !d.unchanged() {
				return result, &ChannelCapacityError{Trigger: capacityUnavailable, RetryAfter: time.Second}
			}
			soft := pass == 0 && choice.Pool != nil
			var r *ChannelReservation
			var err error
			if soft && choice.skipSoft {
				err = &ChannelCapacityError{Trigger: capacitySoft}
			} else {
				r, err = d.try(ctx, client, choice, ticket, estimate, soft)
			}
			if err == nil {
				result.winner, result.reservation, result.backup = choice.Channel, r, choice.Pool == nil
				return result, nil
			}
			var pressure *ChannelCapacityError
			if !errors.As(err, &pressure) {
				if ctx.Err() != nil {
					return result, ctx.Err()
				}
				if d.Rule.Shadow {
					return result, err
				}
				// All outstanding coordination for a failed Redis exchange
				// is unknown. Do not enqueue or retry the same claim.
				client = nil
				result.targets = nil
				pressure = &ChannelCapacityError{Trigger: capacityUnavailable, RetryAfter: time.Second}
			}
			trigger := pressure.Trigger
			if trigger == capacitySoft {
				deferred = append(deferred, choice)
				trigger = CapacityQuotaPacing
			} else {
				result.notePressure(pressure)
				canWait := trigger == CapacityConcurrency || trigger == capacityQueue ||
					(trigger == CapacityRPM || trigger == CapacityUpstream429 || trigger == CapacityQuotaPacing) && pressure.RetryAfter < remaining
				if canWait && remaining > 0 && client != nil && len(result.targets) < 8 {
					if target := dispatchTarget(choice); target != nil && !slices.ContainsFunc(result.targets, func(other waitTarget) bool { return other.key == target.key }) {
						result.targets = append(result.targets, *target)
					}
				}
			}
			result.skipped = append(result.skipped, QuotaFallbackSource{ChannelID: choice.Channel.Id, SharedLimitGroup: choice.plan.group, Trigger: trigger})
		}
	}
	if result.pressure == nil {
		result.pressure = &ChannelCapacityError{Trigger: capacityUnavailable, RetryAfter: time.Second}
	}
	return result, nil
}

// ReplaceUnsent is a single immediate re-selection after a hold was
// invalidated before the network boundary. Never wait with a wallet hold,
// revisit the same resource or widen the original compatibility checks.
func (d *Dispatch) ReplaceUnsent(c *gin.Context) *model.Channel {
	if d.sent || d.reselected || !d.unchanged() || d.pending == nil || d.verify == nil || d.current == nil || c.Request.Context().Err() != nil {
		return nil
	}
	d.reselected = true
	failed, allowed := d.current, d.verify
	d.Release()
	winner, _ := d.Acquire(c, false, func(ch *model.Channel) bool {
		return failed.IndependentUpstream(ch) && allowed(ch)
	})
	return winner
}

func (d *Dispatch) Acquire(c *gin.Context, retry bool, allowed func(*model.Channel) bool) (*model.Channel, error) {
	ctx := c.Request.Context()
	client := quotaRedis()
	permitted := allowed
	allowed = func(ch *model.Channel) bool {
		if !permitted(ch) || model.RouteIsRetreating(d.Model, d.Lane, ch.Id, time.Now()) {
			return false
		}
		if slices.Contains(d.Rule.Policy.Backups, ch.PublicID) {
			if !ch.IndependentDispatchBackup(d.Rule) {
				return false
			}
			if !common.MemoryCacheEnabled {
				for _, other := range d.Choices {
					if other.Pool != nil && !ch.IndependentUpstream(other.Channel) {
						return false
					}
				}
			}
		}
		if !common.MemoryCacheEnabled {
			return true
		}
		candidates, _, err := model.CacheGetRoutingCandidates(c, d.Lane, d.Model)
		return err == nil && slices.ContainsFunc(candidates, func(candidate model.RoutingCandidate) bool {
			return candidate.Group == d.Lane && candidate.Model == d.Model && candidate.Weight > 0 && candidate.Channel.SameDispatchRoute(ch)
		})
	}
	d.verify = allowed
	choices, err := d.prepare(ctx, allowed, retry)
	if err != nil {
		return nil, err
	}

	estimate := ChannelInputTokenEstimate(c)
	budget := time.Duration(d.Rule.Policy.WaitMS)*time.Millisecond - d.wait
	if retry || d.reselected || d.Rule.Shadow {
		budget = 0
	}
	round, err := d.round(ctx, client, choices, nil, estimate, budget)
	if err != nil {
		return nil, err
	}
	if round.winner == nil && len(round.targets) > 0 && client != nil {
		start := time.Now()
		round, err = d.await(c, client, choices, round.targets, estimate, budget, allowed)
		d.wait += time.Since(start)
		if err != nil {
			switch {
			case c.Request.Context().Err() != nil:
				d.queueResult = "canceled"
			case d.wait >= budget || errors.Is(err, context.DeadlineExceeded):
				d.queueResult = "timeout"
			case dispatchRejected(err, capacityQueue):
				d.queueResult = "queue_full"
			default:
				d.queueResult = "interrupted"
			}
			return nil, err
		}
	}
	if round.winner == nil {
		return nil, round.pressure
	}
	if d.Rule.Shadow {
		return round.winner, nil
	}
	d.Release()
	d.pending, d.current, d.sent = round.reservation, round.winner, false
	reason := "preferred"
	if round.backup {
		reason = "overflow"
	}
	if retry {
		reason = "replay"
	}
	d.result = reason
	if d.wait > 0 {
		reason = "queued_" + reason
	}
	if !retry && d.Selected != nil {
		d.Selected(round.winner, reason)
	}
	RecordQuotaFallbacks(round.skipped, d.Model, d.Lane, round.winner)
	return round.winner, nil
}

func (d *Dispatch) await(c *gin.Context, client *redis.Client, choices []dispatchCandidate, targets []waitTarget, estimate int, budget time.Duration, allowed func(*model.Channel) bool) (dispatchRound, error) {
	expired := &ChannelCapacityError{Trigger: capacityQueue, RetryAfter: time.Second}
	release, ok := reserveWaitingMemory(c)
	if !ok {
		return dispatchRound{}, expired
	}
	defer release()
	ctx, cancel := context.WithTimeout(c.Request.Context(), budget)
	defer cancel()
	deadline, _ := ctx.Deadline()
	ticket := waitTargetsKey(common.GetContextKeyInt(c, constant.ContextKeyProjectID), common.GetContextKeyInt(c, constant.ContextKeyTokenId))
	wake, stop := ticket.listen(client)
	defer stop()
	if err := ticket.join(ctx, client, targets, time.Until(deadline)); err != nil {
		ticket.leave(client)
		if errors.Is(err, context.DeadlineExceeded) && c.Request.Context().Err() == nil && time.Until(deadline) <= 0 {
			return dispatchRound{}, expired
		}
		return dispatchRound{}, err
	}
	claimed := false
	defer func() {
		if !claimed {
			ticket.leave(client)
		}
	}()
	for {
		if ctx.Err() != nil {
			if err := c.Request.Context().Err(); err != nil {
				return dispatchRound{}, err
			}
			return dispatchRound{}, expired
		}
		round, err := d.round(ctx, client, choices, ticket, estimate, time.Until(deadline))
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) && c.Request.Context().Err() == nil {
				return dispatchRound{}, expired
			}
			return dispatchRound{}, err
		}
		if round.winner != nil {
			claimed = true
			if ctx.Err() != nil || !allowed(round.winner) || !d.unchanged() {
				round.reservation.Release()
				return dispatchRound{}, expired
			}
			return round, nil
		}
		// A drained first pool must not short-circuit a second pool whose
		// slot can free up. Conversely, don't wait out a known long cooldown.
		if len(round.targets) == 0 {
			return dispatchRound{}, round.pressure
		}
		delay := time.Duration(70+rand.IntN(51)) * time.Millisecond
		if round.pressure.RetryAfter > 0 {
			delay = min(delay, round.pressure.RetryAfter)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
		case <-wake:
		case <-timer.C:
		}
		timer.Stop()
		// Re-read short-lived quota state and the routing snapshot after a wait.
		choices, err = d.prepare(ctx, allowed, false)
		if err != nil && ctx.Err() == nil {
			return dispatchRound{}, err
		}
	}
}
func (e *ChannelCapacityError) RetryAfterSeconds() int {
	if e.RetryAfter <= 0 {
		return 1
	}
	return int(1 + (e.RetryAfter-1)/time.Second)
}

func (e *ChannelCapacityError) IsTemporary() bool {
	return e.Trigger != capacityUnavailable && e.Trigger != capacityDrain
}

// Only the original native, self-contained attempt may be followed by an
// independent fallback. No replay for transport errors or partial responses.
func (d *Dispatch) ReplayEligible() bool {
	if !d.sent || d.pending == nil || !d.pending.rejectionConfirmed || d.Rule.Policy.RetryPercent == 0 {
		return false
	}
	if d.pending.responseStatus != 429 && d.pending.responseStatus != 503 && d.pending.responseStatus != 529 {
		return false
	}
	for _, ch := range d.Choices {
		if ch.Channel == d.current {
			return ch.CanReplay && ch.Pool != nil
		}
	}
	return false
}

var dispatchRetryBudget = redis.NewScript(`
local minute=math.floor(tonumber(redis.call('TIME')[1])/60)
local history=KEYS[1]..':hour:'..math.floor(minute/60)
local requests=tonumber(redis.call('HGET',history,minute..':h')) or 0
local allowed=math.floor(requests*tonumber(ARGV[1])/100)
local counter=minute..':extra'
if (tonumber(redis.call('HGET',history,counter)) or 0)>=allowed then return 0 end
redis.call('HINCRBY',history,counter,1)
return 1
`)

func (d *Dispatch) ClaimRetryBudget(ctx context.Context) bool {
	client := quotaRedis()
	if client == nil || !d.ReplayEligible() {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, quotaRedisTimeout)
	defer cancel()
	settings, _, parseErr := d.current.ReadRoutingSettings()
	if parseErr != nil {
		return false
	}
	key := sharedScope(strings.TrimSpace(settings.SharedLimitGroup))
	n, err := dispatchRetryBudget.Run(ctx, client, []string{key}, d.Rule.Policy.RetryPercent).Int()
	return err == nil && n == 1
}
