package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Schema 42 finishes the lane rename schema 41 began. Schema 41 moved the
// routing configuration to the names stable and agent; every record written
// before it kept the names the two lanes had then. Schema 42 rewrites those
// records (request logs, routing outcomes, probes, hourly rollups, audit and
// job snapshots), renames agent_session_models' request column, and from
// then on nothing reads or accepts the earlier names.
//
// This file is the only place that still spells them. It can go once the
// upgrade floor passes schema 42.

const (
	retiredLaneNamesCore      = "retired_lane_names_core_v42"
	retiredLaneNamesTelemetry = "retired_lane_names_telemetry_v42"
	// retiredLanesPrefilled records a finished prefill; its applied_at is
	// when that prefill started.
	retiredLanesPrefilled = "retired_lane_names_prefill_v42"
	retiredLaneBatch      = 10000
	// retiredLanePrefillMargin reaches back from the prefill's start for
	// rows written late, as a routing outcome is.
	retiredLanePrefillMargin = 24 * time.Hour
)

// retiredLaneSQL lists the stored names schema 42 rewrites.
const retiredLaneSQL = "('direct','cheap','eco')"

func retiredLaneMatch(column string) string {
	return fmt.Sprintf("LOWER(TRIM(%s)) IN %s", column, retiredLaneSQL)
}

func retiredLaneTarget(column string) string {
	return fmt.Sprintf("CASE LOWER(TRIM(%s)) WHEN 'direct' THEN 'stable' ELSE 'agent' END", column)
}

// laneOfRetired returns the current name for a stored one.
func laneOfRetired(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "direct":
		return ChannelLaneStable
	case "cheap", "eco":
		return ChannelLaneAgent
	default:
		return name
	}
}

func canonicalLaneSQL(column string) string {
	return fmt.Sprintf("CASE LOWER(TRIM(%s)) WHEN 'direct' THEN 'stable' WHEN 'cheap' THEN 'agent' WHEN 'eco' THEN 'agent' ELSE %s END", column, column)
}

// retiredLaneColumns are the Telemetry columns whose rows carry a lane and
// whose keys do not include it, so each row can be renamed in place. A
// table's columns are renamed in one pass, so no row is written twice.
// since names, for a lane column no index serves, the indexed time column
// that bounds the stopped step after a prefill.
var retiredLaneColumns = []struct {
	table   string
	columns []string
	since   map[string]string
}{
	{"logs", []string{"group", "ro_final_group"}, map[string]string{"ro_final_group": "ro_outcome_at"}},
	{"routing_attempt_outcome", []string{"final_group"}, nil},
	{"routing_outcome_legacy", []string{"final_group"}, nil},
	{"routing_outcome", []string{"final_group"}, nil},
	{"channel_probe_result", []string{"lane"}, nil},
}

// retiredLanePass says how renameRetiredLaneColumns finds its rows.
type retiredLanePass struct {
	// online walks each partition in short batches.
	online bool
	// prefilledAt, when set, is the start of a finished prefill: every row
	// written before it is already renamed and the previous release writes
	// only the current names, so the stopped step matches exact names
	// through the lane indexes instead of scanning every row.
	prefilledAt *time.Time
}

// PrefillSchema42 renames the Telemetry records online, a batch at a time,
// while the previous release keeps serving: it already writes the current
// names and reads both. The schema step then finds little or nothing left.
func PrefillSchema42(ctx context.Context, telemetry *gorm.DB) error {
	if telemetry == nil || telemetry.Dialector.Name() != "postgres" {
		return errors.New("schema 42 prefill needs the PostgreSQL Telemetry database")
	}
	db := schema33Session(ctx, telemetry)
	started := time.Now().UTC()
	if err := db.AutoMigrate(&SchemaVersion{}); err != nil {
		return err
	}
	if err := renameRetiredTelemetryLanes(db, retiredLanePass{online: true}); err != nil {
		return err
	}
	// The planner still counts the old names until autovacuum catches up,
	// and would scan every row for them in the stopped step.
	for _, target := range retiredLaneColumns {
		relations, err := retiredLaneRelations(db, target.table)
		if err != nil {
			return err
		}
		for _, relation := range relations {
			if err := db.Exec("ANALYZE " + relation).Error; err != nil {
				return fmt.Errorf("schema 42: analyze %s: %w", relation, err)
			}
		}
	}
	// Keep the first finished prefill's start: the earliest bound is safe.
	return db.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&SchemaVersion{Scope: retiredLanesPrefilled, Version: 1, AppliedAt: started}).Error
}

// migrateSchema42Telemetry is the stopped-writer step.
func migrateSchema42Telemetry(db *gorm.DB) error {
	return runOneTimeMigration(db, retiredLaneNamesTelemetry, func() error {
		session := schema33Session(context.Background(), db)
		pass := retiredLanePass{}
		var prefilled SchemaVersion
		err := session.Where("scope = ?", retiredLanesPrefilled).First(&prefilled).Error
		switch {
		case err == nil:
			bound := prefilled.AppliedAt.Add(-retiredLanePrefillMargin)
			pass.prefilledAt = &bound
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}
		return renameRetiredTelemetryLanes(session, pass)
	})
}

// migrateSchema42Core rewrites the lane names kept inside audit, settlement
// and media job snapshots, and drops the health snapshot table schema 31
// retired in Telemetry but left behind in Core.
func migrateSchema42Core(db *gorm.DB) error {
	return runOneTimeMigration(db, retiredLaneNamesCore, func() error {
		for _, target := range []struct{ table, column string }{
			{"token_audit_logs", "before_state"},
			{"token_audit_logs", "after_state"},
			{"admin_audit_logs", "diff_summary"},
			{"settlement_failures", "metadata"},
			{"media_jobs", "request_snapshot"},
			{"media_jobs", "cost_snapshot"},
		} {
			if err := renameRetiredLanesInJSON(db, target.table, target.column); err != nil {
				return fmt.Errorf("schema 42: %s.%s: %w", target.table, target.column, err)
			}
		}
		return db.Exec("DROP TABLE IF EXISTS channel_health_materialized_snapshot").Error
	})
}

// renameAgentSessionRequestColumn moves the per-model agent request count
// to its current column name before AutoMigrate would add an empty one.
func renameAgentSessionRequestColumn(db *gorm.DB) error {
	migrator := db.Migrator()
	if !migrator.HasTable(&AgentSessionModel{}) || !migrator.HasColumn("agent_session_models", "eco_requests") {
		return nil
	}
	if !migrator.HasColumn("agent_session_models", "agent_requests") {
		return db.Exec("ALTER TABLE agent_session_models RENAME COLUMN eco_requests TO agent_requests").Error
	}
	if err := db.Exec("UPDATE agent_session_models SET agent_requests = agent_requests + eco_requests WHERE eco_requests <> 0").Error; err != nil {
		return err
	}
	return db.Exec("ALTER TABLE agent_session_models DROP COLUMN eco_requests").Error
}

func renameRetiredTelemetryLanes(db *gorm.DB, pass retiredLanePass) error {
	for _, target := range retiredLaneColumns {
		if err := renameRetiredLaneColumns(db, target.table, target.columns, target.since, pass); err != nil {
			return fmt.Errorf("schema 42: %s: %w", target.table, err)
		}
	}
	if db.Migrator().HasTable("telemetry_abilities") {
		// A projection of Core's routes, refreshed from Core; Core already
		// stores the current names.
		if err := db.Exec(`DELETE FROM telemetry_abilities WHERE ` + retiredLaneMatch(`"group"`)).Error; err != nil {
			return fmt.Errorf("schema 42: telemetry_abilities: %w", err)
		}
	}
	if err := renameRetiredRouteHealthLanes(db); err != nil {
		return fmt.Errorf("schema 42: route_health_hourly: %w", err)
	}
	if err := renameRetiredUsageSliceLanes(db); err != nil {
		return fmt.Errorf("schema 42: dashboard_usage_hourly_slices: %w", err)
	}
	return nil
}

// renameRetiredLaneColumns renames the lane values in a table's columns.
// Online it walks each PostgreSQL partition in short batches; offline it is
// one statement per partition.
func renameRetiredLaneColumns(db *gorm.DB, table string, columns []string, since map[string]string, pass retiredLanePass) error {
	relations, err := retiredLaneRelations(db, table)
	if err != nil || len(relations) == 0 {
		return err
	}
	var sets, matches []string
	var args []interface{}
	for _, column := range columns {
		if !db.Migrator().HasColumn(table, column) {
			continue
		}
		quoted := `"` + column + `"`
		sets = append(sets, fmt.Sprintf("%s = CASE WHEN %s THEN %s ELSE %s END", quoted, retiredLaneMatch(quoted), retiredLaneTarget(quoted), quoted))
		if pass.prefilledAt == nil {
			matches = append(matches, retiredLaneMatch(quoted))
			continue
		}
		match := quoted + " IN " + retiredLaneSQL
		if at := since[column]; at != "" {
			match = fmt.Sprintf(`(%s AND "%s" >= ?)`, match, at)
			args = append(args, *pass.prefilledAt)
		}
		matches = append(matches, match)
	}
	if len(sets) == 0 {
		return nil
	}
	set, match := strings.Join(sets, ", "), "("+strings.Join(matches, " OR ")+")"
	for _, relation := range relations {
		if !pass.online || db.Dialector.Name() != "postgres" {
			if err := db.Exec(fmt.Sprintf(`UPDATE %s SET %s WHERE %s`, relation, set, match), args...).Error; err != nil {
				return err
			}
			continue
		}
		for {
			if err := db.Statement.Context.Err(); err != nil {
				return err
			}
			result := db.Exec(fmt.Sprintf(`UPDATE %s SET %s WHERE ctid = ANY(ARRAY(SELECT ctid FROM %s WHERE %s LIMIT %d))`,
				relation, set, relation, match, retiredLaneBatch))
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				break
			}
		}
	}
	return nil
}

// retiredLaneRelations returns the tables that hold a table's rows: its
// leaf partitions on PostgreSQL, nothing for a view or a missing table.
func retiredLaneRelations(db *gorm.DB, table string) ([]string, error) {
	if db.Dialector.Name() != "postgres" {
		if db.Migrator().HasTable(table) {
			return []string{`"` + table + `"`}, nil
		}
		return nil, nil
	}
	var kind string
	if err := db.Raw("SELECT COALESCE((SELECT relkind::text FROM pg_class WHERE oid = to_regclass(?)), '')", table).Scan(&kind).Error; err != nil {
		return nil, err
	}
	switch kind {
	case "r":
		return []string{`"` + table + `"`}, nil
	case "p":
		var leaves []string
		if err := db.Raw(`SELECT quote_ident(c.relname) FROM pg_partition_tree(to_regclass(?)) t JOIN pg_class c ON c.oid = t.relid WHERE t.isleaf ORDER BY c.relname`, table).
			Scan(&leaves).Error; err != nil {
			return nil, err
		}
		return leaves, nil
	default:
		return nil, nil
	}
}

// renameRetiredRouteHealthLanes renames hourly health rows. The lane is part
// of the key, so a row whose renamed key already exists is merged into it.
func renameRetiredRouteHealthLanes(db *gorm.DB) error {
	if !db.Migrator().HasTable(&RouteHealthHourly{}) {
		return nil
	}
	if err := db.Exec(`UPDATE route_health_hourly SET lane = ` + retiredLaneTarget("lane") + ` WHERE ` + retiredLaneMatch("lane") + ` AND NOT EXISTS (
		SELECT 1 FROM route_health_hourly other WHERE other.hour = route_health_hourly.hour AND other.model_name = route_health_hourly.model_name
			AND other.channel_id = route_health_hourly.channel_id AND other.kind = route_health_hourly.kind AND other.lane <> route_health_hourly.lane
			AND ` + canonicalLaneSQL("other.lane") + ` = ` + canonicalLaneSQL("route_health_hourly.lane") + `)`).Error; err != nil {
		return err
	}
	var rows []RouteHealthHourly
	if err := db.Where(retiredLaneMatch("lane")).Find(&rows).Error; err != nil {
		return err
	}
	for _, old := range rows {
		if err := db.Transaction(func(tx *gorm.DB) error {
			current := RouteHealthHourly{Hour: old.Hour, ModelName: old.ModelName, Lane: laneOfRetired(old.Lane), ChannelID: old.ChannelID, Kind: old.Kind}
			found := tx.Where(&current, "Hour", "ModelName", "Lane", "ChannelID", "Kind").Limit(1).Find(&current)
			if found.Error != nil {
				return found.Error
			}
			merged := mergeRouteHealthHours(current, old, found.RowsAffected > 0)
			if err := tx.Where(&RouteHealthHourly{Hour: old.Hour, ModelName: old.ModelName, Lane: old.Lane, ChannelID: old.ChannelID, Kind: old.Kind},
				"Hour", "ModelName", "Lane", "ChannelID", "Kind").Delete(&RouteHealthHourly{}).Error; err != nil {
				return err
			}
			return tx.Save(&merged).Error
		}); err != nil {
			return err
		}
	}
	return nil
}

func mergeRouteHealthHours(current, old RouteHealthHourly, exists bool) RouteHealthHourly {
	if !exists {
		old.Lane = laneOfRetired(old.Lane)
		return old
	}
	return addHealthSamples(current, old)
}

// renameRetiredUsageSliceLanes renames hourly usage slices; a slice whose
// renamed key already exists is added into it.
func renameRetiredUsageSliceLanes(db *gorm.DB) error {
	if !db.Migrator().HasTable(&DashboardUsageHourlySlice{}) {
		return nil
	}
	sameKey := `other.bucket_hour = dashboard_usage_hourly_slices.bucket_hour AND other.log_type = dashboard_usage_hourly_slices.log_type
		AND other.project_id = dashboard_usage_hourly_slices.project_id AND other.user_id = dashboard_usage_hourly_slices.user_id
		AND other.token_id = dashboard_usage_hourly_slices.token_id AND other.channel_id = dashboard_usage_hourly_slices.channel_id
		AND other.model_name = dashboard_usage_hourly_slices.model_name AND other.client = dashboard_usage_hourly_slices.client
		AND other.username = dashboard_usage_hourly_slices.username AND other.token_name = dashboard_usage_hourly_slices.token_name`
	if err := db.Exec(`UPDATE dashboard_usage_hourly_slices SET log_group = ` + retiredLaneTarget("log_group") + ` WHERE ` + retiredLaneMatch("log_group") + ` AND NOT EXISTS (
		SELECT 1 FROM dashboard_usage_hourly_slices other WHERE ` + sameKey + ` AND other.id <> dashboard_usage_hourly_slices.id
			AND ` + canonicalLaneSQL("other.log_group") + ` = ` + canonicalLaneSQL("dashboard_usage_hourly_slices.log_group") + `)`).Error; err != nil {
		return err
	}
	var rows []DashboardUsageHourlySlice
	if err := db.Where(retiredLaneMatch("log_group")).Find(&rows).Error; err != nil {
		return err
	}
	for _, old := range rows {
		if err := db.Transaction(func(tx *gorm.DB) error {
			var current DashboardUsageHourlySlice
			found := tx.Where(`bucket_hour = ? AND log_type = ? AND project_id = ? AND user_id = ? AND token_id = ? AND channel_id = ?
				AND model_name = ? AND client = ? AND log_group = ? AND username = ? AND token_name = ?`,
				old.BucketHour, old.LogType, old.ProjectID, old.UserID, old.TokenID, old.ChannelID,
				old.ModelName, old.Client, laneOfRetired(old.LogGroup), old.Username, old.TokenName).Limit(1).Find(&current)
			if found.Error != nil {
				return found.Error
			}
			if found.RowsAffected == 0 {
				return tx.Model(&DashboardUsageHourlySlice{}).Where("id = ?", old.ID).Update("log_group", laneOfRetired(old.LogGroup)).Error
			}
			current.RequestCount += old.RequestCount
			current.AmountMicrousd += old.AmountMicrousd
			current.PromptTokens += old.PromptTokens
			current.CompletionTokens += old.CompletionTokens
			current.CachedInputTokens += old.CachedInputTokens
			current.UpstreamCostUSD += old.UpstreamCostUSD
			current.GrossMarginUSD += old.GrossMarginUSD
			current.CostSampleCount += old.CostSampleCount
			current.ErrorCount += old.ErrorCount
			current.LatencyMsSum += old.LatencyMsSum
			current.LatencySamples += old.LatencySamples
			buckets := addUsageSliceHistogram(addUsageSliceHistogram(nil, current.LatencyBuckets), old.LatencyBuckets)
			current.LatencyBuckets = *encodeDashboardTTFTBuckets(buckets)
			current.LastUsedAt = max(current.LastUsedAt, old.LastUsedAt)
			if err := tx.Delete(&DashboardUsageHourlySlice{}, old.ID).Error; err != nil {
				return err
			}
			return tx.Save(&current).Error
		}); err != nil {
			return err
		}
	}
	return nil
}

// retiredLaneJSONKeys are the snapshot keys whose value, at any depth, is a
// lane or a set of lanes: a field, a diff's before and after under it, a
// vendor or model preference map, a price plan's or tier's lanes.
var retiredLaneJSONKeys = map[string]bool{
	"group": true, "lane": true, "lanes": true, "lane_requested": true, "lane_slug": true,
	"channel_group": true, "final_group": true, "using_group": true, "requested_group": true,
	"default_group": true, "primary_group": true, "vendor_groups": true, "model_lanes": true,
}

func isRetiredLane(value string) bool {
	switch value {
	case "direct", "cheap", "eco":
		return true
	}
	return false
}

// renameRetiredLanesInJSONText rewrites the stored names where a snapshot
// holds a lane: under one of retiredLaneJSONKeys, and as the keys of a
// "routes" map. A name, remark or any other field that happens to read
// "direct" stays as written. Text that is not JSON is returned unchanged.
// A diff wraps a value in before and after, so both rules reach through it.
func renameRetiredLanesInJSONText(text string) string {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var out bytes.Buffer
	changed := false
	var walk func(lane, laneKeys bool) error
	writeString := func(value string) {
		encoded, _ := json.Marshal(value)
		out.Write(bytes.ReplaceAll(bytes.ReplaceAll(bytes.ReplaceAll(encoded, []byte(`\u003c`), []byte("<")), []byte(`\u003e`), []byte(">")), []byte(`\u0026`), []byte("&")))
	}
	walk = func(lane, laneKeys bool) error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		switch value := token.(type) {
		case json.Delim:
			if value == '[' {
				out.WriteByte('[')
				for first := true; decoder.More(); first = false {
					if !first {
						out.WriteByte(',')
					}
					if err := walk(lane, false); err != nil {
						return err
					}
				}
				_, err = decoder.Token()
				out.WriteByte(']')
				return err
			}
			out.WriteByte('{')
			for first := true; decoder.More(); first = false {
				token, err := decoder.Token()
				if err != nil {
					return err
				}
				key, _ := token.(string)
				if !first {
					out.WriteByte(',')
				}
				written := key
				if laneKeys && isRetiredLane(key) {
					written, changed = laneOfRetired(key), true
				}
				writeString(written)
				out.WriteByte(':')
				if err := walk(lane || retiredLaneJSONKeys[key], laneKeys || key == "routes"); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			out.WriteByte('}')
			return err
		case string:
			if lane && isRetiredLane(value) {
				value, changed = laneOfRetired(value), true
			}
			writeString(value)
		case json.Number:
			out.WriteString(value.String())
		case bool:
			out.WriteString(fmt.Sprint(value))
		case nil:
			out.WriteString("null")
		}
		return nil
	}
	if err := walk(false, false); err != nil || !changed {
		return text
	}
	if _, err := decoder.Token(); err == nil {
		return text // more than one value: not a snapshot this step wrote
	}
	return out.String()
}

// renameRetiredLanesInJSON rewrites the stored lane names inside one JSON or
// text column; see renameRetiredLanesInJSONText for which values change.
func renameRetiredLanesInJSON(db *gorm.DB, table, column string) error {
	if !db.Migrator().HasTable(table) || !db.Migrator().HasColumn(table, column) {
		return nil
	}
	type row struct {
		ID   uint
		Text string
	}
	// A waiver commits to the original bytes, including the lane spelling.
	if table == "settlement_failures" {
		db = db.Where("NOT EXISTS (SELECT 1 FROM ledger_legacy_settlement_waivers w WHERE w.failure_id = settlement_failures.id)").Session(&gorm.Session{})
	}
	var lastID uint
	for {
		var rows []row
		if err := db.Table(table).Select(fmt.Sprintf(`id, CAST(%q AS TEXT) AS text`, column)).
			Where(fmt.Sprintf(`id > ? AND (CAST(%[1]q AS TEXT) LIKE ? OR CAST(%[1]q AS TEXT) LIKE ? OR CAST(%[1]q AS TEXT) LIKE ?)`, column),
				lastID, "%direct%", "%cheap%", "%eco%").
			Order("id").Limit(500).Scan(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		for _, current := range rows {
			lastID = current.ID
			renamed := renameRetiredLanesInJSONText(current.Text)
			if renamed == current.Text {
				continue
			}
			if err := db.Table(table).Where("id = ?", current.ID).UpdateColumn(column, renamed).Error; err != nil {
				return err
			}
		}
	}
}

// Schema 45 repairs already upgraded stores. Never re-sign an audit record.
// Only the original compact settlement group field is recoverable. Require
// the exact bytes, the forward migration and the complete waiver to agree.
func restoreSchema42WaiverMetadata(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		return runOneTimeMigration(tx, "restore_waiver_metadata_v45", func() error {
			var batch []LedgerLegacySettlementWaiver
			return tx.FindInBatches(&batch, 100, func(_ *gorm.DB, _ int) error {
				for _, waiver := range batch {
					if err := restoreWaiverSource(tx, waiver); err != nil {
						return err
					}
				}
				return nil
			}).Error
		})
	})
}

func restoreWaiverSource(tx *gorm.DB, waiver LedgerLegacySettlementWaiver) error {
	var source SettlementFailure
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&source, waiver.FailureID).Error; err != nil {
		return fmt.Errorf("load waiver source %d: %w", waiver.FailureID, err)
	}
	current := source.Metadata
	if legacyWaiverStringHash(current) == waiver.MetadataSHA256 {
		return nil
	}
	for _, old := range []string{"direct", "cheap", "eco"} {
		original := strings.Replace(current, `"group":"`+laneOfRetired(old)+`"`, `"group":"`+old+`"`, 1)
		if legacyWaiverStringHash(original) != waiver.MetadataSHA256 || renameRetiredLanesInJSONText(original) != current {
			continue
		}
		if err := tx.Model(&source).UpdateColumn("metadata", original).Error; err != nil {
			return err
		}
		return verifyLegacySettlementWaiver(tx, waiver)
	}
	return fmt.Errorf("waiver %d metadata does not match the schema 42 lane rename", waiver.FailureID)
}
