package model

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// Preserve the existing independent policies when final routing facts move
// into logs. Permanent finance, rollups and event receipts are never cleaned
// by these detail-retention functions.
const (
	RoutingDecisionRetentionDays = 90
	RoutingAttemptRetentionDays  = 90
	RoutingOutcomeRetentionDays  = 365
	ChannelProbeRetentionDays    = 30
)

func effectiveTelemetryLogRetentionDays(days int) int {
	if days <= 0 || int64(days) > int64((1<<63-1)/(24*time.Hour)) {
		return 0
	}
	if days < MinimumLogRetentionDays {
		return MinimumLogRetentionDays
	}
	return days
}

// ExpireRequestLogDetails removes the original log reader's data without
// erasing a co-located routing outcome that still has its own valid lifetime.
// Only keys and routing JSON remain in a hidden LogTypeUnknown carrier.
func ExpireRequestLogDetails(ctx context.Context, cutoff time.Time) (int64, error) {
	db := TelemetryDB()
	if db == nil || cutoff.IsZero() {
		return 0, nil
	}
	if db.Dialector.Name() != "postgres" {
		result := db.WithContext(ctx).Where("created_at < ?", cutoff.Unix()).Delete(&Log{})
		return result.RowsAffected, result.Error
	}
	return expireRequestLogDetailsTx(db.WithContext(ctx), cutoff)
}

// logRequestTSCeiling bounds a retention cutoff by the request_ts partition
// key (with a one-day buffer for clock skew) so PostgreSQL prunes newer
// monthly partitions while still visiting logs_undated via IS NULL.
func logRequestTSCeiling(cutoffUnix int64) int64 {
	return (cutoffUnix + 86400) * 1000
}

func expireRequestLogDetailsTx(tx *gorm.DB, cutoff time.Time) (int64, error) {
	return expireRequestLogDetailsTableTx(tx, "logs", cutoff)
}

func expireRequestLogDetailsTableTx(tx *gorm.DB, table string, cutoff time.Time) (int64, error) {
	parsed, err := schema.Parse(&Log{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		return 0, err
	}
	// Routing facts, JSON and typed columns alike, outlive request details;
	// expireTelemetryFactsTx retires them on their own schedule.
	protected := routingFactColumnSet()
	for _, column := range []string{"id", "public_id", "request_ts", "request_id", "created_at"} {
		protected[column] = true
	}
	updates := make(map[string]interface{}, len(parsed.Fields))
	zero := reflect.ValueOf(Log{})
	for _, field := range parsed.Fields {
		if field.DBName == "" || protected[field.DBName] {
			continue
		}
		// The pre-partition archive stopped gaining columns at schema 24;
		// clear only what it has, or one later Log field fails all retention.
		if table != "logs" && !tx.Migrator().HasColumn(table, field.DBName) {
			continue
		}
		value, _ := field.ValueOf(tx.Statement.Context, zero)
		updates[field.DBName] = value
	}
	// New media carriers keep only temporary diagnostic metadata. Expiry
	// removes its marker too, so a delayed patch or snapshot cannot revive it.
	const expiryBatchSize = 2000
	predicate := "(request_ts IS NULL OR request_ts < ?) AND created_at < ? AND (type <> ? OR (" + provisionalLogTargetSQL("other") + "))"
	args := []any{logRequestTSCeiling(cutoff.Unix()), cutoff.Unix(), LogTypeUnknown}
	// A TID query operates on one heap. Reading one bounded set from a
	// leaf keeps large expiry passes from holding every affected row lock
	// at once or scanning the parent again to reach each batch.
	var tables []string
	if err := tx.Raw(`SELECT c.relname FROM pg_partition_tree(to_regclass(?)) p
		JOIN pg_class c ON c.oid = p.relid WHERE p.isleaf`, table).Scan(&tables).Error; err != nil {
		return 0, err
	}
	if len(tables) == 0 {
		tables = []string{table}
	}
	var affected int64
	for _, child := range tables {
		if month, err := time.Parse("200601", strings.TrimPrefix(child, table+"_")); err == nil && month.UnixMilli() >= logRequestTSCeiling(cutoff.Unix()) {
			continue
		}
		for {
			page := tx.Session(&gorm.Session{}).Table(child).Select("ctid").Where(predicate, args...).Limit(expiryBatchSize)
			result := tx.Session(&gorm.Session{}).Model(&Log{}).Table(child).
				Where("ctid = ANY(ARRAY(?))", page).Where(predicate, args...).Updates(updates)
			affected += result.RowsAffected
			if result.Error != nil {
				return affected, result.Error
			}
			if result.RowsAffected < expiryBatchSize {
				break
			}
		}
	}
	return affected, nil
}

func expireTelemetryFactsTx(tx *gorm.DB, now time.Time, logRetentionDays int) error {
	logTables := []string{"logs"}
	if tx.Migrator().HasTable("logs_unpartitioned_v24") {
		logTables = append(logTables, "logs_unpartitioned_v24")
	}
	if days := effectiveTelemetryLogRetentionDays(logRetentionDays); days > 0 {
		for _, table := range logTables {
			if _, err := expireRequestLogDetailsTableTx(tx, table, now.Add(-time.Duration(days)*24*time.Hour)); err != nil {
				return err
			}
		}
	}
	for _, fact := range []struct {
		column, jsonTime, legacyTable, legacyTime string
		layout                                    routingFactLayout
		timeColumn                                string
		days                                      int
	}{
		{"routing_decision_json", "decision_at", "routing_decision_legacy", "decision_at", routingDecisionLayout(), "rd_decision_at", RoutingDecisionRetentionDays},
		{"routing_outcome_json", "outcome_at", "routing_outcome_legacy", "outcome_at", routingOutcomeLayout(), "ro_outcome_at", RoutingOutcomeRetentionDays},
	} {
		cutoff := now.UTC().Add(-time.Duration(fact.days) * 24 * time.Hour)
		// A fact retires by its own time, which for media may be later than
		// admission; the JSON copy and every typed column go together.
		cleared := map[string]interface{}{fact.column: ""}
		for _, field := range fact.layout.fields {
			cleared[field.column] = gorm.Expr("NULL")
		}
		cutoffUnix := cutoff.Unix()
		cutoffTSCeiling := logRequestTSCeiling(cutoffUnix)
		if err := tx.Model(&Log{}).Table("logs").
			Where("(request_ts IS NULL OR request_ts < ?) AND "+fact.layout.marker+" IS NOT NULL AND ("+fact.timeColumn+" < ? OR ("+fact.timeColumn+" IS NULL AND created_at < ?))",
				cutoffTSCeiling, cutoff, cutoffUnix).
			UpdateColumns(cleared).Error; err != nil {
			return err
		}
		// The pre-partition copy has no typed columns and no post-cutover facts.
		for _, table := range logTables[1:] {
			condition := "(request_ts IS NULL OR request_ts < ?) AND NULLIF(" + fact.column + ",'') IS NOT NULL AND COALESCE((NULLIF(" + fact.column + ",'')::jsonb ->> '" + fact.jsonTime + "')::timestamptz, to_timestamp(created_at)) < ?"
			if err := tx.Model(&Log{}).Table(table).Where(condition, cutoffTSCeiling, cutoff).UpdateColumn(fact.column, "").Error; err != nil {
				return err
			}
		}
		const legacyBatchSize = 5000
		for {
			page := tx.Session(&gorm.Session{}).Table(fact.legacyTable).Select("ctid").
				Where(fact.legacyTime+" < ?", cutoff).Limit(legacyBatchSize)
			result := tx.Session(&gorm.Session{}).Table(fact.legacyTable).
				Where("ctid = ANY(ARRAY(?))", page).Delete(map[string]interface{}{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected < legacyBatchSize {
				break
			}
		}
	}
	if days := effectiveTelemetryLogRetentionDays(logRetentionDays); days > 0 {
		// No read contract needs the stable request/public identity after its
		// final retained fact expires. Receipts keep redelivery idempotence.
		detailCutoffUnix := now.Add(-time.Duration(days) * 24 * time.Hour).Unix()
		detailCutoffTSCeiling := logRequestTSCeiling(detailCutoffUnix)
		for _, table := range logTables {
			if err := tx.Table(table).
				Where("(request_ts IS NULL OR request_ts < ?) AND created_at < ? AND type = ? AND NULLIF(routing_decision_json,'') IS NULL AND NULLIF(routing_outcome_json,'') IS NULL",
					detailCutoffTSCeiling, detailCutoffUnix, LogTypeUnknown).
				Delete(map[string]interface{}{}).Error; err != nil {
				return err
			}
		}
	}
	for _, fact := range []struct {
		table, timestamp string
		days             int
	}{
		{"routing_attempt_outcome", "outcome_at", RoutingAttemptRetentionDays},
		{"channel_probe_result", "probed_at", ChannelProbeRetentionDays},
	} {
		for _, table := range []string{fact.table, fact.table + "_unpartitioned_v24"} {
			if table != fact.table && !tx.Migrator().HasTable(table) {
				continue
			}
			if err := tx.Table(table).Where(fact.timestamp+" < ?", now.UTC().Add(-time.Duration(fact.days)*24*time.Hour)).Delete(map[string]interface{}{}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
