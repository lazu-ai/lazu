package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/setting"
)

// Renew only still-live leases, never a released or expired slot.
// A timer (not a polling goroutine per request) runs only on long streams.
var renewDispatchLease = redis.NewScript(`
local clock=redis.call('TIME')
local now=tonumber(clock[1])*1000+math.floor(tonumber(clock[2])/1000)
local ttl=tonumber(ARGV[2])
for _,key in ipairs(KEYS) do
 if (tonumber(redis.call('ZSCORE',key..':leases',ARGV[1])) or 0)<=now then return 0 end
end
for _,key in ipairs(KEYS) do
 local z=key..':leases'
 redis.call('ZADD',z,'XX',now+ttl,ARGV[1])
 if redis.call('PTTL',z)<ttl then redis.call('PEXPIRE',z,ttl+60000) end
end
return 1
`)

func sustainDispatchLease(client *redis.Client, keys []string, lease string, ttl time.Duration) func() {
	ctx, cancel := context.WithCancel(context.Background())
	var renew func()
	renew = func() {
		deadline, done := context.WithTimeout(ctx, quotaRedisTimeout)
		alive, err := renewDispatchLease.Run(deadline, client, keys, lease, ttl.Milliseconds()).Int()
		done()
		if ctx.Err() != nil || err == nil && alive == 0 {
			return
		}
		delay := ttl / 3
		if err != nil {
			delay = min(delay, 5*time.Second)
		}
		time.AfterFunc(delay, renew)
	}
	first := time.AfterFunc(ttl/3, renew)
	return func() { cancel(); first.Stop() }
}

// The same script serves the legacy peek/send path and policy holds. All
// scope keys use the same hash tag. A hold reserves a real slot but only a
// committed send consumes a token or increments the minute's counters.
var channelAdmissionScript = redis.NewScript(dispatchQueueLua + `
local clock=redis.call('TIME')
local now=tonumber(clock[1])*1000+math.floor(tonumber(clock[2])/1000)
local minute=math.floor(now/60000)
local hour=math.floor(minute/60)
local ttl=tonumber(ARGV[2])
local estimate=tonumber(ARGV[3])
local phase=ARGV[6]
local commit=phase=='commit'
local hold=phase=='hold'
local ticket=ARGV[7]
local scopes=tonumber(ARGV[8])
local softCap=tonumber(ARGV[9])
local softRPM=tonumber(ARGV[10])
local guarded=ARGV[11]=='1'
local values={}
local queue=KEYS[scopes]
local revision=tonumber(ARGV[13])
local window=tonumber(ARGV[17])
if revision>0 and (tonumber(redis.call('GET',ARGV[14])) or 0)>revision then return {8,1000} end
-- Hold and commit both see newer zero, reduced and paused readings, even
-- when a different instance observed the reduction during wallet admission.
local function reading(key,expiry)
 if key=='' then return nil end
 local raw=redis.call('GET',key)
 if not raw or tonumber(expiry)<=now then return false end
 local decoded,data=pcall(cjson.decode,raw)
 if not decoded or type(data)~='table' or data.max_in_flight_reported~=true or
    (tonumber(data.max_in_flight) or 0)<=0 or (tonumber(data.max_rpm) or 0)<=0 or data.state=='paused' or
    ((tonumber(data.reset_at) or 0)>0 and data.reset_at*1000<=now) or
    (data.pool and ((tonumber(data.pool.available) or 0)<=0 or
      (tonumber(data.pool.observed_at) or 0)*1000+tonumber(ARGV[16])<=now)) or
    data.recovery_sample==-1 or data.recovery_sample==1 then return false end
 return data
end
if ARGV[1]~='' and not commit then
 local existing=tonumber(redis.call('ZSCORE',KEYS[1]..':leases',ARGV[1]))
 if existing and existing>now then return {0,math.floor((existing-ttl)/60000)} end
end
-- A channel-only limit must not strand a waiter for a different channel
-- sharing this resource. Yield briefly until that ticket can recheck.
local function rejected(code,delay,i)
 if i==1 and scopes>1 and hold and ticket~='' and redis.call('ZSCORE',queue..':line',ticket) then
  redis.call('ZADD',queue..':yield',now+math.min(delay,150),ticket)
  redis.call('PEXPIRE',queue..':yield',20000)
 end
 return {code,delay}
end
if ARGV[12]~='' then
 local untilSeconds=tonumber(redis.call('GET',ARGV[12]..':cooldown')) or 0
 if untilSeconds*1000>now then return rejected(5,untilSeconds*1000-now,1) end
end
if ARGV[4]=='1' then
 local untilSeconds=tonumber(redis.call('GET',KEYS[1]..':cooldown')) or 0
 if untilSeconds*1000>now then return rejected(5,untilSeconds*1000-now,1) end
end
if ARGV[5]=='1' then return {4,1000} end
if guarded and not commit then
 if phase=='shadow' then
  if redis.call('ZCOUNT',queue..':expires','('..now,'+inf')>0 then return {7,100} end
 else
 local head=first(queue,now)
 if head~='' and head~=ticket then return {7,100} end
 if ticket~='' then
  local alive=false
  for i=scopes+1,#KEYS do
   local expiry=tonumber(redis.call('ZSCORE',KEYS[i]..':expires',ticket)) or 0
   if expiry>now then alive=true end
  end
  if not alive then return {7,100} end
 end
 end
end
local probe=false
local recovering=0
for i=1,scopes do
 local offset=18+(i-1)*11
 local rate=tonumber(ARGV[offset])
 local cap=tonumber(ARGV[offset+1])
 local rpm=tonumber(ARGV[offset+2])
 local fresh=reading(ARGV[offset+6],ARGV[offset+7])
 if fresh==false then return rejected(8,1000,i) end
 if fresh then
  -- A changed throttling tier can lower concurrency, introduce spacing
  -- or prohibit all sends even when the raw account count has not fallen.
  -- Require a fresh plan instead of applying old pacing to new capacity.
  if (fresh.state=='paced' or fresh.state=='trickle') and
    (fresh.state~=ARGV[offset+8] or fresh.max_in_flight<tonumber(ARGV[offset+9]) or
     fresh.max_rpm<tonumber(ARGV[offset+10])) then return rejected(8,1000,i) end
  local pct=i==scopes and tonumber(ARGV[15]) or 100
  if fresh.recovery_sample and fresh.recovery_sample>1 then pct=math.min(pct,25*(fresh.recovery_sample-1)) end
  cap=math.min(cap,math.max(1,math.floor(fresh.max_in_flight*pct/100)))
  rpm=math.min(rpm,math.max(1,math.floor(fresh.max_rpm*pct/100)))
 end
 local burst=tonumber(ARGV[offset+3])
 local interval=tonumber(ARGV[offset+4])
 local managed=ARGV[offset+5]~='0'
 local adaptive=ARGV[offset+5]=='2'
 local base=KEYS[i]
 local rateKey=base..':rate'
 local leaseKey=base..':leases'
 local historyKey=base..':hour:'..hour
 local held=0
 if guarded or rpm>0 or rate>0 or interval>0 then
  held=redis.call('ZCOUNT',base..':holds','('..now,'+inf')
  if commit then
   if (tonumber(redis.call('ZSCORE',base..':holds',ARGV[1])) or 0)<=now or
      (tonumber(redis.call('ZSCORE',leaseKey,ARGV[1])) or 0)<=now then return {8,1000} end
   held=held-1
  end
 end
 if managed then
  local state=redis.call('HMGET',base..':adaptive','until','limit','rpm','probe')
  local untilMS=tonumber(state[1]) or 0
  if untilMS>0 or (adaptive and (state[2] or state[3])) then recovering=1 end
  if untilMS>now then return {5,untilMS-now} end
  if untilMS>0 then
   if phase=='' then return {5,1000} end
   local owner=state[4]
   if owner and owner~=ARGV[1] and (tonumber(redis.call('ZSCORE',leaseKey,owner)) or 0)>now then return {5,1000} end
   probe=base
  end
  if adaptive and state[2] and cap>0 then cap=math.min(cap,tonumber(state[2])) end
  if adaptive and state[3] and rpm>0 then rpm=math.min(rpm,tonumber(state[3])) end
 end
 local raw=redis.call('HMGET',rateKey,'tokens','updated','last')
 if burst<=0 then burst=rate end
 local tokens=tonumber(raw[1]) or burst
 local updated=tonumber(raw[2]) or now
 local last=tonumber(raw[3])
 if rate>0 then tokens=math.min(burst,tokens+math.max(0,now-updated)*rate/1000) end
 local flight=redis.call('ZCOUNT',leaseKey,'('..now,'+inf')
 if commit then flight=flight-1 end
 local hits=tonumber(redis.call('HGET',historyKey,minute..':h')) or 0
 if cap>0 and flight>=cap then return rejected(1,1000,i) end
 local retry=60000-now%60000
 if i==scopes and window==2 and rpm>0 then
  -- The current minute is fully inside the last 60 seconds. Of the
  -- previous minute, subtract only sends known to have aged out. This
  -- remains conservative for the first minute after enabling tracking.
  local prev=minute-1
  local previous=tonumber(redis.call('HGET',base..':hour:'..math.floor(prev/60),prev..':h')) or 0
  local recent=base..':rolling'
  local cutoff=now-60000
  hits=hits+math.max(0,previous-redis.call('ZCOUNT',recent,prev*60000,cutoff))
  if hits+held>=rpm then
   -- When capacity shrinks, several sends may need to expire. Select
   -- the relevant send by rank, without an unbounded forward scan.
   local missing=math.max(0,hits-redis.call('ZCOUNT',recent,'('..cutoff,'+inf'))
   local rank=rpm-held-missing-1
   if rank>=0 then
    local at=redis.call('ZREVRANGE',recent,rank,rank,'WITHSCORES')[2]
    if at then retry=math.max(1,tonumber(at)-cutoff) end
   elseif held>=rpm then retry=1000 end
  end
 end
 if rpm>0 and hits+held>=rpm then return rejected(2,retry,i) end
 if rate>0 and tokens-held<1 then return rejected(2,math.ceil((1+held-tokens)*1000/rate),i) end
 if interval>0 and held>0 then return rejected(4,interval,i) end
 if interval>0 and last and now-last<interval then return rejected(4,interval-(now-last),i) end
 if not commit then
  if softCap>0 and cap>0 and flight>=math.max(1,math.floor(cap*softCap/100)) then return {6,0} end
  if softRPM>0 and rpm>0 and hits+held>=math.max(1,math.floor(rpm*softRPM/100)) then return {6,0} end
 end
 values[i]={tokens,rate,flight,rateKey,leaseKey,historyKey,interval}
end
if ARGV[1]=='' then return {0,minute} end
if ticket~='' and hold then
 for i=scopes+1,#KEYS do remove(KEYS[i],ticket) end
 rotate(queue,ticket)
end
-- ZCOUNT already excludes expired claims. Bound housekeeping work even
-- after many long streams disappear at the same time.
local function pruneClaims(key,before)
 local stale=redis.call('ZRANGEBYSCORE',key,'-inf',before or now,'LIMIT',0,64)
 if #stale>0 then redis.call('ZREM',key,unpack(stale)) end
end
if probe then redis.call('HSET',probe..':adaptive','probe',ARGV[1]) end
for i=1,scopes do
 local v=values[i]
 pruneClaims(v[5])
 redis.call('ZADD',v[5],now+ttl,ARGV[1])
 local latest=redis.call('ZREVRANGE',v[5],0,0,'WITHSCORES')
 redis.call('PEXPIREAT',v[5],tonumber(latest[2])+60000)
 if hold then
  local pending=KEYS[i]..':holds'
  pruneClaims(pending)
  redis.call('ZADD',pending,now+ttl,ARGV[1])
  redis.call('PEXPIRE',pending,ttl+60000)
 else
  if commit then redis.call('ZREM',KEYS[i]..':holds',ARGV[1]) end
  redis.call('HSET',v[4],'last',now)
  if v[2]>0 then redis.call('HSET',v[4],'tokens',v[1]-1,'updated',now) end
  redis.call('PEXPIRE',v[4],math.max(ttl,60000,v[7]))
  if i==scopes and window>0 then
   local recent=KEYS[i]..':rolling'
   pruneClaims(recent,(minute-1)*60000-1)
   redis.call('ZADD',recent,now,ARGV[1])
   redis.call('PEXPIRE',recent,121000)
  end
  redis.call('HINCRBY',v[6],minute..':h',1)
  redis.call('HINCRBY',v[6],minute..':t',estimate)
  redis.call('HINCRBY',v[6],'hits',1)
  local peak=tonumber(redis.call('HGET',v[6],minute..':p')) or 0
  local current=v[3]+1
  if guarded then current=current-redis.call('ZCOUNT',KEYS[i]..':holds','('..now,'+inf') end
  if current>peak then redis.call('HSET',v[6],minute..':p',current) end
  redis.call('EXPIREAT',v[6],(hour+169)*3600)
 end
end
if commit then
 redis.call('SET',KEYS[1]..':committed:'..ARGV[1],minute,'PX',30000)
end
return {0,minute,recovering}
`)

// A dropped Redis reply is ambiguous. Read back the original ID, without
// sending another admission, before trusting the lease. A short-lived
// receipt distinguishes a committed send from an expired or canceled hold.
var confirmDispatchLease = redis.NewScript(`
local clock=redis.call('TIME')
local now=tonumber(clock[1])*1000+math.floor(tonumber(clock[2])/1000)
local id=ARGV[1]
local commit=ARGV[2]=='commit'
local minute=math.floor(now/60000)
if commit then
 minute=tonumber(redis.call('GET',KEYS[1]..':committed:'..id))
 if not minute then return {} end
end
for _,scope in ipairs(KEYS) do
 if (tonumber(redis.call('ZSCORE',scope..':leases',id)) or 0)<=now then return {} end
 local held=tonumber(redis.call('ZSCORE',scope..':holds',id)) or 0
 if (held>now)==commit then return {} end
end
return {0,minute,1}
`)

func redisChannelAdmission(ctx context.Context, client *redis.Client, scopes []channelLimitScope, lease string, ttl time.Duration, estimate int, mode ...*dispatchAdmission) (*ChannelReservation, error) {
	var opts dispatchAdmission
	if len(mode) > 0 {
		opts = *mode[0]
	}
	last := scopes[len(scopes)-1]
	pool := last.pool
	guarded := pool != nil || opts.phase != ""
	var ticketID string
	if opts.ticket != nil {
		ticketID = opts.ticket.id
	}
	keys := make([]string, 0, len(scopes))
	percent := 100
	if pool != nil && pool.CapacityPercent > 0 {
		percent = pool.CapacityPercent
	}
	// Collect timestamps only for explicitly enabled groups. A shadow
	// peek can model the limit without imposing it on the legacy path.
	window := 0
	if pool != nil && pool.RollingRPM {
		window = 2
	} else if last.trackRolling {
		window = 1
	}
	args := []interface{}{lease, ttl.Milliseconds(), estimate, scopes[0].cooldown, scopes[0].pacingRejected, opts.phase, ticketID, len(scopes), opts.softConcurrency, opts.softRPM, guarded, opts.modelScope, last.revision, setting.DispatchRevisionKey, percent, quotaStaleTolerance.Milliseconds(), window}
	for _, scope := range scopes {
		keys = append(keys, scope.key)
		burst, protection := 0, 0
		if scope.pool != nil {
			burst, protection = scope.pool.Burst, 1
			if scope.pool.Adaptive {
				protection = 2
			}
		}
		args = append(args, scope.rps, scope.inFlight, scope.rpm, burst, scope.intervalMS, protection, scope.freshKey, scope.freshUntil, string(scope.freshState), scope.freshFlight, scope.freshRPM)
	}
	allKeys := keys
	if opts.ticket != nil {
		allKeys = append(allKeys, opts.ticket.keys...)
	}
	reservation := &ChannelReservation{}
	run := func(ctx context.Context) (int64, error) {
		checkCtx, cancel := context.WithTimeout(ctx, quotaRedisTimeout)
		defer cancel()
		result, err := channelAdmissionScript.Run(checkCtx, client, allKeys, args...).Int64Slice()
		// The Redis client may already have retried a committed write.
		if opts.phase == "hold" && ctx.Err() == nil && (err != nil || args[5] == "commit" && len(result) > 0 && result[0] == 8) {
			confirm, done := context.WithTimeout(ctx, 100*time.Millisecond)
			receipt, readErr := confirmDispatchLease.Run(confirm, client, keys, lease, args[5]).Int64Slice()
			done()
			if readErr == nil && len(receipt) == 3 {
				result, err = receipt, nil
			}
		}
		if err != nil {
			return 0, err
		}
		triggers := [...]string{"", CapacityConcurrency, CapacityRPM, CapacityTPM, CapacityQuotaPacing, CapacityUpstream429, capacitySoft, capacityQueue, capacityDrain}
		if len(result) == 3 {
			reservation.recovering = result[2] == 1
		}
		if (len(result) != 2 && len(result) != 3) || result[0] < 0 || result[0] >= int64(len(triggers)) {
			return 0, fmt.Errorf("invalid channel admission result")
		}
		if result[0] > 0 {
			return 0, &ChannelCapacityError{Trigger: triggers[result[0]], RetryAfter: time.Duration(result[1]) * time.Millisecond}
		}
		return result[1], nil
	}
	if opts.phase == "hold" {
		args[1] = int64(15000)
	}
	minute, err := run(ctx)
	if err != nil || lease == "" {
		return nil, err
	}
	var released, reconciled sync.Once
	var stop func()
	if guarded && opts.phase != "hold" {
		stop = sustainDispatchLease(client, keys, lease, ttl)
	}
	if pool != nil {
		reservation.feedback = &poolFeedback{client: client, base: last.key, source: keys[0], lease: lease, pool: pool, maxFlight: last.inFlight, maxRPM: last.rpm}
	}
	if opts.phase == "hold" {
		reservation.commit = func(ctx context.Context) error {
			if args[5] != "hold" {
				return fmt.Errorf("dispatch already committed")
			}
			args[5], args[1] = "commit", ttl.Milliseconds()
			var err error
			minute, err = run(ctx)
			if err == nil {
				stop = sustainDispatchLease(client, keys, lease, ttl)
			}
			return err
		}
	}
	reservation.release = func() {
		released.Do(func() {
			if stop != nil {
				stop()
			}
			writeCtx, cancel := context.WithTimeout(context.Background(), quotaRedisTimeout)
			defer cancel()
			var releaseErr error
			if guarded {
				releaseErr = dispatchRelease.Run(writeCtx, client, keys, lease, dispatchNotify).Err()
			} else {
				_, releaseErr = client.Pipelined(writeCtx, func(pipe redis.Pipeliner) error {
					for _, key := range keys {
						pipe.ZRem(writeCtx, key+":leases", lease)
					}
					return nil
				})
			}
			if releaseErr != nil {
				common.SysLog("channel lease release failed; expiry will reclaim it")
			}
		})
	}
	reservation.reconcile = func(actual int) {
		reconciled.Do(func() {
			delta := int64(actual) - int64(estimate)
			if delta == 0 {
				return
			}
			writeCtx, cancel := context.WithTimeout(context.Background(), quotaRedisTimeout)
			defer cancel()
			_, err := client.Pipelined(writeCtx, func(pipe redis.Pipeliner) error {
				for _, key := range keys {
					pipe.Eval(writeCtx, reconcileTPMLua, []string{quotaHourKey(key, minute/60)}, fmt.Sprintf("%d:t", minute), delta, lease)
				}
				return nil
			})
			if err != nil {
				common.SysLog("channel token reconciliation unavailable")
			}
		})
	}
	return reservation, nil
}

const reconcileTPMLua = `
if redis.call('HEXISTS',KEYS[1],ARGV[1])==1 and
 redis.call('SET',KEYS[1]..':reconciled:'..ARGV[3],1,'NX','EX',60) then
 return redis.call('HINCRBY',KEYS[1],ARGV[1],ARGV[2])
end
return 0
`

func acquireRedisChannelCapacity(ctx context.Context, scopes []channelLimitScope, lease string, ttl time.Duration) (func(), error) {
	reservation, err := redisChannelAdmission(ctx, common.RDB, scopes, lease, ttl, 1)
	if err != nil {
		return nil, err
	}
	return reservation.Release, nil
}
