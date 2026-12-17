package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
)

type QuotaRuntime struct {
	SharedLimitGroup     string           `json:"shared_limit_group"`
	InFlight             int64            `json:"in_flight"`
	EffectiveMaxInFlight int              `json:"effective_max_in_flight"`
	CurrentRPM           int64            `json:"current_rpm"`
	EffectiveMaxRPM      int              `json:"effective_max_rpm"`
	CurrentTPM           int64            `json:"current_tpm"`
	EffectiveMaxTPM      int              `json:"effective_max_tpm"`
	PacingEnabled        bool             `json:"pacing_enabled"`
	PacingState          QuotaPacingState `json:"pacing_state"`
	UsedPercent          *float64         `json:"used_percent"`
	ResetAt              int64            `json:"reset_at"`
	CooldownUntil        int64            `json:"cooldown_until,omitempty"`
	StatusStale          bool             `json:"status_stale,omitempty"`
	StatusError          string           `json:"status_error,omitempty"`
	FallbackCount24h     int64            `json:"fallback_count_24h"`
	FallbackRate24h      float64          `json:"fallback_rate_24h"`
}

type QuotaFallbackEvent struct {
	Timestamp         int64  `json:"timestamp"`
	Model             string `json:"model"`
	Lane              string `json:"lane"`
	Trigger           string `json:"trigger"`
	TargetChannelID   int    `json:"target_channel_id"`
	TargetChannelName string `json:"target_channel_name"`
	SwitchMS          int    `json:"switch_ms"`
}

type QuotaMonitorBucket struct {
	Label     string `json:"label"`
	Hits      int64  `json:"hits"`
	Fallbacks int64  `json:"fallbacks"`
}

type QuotaMonitorReason struct {
	Key   string  `json:"key"`
	Count int64   `json:"count"`
	Pct   float64 `json:"pct"`
}

type CapacityWaitStats struct {
	Total      int64   `json:"total"`
	Admitted   int64   `json:"admitted"`
	TimedOut   int64   `json:"timed_out"`
	Canceled   int64   `json:"canceled"`
	Full       int64   `json:"full"`
	Rejected   int64   `json:"rejected"`
	AverageMS  int64   `json:"average_ms"`
	P95MS      int64   `json:"p95_ms"`
	SuccessPct float64 `json:"success_pct"`
}

// Sparse minute counters share the admission history and its retention.
// Duration buckets are upper bounds, in the same 25ms steps as the poll.
func recordCapacityWait(id int, elapsed time.Duration, err error) {
	metric := "q_ok"
	switch {
	case errors.Is(err, errQueueFull):
		metric = "q_full"
	case errors.Is(err, context.Canceled):
		metric = "q_cancel"
	case errors.Is(err, context.DeadlineExceeded):
		metric = "q_timeout"
	case err != nil:
		metric = "q_reject"
	}
	key := channelScope(id)
	minute := time.Now().Unix() / 60
	counts := map[string]int64{metric: 1}
	if metric != "q_full" {
		ms := min(capacityWaitBudget.Milliseconds(), elapsed.Milliseconds())
		counts["q_ms"] = ms
		counts[fmt.Sprintf("q_p%d", (ms+capacityPoll.Milliseconds()-1)/capacityPoll.Milliseconds())] = 1
	}
	local := func() {
		channelLimits.mu.Lock()
		defer channelLimits.mu.Unlock()
		state := channelLimits.scopes[key]
		if state == nil {
			state = &localChannelLimit{leases: make(map[string]time.Time)}
			channelLimits.scopes[key] = state
		}
		sample := state.minute(minute)
		for k, v := range counts {
			sample.addWait(k, v)
		}
	}
	client := quotaRedis()
	if client == nil || !enqueueQuotaWrite(func() {
		ctx, cancel := context.WithTimeout(context.Background(), quotaRedisTimeout)
		defer cancel()
		hour := quotaHourKey(key, minute/60)
		_, e := client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
			for k, v := range counts {
				pipe.HIncrBy(ctx, hour, fmt.Sprintf("%d:%s", minute, k), v)
			}
			pipe.ExpireAt(ctx, hour, time.Unix((minute/60+169)*3600, 0))
			return nil
		})
		if e != nil {
			local()
		}
	}) {
		local()
	}
}

func (m *quotaMinute) addWait(k string, v int64) {
	if m.wait == nil {
		m.wait = make(map[string]int64)
	}
	m.wait[k] += v
}

func (m quotaMinute) waitStats() CapacityWaitStats {
	w := m.wait
	r := CapacityWaitStats{Admitted: w["q_ok"], TimedOut: w["q_timeout"], Canceled: w["q_cancel"], Full: w["q_full"], Rejected: w["q_reject"]}
	r.Total = r.Admitted + r.TimedOut + r.Canceled + r.Rejected
	if r.Total > 0 {
		r.SuccessPct = quotaPercentage(r.Admitted, r.Total)
		r.AverageMS = w["q_ms"] / r.Total
		var n int64
		for i := int64(0); i <= int64(capacityWaitBudget/capacityPoll); i++ {
			n += w[fmt.Sprintf("q_p%d", i)]
			if n*100 >= r.Total*95 {
				r.P95MS = i * capacityPoll.Milliseconds()
				break
			}
		}
	}
	return r
}

type QuotaMonitor struct {
	TierMetrics      map[string]int64     `json:"tier_metrics,omitempty"`
	Pressure         float64              `json:"window_pressure,omitempty"`
	Wait             CapacityWaitStats    `json:"wait"`
	ChannelID        int                  `json:"channel_id"`
	ChannelName      string               `json:"channel_name"`
	SharedLimitGroup string               `json:"shared_limit_group"`
	Range            string               `json:"range"`
	Runtime          QuotaRuntime         `json:"runtime"`
	PeakInFlight     int64                `json:"peak_in_flight"`
	P95InFlight      int64                `json:"p95_in_flight"`
	P95RPM           int64                `json:"p95_rpm"`
	PeakRPM          int64                `json:"peak_rpm"`
	P95TPM           int64                `json:"p95_tpm"`
	PeakTPM          int64                `json:"peak_tpm"`
	FallbackTotal    int64                `json:"fallback_total"`
	FallbackRatePct  float64              `json:"fallback_rate_pct"`
	Buckets          []QuotaMonitorBucket `json:"buckets"`
	Reasons          []QuotaMonitorReason `json:"reasons"`
	RecentEvents     []QuotaFallbackEvent `json:"recent_events"`
}

var quotaFallbackReasons = [...]string{CapacityRPM, CapacityConcurrency, CapacityTPM, CapacityQuotaPacing, CapacityUpstream429, CapacityModelCooldown}

type quotaMinute struct {
	wait                     map[string]int64
	hits, tokens, peakFlight int64
	fallbacks                [len(quotaFallbackReasons)]int64
}

func (m quotaMinute) fallbackTotal() int64 {
	var total int64
	for _, count := range m.fallbacks {
		total += count
	}
	return total
}

func (s *localChannelLimit) minute(minute int64) *quotaMinute {
	if s.minutes == nil {
		s.minutes = make(map[int64]*quotaMinute)
	}
	if s.minutes[minute] == nil {
		s.minutes[minute] = &quotaMinute{}
	}
	return s.minutes[minute]
}

func (store *channelLimitStore) clean(now time.Time) {
	if now.Before(store.sweep) {
		return
	}
	cutoff := now.Add(-quotaStoreTTL)
	for key, scope := range store.scopes {
		for id, deadline := range scope.leases {
			if !deadline.After(now) {
				delete(scope.leases, id)
			}
		}
		for minute := range scope.minutes {
			if minute < cutoff.Unix()/60 {
				delete(scope.minutes, minute)
			}
		}
		if len(scope.minutes) == 0 && len(scope.leases) == 0 && scope.updated.Before(cutoff) && scope.cooldownUntil <= now.Unix() {
			delete(store.scopes, key)
		}
	}
	store.sweep = now.Add(time.Hour)
}

func quotaHourKey(scope string, hour int64) string {
	return fmt.Sprintf("%s:hour:%d", scope, hour)
}

type QuotaFallbackSource struct {
	ChannelID        int
	SharedLimitGroup string
	Trigger          string
}

var quotaWrites = make(chan func(), 1024)
var quotaWriterOnce sync.Once

func enqueueQuotaWrite(write func()) bool {
	quotaWriterOnce.Do(func() {
		go func() {
			for job := range quotaWrites {
				job()
				diagnosticWork.Done()
			}
		}()
	})
	diagnosticWork.Add(1)
	select {
	case quotaWrites <- write:
		return true
	default:
		diagnosticWork.Done()
		return false
	}
}

// observeChannel dispatches only the detailed monitor for channels without
// limits, a shared pool, quota pacing or cooldown. No send decision depends
// on this write. Use the existing bounded FIFO and its captured client, never
// the request or a mutable global. Backpressure falls back to inline work.
func observeChannel(client *redis.Client, scope channelLimitScope, ttl time.Duration, estimate int) *ChannelReservation {
	ready := make(chan struct{})
	var recorded *ChannelReservation
	start := func() {
		defer close(ready)
		var err error
		scopes := []channelLimitScope{scope}
		id := common.GenerateRequestID()
		recorded, err = redisChannelAdmission(context.Background(), client, scopes, id, ttl, estimate)
		if err != nil {
			recorded, _ = channelLimits.admission(scopes, id, ttl, estimate, time.Time{})
		}
	}
	// Leave room for release and reconciliation as well as quota updates.
	if len(quotaWrites) >= cap(quotaWrites)/4 || !enqueueQuotaWrite(start) {
		return nil
	}
	after := func(fn func()) {
		if !enqueueQuotaWrite(fn) {
			<-ready
			fn()
		}
	}
	return &ChannelReservation{
		release:   sync.OnceFunc(func() { after(func() { recorded.Release() }) }),
		reconcile: func(n int) { after(func() { recorded.ReconcileTPM(n) }) },
	}
}

func (r *ChannelReservation) ObserveQuotaHeaders(headers http.Header) {
	if r == nil || r.quota.key == "" || r.quota.cfg.Source != dto.QuotaSourceResponseHeader {
		return
	}
	snapshot := quotaSnapshotFromHeaders(r.quota.cfg, headers)
	if !snapshot.valid() {
		return
	}
	target, now := r.quota, time.Now()
	write := func() { publishQuota(context.Background(), target, snapshot, now) }
	if quotaRedis() == nil || !enqueueQuotaWrite(write) {
		write()
	}
}

func RecordQuotaFallbacks(sources []QuotaFallbackSource, modelName, lane string, target *model.Channel) {
	if len(sources) == 0 || target == nil {
		return
	}
	now := time.Now()
	type update struct {
		key    string
		event  QuotaFallbackEvent
		reason int
	}
	updates := make([]update, 0, len(sources)*2)
	seen := make(map[string]bool)
	for _, source := range sources {
		if source.ChannelID == target.Id {
			continue
		}
		reason := -1
		for i, key := range quotaFallbackReasons {
			if key == source.Trigger {
				reason = i
				break
			}
		}
		if reason < 0 {
			continue
		}
		event := QuotaFallbackEvent{
			Timestamp: now.Unix(), Model: modelName, Lane: model.NormalizeChannelLane(lane),
			Trigger: source.Trigger, TargetChannelID: target.Id, TargetChannelName: target.Name,
		}
		key := channelScope(source.ChannelID)
		if !seen[key] {
			seen[key] = true
			updates = append(updates, update{key, event, reason})
		}
		group := strings.TrimSpace(source.SharedLimitGroup)
		if group != "" && group != strings.TrimSpace(target.GetSetting().SharedLimitGroup) {
			key = sharedScope(group)
			if !seen[key] {
				seen[key] = true
				updates = append(updates, update{key, event, reason})
			}
		}
	}
	if len(updates) == 0 {
		return
	}
	minute := now.Unix() / 60
	local := func() {
		channelLimits.mu.Lock()
		defer channelLimits.mu.Unlock()
		channelLimits.clean(now)
		for _, change := range updates {
			scope := channelLimits.scopes[change.key]
			if scope == nil {
				scope = &localChannelLimit{leases: make(map[string]time.Time)}
				channelLimits.scopes[change.key] = scope
			}
			scope.minute(minute).fallbacks[change.reason]++
			if len(scope.events) == 100 {
				copy(scope.events, scope.events[1:])
				scope.events = scope.events[:99]
			}
			scope.events = append(scope.events, change.event)
		}
	}
	client := quotaRedis()
	if client == nil || !enqueueQuotaWrite(func() {
		ctx, cancel := context.WithTimeout(context.Background(), quotaRedisTimeout)
		defer cancel()
		_, err := client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
			for _, change := range updates {
				hourKey := quotaHourKey(change.key, minute/60)
				pipe.HIncrBy(ctx, hourKey, fmt.Sprintf("%d:f%d", minute, change.reason), 1)
				pipe.HIncrBy(ctx, hourKey, "fallbacks", 1)
				pipe.ExpireAt(ctx, hourKey, time.Unix((minute/60+169)*3600, 0))
				raw, _ := json.Marshal(change.event)
				eventKey := change.key + ":events"
				pipe.LPush(ctx, eventKey, raw)
				pipe.LTrim(ctx, eventKey, 0, 99)
				pipe.Expire(ctx, eventKey, quotaStoreTTL)
			}
			return nil
		})
		if err != nil {
			local()
		}
	}) {
		local()
	}
}

type quotaHistory struct {
	flight               int64
	cooldownUntil        int64
	minutes              map[int64]quotaMinute
	events               []QuotaFallbackEvent
	hits24h, fallback24h int64
}

func quotaHistoryFor(ctx context.Context, key string, now time.Time, hours int, detailed bool) quotaHistory {
	history := quotaHistory{minutes: make(map[int64]quotaMinute)}
	minute := now.Unix() / 60
	first24Minute := minute - 24*60 + 1
	first24Hour := first24Minute / 60
	firstDetailHour := minute/60 - int64(hours) + 1
	firstHour := min(first24Hour, firstDetailHour)
	if client := quotaRedis(); client != nil {
		readCtx, cancel := context.WithTimeout(ctx, quotaRedisTimeout)
		var flight *redis.IntCmd
		var cooldown *redis.StringCmd
		var events *redis.StringSliceCmd
		summaries := make(map[int64]*redis.SliceCmd)
		details := make(map[int64]*redis.StringStringMapCmd)
		_, err := client.Pipelined(readCtx, func(pipe redis.Pipeliner) error {
			flight = pipe.ZCount(readCtx, key+":leases", fmt.Sprintf("(%d", now.UnixMilli()), "+inf")
			for hour := firstHour; hour <= minute/60; hour++ {
				hourKey := quotaHourKey(key, hour)
				if detailed && hour >= firstDetailHour || hour == first24Hour && first24Minute%60 != 0 {
					details[hour] = pipe.HGetAll(readCtx, hourKey)
				} else if hour == minute/60 {
					summaries[hour] = pipe.HMGet(readCtx, hourKey, "hits", "fallbacks", fmt.Sprintf("%d:h", minute), fmt.Sprintf("%d:t", minute))
				} else {
					summaries[hour] = pipe.HMGet(readCtx, hourKey, "hits", "fallbacks")
				}
			}
			if detailed {
				events = pipe.LRange(readCtx, key+":events", 0, 99)
			}
			cooldown = pipe.Get(readCtx, key+":cooldown")
			return nil
		})
		cancel()
		if err == nil || err == redis.Nil {
			history.flight = flight.Val()
			history.cooldownUntil, _ = cooldown.Int64()
			for hour, summary := range summaries {
				values := summary.Val()
				if hour >= first24Hour {
					history.hits24h += redisCounter(values[0])
					history.fallback24h += redisCounter(values[1])
				}
				if len(values) == 4 {
					history.minutes[minute] = quotaMinute{hits: redisCounter(values[2]), tokens: redisCounter(values[3])}
				}
			}
			for hour, detail := range details {
				fields := detail.Val()
				partial := hour == first24Hour && first24Minute%60 != 0
				if hour >= first24Hour && !partial {
					history.hits24h += redisCounter(fields["hits"])
					history.fallback24h += redisCounter(fields["fallbacks"])
				}
				for field, value := range fields {
					slot, metric, ok := strings.Cut(field, ":")
					if !ok {
						continue
					}
					m, parseErr := strconv.ParseInt(slot, 10, 64)
					if parseErr != nil {
						continue
					}
					count := redisCounter(value)
					if partial && m >= first24Minute {
						if metric == "h" {
							history.hits24h += count
						} else if quotaFallbackMetricIndex(metric) >= 0 {
							history.fallback24h += count
						}
					}
					if detailed && m/60 >= firstDetailHour || m == minute {
						history.addMetric(m, metric, count)
					}
				}
			}
			if events != nil {
				for _, raw := range events.Val() {
					var event QuotaFallbackEvent
					if json.Unmarshal([]byte(raw), &event) == nil {
						history.events = append(history.events, event)
					}
				}
			}
		}
	}
	// Add the telemetry collected locally during a Redis outage.
	channelLimits.mu.Lock()
	defer channelLimits.mu.Unlock()
	if state := channelLimits.scopes[key]; state != nil {
		history.cooldownUntil = max(history.cooldownUntil, state.cooldownUntil)
		for _, deadline := range state.leases {
			if deadline.After(now) {
				history.flight++
			}
		}
		for m, sample := range state.minutes {
			if m >= first24Minute && m <= minute {
				history.hits24h += sample.hits
				history.fallback24h += sample.fallbackTotal()
			}
			if m == minute || detailed && m/60 >= firstDetailHour {
				current := history.minutes[m]
				for k, v := range sample.wait {
					current.addWait(k, v)
				}
				current.hits += sample.hits
				current.tokens += sample.tokens
				current.peakFlight = max(current.peakFlight, sample.peakFlight)
				for i, count := range sample.fallbacks {
					current.fallbacks[i] += count
				}
				history.minutes[m] = current
			}
		}
		if detailed {
			for i := len(state.events) - 1; i >= 0; i-- {
				event := state.events[i]
				if now.Unix()-event.Timestamp <= int64(quotaStoreTTL/time.Second) {
					history.events = append(history.events, event)
				}
			}
		}
	}
	if history.cooldownUntil <= now.Unix() {
		history.cooldownUntil = 0
	}
	return history
}

func redisCounter(value interface{}) int64 {
	raw, _ := value.(string)
	count, _ := strconv.ParseInt(raw, 10, 64)
	return count
}

func (h *quotaHistory) addMetric(minute int64, metric string, count int64) {
	sample := h.minutes[minute]
	switch metric {
	case "h":
		sample.hits = count
	case "t":
		sample.tokens = count
	case "p":
		sample.peakFlight = count
	default:
		if strings.HasPrefix(metric, "q_") || strings.HasPrefix(metric, "tier") {
			sample.addWait(metric, count)
		} else if i := quotaFallbackMetricIndex(metric); i >= 0 {
			sample.fallbacks[i] = count
		}
	}
	h.minutes[minute] = sample
}

func quotaFallbackMetricIndex(metric string) int {
	if index, ok := strings.CutPrefix(metric, "f"); ok {
		if i, err := strconv.Atoi(index); err == nil && i >= 0 && i < len(quotaFallbackReasons) {
			return i
		}
	}
	return -1
}

func quotaPercentage(count, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(count) * 100 / float64(total)
}

// Live counters come from the shared scope when a channel belongs to one.
// Historical fallback statistics still belong to the channel being inspected.
func (plan channelCapacityPlan) runtimeHistory(ctx context.Context, now time.Time, channelHistory quotaHistory) quotaHistory {
	if plan.group == "" {
		return channelHistory
	}
	history := quotaHistoryFor(ctx, sharedScope(plan.group), now, 24, false)
	history.hits24h = channelHistory.hits24h
	history.fallback24h = channelHistory.fallback24h
	history.cooldownUntil = channelHistory.cooldownUntil
	return history
}

func (plan channelCapacityPlan) runtime(now time.Time, history quotaHistory) QuotaRuntime {
	sample := history.minutes[now.Unix()/60]
	result := QuotaRuntime{
		SharedLimitGroup: plan.group, InFlight: history.flight,
		CurrentRPM: sample.hits, CurrentTPM: sample.tokens,
		PacingEnabled: plan.target.key != "", PacingState: plan.quota.State,
		UsedPercent: plan.quota.UsedPercent, ResetAt: plan.quota.ResetAt,
		CooldownUntil: history.cooldownUntil, StatusStale: plan.quota.statusStale, StatusError: plan.quota.statusError,
		FallbackCount24h: history.fallback24h,
		FallbackRate24h:  quotaPercentage(history.fallback24h, history.hits24h+history.fallback24h),
	}
	for _, scope := range plan.scopes {
		result.EffectiveMaxInFlight = minPositive(result.EffectiveMaxInFlight, scope.inFlight)
		result.EffectiveMaxRPM = minPositive(result.EffectiveMaxRPM, scope.rpm)
	}
	return result
}

func ChannelQuotaRuntime(ctx context.Context, channel *model.Channel) *QuotaRuntime {
	plan, err := channelCapacity(ctx, channel.Id, channel.GetSetting(), channel.GetOtherSettings().QuotaPacing)
	if err != nil || len(plan.scopes) == 0 {
		return nil
	}
	now := time.Now()
	history := quotaHistoryFor(ctx, channelScope(channel.Id), now, 24, false)
	runtime := plan.runtime(now, plan.runtimeHistory(ctx, now, history))
	return &runtime
}

func ChannelQuotaMonitor(ctx context.Context, channel *model.Channel, period string) (QuotaMonitor, error) {
	plan, err := channelCapacity(ctx, channel.Id, channel.GetSetting(), channel.GetOtherSettings().QuotaPacing)
	if err != nil {
		return QuotaMonitor{}, err
	}
	hours, width := 24, int64(60)
	switch period {
	case "1h":
		hours, width = 1, 5
	case "7d":
		hours = 168
	}
	now := time.Now()
	minute := now.Unix() / 60
	// Read the extra hour that can contain the earliest five-minute bucket.
	readHours := hours
	if width == 5 {
		readHours++
	}
	history := quotaHistoryFor(ctx, channelScope(channel.Id), now, readHours, true)
	count := int64(hours) * 60 / width
	start := minute/width*width - (count-1)*width
	monitor := QuotaMonitor{
		ChannelID: channel.Id, ChannelName: channel.Name, SharedLimitGroup: plan.group, Range: period,
		Runtime: plan.runtime(now, plan.runtimeHistory(ctx, now, history)), Buckets: make([]QuotaMonitorBucket, count),
		Reasons: make([]QuotaMonitorReason, 0, len(quotaFallbackReasons)), RecentEvents: []QuotaFallbackEvent{},
	}
	for i := range monitor.Buckets {
		layout := "15"
		if width == 5 {
			layout = "15:04"
		} else if hours > 24 {
			layout = "01-02 15"
		}
		monitor.Buckets[i].Label = time.Unix((start+int64(i)*width)*60, 0).UTC().Format(layout)
	}
	var waits quotaMinute
	var flight, rpm, tpm []int64
	var hits int64
	var reasons [len(quotaFallbackReasons)]int64
	for m, sample := range history.minutes {
		if m < start || m > minute {
			continue
		}
		bucket := &monitor.Buckets[(m-start)/width]
		for k, v := range sample.wait {
			waits.addWait(k, v)
		}
		bucket.Hits += sample.hits
		bucket.Fallbacks += sample.fallbackTotal()
		hits += sample.hits
		monitor.FallbackTotal += sample.fallbackTotal()
		for i, count := range sample.fallbacks {
			reasons[i] += count
		}
		if sample.hits > 0 {
			flight = append(flight, sample.peakFlight)
			rpm = append(rpm, sample.hits)
			tpm = append(tpm, sample.tokens)
		}
	}
	monitor.Wait = waits.waitStats()
	monitor.Pressure = windowPressure(plan.quota.Windows, now)
	for k, v := range waits.wait {
		if strings.HasPrefix(k, "tier") {
			if monitor.TierMetrics == nil {
				monitor.TierMetrics = map[string]int64{}
			}
			monitor.TierMetrics[k] = v
		}
	}
	monitor.P95InFlight, monitor.PeakInFlight = quotaPercentile(flight)
	monitor.P95RPM, monitor.PeakRPM = quotaPercentile(rpm)
	monitor.P95TPM, monitor.PeakTPM = quotaPercentile(tpm)
	monitor.FallbackRatePct = quotaPercentage(monitor.FallbackTotal, hits+monitor.FallbackTotal)
	for i, key := range quotaFallbackReasons {
		if (key == CapacityTPM || key == CapacityModelCooldown) && reasons[i] == 0 {
			continue
		}
		monitor.Reasons = append(monitor.Reasons, QuotaMonitorReason{
			Key: key, Count: reasons[i], Pct: quotaPercentage(reasons[i], monitor.FallbackTotal),
		})
	}
	sort.SliceStable(history.events, func(i, j int) bool { return history.events[i].Timestamp > history.events[j].Timestamp })
	for _, event := range history.events {
		if event.Timestamp >= start*60 && len(monitor.RecentEvents) < 100 {
			monitor.RecentEvents = append(monitor.RecentEvents, event)
		}
	}
	return monitor, nil
}

func quotaPercentile(samples []int64) (p95, peak int64) {
	if len(samples) == 0 {
		return 0, 0
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	return samples[(95*len(samples)+99)/100-1], samples[len(samples)-1]
}
