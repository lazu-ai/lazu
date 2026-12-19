package model

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const usageExportPrefillMarker = "telemetry_usage_exports_prefill_v48"

var usageExportLogIndexes = []logListIndex{
	{name: "idx_logs_client_page", columns: "COALESCE(client_framework,''), created_at, id"},
	{name: "idx_logs_export_page", columns: "created_at, id", predicate: exportableLogSQL},
	{name: "logs_late_created", columns: "created_at DESC, id DESC", predicate: logDateExceptionSQL},
}

func ensureUsageExportIndexes(db *gorm.DB, online bool) error {
	for _, index := range usageExportLogIndexes {
		if err := ensurePartitionedLogIndex(db, index, online); err != nil {
			return fmt.Errorf("schema 48: index %s: %w", index.name, err)
		}
	}
	// The smaller slice table is not partitioned but also has live writers.
	return ensureRelationIndex(db, "dashboard_usage_hourly_slices", logListIndex{name: "idx_usage_slice_client", columns: "client, bucket_hour"}, online)
}

// Recompute whole refund buckets. A late refund can share a key with a
// prefilled row, so skipping conflicts loses it and adding would count twice.
func backfillUsageRefunds(db *gorm.DB, from int64) error {
	return db.Exec(`INSERT INTO dashboard_usage_hourly_slices
 (bucket_hour,log_type,project_id,user_id,token_id,channel_id,model_name,client,log_group,username,token_name,
 request_count,amount_microusd,prompt_tokens,completion_tokens,last_used_at)
 SELECT created_at-created_at%3600,log_type,project_id,user_id,token_id,channel_id,
 LEFT(model_name,191),LEFT(client,64),LEFT(log_group,64),LEFT(username,191),LEFT(token_name,191),
 COUNT(*),COALESCE(SUM(amount_microusd),0),COALESCE(SUM(prompt_tokens),0),COALESCE(SUM(completion_tokens),0),MAX(created_at)
 FROM (SELECT `+usageSliceDimensions+`,created_at,amount_microusd,prompt_tokens,completion_tokens
 FROM logs WHERE type=6 AND created_at >= ? AND created_at <= ?) AS refunds
 GROUP BY 1,2,3,4,5,6,7,8,9,10,11 ON CONFLICT (`+strings.Join(usageSliceKeyColumns, ",")+`) DO UPDATE SET
 request_count=EXCLUDED.request_count,amount_microusd=EXCLUDED.amount_microusd,
 prompt_tokens=EXCLUDED.prompt_tokens,completion_tokens=EXCLUDED.completion_tokens,
 last_used_at=EXCLUDED.last_used_at`, from, time.Now().Unix()).Error
}

// PrefillSchema48 runs outside a transaction while the prior release
// serves traffic. Publish the start time only after every step succeeds.
func PrefillSchema48(ctx context.Context, telemetry *gorm.DB) error {
	if telemetry == nil || telemetry.Dialector.Name() != "postgres" {
		return errors.New("schema 48 prefill needs the PostgreSQL Telemetry database")
	}
	db := schema33Session(ctx, telemetry)
	started := time.Now().UTC()
	if err := ensureUsageExportIndexes(db, true); err != nil {
		return err
	}
	if err := backfillUsageRefunds(db, 1); err != nil {
		return err
	}
	return db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "scope"}}, DoUpdates: clause.AssignmentColumns([]string{"version", "applied_at"})}).Create(&SchemaVersion{Scope: usageExportPrefillMarker, Version: 1, AppliedAt: started}).Error
}

func migrateUsageExports(db *gorm.DB) error {
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	return runOneTimeMigration(db, "usage_exports_v48", func() error {
		if err := ensureUsageExportIndexes(db, false); err != nil {
			return err
		}
		var marker SchemaVersion
		if err := db.Where("scope = ?", usageExportPrefillMarker).Limit(1).Find(&marker).Error; err != nil {
			return err
		}
		from := int64(1)
		if !marker.AppliedAt.IsZero() {
			from = max(from, dashboardRollupHour(marker.AppliedAt.Unix()-secondsInDay))
		}
		return backfillUsageRefunds(db, from)
	})
}
