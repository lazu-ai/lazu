package service

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/dto"
)

func quotaRetryAfter(raw string, now time.Time) time.Duration {
	raw = strings.TrimSpace(raw)
	if seconds, err := strconv.ParseInt(raw, 10, 64); err == nil || errors.Is(err, strconv.ErrRange) {
		return time.Duration(min(120, max(5, seconds))) * time.Second
	}
	if deadline, err := http.ParseTime(raw); err == nil {
		return min(120*time.Second, max(5*time.Second, deadline.Sub(now)))
	}
	return 15 * time.Second
}

func (r *ChannelReservation) ObserveUpstreamResponse(statusCode int, headers http.Header) {
	r.ObserveQuotaHeaders(headers)
	if r == nil {
		return
	}
	now := time.Now()
	r.responseStatus = statusCode
	delay := r.observeDispatchHeaders(statusCode, headers, now)
	if r.cooldownScope == "" || delay == 0 && statusCode != http.StatusTooManyRequests {
		return
	}
	if delay == 0 {
		delay = quotaRetryAfter(headers.Get("Retry-After"), now)
	}
	until := now.Add(delay).Unix()
	if r.commit != nil || r.feedback != nil {
		until = now.Add(delay).Add(time.Second - time.Nanosecond).Unix()
	}
	scope := r.cooldownScope
	if r.modelScope != "" && strings.EqualFold(strings.TrimSpace(headers.Get("X-RateLimit-Scope")), "model") {
		scope = r.modelScope
	}
	channelLimits.setCooldown(scope, until, now)
	if r.quota.cfg.Source == dto.QuotaSourceStatusURL {
		refreshQuotaStatus(r.quota, now)
	}
	if client := quotaRedis(); client != nil {
		ctx, cancel := context.WithTimeout(context.Background(), quotaRedisTimeout)
		defer cancel()
		_ = quotaCooldownScript.Run(ctx, client, []string{scope + ":cooldown"}, until).Err()
	}
}

// Overlapping 429 responses can extend a cooldown. An earlier deadline cannot
// erase a later one, even when the responses were observed by different replicas.
var quotaCooldownScript = redis.NewScript(`
local current=tonumber(redis.call('GET',KEYS[1])) or 0
local deadline=tonumber(ARGV[1])
if deadline>current then
 redis.call('SET',KEYS[1],deadline)
 redis.call('EXPIREAT',KEYS[1],deadline)
end
return 1
`)

func (store *channelLimitStore) setCooldown(key string, until int64, now time.Time) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.clean(now)
	state := store.scopes[key]
	if state == nil {
		state = &localChannelLimit{updated: now, leases: make(map[string]time.Time)}
		store.scopes[key] = state
	}
	state.cooldownUntil = max(state.cooldownUntil, until)
}

func (store *channelLimitStore) cooldown(key string, now time.Time) *ChannelCapacityError {
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.cooldownLocked(key, now)
}

func (store *channelLimitStore) cooldownLocked(key string, now time.Time) *ChannelCapacityError {
	if state := store.scopes[key]; state != nil && now.Unix() < state.cooldownUntil {
		return &ChannelCapacityError{Trigger: CapacityUpstream429, RetryAfter: time.Unix(state.cooldownUntil, 0).Sub(now)}
	}
	return nil
}
