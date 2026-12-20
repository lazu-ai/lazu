package model

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	streamMetricsMigration = "telemetry_stream_metrics_v49"
	streamMetricsPrefill   = "telemetry_stream_metrics_prefill_v49"
	// streamSpeedRebuild records how far RebuildStreamSpeeds got.
	streamSpeedRebuild = "telemetry_stream_speed_rebuild_v1"
)

// RebuildStreamSpeeds recomputes the stored first-token and speed summaries
// from retained outcomes after the speed measurement changed. It runs next to
// current writers, leaves request counts alone and resumes after an
// interruption.
func RebuildStreamSpeeds(ctx context.Context, telemetry *gorm.DB) error {
	if telemetry == nil || telemetry.Dialector.Name() != "postgres" {
		return errors.New("stream speed rebuild needs the PostgreSQL Telemetry database")
	}
	release, err := acquireMigrationLock(telemetry, schemaVersionLog)
	if err != nil {
		return err
	}
	defer release()
	return rebuildStreamMetrics(schema33Session(ctx, telemetry), true, streamSpeedRebuild)
}

// PrefillSchema49 runs with schema 48 writers. The new columns are nullable:
// NULL identifies summaries replaced by an old writer, "" an empty histogram.
func PrefillSchema49(ctx context.Context, telemetry *gorm.DB) error {
	if telemetry == nil || telemetry.Dialector.Name() != "postgres" {
		return errors.New("schema 49 prefill needs the PostgreSQL Telemetry database")
	}
	release, err := acquireMigrationLock(telemetry, schemaVersionLog)
	if err != nil {
		return err
	}
	defer release()
	db := schema33Session(ctx, telemetry)
	var done bool
	if err := db.Raw("SELECT EXISTS (SELECT 1 FROM schema_versions WHERE scope = ?)", streamMetricsMigration).Scan(&done).Error; err != nil || done {
		return err
	}
	// Do not hold one table's exclusive lock while waiting for another.
	for _, ddl := range []string{
		"ALTER TABLE dashboard_usage_hourly_totals ADD COLUMN IF NOT EXISTS output_tps_buckets text",
		"ALTER TABLE route_health_hourly ADD COLUMN IF NOT EXISTS speed_hist text",
		// A direct upgrade from 48 runs the current speed SQL before AutoMigrate.
		"ALTER TABLE logs ADD COLUMN IF NOT EXISTS ro_reasoning_kind text",
		"ALTER TABLE channel_probe_result ADD COLUMN IF NOT EXISTS output_span_ms bigint, ADD COLUMN IF NOT EXISTS reasoning_kind text",
	} {
		if err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SET LOCAL lock_timeout = '1s'").Error; err != nil {
				return err
			}
			return tx.Exec(ddl).Error
		}); err != nil {
			return fmt.Errorf("schema 49: %s: %w", ddl, err)
		}
	}
	return rebuildStreamMetrics(db, true, streamMetricsPrefill)
}

// AutoMigrate also adds the columns on upgrades without an online prefill.
func migrateStreamMetrics(db *gorm.DB) error {
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	return runOneTimeMigration(db, streamMetricsMigration, func() error {
		return rebuildStreamMetrics(schema33Session(context.Background(), db), false, streamMetricsPrefill)
	})
}

// Version is the exclusive Unix hour committed with the last batch. AppliedAt
// stays at the start of the first pass so a restart cannot hide late writes.
func rebuildStreamMetrics(db *gorm.DB, online bool, scope string) error {
	now := time.Now().UTC()
	end := now.Truncate(time.Hour).Add(time.Hour)
	floor := end.AddDate(0, 0, -RoutingOutcomeRetentionDays)
	healthFloor := end.Add(-routeHealthRetention)
	if online {
		end = now.Add(-schema33ClosedHourLag).Truncate(time.Hour)
	}
	var progress SchemaVersion
	if err := db.Where("scope = ?", scope).Limit(1).Find(&progress).Error; err != nil {
		return err
	}
	var first struct{ Hour *int64 }
	if err := db.Model(&RouteHealthHourly{}).Select("MIN(hour) AS hour").Scan(&first).Error; err != nil {
		return err
	}
	healthStart := end
	if first.Hour != nil {
		healthStart = time.Unix(max(*first.Hour, healthFloor.Unix()), 0).UTC()
	}
	legacy := db.Migrator().HasTable("routing_outcome_legacy")
	batch := func(start, until time.Time) error {
		return withoutJIT(db, func(tx *gorm.DB) error {
			if online {
				if err := tx.Exec("SET LOCAL lock_timeout = '1s'").Error; err != nil {
					return err
				}
			}
			if healthStart.Before(until) {
				from := start
				if healthStart.After(from) {
					from = healthStart
				}
				if err := rebuildStreamHealth(tx, from, until, online); err != nil {
					return err
				}
			}
			if err := rebuildDashboardTTFTRange(tx, start, until, legacy, true); err != nil {
				return err
			}
			if !online {
				return nil
			}
			progress.Version = int(until.Unix() / 3600)
			return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "scope"}}, DoUpdates: clause.AssignmentColumns([]string{"version"})}).Create(&progress).Error
		})
	}

	start := healthStart
	if progress.Scope == "" {
		progress = SchemaVersion{Scope: scope, AppliedAt: now}
		oldest, found, err := dashboardTTFTOldestOutcome(db)
		if err != nil {
			return err
		}
		if found && oldest.Before(start) {
			start = oldest
		}
	} else {
		start = time.Unix(int64(progress.Version)*3600, 0).UTC()
		if !online {
			// Every incoming outcome updates the global hourly total, even
			// when an old writer merges into an already populated histogram.
			// A NULL dashboard column alone may predate retained outcomes.
			// The old health worker replaces whole rows, leaving speed NULL.
			var changed []int64
			if err := db.Raw(`SELECT bucket_hour FROM dashboard_usage_hourly_totals
				WHERE scope_user_id = 0 AND bucket_hour >= ? AND bucket_hour < ?
				AND updated_at >= ? AND (outcome_count > 0 OR output_tps_buckets IS NULL)
				UNION SELECT hour FROM route_health_hourly
				WHERE hour >= ? AND hour < ? AND speed_hist IS NULL ORDER BY 1`,
				floor.Unix(), start.Unix(), progress.AppliedAt, healthFloor.Unix(), start.Unix()).Scan(&changed).Error; err != nil {
				return err
			}
			for _, hour := range changed {
				at := time.Unix(hour, 0).UTC()
				if err := batch(at, at.Add(time.Hour)); err != nil {
					return fmt.Errorf("schema 49: changed hour %s: %w", at, err)
				}
			}
		}
	}
	if start.Before(floor) {
		start = floor
	}
	for start.Before(end) {
		until := start.Add(dashboardTTFTRebuildSpan)
		if until.After(end) {
			until = end
		}
		if err := batch(start, until); err != nil {
			return fmt.Errorf("schema 49: stream metrics from %s: %w", start, err)
		}
		start = until
	}
	return nil
}

func rebuildStreamHealth(tx *gorm.DB, from, until time.Time, online bool) error {
	rows, err := computeHealthInterval(tx, from, until)
	if err != nil {
		return err
	}
	if !online {
		return storeRouteHealthHours(tx.Statement.Context, tx, from.Unix(), until.Unix(), rows)
	}
	// The old binary still reads output_tokens and decode_ms. Replacing
	// its rows would zero both. Leave counts and the worker watermark alone.
	if len(rows) == 0 {
		return nil
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "hour"}, {Name: "model_name"}, {Name: "lane"}, {Name: "channel_id"}, {Name: "kind"}},
		DoUpdates: clause.AssignmentColumns([]string{"ttft_hist", "speed_hist", "interrupted", "streamed"}),
	}).CreateInBatches(rows, 500).Error
}
