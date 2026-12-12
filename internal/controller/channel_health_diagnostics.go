package controller

import (
	"context"
	"sort"
	"time"

	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service/alerting"
)

type channelHealthRejection struct {
	Code  string `json:"error_code"`
	Count int64  `json:"count"`
}

type channelHealthDegradedSource struct {
	ChannelID           int    `json:"channel_id"`
	ChannelName         string `json:"channel_name"`
	Role                string `json:"role"`
	LastError           string `json:"last_error,omitempty"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
}

func channelHealthRejectionTop(counts map[string]int64) []channelHealthRejection {
	result := make([]channelHealthRejection, 0, len(counts))
	for code, count := range counts {
		result = append(result, channelHealthRejection{Code: code, Count: count})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Count != result[j].Count {
			return result[i].Count > result[j].Count
		}
		return result[i].Code < result[j].Code
	})
	if len(result) > 5 {
		result = result[:5]
	}
	return result
}

func attachChannelHealthRejections(rows []channelHealthLaneView, rejected []model.ChannelHealthRejectedRow, catalog map[string]bool) []channelHealthLaneView {
	result := append([]channelHealthLaneView(nil), rows...)
	cells := map[string]map[string]int64{}
	for _, r := range rejected {
		name, _ := channelHealthCatalogName(catalog, r.ModelName)
		key := model.ChannelHealthCellKey(name, r.Lane, r.ChannelID)
		if cells[key] == nil {
			cells[key] = map[string]int64{}
		}
		cells[key][r.ErrorCode] += r.Count
	}
	for i := range result {
		row := &result[i]
		row.Sources = append([]channelHealthSourceView(nil), row.Sources...)
		totals := map[string]int64{}
		seen := map[int]bool{}
		for _, source := range row.Sources {
			seen[source.ChannelID] = true
		}
		// A removed channel may have only rejections and no health evidence.
		for _, r := range rejected {
			name, _ := channelHealthCatalogName(catalog, r.ModelName)
			if name != row.ModelName || model.NormalizeChannelLane(r.Lane) != row.LaneSlug {
				continue
			}
			totals[r.ErrorCode] += r.Count
			if !seen[r.ChannelID] {
				row.Sources = append(row.Sources, channelHealthSourceView{ChannelID: r.ChannelID, Status: publicStatusUnknown, Source: channelHealthSourceNone, Disabled: true, excludedFromCurrent: true})
				seen[r.ChannelID] = true
			}
		}
		row.RejectedCount = 0
		for _, count := range totals {
			row.RejectedCount += count
		}
		row.RejectedTop = channelHealthRejectionTop(totals)
		for j := range row.Sources {
			source := &row.Sources[j]
			counts := cells[model.ChannelHealthCellKey(row.ModelName, row.LaneSlug, source.ChannelID)]
			source.RejectedCount = 0
			for _, count := range counts {
				source.RejectedCount += count
			}
			source.RejectedTop = channelHealthRejectionTop(counts)
		}
	}
	return result
}

func attachChannelHealthProbeStreaks(rows []channelHealthLaneView, streaks []model.ChannelHealthProbeStreak, catalog map[string]bool) {
	cells := map[string]model.ChannelHealthProbeStreak{}
	for _, streak := range streaks {
		name, _ := channelHealthCatalogName(catalog, streak.ModelName)
		key := model.ChannelHealthCellKey(name, streak.Lane, streak.ChannelID)
		if old, ok := cells[key]; !ok || streak.ConsecutiveFailures > old.ConsecutiveFailures {
			cells[key] = streak
		}
	}
	for i := range rows {
		row := &rows[i]
		for j := range row.Sources {
			source := &row.Sources[j]
			if streak, ok := cells[model.ChannelHealthCellKey(row.ModelName, row.LaneSlug, source.ChannelID)]; ok {
				source.ProbeConsecutiveFailures = streak.ConsecutiveFailures
				if streak.LastError != "" || source.ConsecutiveFailures == 0 {
					source.LastError = streak.LastError
				}
				source.probeObserved = true
				if source.ProbeConsecutiveFailures >= 3 {
					source.Status = publicStatusOutage
				}
			}
		}
		setChannelHealthRedundancy(row)
	}
}

func setChannelHealthRedundancy(row *channelHealthLaneView) {
	row.DegradedSources = nil
	for _, source := range row.Sources {
		if source.Disabled || source.excludedFromCurrent {
			continue
		}
		role := model.NormalizeAbilityRole(source.Role)
		failures := source.ProbeConsecutiveFailures
		degraded := role == model.AbilityRoleBackup && failures >= 3
		if role == model.AbilityRolePrimary && row.FallbackActive && (source.Retreating || source.ConsecutiveFailures > 0) {
			degraded = true
			if source.ConsecutiveFailures > failures {
				failures = source.ConsecutiveFailures
			}
		}
		if degraded {
			row.DegradedSources = append(row.DegradedSources, channelHealthDegradedSource{source.ChannelID, source.ChannelName, role, source.LastError, failures})
		}
	}
	row.RedundancyDegraded = len(row.DegradedSources) > 0
}

// This runs independently of availability rollups after a sweep. A rollup
// failure must not prevent standby failure reporting or recovery.
func evaluateChannelHealthStandbyAlerts(ctx context.Context, now time.Time) error {
	grid, err := model.LoadChannelHealthGridContext(ctx)
	if err != nil {
		return err
	}
	states, err := model.LoadRouteHealthStates()
	if err != nil {
		return err
	}
	streaks, err := model.QueryChannelHealthProbeStreaksContext(ctx, now.Add(-30*24*time.Hour))
	if err != nil {
		return err
	}
	breaker := map[string]model.RouteHealthState{}
	for _, state := range states {
		breaker[model.RouteHealthCacheKey(state.ModelName, state.Lane, state.ChannelId)] = state
	}
	// Use routed names for incident identities, so aliases cannot hide a failure.
	rows := foldChannelHealth(channelHealthFoldInput{grid: grid, breaker: breaker, now: now, since: now.Add(-24 * time.Hour), bucketSeconds: 3600})
	attachChannelHealthProbeStreaks(rows, streaks, nil)
	for _, row := range rows {
		degraded := map[int]channelHealthDegradedSource{}
		for _, source := range row.DegradedSources {
			degraded[source.ChannelID] = source
		}
		serving, _ := electChannelHealthServingSources(row.Sources)
		var servingID int
		for _, source := range serving {
			if source.ConsecutiveFailures == 0 && source.ProbeConsecutiveFailures == 0 && source.probeObserved {
				servingID = source.ChannelID
				break
			}
		}
		for _, source := range row.Sources {
			if source.Disabled || model.NormalizeAbilityRole(source.Role) == model.AbilityRoleInventory {
				continue
			}
			d, bad := degraded[source.ChannelID]
			alerting.ObserveStandby(alerting.StandbyObservation{
				Model: row.ModelName, Lane: row.LaneSlug, ChannelID: source.ChannelID, ChannelName: source.ChannelName,
				Role: model.NormalizeAbilityRole(source.Role), Degraded: bad, Recovered: source.probeObserved && source.ProbeConsecutiveFailures == 0 && source.ConsecutiveFailures == 0 && !source.Retreating,
				ConsecutiveFailures: d.ConsecutiveFailures, Error: d.LastError, ServingChannelID: servingID,
			})
		}
	}
	return nil
}
