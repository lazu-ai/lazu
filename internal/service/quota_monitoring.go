package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service/alerting"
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
				Message: fmt.Sprintf("Quota status is stale for %s (%s). Routing is using manual limits.", label, view.statusError),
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
	for {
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
	seenGroups := make(map[string]bool)
	var loadErr error
	for _, row := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if row.Status != common.ChannelStatusEnabled {
			continue
		}
		cfg := row.GetOtherSettings().QuotaPacing
		if cfg == nil || !cfg.Enabled {
			continue
		}
		setting := row.GetSetting()
		group := strings.TrimSpace(setting.SharedLimitGroup)
		if group != "" && seenGroups[group] {
			continue
		}
		plan, err := channelCapacity(ctx, row.Id, setting, cfg)
		if err != nil {
			loadErr = err
			continue
		}
		seenGroups[group] = true
		queueQuotaAlerts(plan.target, time.Now())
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
			if update.recovery != "" {
				alerting.Resolve(update.incident.Key, update.recovery)
			} else {
				alerting.Report(update.incident)
			}
		}
	})
}
