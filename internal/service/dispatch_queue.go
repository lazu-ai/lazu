package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
)

const (
	capacitySoft        = "soft_limit"
	capacityQueue       = "queue"
	capacityDrain       = "drain"
	capacityUnavailable = "unavailable"
	dispatchNotify      = "chlimit:{admission}:wake"
)

type dispatchAdmission struct {
	phase, modelScope        string
	softConcurrency, softRPM int
	ticket                   *dispatchTicket
}

func dispatchRejected(err error, trigger string) bool {
	var e *ChannelCapacityError
	return errors.As(err, &e) && e.Trigger == trigger
}

type dispatchTicket struct {
	id   string
	keys []string
}

func newDispatchTicket(owner, key string) *dispatchTicket {
	return &dispatchTicket{id: fmt.Sprintf("%x:%x:%s", sha256.Sum256([]byte(owner)), sha256.Sum256([]byte(key)), common.GenerateRequestID())}
}

type waitTarget struct {
	key                       string
	limit, perKey, perProject int
}

// Only opaque ticket IDs go to Redis. One ticket may be eligible for several
// pools. The claim and removal from every queue happen in the admission script.
// Each line is capped at 128. The ordered set carries server time with a
// monotone sequence for ties. Expiry is independent of position.
const dispatchQueueLua = `
local global='chlimit:{admission}:waiting'
local function prune(q,now)
 local stale=redis.call('ZRANGEBYSCORE',q..':expires','-inf',now,'LIMIT',0,128)
 if #stale>0 then
  redis.call('ZREM',q..':line',unpack(stale))
  redis.call('ZREM',q..':expires',unpack(stale))
  redis.call('ZREM',q..':yield',unpack(stale))
 end
end
local function owner(id) return string.sub(id,1,64) end
local function token(id) return string.sub(id,66,129) end
local function remove(q,id)
 redis.call('ZREM',q..':line',id)
 redis.call('ZREM',q..':expires',id)
 redis.call('ZREM',q..':yield',id)
 redis.call('ZREM',global,id)
end
local function first(q,now)
 prune(q,now)
 local line=redis.call('ZRANGE',q..':line',0,127)
 for _,id in ipairs(line) do
  if (tonumber(redis.call('ZSCORE',q..':yield',id)) or 0)<=now then return id end
 end
 return ''
end
-- Keep FIFO within each tenant. Rotate all the winning tenant's remaining
-- tickets behind other tenants, including when more than two are waiting.
local function rotate(q,winner)
 local seq=q..':sequence'
 for _,id in ipairs(redis.call('ZRANGE',q..':line',0,127)) do
  if owner(id)==owner(winner) then
   redis.call('ZADD',q..':line',redis.call('INCR',seq),id)
  end
 end
end
`

var joinDispatchQueue = redis.NewScript(dispatchQueueLua + `
local clock=redis.call('TIME')
local now=tonumber(clock[1])*1000+math.floor(tonumber(clock[2])/1000)
local deadline=now+tonumber(ARGV[2])
local id=ARGV[1]
if deadline<=now then return 0 end
local expired=redis.call('ZRANGEBYSCORE',global,'-inf',now,'LIMIT',0,128)
if #expired>0 then redis.call('ZREM',global,unpack(expired)) end
if redis.call('ZCARD',global)>=4096 and not redis.call('ZSCORE',global,id) then return 0 end
local eligible={}
for i,q in ipairs(KEYS) do
 prune(q,now)
 local offset=3+(i-1)*3
 local row=redis.call('ZRANGE',q..':line',0,127)
 if redis.call('ZSCORE',q..':line',id) then
  table.insert(eligible,q)
 elseif #row<tonumber(ARGV[offset]) then
  local projects,keys=0,0
  for _,item in ipairs(row) do
   if owner(item)==owner(id) then projects=projects+1 end
   if token(item)==token(id) then keys=keys+1 end
  end
  if keys<tonumber(ARGV[offset+1]) and projects<tonumber(ARGV[offset+2]) then table.insert(eligible,q) end
 end
end
if #eligible==0 then return 0 end
redis.call('ZADD',global,'NX',deadline,id)
redis.call('PEXPIRE',global,20000)
for _,q in ipairs(eligible) do
 local seq=redis.call('INCR',q..':sequence')
 redis.call('ZADD',q..':line','NX',seq,id)
 redis.call('ZADD',q..':expires','NX',deadline,id)
 for _,suffix in ipairs({':sequence',':line',':expires'}) do redis.call('PEXPIRE',q..suffix,20000) end
end
return 1
`)

var cancelDispatchQueue = redis.NewScript(dispatchQueueLua + `
local clock=redis.call('TIME')
local now=tonumber(clock[1])*1000+math.floor(tonumber(clock[2])/1000)
for _,q in ipairs(KEYS) do
 remove(q,ARGV[1])
 local head=first(q,now)
 if head~='' then redis.call('PUBLISH',ARGV[2],head) end
end
return 1
`)

func (t *dispatchTicket) join(ctx context.Context, client *redis.Client, targets []waitTarget, delay time.Duration) error {
	args := []interface{}{t.id, delay.Milliseconds()}
	for _, target := range targets {
		t.keys = append(t.keys, target.key)
		args = append(args, min(target.limit, 128), target.perKey, target.perProject)
	}
	if len(t.keys) == 0 || delay < time.Millisecond {
		return &ChannelCapacityError{Trigger: capacityQueue, RetryAfter: time.Second}
	}
	ctx, cancel := context.WithTimeout(ctx, quotaRedisTimeout)
	defer cancel()
	granted, err := joinDispatchQueue.Run(ctx, client, t.keys, args...).Int()
	if err != nil {
		return err
	}
	if granted != 1 {
		return &ChannelCapacityError{Trigger: capacityQueue, RetryAfter: time.Second}
	}
	return nil
}

func (t *dispatchTicket) leave(client *redis.Client) {
	if len(t.keys) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), quotaRedisTimeout)
	defer cancel()
	_ = cancelDispatchQueue.Run(ctx, client, t.keys, t.id, dispatchNotify).Err()
}

// A single subscription per waiting instance. Only the owner of the head
// ticket wakes. A bounded, jittered recheck covers lost wakeups and expiries.
var dispatchSignals = struct {
	sync.Mutex
	waiters map[string]chan struct{}
	stop    context.CancelFunc
}{waiters: make(map[string]chan struct{})}

func (t *dispatchTicket) listen(client *redis.Client) (<-chan struct{}, func()) {
	signals := &dispatchSignals
	signals.Lock()
	defer signals.Unlock()
	wake := make(chan struct{}, 1)
	signals.waiters[t.id] = wake
	if signals.stop == nil {
		ctx, cancel := context.WithCancel(context.Background())
		signals.stop = cancel
		// Dial away from the waiter lock. A failed subscription must never
		// consume a request's queue budget or hold up other admissions.
		go func() {
			sub := client.Subscribe(ctx, dispatchNotify)
			defer sub.Close()
			messages := sub.Channel()
			for {
				select {
				case <-ctx.Done():
					return
				case msg, ok := <-messages:
					if !ok {
						return
					}
					signals.Lock()
					select {
					case signals.waiters[msg.Payload] <- struct{}{}:
					default:
					}
					signals.Unlock()
				}
			}
		}()
	}
	return wake, func() {
		signals.Lock()
		delete(signals.waiters, t.id)
		if len(signals.waiters) == 0 && signals.stop != nil {
			signals.stop()
			signals.stop = nil
		}
		signals.Unlock()
	}
}

func waitTargetsKey(project, token int) *dispatchTicket {
	if project <= 0 {
		project = token
	}
	return newDispatchTicket(strconv.Itoa(project), strconv.Itoa(token))
}

var dispatchRelease = redis.NewScript(dispatchQueueLua + `
local clock=redis.call('TIME')
local now=tonumber(clock[1])*1000+math.floor(tonumber(clock[2])/1000)
redis.call('DEL',KEYS[1]..':committed:'..ARGV[1])
for _,base in ipairs(KEYS) do
 redis.call('ZREM',base..':holds',ARGV[1])
 if redis.call('ZREM',base..':leases',ARGV[1])>0 then
  local head=first(base,now)
  if head~='' then redis.call('PUBLISH',ARGV[2],head) end
 end
end
return 1
`)
