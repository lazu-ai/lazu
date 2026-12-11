package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sync/singleflight"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
)

type QuotaPacingState string

const (
	QuotaNormal  QuotaPacingState = "normal"
	QuotaPaced   QuotaPacingState = "paced"
	QuotaTrickle QuotaPacingState = "trickle"
	QuotaPaused  QuotaPacingState = "paused"

	quotaStaleTolerance = 5 * time.Minute
	quotaStoreTTL       = 7 * 24 * time.Hour
	quotaRedisTimeout   = 500 * time.Millisecond
)

type quotaSnapshot struct {
	UsedPercent *float64 `json:"used_percent"`
	MaxInFlight int      `json:"max_in_flight"`
	MaxRPM      int      `json:"max_rpm"`
	MaxTPM      int      `json:"max_tpm"`
	ResetAt     int64    `json:"reset_at"`
}

func (s quotaSnapshot) valid() bool {
	return s.UsedPercent != nil && *s.UsedPercent >= 0 && !math.IsInf(*s.UsedPercent, 0) &&
		s.MaxInFlight >= 0 && s.MaxRPM >= 0 && s.MaxTPM >= 0 && s.ResetAt >= 0
}

type quotaRecord struct {
	quotaSnapshot
	State      QuotaPacingState `json:"state"`
	ObservedAt time.Time        `json:"observed_at"`
}

func (r quotaRecord) effective(now time.Time, source string) quotaRecord {
	if r.ObservedAt.IsZero() ||
		(source != dto.QuotaSourceResponseHeader && now.Sub(r.ObservedAt) >= quotaStaleTolerance) {
		return quotaRecord{State: QuotaNormal}
	}
	if r.ResetAt > 0 && now.After(time.Unix(r.ResetAt, 0)) {
		r.UsedPercent = common.GetPointer(0.0)
		r.ResetAt = 0
		r.State = QuotaNormal
	}
	return r
}

func nextQuotaState(previous QuotaPacingState, used float64, cfg dto.QuotaPacingConfig) QuotaPacingState {
	ranks := map[QuotaPacingState]int{QuotaNormal: 0, QuotaPaced: 1, QuotaTrickle: 2, QuotaPaused: 3}
	for _, tier := range []struct {
		state     QuotaPacingState
		threshold int
	}{
		{QuotaPaused, cfg.PausedThresholdPct},
		{QuotaTrickle, cfg.TrickleThresholdPct},
		{QuotaPaced, cfg.PacedThresholdPct},
	} {
		threshold := tier.threshold
		if ranks[previous] >= ranks[tier.state] {
			threshold -= cfg.RecoveryBufferPct
		}
		if used >= float64(threshold) {
			return tier.state
		}
	}
	return QuotaNormal
}

func quotaRecordFor(previous quotaRecord, snapshot quotaSnapshot, cfg dto.QuotaPacingConfig, now time.Time) quotaRecord {
	if !previous.ObservedAt.Before(now) {
		return previous
	}
	previous = previous.effective(now, cfg.Source)
	if snapshot.ResetAt > 0 && now.After(time.Unix(snapshot.ResetAt, 0)) {
		snapshot.UsedPercent = common.GetPointer(0.0)
		snapshot.ResetAt = 0
		return quotaRecord{quotaSnapshot: snapshot, State: QuotaNormal, ObservedAt: now}
	}
	return quotaRecord{
		quotaSnapshot: snapshot, ObservedAt: now,
		State: nextQuotaState(previous.State, *snapshot.UsedPercent, cfg),
	}
}

type quotaTarget struct {
	key      string
	cfg      dto.QuotaPacingConfig
	channels []int
}

func newQuotaTarget(scope string, channels []int, config *dto.QuotaPacingConfig) quotaTarget {
	if config == nil || !config.Enabled {
		return quotaTarget{}
	}
	cfg := config.WithDefaults()
	cfg.StatusTokenConfigured, cfg.ClearStatusToken = false, false
	raw, _ := json.Marshal(cfg)
	if cfg.Source == dto.QuotaSourceStatusURL && !strings.Contains(scope, ":group:") {
		// Identical status configurations can share one cached state.
		scope = "endpoint"
	}
	return quotaTarget{
		key: fmt.Sprintf("quota:state:%s:%x", scope, sha256.Sum256(raw)),
		cfg: cfg, channels: channels,
	}
}

type quotaCacheEntry struct {
	record      quotaRecord
	nextPoll    time.Time
	warned      bool
	failedSince time.Time
	touched     time.Time
}

var quotaCache = struct {
	sync.Mutex
	entries map[string]quotaCacheEntry
	sweep   time.Time
}{entries: make(map[string]quotaCacheEntry)}

var quotaPollSlots = make(chan struct{}, 16)

func quotaRedis() *redis.Client {
	if common.RedisEnabled {
		return common.RDB
	}
	return nil
}

func resolveQuota(ctx context.Context, target quotaTarget) quotaRecord {
	if target.key == "" {
		return quotaRecord{State: QuotaNormal}
	}
	now := time.Now()
	var shared quotaRecord
	if client := quotaRedis(); client != nil {
		readCtx, cancel := context.WithTimeout(ctx, quotaRedisTimeout)
		if raw, err := client.Get(readCtx, target.key).Bytes(); err == nil {
			_ = json.Unmarshal(raw, &shared)
		}
		cancel()
	}
	quotaCache.Lock()
	if now.After(quotaCache.sweep) {
		for key, entry := range quotaCache.entries {
			if now.Sub(entry.touched) > quotaStoreTTL {
				delete(quotaCache.entries, key)
			}
		}
		quotaCache.sweep = now.Add(time.Hour)
	}
	entry := quotaCache.entries[target.key]
	entry.touched = now
	if shared.ObservedAt.After(entry.record.ObservedAt) {
		entry.record = shared
		entry.warned = false
		entry.failedSince = time.Time{}
	}
	if !entry.failedSince.IsZero() {
		staleSince := entry.record.ObservedAt
		if staleSince.IsZero() {
			staleSince = entry.failedSince
		}
		if !entry.warned && now.Sub(staleSince) >= quotaStaleTolerance {
			entry.warned = true
			common.SysLog("quota pacing readings are stale; using manual channel limits")
		}
	}
	if target.cfg.Source != dto.QuotaSourceResponseHeader && !now.Before(entry.nextPoll) {
		select {
		case quotaPollSlots <- struct{}{}:
			entry.nextPoll = now.Add(time.Duration(target.cfg.PollIntervalSeconds) * time.Second)
			go pollQuota(target)
		default:
		}
	}
	quotaCache.entries[target.key] = entry
	quotaCache.Unlock()
	return entry.record.effective(now, target.cfg.Source)
}

func publishQuota(ctx context.Context, target quotaTarget, snapshot quotaSnapshot, now time.Time) {
	if !snapshot.valid() {
		return
	}
	var shared quotaRecord
	var sharedWritten bool
	if client := quotaRedis(); client != nil {
		writeCtx, cancel := context.WithTimeout(ctx, quotaRedisTimeout)
		for attempt := 0; attempt < 3; attempt++ {
			err := client.Watch(writeCtx, func(tx *redis.Tx) error {
				var previous quotaRecord
				raw, err := tx.Get(writeCtx, target.key).Bytes()
				if err != nil && !errors.Is(err, redis.Nil) {
					return err
				}
				_ = json.Unmarshal(raw, &previous)
				shared = quotaRecordFor(previous, snapshot, target.cfg, now)
				raw, err = json.Marshal(shared)
				if err != nil {
					return err
				}
				_, err = tx.TxPipelined(writeCtx, func(pipe redis.Pipeliner) error {
					pipe.Set(writeCtx, target.key, raw, quotaStoreTTL)
					return nil
				})
				return err
			}, target.key)
			if err == nil {
				sharedWritten = true
			}
			if !errors.Is(err, redis.TxFailedErr) {
				break
			}
		}
		cancel()
	}
	quotaCache.Lock()
	entry := quotaCache.entries[target.key]
	if entry.record.ObservedAt.After(now) {
		quotaCache.Unlock()
		return
	}
	if sharedWritten {
		if !entry.record.ObservedAt.After(shared.ObservedAt) {
			entry.record = shared
		}
	} else {
		entry.record = quotaRecordFor(entry.record, snapshot, target.cfg, now)
	}
	entry.touched, entry.warned = time.Now(), false
	entry.failedSince = time.Time{}
	quotaCache.entries[target.key] = entry
	quotaCache.Unlock()
}

func pollQuota(target quotaTarget) {
	defer func() { <-quotaPollSlots }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	now := time.Now()
	var reading quotaStatusRead
	var err error
	switch target.cfg.Source {
	case dto.QuotaSourceStatusURL:
		reading, err = pollQuotaStatus(ctx, target.cfg)
	case dto.QuotaSourceBudgetWindow:
		if !claimQuotaPoll(ctx, target.key, target.cfg.PollIntervalSeconds) {
			return
		}
		reading.snapshot, err = fetchQuotaBudget(ctx, target, now)
		reading.observedAt = time.Now()
	}
	if err == nil {
		publishQuota(context.Background(), target, reading.snapshot, reading.observedAt)
		return
	}
	quotaCache.Lock()
	defer quotaCache.Unlock()
	entry := quotaCache.entries[target.key]
	if errors.Is(err, errQuotaPollInProgress) {
		entry.nextPoll = now.Add(time.Second)
		quotaCache.entries[target.key] = entry
		return
	}
	if entry.failedSince.IsZero() {
		entry.failedSince = now
	}
	quotaCache.entries[target.key] = entry
}

func claimQuotaPoll(ctx context.Context, key string, interval int) bool {
	if client := quotaRedis(); client != nil {
		lockCtx, cancel := context.WithTimeout(ctx, quotaRedisTimeout)
		defer cancel()
		won, err := client.SetNX(lockCtx, key+":poll", 1, time.Duration(interval)*time.Second).Result()
		return err != nil || won
	}
	return true
}

var quotaStatusClient = &http.Client{
	Transport:     relayTransport(&net.Dialer{Timeout: 5 * time.Second}, true, noProxy),
	Timeout:       5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type quotaStatusRead struct {
	snapshot   quotaSnapshot
	observedAt time.Time
}

type cachedQuotaStatus struct {
	reading   quotaStatusRead
	err       error
	checkedAt time.Time
}

var quotaStatusCache = struct {
	sync.Mutex
	reads map[string]cachedQuotaStatus
	sweep time.Time
	polls singleflight.Group
}{reads: make(map[string]cachedQuotaStatus)}

var errQuotaPollInProgress = errors.New("quota status check in progress")

func pollQuotaStatus(ctx context.Context, cfg dto.QuotaPacingConfig) (quotaStatusRead, error) {
	key := fmt.Sprintf("quota:status:%x", sha256.Sum256([]byte(cfg.StatusURL+"\x00"+cfg.StatusToken)))
	interval := time.Duration(cfg.PollIntervalSeconds) * time.Second
	value, err, _ := quotaStatusCache.polls.Do(key, func() (interface{}, error) {
		now := time.Now()
		quotaStatusCache.Lock()
		if now.After(quotaStatusCache.sweep) {
			for key, entry := range quotaStatusCache.reads {
				if now.Sub(entry.checkedAt) > quotaStaleTolerance {
					delete(quotaStatusCache.reads, key)
				}
			}
			quotaStatusCache.sweep = now.Add(time.Minute)
		}
		cached := quotaStatusCache.reads[key]
		quotaStatusCache.Unlock()
		if now.Sub(cached.checkedAt) < interval {
			return cached.reading, cached.err
		}
		if client := quotaRedis(); client != nil {
			readCtx, cancel := context.WithTimeout(ctx, quotaRedisTimeout)
			raw, readErr := client.Get(readCtx, key).Bytes()
			cancel()
			if readErr == nil {
				var record quotaRecord
				if json.Unmarshal(raw, &record) == nil && record.quotaSnapshot.valid() && now.Sub(record.ObservedAt) < interval {
					reading := quotaStatusRead{snapshot: record.quotaSnapshot, observedAt: record.ObservedAt}
					cacheQuotaStatus(key, cachedQuotaStatus{reading: reading, checkedAt: record.ObservedAt})
					return reading, nil
				}
			}
		}
		if !claimQuotaPoll(ctx, key, cfg.PollIntervalSeconds) {
			return quotaStatusRead{}, errQuotaPollInProgress
		}
		snapshot, err := fetchQuotaStatus(ctx, cfg, quotaStatusClient)
		reading := quotaStatusRead{snapshot: snapshot, observedAt: time.Now()}
		if client := quotaRedis(); client != nil && err == nil {
			raw, _ := json.Marshal(quotaRecord{quotaSnapshot: snapshot, ObservedAt: reading.observedAt})
			writeCtx, cancel := context.WithTimeout(ctx, quotaRedisTimeout)
			_ = client.Set(writeCtx, key, raw, interval).Err()
			cancel()
		}
		cacheQuotaStatus(key, cachedQuotaStatus{reading: reading, err: err, checkedAt: now})
		return reading, err
	})
	return value.(quotaStatusRead), err
}

func cacheQuotaStatus(key string, status cachedQuotaStatus) {
	quotaStatusCache.Lock()
	quotaStatusCache.reads[key] = status
	quotaStatusCache.Unlock()
}

func fetchQuotaStatus(ctx context.Context, cfg dto.QuotaPacingConfig, client *http.Client) (quotaSnapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.StatusURL, nil)
	if err != nil {
		return quotaSnapshot{}, err
	}
	if cfg.StatusToken != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.StatusToken)
	}
	resp, err := client.Do(req)
	if err != nil {
		return quotaSnapshot{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return quotaSnapshot{}, fmt.Errorf("quota status returned HTTP %d", resp.StatusCode)
	}
	var snapshot quotaSnapshot
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024+1))
	if err != nil || len(raw) > 16*1024 || json.Unmarshal(raw, &snapshot) != nil || !snapshot.valid() {
		return quotaSnapshot{}, errors.New("invalid quota status response")
	}
	return snapshot, nil
}

func fetchQuotaBudget(ctx context.Context, target quotaTarget, now time.Time) (quotaSnapshot, error) {
	if model.TelemetryDB() == nil {
		return quotaSnapshot{}, errors.New("usage storage unavailable")
	}
	start := now.Add(-time.Duration(target.cfg.BudgetWindowDays) * 24 * time.Hour)
	rows, err := model.BuildAdminDashboardChannelRowsContext(ctx, target.channels, start.Unix(), now.Unix())
	if err != nil {
		return quotaSnapshot{}, err
	}
	var cost float64
	for _, row := range rows {
		cost += float64(row.UpstreamMicrousd) / 1e6
	}
	used := 100 * cost / target.cfg.BudgetLimitUSD
	return quotaSnapshot{UsedPercent: &used}, nil
}

func quotaSnapshotFromHeaders(cfg dto.QuotaPacingConfig, headers http.Header) quotaSnapshot {
	used, err := strconv.ParseFloat(strings.TrimSpace(headers.Get(cfg.HeaderUsedPercent)), 64)
	if err != nil {
		return quotaSnapshot{}
	}
	snapshot := quotaSnapshot{UsedPercent: &used}
	if text := strings.TrimSpace(headers.Get(cfg.HeaderResetAt)); text != "" {
		if unix, err := strconv.ParseInt(text, 10, 64); err == nil {
			snapshot.ResetAt = max(0, unix)
		} else if timestamp, err := time.Parse(time.RFC3339, text); err == nil {
			snapshot.ResetAt = max(0, timestamp.Unix())
		}
	}
	return snapshot
}

func effectiveQuotaLimits(scope channelLimitScope, cfg dto.QuotaPacingConfig, record quotaRecord) channelLimitScope {
	if cfg.SyncUpstreamLimits {
		scope.inFlight = minPositive(scope.inFlight, record.MaxInFlight)
		scope.rpm = minPositive(scope.rpm, record.MaxRPM)
		scope.tpm = minPositive(scope.tpm, record.MaxTPM)
	}
	scale := func(value, pct int) int {
		if value <= 0 || pct == 100 {
			return value
		}
		// Split the calculation to keep large configured limits in range.
		return max(1, value/100*pct+(value%100*pct+50)/100)
	}
	switch record.State {
	case QuotaPaced:
		scope.inFlight = scale(scope.inFlight, cfg.PacedRatePct)
		scope.rpm = scale(scope.rpm, cfg.PacedRatePct)
		scope.tpm = scale(scope.tpm, cfg.PacedRatePct)
	case QuotaTrickle:
		scope.inFlight = minPositive(scope.inFlight, cfg.TrickleMaxInFlight)
		scope.rpm = minPositive(scope.rpm, cfg.TrickleMaxRPM)
		scope.tpm = scale(scope.tpm, cfg.TrickleTPMScalePct)
		scope.intervalMS = int64(cfg.TrickleMinIntervalSec) * 1000
	case QuotaPaused:
		scope.inFlight, scope.rpm, scope.tpm = 0, 0, 0
	}
	return scope
}
