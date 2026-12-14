package model

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// One row also records coverage for an empty hour. These are operator-only
// diagnostics, never samples in the availability or latency populations.
type routeHealthDiagnostic struct {
	Hour     int64 `gorm:"primaryKey;autoIncrement:false"`
	Checked  int64
	Rejected []ChannelHealthRejectedRow `gorm:"serializer:json;type:text"`
	Probes   []probeSegment             `gorm:"serializer:json;type:text"`
}

type probeSegment struct {
	ChannelHealthProbeStreak `gorm:"embedded"`
	HasSuccess               int
}

// Split [from,to) into exact raw edges, covered hours and contiguous gaps.
// The open hour always comes from raw evidence, even with a stopped worker.
func diagnosticSegments(ctx context.Context, from, to time.Time, column string, visit func(time.Time, time.Time, *routeHealthDiagnostic) error) error {
	db := channelHealthDB()
	first := from.UTC().Truncate(time.Hour)
	if first.Before(from) {
		first = first.Add(time.Hour)
	}
	last := time.Now().UTC().Truncate(time.Hour)
	if !to.IsZero() && to.Before(last) {
		last = to.UTC().Truncate(time.Hour)
	}
	if !routingFactsAreViews(db) || !first.Before(last) {
		return visit(from, to, nil)
	}
	state, found, err := loadRouteHealthRollupState(ctx, db)
	if err != nil {
		return err
	}
	if !found || time.Since(time.UnixMilli(state.RefreshedAtMs)) > routeHealthStaleAfter {
		return visit(from, to, nil)
	}
	var hours []routeHealthDiagnostic
	if err := db.WithContext(ctx).Select("hour", column).Where("checked >= 0 AND hour >= ? AND hour < ?", first.Unix(), last.Unix()).Order("hour").Find(&hours).Error; err != nil {
		return err
	}
	cursor := from
	for i := range hours {
		h := time.Unix(hours[i].Hour, 0).UTC()
		if cursor.Before(h) {
			if err := visit(cursor, h, nil); err != nil {
				return err
			}
		}
		if err := visit(h, h.Add(time.Hour), &hours[i]); err != nil {
			return err
		}
		cursor = h.Add(time.Hour)
	}
	if to.IsZero() || cursor.Before(to) {
		return visit(cursor, to, nil)
	}
	return nil
}

func QueryChannelHealthRejectedContext(ctx context.Context, from, to time.Time) ([]ChannelHealthRejectedRow, error) {
	var out []ChannelHealthRejectedRow
	positions := make(map[ChannelHealthRejectedRow]int)
	err := diagnosticSegments(ctx, from, to, "rejected", func(a, b time.Time, h *routeHealthDiagnostic) error {
		var rows []ChannelHealthRejectedRow
		if h != nil {
			rows = h.Rejected
		} else {
			var err error
			rows, err = rawHealthRejected(ctx, a, b)
			if err != nil {
				return err
			}
		}
		for _, r := range rows {
			key := r
			key.Count = 0
			if i, ok := positions[key]; ok {
				out[i].Count += r.Count
			} else {
				positions[key] = len(out)
				out = append(out, r)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func QueryChannelHealthProbeStreaksContext(ctx context.Context, since time.Time) ([]ChannelHealthProbeStreak, error) {
	var out []ChannelHealthProbeStreak
	positions := map[string]int{}
	err := diagnosticSegments(ctx, since, time.Time{}, "probes", func(a, b time.Time, h *routeHealthDiagnostic) error {
		var rows []probeSegment
		if h != nil {
			rows = h.Probes
		} else {
			var err error
			rows, err = rawProbeStreaks(ctx, a, b)
			if err != nil {
				return err
			}
		}
		for _, r := range rows {
			key := ChannelHealthCellKey(r.ModelName, r.Lane, r.ChannelID)
			i, ok := positions[key]
			if !ok {
				positions[key] = len(out)
				out = append(out, r.ChannelHealthProbeStreak)
				continue
			}
			if r.HasSuccess == 0 {
				r.ConsecutiveFailures += out[i].ConsecutiveFailures
			}
			out[i] = r.ChannelHealthProbeStreak
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func storeDiagnostic(ctx context.Context, db *gorm.DB, h int64, now time.Time) error {
	start := time.Unix(h, 0).UTC()
	end := start.Add(time.Hour)
	probes, err := rawProbeStreaks(ctx, start, end)
	if err != nil {
		return err
	}
	rejected, err := rawHealthRejected(ctx, start, end)
	if err != nil {
		return err
	}
	row := routeHealthDiagnostic{Hour: h, Checked: now.UnixMilli(), Rejected: rejected, Probes: probes}
	return db.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error
}
