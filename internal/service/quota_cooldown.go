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
	// Only a managed status source can attest that the entire model pool is cooling.
	if r != nil && r.quota.modelScope != "" && (statusCode == 429 || statusCode == 503) && headers.Get("X-Capacity-Reason") != "" {
		if seconds, err := strconv.Atoi(headers.Get("Retry-After")); err == nil && seconds > 0 && headers.Get("X-Capacity-Reason") == "model_cooldown" {
			now := time.Now()
			channelLimits.setCooldown(r.quota.modelScope, now.Unix()+int64(min(seconds, 3600)), now)
			refreshQuotaStatus(r.quota, now)
		}
		return
	}
	if r == nil || r.cooldownScope == "" || statusCode != http.StatusTooManyRequests {
		return
	}
	now := time.Now()
	until := now.Add(quotaRetryAfter(headers.Get("Retry-After"), now)).Unix()
	channelLimits.setCooldown(r.cooldownScope, until, now)
	if r.quota.cfg.Source == dto.QuotaSourceStatusURL {
		refreshQuotaStatus(r.quota, now)
	}
	if client := quotaRedis(); client != nil {
		ctx, cancel := context.WithTimeout(context.Background(), quotaRedisTimeout)
		defer cancel()
		_ = quotaCooldownScript.Run(ctx, client, []string{r.cooldownScope + ":cooldown"}, until).Err()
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
