package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
)

// The hash tag keeps every scope in one slot. The first loop checks
// capacity. Neither peeks nor rejected reservations charge any scope.
var channelAdmissionScript = redis.NewScript(`
local clock = redis.call('TIME')
local now = tonumber(clock[1])*1000 + math.floor(tonumber(clock[2])/1000)
local minute = math.floor(now/60000)
local hour = math.floor(minute/60)
local ttl = tonumber(ARGV[2])
local estimate = tonumber(ARGV[3])
local values = {}
local busy=false
local metric=nil
if ARGV[1]~='' then
 local existing=tonumber(redis.call('ZSCORE',KEYS[1]..':leases',ARGV[1]))
 if existing and existing>now then return {0,math.floor((existing-ttl)/60000)} end
end
if ARGV[4]=='1' then
 local untilSeconds=tonumber(redis.call('GET',KEYS[1]..':cooldown')) or 0
 if untilSeconds*1000>now then return {5,untilSeconds*1000-now} end
end
if ARGV[5]=='1' then return {4,1000} end
for i=1,#KEYS do
 local offset=6+(i-1)*13
 local rate=tonumber(ARGV[offset])
 local cap=tonumber(ARGV[offset+1])
 local rpm=tonumber(ARGV[offset+2])

 local interval=tonumber(ARGV[offset+4])
 local base=KEYS[i]
 local rateKey=base..':rate'
 local leaseKey=base..':leases'
 local historyKey=base..':hour:'..hour
 local raw=redis.call('HMGET',rateKey,'tokens','updated','last')
 local tokens=tonumber(raw[1]) or rate
 local updated=tonumber(raw[2]) or now
 local last=tonumber(raw[3])
 if rate>0 then tokens=math.min(rate,tokens+math.max(0,now-updated)*rate/1000) end
 local flight=redis.call('ZCOUNT',leaseKey,'('..now,'+inf')
 local counters=redis.call('HMGET',historyKey,minute..':h')
 local hits=tonumber(counters[1]) or 0
 local rank=tonumber(ARGV[offset+5])
 if rank>0 then
  local f=tonumber(ARGV[offset+6])
  local r=tonumber(ARGV[offset+7])
  local demand=base..':demand'
  redis.call('HSET',demand,rank,now)
  redis.call('EXPIRE',demand,61)
  local last=0
  for j=1,rank-1 do last=math.max(last,tonumber(redis.call('HGET',demand,j)) or 0) end
  local function verdict(f,r,borrow)
   if flight<f and hits<r then return 'normal' end
   if borrow=='1' and now-last>=30000 then
    local step=now-last>=60000 and 2 or 1
    f=f+math.floor((cap-f)*step/2)
    r=r+math.floor((rpm-r)*step*(now%60000)/120000)
   end
   if (flight>=f and f<cap) or (hits>=r and r<rpm) then return 'protected' end
   return 'borrow'
  end
  local mode=verdict(f,r,ARGV[offset+8])
  local h=KEYS[1]..':hour:'..hour
  local trial=tonumber(ARGV[offset+9])
  if trial>0 then
   local other=verdict(trial,tonumber(ARGV[offset+10]),ARGV[offset+11])
   if ARGV[1]=='' and flight<cap and hits<rpm then
    redis.call('HINCRBY',h,minute..':tier_compare',1)
    if mode=='protected' and other~='protected' then redis.call('HINCRBY',h,minute..':tier_gain',1) end
    if mode~='protected' and other=='protected' then redis.call('HINCRBY',h,minute..':tier_loss',1) end
    redis.call('EXPIREAT',h,(hour+169)*3600)
   end
   if ARGV[offset+12]=='1' then mode=other end
  end
  metric='tier'..rank..'_'..mode
  if mode=='protected' then
   if ARGV[#ARGV-2]~='1' then
    redis.call('HINCRBY',h,minute..':'..metric,1)
    redis.call('EXPIREAT',h,(hour+169)*3600)
   end
   return {4,1000}
  end
 end
 if cap>0 and flight>=cap then busy=true end
 if rpm>0 and hits>=rpm then return {2,60000-now%60000} end
 if rate>0 and tokens<1 then return {2,math.ceil((1-tokens)*1000/rate)} end
 if interval>0 and last and now-last<interval then return {4,interval-(now-last)} end
 values[i]={tokens,rate,flight,rateKey,leaseKey,historyKey,interval}
end
-- Check every rate constraint before offering a wait. A fresh caller
-- cannot take the next slot ahead of an existing FIFO ticket.
local limit=tonumber(ARGV[#ARGV])
if limit>0 then
 local q=ARGV[#ARGV-1]..':wait'
 local us=now*1000+tonumber(clock[2])%1000
 redis.call('ZREMRANGEBYSCORE',q,'-inf',us-tonumber(ARGV[#ARGV-3]))
 local head=redis.call('ZRANGE',q,0,0)[1]
 local waiting=ARGV[#ARGV-2]=='1'
 if head and head~=ARGV[1] then busy=true end
 if busy and waiting and not redis.call('ZSCORE',q,ARGV[1]) then
  if redis.call('ZCARD',q)>=limit then return {6,0} end
  redis.call('ZADD',q,us,ARGV[1])
  redis.call('PEXPIRE',q,1000)
 end
 if not busy and head then redis.call('ZREM',q,ARGV[1]) end
end
if busy then return {1,1000} end
if ARGV[1]=='' then return {0,minute} end
if metric then redis.call('HINCRBY',values[1][6],minute..':'..metric,1) end
for i=1,#KEYS do
 local v=values[i]
 redis.call('HSET',v[4],'last',now)
 if v[2]>0 then redis.call('HSET',v[4],'tokens',v[1]-1,'updated',now) end
 redis.call('PEXPIRE',v[4],math.max(ttl,60000,v[7]))
 redis.call('ZREMRANGEBYSCORE',v[5],'-inf',now)
 redis.call('ZADD',v[5],now+ttl,ARGV[1])
 local latest=redis.call('ZREVRANGE',v[5],0,0,'WITHSCORES')
 redis.call('PEXPIREAT',v[5],tonumber(latest[2])+60000)
 redis.call('HINCRBY',v[6],minute..':h',1)
 redis.call('HINCRBY',v[6],minute..':t',estimate)
 redis.call('HINCRBY',v[6],'hits',1)
 local peak=tonumber(redis.call('HGET',v[6],minute..':p')) or 0
 if v[3]+1>peak then redis.call('HSET',v[6],minute..':p',v[3]+1) end
 redis.call('EXPIREAT',v[6],(hour+169)*3600)
end
return {0,minute}
`)

func redisChannelAdmission(ctx context.Context, client *redis.Client, scopes []channelLimitScope, lease string, ttl time.Duration, estimate int) (*ChannelReservation, error) {
	keys := make([]string, 0, len(scopes))
	args := []interface{}{lease, ttl.Milliseconds(), estimate, scopes[0].cooldown, scopes[0].pacingRejected}
	for _, scope := range scopes {
		keys = append(keys, scope.key)
		args = append(args, scope.rps, scope.inFlight, scope.rpm, 0, scope.intervalMS, scope.tier.rank, scope.tier.flight, scope.tier.rpm, scope.tier.borrow)
		if t := scope.trial; t != nil {
			args = append(args, t.flight, t.rpm, t.borrow, scope.useTrial)
		} else {
			args = append(args, 0, 0, false, false)
		}
	}
	q, limit := waitScope(scopes)
	args = append(args, capacityWaitBudget.Microseconds(), scopes[0].wait != nil, q, limit)
	checkCtx, cancel := context.WithTimeout(ctx, quotaRedisTimeout)
	defer cancel()
	result, err := channelAdmissionScript.Run(checkCtx, client, keys, args...).Int64Slice()
	if err != nil {
		return nil, err
	}
	if len(result) == 2 && result[0] == 6 {
		return nil, errQueueFull
	}
	triggers := [...]string{"", CapacityConcurrency, CapacityRPM, CapacityTPM, CapacityQuotaPacing, CapacityUpstream429}
	if len(result) != 2 || result[0] < 0 || result[0] >= int64(len(triggers)) {
		return nil, fmt.Errorf("invalid channel admission result")
	}
	if result[0] > 0 {
		return nil, &ChannelCapacityError{Trigger: triggers[result[0]], RetryAfter: time.Duration(result[1]) * time.Millisecond}
	}
	if lease == "" {
		return nil, nil
	}
	minute := result[1]
	var released, reconciled sync.Once
	return &ChannelReservation{
		release: func() {
			released.Do(func() {
				writeCtx, cancel := context.WithTimeout(context.Background(), quotaRedisTimeout)
				defer cancel()
				_, err := client.Pipelined(writeCtx, func(pipe redis.Pipeliner) error {
					for _, key := range keys {
						pipe.ZRem(writeCtx, key+":leases", lease)
					}
					return nil
				})
				if err != nil {
					common.SysLog("channel lease release failed; expiry will reclaim it")
				}
			})
		},
		reconcile: func(actual int) {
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
		},
	}, nil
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
