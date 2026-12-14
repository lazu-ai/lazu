package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/setting"
)

func dispatchStatsKey(rev int64, b *setting.DispatchBinding, now time.Time) string {
	return fmt.Sprintf("dispatch:counts:%d:%x:%d", rev, sha256.Sum256([]byte(b.Lane+"\x00"+b.Model)), now.Unix()/3600)
}

var waitBoundaries = [...]int64{25, 50, 100, 200, 500, 1000, 1500, 2000, 3000, 5000, 10000}

var ttftBounds = [...]int64{100, 250, 500, 750, 1000, 1500, 2000, 3000, 5000, 7500, 10000, 15000, 20000, 30000, 45000, 60000, 90000, 120000, 180000, 300000}

func dispatchTimeBucket(kind string, duration time.Duration) string {
	for _, ms := range ttftBounds {
		if duration <= time.Duration(ms)*time.Millisecond {
			return kind + "_" + strconv.FormatInt(ms, 10)
		}
	}
	return kind + "_over"
}

func dispatchStats(client *redis.Client, rule *setting.DispatchRule, wait time.Duration, fields ...string) {
	if client == nil {
		return
	}
	key := dispatchStatsKey(rule.Config.Revision, rule.Binding, time.Now())
	enqueueQuotaWrite(func() {
		ctx, cancel := context.WithTimeout(context.Background(), quotaRedisTimeout)
		defer cancel()
		_, _ = client.Pipelined(ctx, func(p redis.Pipeliner) error {
			for _, field := range fields {
				p.HIncrBy(ctx, key, field, 1)
			}
			if wait > 0 {
				p.HIncrBy(ctx, key, "waited", 1)
				p.HIncrBy(ctx, key, "wait_ms", wait.Milliseconds())
				for _, ms := range waitBoundaries {
					if wait <= time.Duration(ms)*time.Millisecond || ms == 10000 {
						p.HIncrBy(ctx, key, "le_"+strconv.FormatInt(ms, 10), 1)
						break
					}
				}
			}
			p.Expire(ctx, key, 48*time.Hour)
			return nil
		})
	})
}

// Shadow work receives only the prefiltered route list, never the body,
// HTTP connection, credentials belonging to the caller, or a live ticket.
// Shadow and real counters are kept separate, including in a partial rollout.
func (d *Dispatch) ObserveShadow(estimate int, allowed func(*model.Channel) bool) {
	if d == nil || !d.Rule.Shadow {
		return
	}
	client := quotaRedis()
	if client == nil {
		return
	}
	// Build from immutable in-process observations on the request goroutine.
	// Neither cached channels nor status endpoint credentials escape to a worker.
	choices, err := d.prepare(context.Background(), allowed, false)
	if err != nil {
		return
	}
	for i := range choices {
		choices[i].Channel = &model.Channel{Id: choices[i].Channel.Id}
		choices[i].plan.target = quotaTarget{}
	}
	shadow := Dispatch{Rule: d.Rule, Model: d.Model}
	enqueueQuotaWrite(func() {
		ctx, cancel := context.WithTimeout(context.Background(), quotaRedisTimeout)
		defer cancel()
		r, err := shadow.round(ctx, client, choices, nil, estimate, 0)
		if err != nil {
			return
		}
		field := "shadow_preferred"
		if r.winner == nil {
			field = "shadow_busy"
		} else if r.backup {
			field = "shadow_overflow"
		}
		dispatchStats(client, shadow.Rule, 0, field)
	})
}

type DispatchMetrics struct {
	Held      int64 `json:"held"`
	Peak      int64 `json:"peak"`
	RPS       int   `json:"rps"`
	Burst     int   `json:"burst"`
	Remaining int   `json:"remaining"`
	Probing   bool  `json:"probing"`

	Queued     int64        `json:"queued"`
	InFlight   int64        `json:"in_flight"`
	RollingRPM int64        `json:"rolling_rpm"`
	CurrentRPM int64        `json:"current_rpm"`
	Limit      int          `json:"limit"`
	RPM        int          `json:"rpm"`
	Cooldown   int64        `json:"cooldown_until"`
	Rejections int64        `json:"rejections"`
	Pool       *PoolReading `json:"pool,omitempty"`
	ObservedAt int64        `json:"observed_at,omitempty"`
	Paused     bool         `json:"paused"`
	Stale      bool         `json:"stale"`
}
type DispatchReport struct {
	Since  int64                      `json:"since"`
	Pools  map[string]DispatchMetrics `json:"pools"`
	Counts []map[string]int64         `json:"counts"`
}

type dispatchPoolCommands struct {
	active, waiting, held *redis.IntCmd
	previous              *redis.StringCmd
	expired               *redis.IntCmd
	peak                  *redis.StringCmd
	rate                  *redis.StringStringMapCmd
	rpm                   *redis.StringCmd
	state                 *redis.StringStringMapCmd
	snapshot              *redis.StringCmd
	cfg                   *setting.DispatchPool
	target                quotaTarget
	shared                sharedQuotaGroup
}

func DispatchReportFor(parent context.Context, cfg *setting.DispatchConfig) *DispatchReport {
	client := quotaRedis()
	if client == nil || cfg == nil {
		return nil
	}
	now := time.Now()
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	report := &DispatchReport{Since: now.Unix() / 3600 * 3600, Pools: make(map[string]DispatchMetrics), Counts: make([]map[string]int64, len(cfg.Bindings))}
	commands := make([]dispatchPoolCommands, len(cfg.Pools))
	counts := make([]*redis.StringStringMapCmd, len(cfg.Bindings))
	pipeline := client.Pipeline()
	defer pipeline.Close()
	from := "(" + strconv.FormatInt(now.UnixMilli(), 10)
	pipeline.Ping(ctx)
	for i := range cfg.Pools {
		p := &cfg.Pools[i]
		key := sharedScope(p.Name)
		entry := &commands[i]
		entry.cfg = p
		shared, err := sharedChannelLimit(ctx, p.Name, dto.ChannelSettings{})
		if err != nil {
			return nil
		}
		entry.shared = shared
		entry.target = newQuotaTarget(key, shared.members, shared.config)
		if entry.target.key != "" {
			entry.snapshot = pipeline.Get(ctx, entry.target.key)
		}
		entry.held = pipeline.ZCount(ctx, key+":holds", from, "+inf")
		entry.peak = pipeline.HGet(ctx, quotaHourKey(key, now.Unix()/3600), fmt.Sprintf("%d:p", now.Unix()/60))
		if p.MaxRPS > 0 || shared.limit.rps > 0 {
			entry.rate = pipeline.HGetAll(ctx, key+":rate")
		}
		entry.active = pipeline.ZCount(ctx, key+":leases", from, "+inf")
		entry.waiting = pipeline.ZCount(ctx, key+":expires", from, "+inf")
		entry.rpm = pipeline.HGet(ctx, quotaHourKey(key, now.Unix()/3600), fmt.Sprintf("%d:h", now.Unix()/60))
		if cfg.TracksRollingRPM(p.Name) {
			previous := now.Unix()/60 - 1
			entry.previous = pipeline.HGet(ctx, quotaHourKey(key, previous/60), fmt.Sprintf("%d:h", previous))
			entry.expired = pipeline.ZCount(ctx, key+":rolling", strconv.FormatInt(previous*60000, 10), strconv.FormatInt(now.UnixMilli()-60000, 10))
		}
		entry.state = pipeline.HGetAll(ctx, key+":adaptive")
	}
	for i := range cfg.Bindings {
		counts[i] = pipeline.HGetAll(ctx, dispatchStatsKey(cfg.Revision, &cfg.Bindings[i], now))
	}
	cmds, err := pipeline.Exec(ctx)
	if err != nil && err != redis.Nil {
		return nil
	}
	for _, cmd := range cmds {
		if cmd.Err() != nil && cmd.Err() != redis.Nil {
			return nil
		}
	}
	for _, entry := range commands {
		p := entry.cfg
		state := entry.state.Val()
		value := func(key string) int64 { n, _ := strconv.ParseInt(state[key], 10, 64); return n }
		var record quotaRecord
		if entry.snapshot != nil && entry.snapshot.Err() == nil {
			_ = json.Unmarshal([]byte(entry.snapshot.Val()), &record)
		}
		plan := channelCapacityPlan{scopes: []channelLimitScope{{}, entry.shared.limit}, target: entry.target, quota: quotaView{quotaRecord: record.effective(now, entry.target.cfg.Source)}}
		if entry.target.key != "" {
			plan.scopes[1] = effectiveQuotaLimits(plan.scopes[1], entry.target.cfg, plan.quota.quotaRecord)
			plan.scopes[0].pacingRejected = plan.quota.paused(entry.target.cfg)
		}
		plan.guardPool(p, now)
		current, _ := entry.rpm.Int64()
		peak, _ := entry.peak.Int64()
		pool := DispatchMetrics{InFlight: max(0, entry.active.Val()-entry.held.Val()), Held: entry.held.Val(), Peak: peak, Queued: entry.waiting.Val(), CurrentRPM: current,
			Limit: plan.scopes[1].inFlight, RPM: plan.scopes[1].rpm, Paused: plan.scopes[0].pacingRejected, Pool: record.Pool,
			Stale: p.RequireFresh && (record.ObservedAt.IsZero() || now.Sub(record.ObservedAt) >= quotaStaleTolerance)}
		if !record.ObservedAt.IsZero() {
			pool.ObservedAt = record.ObservedAt.Unix()
		}
		if record.Pool != nil {
			pool.ObservedAt = min(pool.ObservedAt, record.Pool.ObservedAt)
			pool.Stale = pool.Stale || !record.Pool.valid(now)
		}
		if entry.previous != nil {
			previous, _ := entry.previous.Int64()
			pool.RollingRPM = current + max(0, previous-entry.expired.Val())
		}
		pool.RPS = plan.scopes[1].rps
		if entry.rate != nil && pool.RPS > 0 {
			pool.Burst = p.Burst
			if pool.Burst == 0 {
				pool.Burst = pool.RPS
			}
			rate := entry.rate.Val()
			remaining, _ := strconv.ParseFloat(rate["tokens"], 64)
			updated, _ := strconv.ParseInt(rate["updated"], 10, 64)
			pool.Remaining = max(0, min(pool.Burst, int(remaining+float64(max(int64(0), now.UnixMilli()-updated))*float64(pool.RPS)/1000))-int(pool.Held))
		}
		pool.Cooldown = (value("until") + 999) / 1000
		pool.Probing = value("until") > 0 && value("until") <= now.UnixMilli()
		pool.Rejections = value("rejections")
		if p.Adaptive {
			pool.Limit = minPositive(pool.Limit, int(value("limit")))
			pool.RPM = minPositive(pool.RPM, int(value("rpm")))
		}
		if pool.Paused || pool.Cooldown > now.Unix() {
			pool.Limit, pool.RPM, pool.RPS, pool.Remaining = 0, 0, 0, 0
		}
		report.Pools[p.Name] = pool
	}
	for i, cmd := range counts {
		m := make(map[string]int64)
		for k, v := range cmd.Val() {
			m[k], _ = strconv.ParseInt(v, 10, 64)
		}
		var sum int64
		if m["waited"] > 0 {
			for _, ms := range waitBoundaries {
				sum += m["le_"+strconv.FormatInt(ms, 10)]
				if sum*100 >= m["waited"]*95 {
					m["p95_upper_ms"] = ms
					break
				}
			}
		}
		if samples := m["ttft_samples"]; samples > 0 {
			for _, kind := range []string{"end", "attempt"} {
				var cumulative int64
				for _, ms := range ttftBounds {
					cumulative += m[kind+"_"+strconv.FormatInt(ms, 10)]
					if cumulative*100 >= samples*95 {
						m[kind+"_p95_ms"] = ms
						break
					}
				}
			}
		}
		report.Counts[i] = m
	}
	return report
}
