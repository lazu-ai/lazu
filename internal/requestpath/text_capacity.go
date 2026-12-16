package requestpath

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/ledger"
	"github.com/lazu-ai/lazu/internal/model"
)

const (
	TextWaitBudget   = 3 * time.Second
	textQueueLimit   = 100
	textLeaseTTL     = time.Minute
	textRedisTimeout = 250 * time.Millisecond
)

// The keys share a cluster slot per payer, across projects, credentials
// and gateway replicas. Each earlier waiter has first claim on one token
// AND one slot. A poll cannot buy priority or duplicate an admission.
// One token is 60,000 units, refilled by exactly RPM units per millisecond.
var textAdmission = redis.NewScript(`
local state, leases, queue, stats = KEYS[1], KEYS[2], KEYS[3], KEYS[4]
local id, rpm, cap, burst = ARGV[1], tonumber(ARGV[2]), tonumber(ARGV[3]), tonumber(ARGV[4])
local ttl, wait, limit = tonumber(ARGV[5]), tonumber(ARGV[6]), tonumber(ARGV[7])
local clock = redis.call('TIME')
local us = tonumber(clock[1])*1000000 + tonumber(clock[2])
local now = math.floor(us/1000)
-- Only the warm, standalone Redis path supplies generation fences.
-- Never touch the payer bucket on an unknown, stale or pending identity.
local provisional = #KEYS > 4
if provisional then
 if #KEYS ~= 4 + 2*(#ARGV-7) then return {-1} end
 for i=5,#KEYS,2 do
  local expected = ARGV[8+(i-5)/2]
  if expected=='' or redis.call('GET',KEYS[i])~=expected then return {-1} end
  redis.call('ZREMRANGEBYSCORE',KEYS[i+1],'-inf',now)
  if redis.call('ZCARD',KEYS[i+1])>0 then return {-1} end
 end
end
local bucket = redis.call('HMGET',state,'units','updated','started')
local units = math.min(burst*60000, (tonumber(bucket[1]) or burst*60000) + math.max(0,now-(tonumber(bucket[2]) or now))*rpm)
redis.call('ZREMRANGEBYSCORE',leases,'-inf',now)
redis.call('ZREMRANGEBYSCORE',queue,'-inf',us-wait*1000)
local active = redis.call('ZCARD',leases)
local left = math.floor(units/60000)
local free = math.max(0,cap-active)
if redis.call('ZSCORE',leases,id) then
 if provisional then return {0,left,free,now,redis.call('HGET',state,'filled') or ''} end
 return {0,left,free,0,0}
end
local waiting = redis.call('ZCARD',queue)
-- Never jump a queue or speculate on the last slot or token.
if provisional and (waiting>0 or left<2 or free<2) then return {3} end
local position = waiting>0 and redis.call('ZRANK',queue,id)
local ahead = position or waiting
-- The first min(free,left) tickets are all entitled to run. Reserve both
-- resources for every earlier ticket, even when its poller is asleep. No
-- lease or RPM is charged for a waiter that cancels before claiming it.
if free>ahead and left>ahead then
 if position then redis.call('ZREM',queue,id) end
 local sameMinute = math.floor((tonumber(bucket[2]) or 0)/60000)==math.floor(now/60000)
 local starts = sameMinute and (tonumber(bucket[3]) or 0) or 0
 if units==burst*60000 then redis.call('HSET',state,'filled',id) end
 redis.call('HSET',state,'units',units-60000,'updated',now,'started',starts+1)
 redis.call('PEXPIRE',state,60000)
 redis.call('ZADD',leases,now+ttl,id)
 redis.call('PEXPIRE',leases,ttl)
 if provisional then
  return {0,left-1,free-1,now,redis.call('HGET',state,'filled') or ''}
 end
 return {0,left-1,free-1,0,0}
end
-- Report RPM when it is the tighter constraint.
if left<free and left<=ahead then left=0 end
local reason = left==0 and 2 or 1
local refill = math.max(0,math.ceil((60000-units)/rpm))
if not position then
 position=ahead
 if position>=limit or refill>=wait then
  redis.call('HINCRBY',stats,'rejected',1)
  redis.call('EXPIRE',stats,3601)
  return {reason,left,free,-1,refill}
 end
 redis.call('HINCRBY',stats,'queued',1)
 redis.call('EXPIRE',stats,3601)
 -- Break even equal-microsecond arrivals in Redis execution order.
 local tail=redis.call('ZREVRANGE',queue,0,0,'WITHSCORES')
 redis.call('ZADD',queue,math.max(us,(tonumber(tail[2]) or 0)+1),id)
 redis.call('PEXPIRE',queue,wait+1)
end
return {reason,left,free,position,refill}
`)

// Return an unused ticket exactly once. A refill to burst has already
// absorbed its debit, and a new wall-clock minute owns its own counters.
var returnTicket = redis.NewScript(`
if redis.call('ZREM',KEYS[2],ARGV[1])==0 then return 0 end
local b=redis.call('HMGET',KEYS[1],'units','updated','started','filled')
if not b[1] then return 0 end
if (b[4] or '')==ARGV[4] then
 redis.call('HSET',KEYS[1],'units',math.min(tonumber(ARGV[2])*60000,tonumber(b[1])+60000))
end
if math.floor(tonumber(b[2])/60000)==math.floor(tonumber(ARGV[3])/60000) and tonumber(b[3])>0 then
 redis.call('HINCRBY',KEYS[1],'started',-1)
end
return 1
`)

// A long stream renews only a live lease. A late timer cannot resurrect
// a released lease or erase another request's slot.
var renewTextLease = redis.NewScript(`
local clock=redis.call('TIME')
local now=tonumber(clock[1])*1000+math.floor(tonumber(clock[2])/1000)
if (tonumber(redis.call('ZSCORE',KEYS[1],ARGV[1])) or 0)<=now then return 0 end
redis.call('ZADD',KEYS[1],now+tonumber(ARGV[2]),ARGV[1])
redis.call('PEXPIRE',KEYS[1],ARGV[2])
return 1
`)

type TextWindow struct {
	Remaining  int
	Free       int
	RetryAfter int
	Waited     time.Duration
}

var (
	ErrTextConcurrency = errors.New("account text concurrency exhausted")
	ErrTextRPM         = errors.New("account text request rate exhausted")
)

func textKeys(payer int) []string {
	prefix := fmt.Sprintf("text:{%d}:", payer)
	return []string{prefix + "bucket", prefix + "active", prefix + "wait", fmt.Sprintf("%shour:%d", prefix, time.Now().Unix()/3600)}
}

// TextStatus is a point-in-time view, with wall-clock minute and hour
// counters. Reads never mutate admission state or scan request history.
type TextStatus struct {
	Active   int64 `json:"active"`
	Waiting  int64 `json:"waiting"`
	Started  int64 `json:"started_this_minute"`
	Queued   int64 `json:"queued_this_hour"`
	Rejected int64 `json:"rejected_this_hour"`
	Timeouts int64 `json:"timeouts_this_hour"`
}

var readTextStatus = redis.NewScript(`
local clock=redis.call('TIME')
local us=tonumber(clock[1])*1000000+tonumber(clock[2])
local now=math.floor(us/1000)
local bucket=redis.call('HMGET',KEYS[1],'updated','started')
local stats=redis.call('HMGET',KEYS[4],'queued','rejected','timeouts')
local active=redis.call('ZCOUNT',KEYS[2],'('..now,'+inf')
local waiting=redis.call('ZCOUNT',KEYS[3],'('..string.format('%.0f',us-tonumber(ARGV[1])*1000),'+inf')
local sameMinute=math.floor((tonumber(bucket[1]) or 0)/60000)==math.floor(now/60000)
return {active,waiting,sameMinute and tonumber(bucket[2]) or 0,tonumber(stats[1]) or 0,tonumber(stats[2]) or 0,tonumber(stats[3]) or 0}
`)

// A missing snapshot is distinct from zero usage. A monitoring read must
// never take down the rest of the account page.
func CurrentTextStatus(parent context.Context, payer int) *TextStatus {
	if common.RDB == nil || payer <= 0 {
		return nil
	}
	return textStatus(parent, common.RDB, textKeys(payer))
}

func textStatus(parent context.Context, client *redis.Client, keys []string) *TextStatus {
	ctx, cancel := context.WithTimeout(parent, textRedisTimeout)
	defer cancel()
	r, err := readTextStatus.Run(ctx, client, keys, TextWaitBudget.Milliseconds()).Int64Slice()
	if err != nil || len(r) != 6 {
		return nil
	}
	return &TextStatus{Active: r[0], Waiting: r[1], Started: r[2], Queued: r[3], Rejected: r[4] + r[5], Timeouts: r[5]}
}

type TextLease struct {
	client *redis.Client
	keys   []string
	id     string
	once   sync.Once
	timer  *time.Timer
	mu     sync.Mutex
	closed bool
}

// TextTicket is held briefly while the authenticated body is parsed.
// Only Distribute can claim it, after model authorization. Unclaimed tickets
// are returned on rejection, cancellation or a slow upload.
type TextTicket struct {
	lease    *TextLease
	window   TextWindow
	payer    int
	limits   dto.TextLimits
	started  int64
	filled   string
	once     sync.Once
	expiry   *time.Timer
	deadline time.Time
}

func (t *TextTicket) Return() {
	t.once.Do(func() {
		ctx, cancel := context.WithTimeout(common.WithRequestRedisMetrics(context.Background()), textRedisTimeout)
		defer cancel()
		if err := returnTicket.Run(ctx, t.lease.client, t.lease.keys[:2], t.lease.id, t.limits.Burst, t.started, t.filled).Err(); err != nil {
			common.SysLog("unused text ticket will expire")
		}
	})
}

func (t *TextTicket) Claim(payer int, limits dto.TextLimits) (lease *TextLease, window TextWindow) {
	if t == nil {
		return
	}
	t.expiry.Stop()
	if payer != t.payer || limits != t.limits || !time.Now().Before(t.deadline) {
		t.Return()
		return
	}
	t.once.Do(func() {
		lease, window = t.lease, t.window
		lease.mu.Lock()
		lease.timer = time.AfterFunc(textLeaseTTL/3, lease.renew)
		lease.mu.Unlock()
	})
	return
}

func WarmTextIdentity(ctx context.Context, key, host string) (*model.IdentitySnapshot, *TextTicket) {
	s := model.CachedIdentityCandidate(key)
	if s == nil || s.Payer.Id <= 0 || s.Payer.Id != s.Principal.PayerUserID || len(s.Token.GetIpLimitsMap()) != 0 || len(s.Token.GetIPBlacklistMap()) != 0 {
		return nil, nil
	}
	if registered, allowed := model.AccessAddressAllowed(host, s.Payer.Id); registered && !allowed {
		return nil, nil
	}
	t, verified := warmTicket(ctx, common.RDB, s.Payer.Id, s.Payer.TextCapacity.Effective(time.Now().Unix()), s.Generations)
	if !verified {
		return nil, nil
	}
	now := time.Now()
	if ctx.Err() != nil || s.CachedUntil <= now.UnixMilli() || s.Validate(now) != nil {
		if t != nil {
			t.Return()
		}
		return nil, nil
	}
	s.Token.Key = common.NormalizeAPIKey(key)
	return s, t
}

func warmTicket(ctx context.Context, client *redis.Client, payer int, limits dto.TextLimits, fences []model.IdentityGeneration) (*TextTicket, bool) {
	if client == nil || ctx.Err() != nil || len(fences) == 0 || limits.Burst < 2 || limits.Concurrency < 2 || limits.RPM < 1 {
		return nil, false
	}
	l := &TextLease{client: client, keys: textKeys(payer), id: common.GenerateRequestID()}
	keys := append(l.keys, model.IdentityFenceKeys(fences)...)
	args := []any{l.id, limits.RPM, limits.Concurrency, limits.Burst, textLeaseTTL.Milliseconds(), TextWaitBudget.Milliseconds(), textQueueLimit}
	for _, g := range fences {
		args = append(args, g.Value)
	}
	check, cancel := context.WithTimeout(ctx, textRedisTimeout)
	defer cancel()
	result, err := textAdmission.Run(check, client, keys, args...).Slice()
	if err != nil {
		l.remove(false, "")
		return nil, false
	}
	// Contention still proves the credential. Join the normal queue only after model authorization.
	if len(result) == 1 && result[0] == int64(3) {
		return nil, true
	}
	if len(result) != 5 || result[0] != int64(0) {
		return nil, false
	}
	remaining, rOK := result[1].(int64)
	free, fOK := result[2].(int64)
	started, sOK := result[3].(int64)
	filled, bOK := result[4].(string)
	if !rOK || !fOK || !sOK || !bOK {
		l.remove(false, "")
		return nil, false
	}
	t := &TextTicket{lease: l, payer: payer, limits: limits, window: TextWindow{Remaining: int(remaining), Free: int(free)}, started: started, filled: filled}
	t.deadline = time.Now().Add(time.Second)
	t.expiry = time.AfterFunc(time.Second, t.Return)
	return t, true
}

// AcquireText runs once per logical request, before route selection and
// financial admission. Retries inside the gateway reuse the same lease.
func AcquireText(parent context.Context, payer int, limits dto.TextLimits) (*TextLease, TextWindow, error) {
	return acquireText(parent, common.RDB, payer, limits, TextWaitBudget)
}

func acquireText(parent context.Context, client *redis.Client, payer int, limits dto.TextLimits, budget time.Duration) (lease *TextLease, window TextWindow, err error) {
	if payer <= 0 || client == nil || limits.RPM <= 0 || limits.Concurrency <= 0 || limits.Burst <= 0 {
		return nil, window, errors.New("invalid text admission configuration")
	}
	if err = parent.Err(); err != nil {
		return nil, window, err
	}
	ticket := &TextLease{client: client, keys: textKeys(payer), id: common.GenerateRequestID()}
	start := time.Now()
	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()
	var reason error
	var queued bool
	defer func() {
		if queued {
			window.Waited = time.Since(start)
		}
		if lease == nil && queued {
			var counter string
			if errors.Is(err, ErrTextRPM) || errors.Is(err, ErrTextConcurrency) {
				counter = "rejected"
				if ctx.Err() != nil {
					counter = "timeouts"
				}
			}
			ticket.remove(true, counter)
		}
	}()
	for {
		check, done := context.WithTimeout(ctx, textRedisTimeout)
		result, checkErr := textAdmission.Run(check, client, ticket.keys, ticket.id, limits.RPM, limits.Concurrency, limits.Burst, textLeaseTTL.Milliseconds(), TextWaitBudget.Milliseconds(), textQueueLimit).Int64Slice()
		done()
		if checkErr != nil || len(result) != 5 || ctx.Err() != nil {
			// Redis may have accepted a call whose reply did not reach the client.
			queued = true
			if parent.Err() != nil {
				return nil, window, parent.Err()
			}
			if ctx.Err() != nil && reason != nil {
				return nil, window, reason
			}
			if checkErr == nil {
				checkErr = errors.New("invalid or late text admission result")
			}
			return nil, window, checkErr
		}
		window.Remaining, window.Free = int(result[1]), int(result[2])
		switch result[0] {
		case 0:
			window.RetryAfter = 0
			ticket.mu.Lock()
			ticket.timer = time.AfterFunc(textLeaseTTL/3, ticket.renew)
			ticket.mu.Unlock()
			return ticket, window, nil
		case 1:
			reason = ErrTextConcurrency
		case 2:
			reason = ErrTextRPM
		default:
			queued = true
			return nil, window, errors.New("unknown text admission decision")
		}
		window.RetryAfter = max(1, int((result[4]+999)/1000))
		if result[3] < 0 {
			return nil, window, reason
		}
		queued = true
		// Space out callers behind the head. Sleep through empty bucket time
		// instead of polling every waiter at the rate of the first one.
		delay := time.Duration(max(result[4], min(200, 5+result[3]*5))) * time.Millisecond
		if time.Duration(result[4])*time.Millisecond > budget-time.Since(start) && result[4] > 0 {
			return nil, window, reason
		}
		select {
		case <-ctx.Done():
			if parent.Err() != nil {
				return nil, window, parent.Err()
			}
			return nil, window, reason
		case <-time.After(delay):
		}
	}
}

func (l *TextLease) renew() {
	ctx, cancel := context.WithTimeout(context.Background(), textRedisTimeout)
	defer cancel()
	n, err := renewTextLease.Run(ctx, l.client, l.keys[1:2], l.id, textLeaseTTL.Milliseconds()).Int()
	if err != nil {
		common.SysLog("text capacity lease renewal failed")
	} else if n == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.closed {
		l.timer.Reset(textLeaseTTL / 3)
	}
}

func (l *TextLease) stop() {
	l.mu.Lock()
	l.closed = true
	l.timer.Stop()
	l.mu.Unlock()
}

// WithSettlement lets an acknowledged final charge replace the deferred
// ZREM. No acknowledgement (including a lost reply) keeps Release armed.
func (l *TextLease) WithSettlement(ctx context.Context) context.Context {
	return ledger.WithSettlementLease(ctx, l.client, l.keys[1], l.id, func() { l.once.Do(l.stop) })
}

func (l *TextLease) Release() {
	l.once.Do(func() {
		l.stop()
		l.remove(false, "")
	})
}

func (l *TextLease) remove(waiting bool, counter string) {
	ctx, cancel := context.WithTimeout(common.WithRequestRedisMetrics(context.Background()), textRedisTimeout)
	defer cancel()
	_, err := l.client.Pipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.ZRem(ctx, l.keys[1], l.id)
		if waiting {
			pipe.ZRem(ctx, l.keys[2], l.id)
		}
		if counter != "" {
			pipe.HIncrBy(ctx, l.keys[3], counter, 1)
			pipe.Expire(ctx, l.keys[3], time.Hour+time.Second)
		}
		return nil
	})
	if err != nil {
		common.SysLog("text capacity lease cleanup failed; expiry will reclaim it")
	}
}
