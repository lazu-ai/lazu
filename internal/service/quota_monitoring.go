package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service/alerting"
	"github.com/lazu-ai/lazu/internal/setting"
)

const quotaPauseTolerance = 10 * time.Minute

type quotaAlertState struct {
	fingerprint string
	nextUpdate  time.Time
}

// An empty fingerprint means recovery. Unknown readings do not call update.
// Periodic reports let the alert manager deliver retries and its own reminders.
func (state *quotaAlertState) update(fingerprint string, now time.Time) bool {
	if state.fingerprint == fingerprint && now.Before(state.nextUpdate) {
		return false
	}
	interval := time.Minute
	if fingerprint == "" {
		// Retry recovery if delivery or the Redis update failed.
		interval = quotaStaleTolerance
	}
	*state = quotaAlertState{fingerprint: fingerprint, nextUpdate: now.Add(interval)}
	return true
}

type quotaAlertUpdate struct {
	incident alerting.Incident
	recovery string
}

func (entry *quotaCacheEntry) alertUpdates(target quotaTarget, now time.Time) []quotaAlertUpdate {
	view := entry.view(target.cfg, now)
	label := target.scopeLabel
	if len(target.channels) > 0 {
		label = fmt.Sprintf("channel #%d", target.channels[0])
		if strings.HasPrefix(target.scopeLabel, "group:") {
			label = "the shared quota group for " + label
		}
	}
	var updates []quotaAlertUpdate
	if target.cfg.Source == dto.QuotaSourceStatusURL {
		key := "quota_status_stale:" + target.scopeLabel
		if view.statusStale && entry.staleAlert.update(view.statusError, now) {
			updates = append(updates, quotaAlertUpdate{incident: alerting.Incident{
				Key: key, Fingerprint: view.statusError, Priority: alerting.PriorityHigh,
				Message: fmt.Sprintf("Quota status is stale for %s (%s). Check the status source and effective capacity before restoring traffic.", label, view.statusError),
			}})
		} else if !view.statusStale && view.statusError == "" && !view.ObservedAt.IsZero() && entry.staleAlert.update("", now) {
			updates = append(updates, quotaAlertUpdate{incident: alerting.Incident{Key: key}, recovery: "Quota status recovered for " + label})
		}
	}
	if view.ObservedAt.IsZero() {
		return updates
	}
	key := "quota_paused:" + target.scopeLabel
	if view.paused(target.cfg) {
		since := view.ObservedAt
		if view.PausedSince != nil {
			since = *view.PausedSince
		}
		if now.Sub(since) >= quotaPauseTolerance && entry.pausedAlert.update("paused", now) {
			updates = append(updates, quotaAlertUpdate{incident: alerting.Incident{
				Key: key, Fingerprint: "paused", Priority: alerting.PriorityMaintenance,
				Message: "Quota pacing has paused " + label + " for at least 10 minutes. Traffic can use eligible fallback channels.",
			}})
		}
	} else if !view.AwaitingCapacity && entry.pausedAlert.update("", now) {
		updates = append(updates, quotaAlertUpdate{incident: alerting.Incident{Key: key}, recovery: "Quota pacing resumed for " + label})
	}
	return updates
}

// Sweep configured targets so idle routes can refresh and raise quota alerts.
func RunQuotaMonitoring(ctx context.Context) {
	ticker := time.NewTicker(quotaRefreshDebounce)
	defer ticker.Stop()
	var pressure dispatchAlertSweep
	for {
		pressure.observe(ctx, time.Now())
		if err := monitorQuotaTargets(ctx); err != nil && ctx.Err() == nil {
			common.SysError("quota monitoring could not load channel settings")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func monitorQuotaTargets(ctx context.Context) error {
	rows := model.CachedChannelSettings()
	if rows == nil {
		db := model.CoreDB()
		if db == nil {
			return errors.New("channel storage unavailable")
		}
		if err := db.WithContext(ctx).Select("id", "status", "setting", "settings").
			Where("status = ?", common.ChannelStatusEnabled).Find(&rows).Error; err != nil {
			return err
		}
	}
	seenGroups := make(map[string]string)
	var loadErr error
	for _, row := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if row.Status != common.ChannelStatusEnabled {
			continue
		}
		settings, other, err := row.ReadRoutingSettings()
		if err != nil {
			loadErr = err
			continue
		}
		cfg := other.QuotaPacing
		if cfg == nil || !cfg.Enabled {
			continue
		}
		group := strings.TrimSpace(settings.SharedLimitGroup)
		if source, seen := seenGroups[group]; group != "" && seen && (activeDispatchPool(group) == nil || source == cfg.StatusURL) {
			continue
		}
		plan, err := channelCapacity(ctx, row.Id, settings, cfg)
		if err != nil {
			loadErr = err
			continue
		}
		if _, seen := seenGroups[group]; group == "" || !seen {
			queueQuotaAlerts(plan.target, time.Now())
			seenGroups[group] = plan.target.cfg.StatusURL
		}
		if plan.member.key != "" {
			queueQuotaAlerts(plan.member, time.Now())
		}
	}
	return loadErr
}

var quotaAlertSlots = make(chan struct{}, 8)

func queueQuotaAlerts(target quotaTarget, now time.Time) {
	select {
	case quotaAlertSlots <- struct{}{}:
	default:
		return
	}
	quotaCache.Lock()
	entry := quotaCache.entries[target.key]
	var updates []quotaAlertUpdate
	if !entry.alerting {
		updates = entry.alertUpdates(target, now)
		entry.alerting = len(updates) > 0
		quotaCache.entries[target.key] = entry
	}
	quotaCache.Unlock()
	if len(updates) == 0 {
		<-quotaAlertSlots
		return
	}
	common.SafeGo("quota-alert", func() {
		defer func() {
			quotaCache.Lock()
			entry := quotaCache.entries[target.key]
			entry.alerting = false
			quotaCache.entries[target.key] = entry
			quotaCache.Unlock()
			<-quotaAlertSlots
		}()
		for _, update := range updates {
			update.deliver()
		}
	})
}

// Reuse the quota sweep and the existing incident manager. One pipeline
// samples only opted-in pools. A single rejection or an unreadable sample
// must not trigger an incident or report a recovery.
type dispatchAlertSweep struct {
	next   time.Time
	states map[string]quotaAlertState
}

func (s *dispatchAlertSweep) observe(ctx context.Context, now time.Time) {
	cfg, client := setting.CurrentDispatch(), quotaRedis()
	if cfg == nil || client == nil || now.Before(s.next) {
		return
	}
	s.next = now.Add(30 * time.Second)
	samples := make(map[string]*redis.StringCmd)
	pipe := client.Pipeline()
	defer pipe.Close()
	for _, p := range cfg.Pools {
		if cfg.ActivePool(p.Name) != nil && !p.Drain {
			samples[p.Name] = pipe.HGet(ctx, sharedScope(p.Name)+":adaptive", "pressure_since")
		}
	}
	if len(samples) == 0 {
		s.states = nil
		return
	}
	limit, cancel := context.WithTimeout(ctx, quotaRedisTimeout)
	defer cancel()
	if _, err := pipe.Exec(limit); err != nil && !errors.Is(err, redis.Nil) {
		return
	}
	next := make(map[string]quotaAlertState, len(samples))
	for name, cmd := range samples {
		state := s.states[name]
		since, err := cmd.Int64()
		if errors.Is(err, redis.Nil) {
			since = 0
		}
		if err == nil || errors.Is(err, redis.Nil) {
			if update, ok := dispatchAlert(&state, name, since, now); ok {
				select {
				case quotaAlertSlots <- struct{}{}:
					common.SafeGo("dispatch-alert", func() {
						defer func() { <-quotaAlertSlots }()
						update.deliver()
					})
				default:
					state = s.states[name]
				}
			}
		}
		next[name] = state
	}
	s.states = next
}

func dispatchAlert(state *quotaAlertState, name string, since int64, now time.Time) (quotaAlertUpdate, bool) {
	event := alerting.Incident{Key: "dispatch_pressure:" + sharedScope(name), Priority: alerting.PriorityHigh}
	if since > 0 {
		if now.Sub(time.UnixMilli(since)) < 2*time.Minute || !state.update("sustained", now) {
			return quotaAlertUpdate{}, false
		}
		event.Fingerprint = "sustained"
		event.Message = fmt.Sprintf("Shared pool %q has been cooling down or capacity-limited for two minutes. Check upstream rejections, queue timeouts and independent routes.", name)
		return quotaAlertUpdate{incident: event}, true
	}
	if !state.update("", now) {
		return quotaAlertUpdate{}, false
	}
	return quotaAlertUpdate{incident: event, recovery: fmt.Sprintf("Shared pool %q has recovered from upstream overload.", name)}, true
}

func (update quotaAlertUpdate) deliver() {
	if update.recovery != "" {
		alerting.Resolve(update.incident.Key, update.recovery)
	} else {
		alerting.Report(update.incident)
	}
}
