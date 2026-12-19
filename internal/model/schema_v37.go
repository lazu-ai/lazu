package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Schema 37 makes every log list read only its own page.
//
// A list is ordered newest first by created_at, then id (orderLogsNewestFirst),
// and each filter it narrows by has a (column, created_at) index. On the
// partitioned table each partition's index then yields rows already in page
// order, and LIMIT stops after one page however wide the window and however
// sparse the matching rows. Ordered by id alone, PostgreSQL had to choose
// between walking the id index (throwing away every row of other projects,
// 40 000 rows for a five-row page on 2026-10-23) and reading every matching
// row before sorting.
//
// A project's logs were also found through a fallback, rows without a
// project written by the project's owner, which no index can serve in time
// order. Schema 37 gives those rows their owner's project, the one the
// console already showed them in, and the writer does the same for every
// log that arrives without one, including events a previous release queued
// (attributeEventsToOwnedProjects), so a project's logs are exactly
// logs.project_id.

const logProjectPrefillMarker = "telemetry_log_project_prefill_v37"

type logListIndex struct{ name, columns, predicate string }

func (index logListIndex) definition() string {
	sql := " (" + index.columns + ")"
	if index.predicate != "" {
		sql += " WHERE " + index.predicate
	}
	return sql
}

// logListIndexes are the indexes the log lists are ordered through. The
// user, token and channel ones are also declared as GORM tags, but on
// PostgreSQL those were built on the table that partitioning renamed away, so
// the partitioned table may lack them; each is built only when no valid index
// with the same key exists.
var logListIndexes = []logListIndex{
	{name: "logs_project_created", columns: "project_id, created_at"},
	{name: "logs_user_created", columns: "user_id, created_at"},
	{name: "logs_token_created", columns: "token_id, created_at"},
	{name: "logs_channel_created", columns: "channel_id, created_at"},
}

// ensureLogListIndexes builds the missing list indexes. Online, each
// partition's index is built concurrently and attached, so writers are never
// blocked; offline (writers stopped) it builds them directly. SQLite has the
// GORM-tagged indexes on its single table and needs only the project one.
func ensureLogListIndexes(db *gorm.DB, online bool) error {
	if db.Dialector.Name() != "postgres" {
		return db.Exec("CREATE INDEX IF NOT EXISTS " + logListIndexes[0].name + " ON logs (" + logListIndexes[0].columns + ")").Error
	}
	for _, index := range logListIndexes {
		if err := ensurePartitionedLogIndex(db, index, online); err != nil {
			return fmt.Errorf("schema 37: index %s: %w", index.name, err)
		}
	}
	return nil
}

// Compare the complete btree key (including expressions and direction)
// and predicate. PostgreSQL prints implicit casts and rewrites IN as ANY.
func logsHasValidIndexOn(db *gorm.DB, index logListIndex) (bool, error) {
	var indexes []struct{ KeySQL, Predicate string }
	if err := db.Raw(`SELECT split_part(split_part(pg_get_indexdef(x.indexrelid),' USING btree ',2),' WHERE ',1) AS key_sql,
 COALESCE(pg_get_expr(x.indpred,x.indrelid,true),'') AS predicate
 FROM pg_index x WHERE x.indrelid='logs'::regclass AND x.indisvalid`).Scan(&indexes).Error; err != nil {
		return false, err
	}
	normalize := strings.NewReplacer("::character varying", "", "::bigint", "", "::integer", "", "::text", "", ", ", ",")
	predicate := index.predicate
	switch predicate {
	case exportableLogSQL:
		predicate = "type = ANY (ARRAY[2, 5, 6])"
	case logDateExceptionSQL:
		predicate = "request_ts IS NULL OR request_ts < ((created_at - 86400) * 1000) OR request_ts > ((created_at + 86400) * 1000)"
	}
	for _, existing := range indexes {
		if normalize.Replace(existing.KeySQL) == normalize.Replace("("+index.columns+")") && normalize.Replace(existing.Predicate) == normalize.Replace(predicate) {
			return true, nil
		}
	}
	return false, nil
}

// A failed concurrent build can leave an invalid standalone or child
// index. Drop only that index on the intended relation before retrying.
func ensureRelationIndex(db *gorm.DB, table string, index logListIndex, online bool) error {
	var existing struct{ Valid bool }
	result := db.Raw(`SELECT indisvalid AS valid FROM pg_index WHERE indrelid=?::regclass AND indexrelid=to_regclass(?)`, table, index.name).Scan(&existing)
	if result.Error != nil || existing.Valid {
		return result.Error
	}
	concurrently := ""
	if online {
		concurrently = "CONCURRENTLY "
	}
	if result.RowsAffected > 0 {
		if err := db.Exec("DROP INDEX " + concurrently + "IF EXISTS " + index.name).Error; err != nil {
			return err
		}
	}
	return db.Exec("CREATE INDEX " + concurrently + index.name + " ON " + table + index.definition()).Error
}

// ensurePartitionedLogIndex creates the index on the parent only, then builds
// and attaches one index per partition. A partition created afterwards gets
// the index from its parent. Every step is idempotent, so an interrupted run,
// online or not, is finished by the next one.
func ensurePartitionedLogIndex(db *gorm.DB, index logListIndex, online bool) error {
	if found, err := logsHasValidIndexOn(db, index); err != nil || found {
		return err
	}
	if err := db.Exec("CREATE INDEX IF NOT EXISTS " + index.name + " ON ONLY logs" + index.definition()).Error; err != nil {
		return err
	}
	var partitions []string
	if err := db.Raw(`SELECT c.relname FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
		WHERE i.inhparent = 'logs'::regclass ORDER BY c.relname`).Scan(&partitions).Error; err != nil {
		return err
	}
	for _, partition := range partitions {
		var attached bool
		if err := db.Raw(`SELECT EXISTS (SELECT 1 FROM pg_inherits i JOIN pg_index x ON x.indexrelid = i.inhrelid
			WHERE i.inhparent = ?::regclass AND x.indrelid = ?::regclass)`, index.name, partition).Scan(&attached).Error; err != nil {
			return err
		}
		if attached {
			continue
		}
		child := index
		child.name = partition + "_" + strings.TrimPrefix(index.name, "logs_")
		if err := ensureRelationIndex(db, partition, child, online); err != nil {
			return err
		}
		if err := db.Exec("ALTER INDEX " + index.name + " ATTACH PARTITION " + child.name).Error; err != nil {
			return err
		}
	}
	valid, err := logsHasValidIndexOn(db, index)
	if err != nil {
		return err
	}
	if !valid {
		return errors.New("no valid index with the expected key and predicate after attaching partitions")
	}
	return nil
}

// backfillLogProjectIDs gives each log an owner wrote without a project the
// owner's project. Each user owns at most one project, so the mapping is
// exact. from is a request_ts in milliseconds; on PostgreSQL rows are updated
// a day of request_ts at a time from the next row still waiting.
func backfillLogProjectIDs(core, telemetry *gorm.DB, from int64) error {
	if core == nil || telemetry == nil {
		return errors.New("schema 37: both databases are required")
	}
	// A Core without projects has no owner whose logs could need one.
	if !core.Migrator().HasTable(&Project{}) {
		return nil
	}
	var owners []struct {
		ID          int
		OwnerUserID int
	}
	if err := core.Model(&Project{}).Select("id", "owner_user_id").Where("owner_user_id > 0").Order("id").Scan(&owners).Error; err != nil {
		return fmt.Errorf("schema 37: read project owners: %w", err)
	}
	if len(owners) == 0 {
		return nil
	}
	const waiting = "(logs.project_id = 0 OR logs.project_id IS NULL)"
	if telemetry.Dialector.Name() != "postgres" {
		for _, owner := range owners {
			if err := telemetry.Exec("UPDATE logs SET project_id = ? WHERE user_id = ? AND "+waiting, owner.ID, owner.OwnerUserID).Error; err != nil {
				return fmt.Errorf("schema 37: backfill owner %d: %w", owner.OwnerUserID, err)
			}
		}
		return nil
	}
	projectIDs, userIDs := make([]int, len(owners)), make([]int, len(owners))
	for i, owner := range owners {
		projectIDs[i], userIDs[i] = owner.ID, owner.OwnerUserID
	}
	users, projects := postgresIntArray(userIDs), postgresIntArray(projectIDs)
	pending := "SELECT MIN(logs.request_ts) AS next FROM logs WHERE logs.request_ts >= ? AND " + waiting + " AND logs.user_id = ANY(?::int[])"
	update := `UPDATE logs SET project_id = owner.project_id
		FROM unnest(?::int[], ?::int[]) AS owner(user_id, project_id)
		WHERE logs.request_ts >= ? AND logs.request_ts < ? AND ` + waiting + ` AND logs.user_id = owner.user_id`
	cursor := from
	for {
		var next struct{ Next *int64 }
		if err := telemetry.Raw(pending, cursor, users).Scan(&next).Error; err != nil {
			return fmt.Errorf("schema 37: find pending logs: %w", err)
		}
		if next.Next == nil {
			return nil
		}
		to := *next.Next + routingFactBackfillSpan
		if to < *next.Next {
			to = math.MaxInt64
		}
		if err := telemetry.Exec(update, users, projects, *next.Next, to).Error; err != nil {
			return fmt.Errorf("schema 37: backfill from %d: %w", *next.Next, err)
		}
		if to == math.MaxInt64 {
			return nil
		}
		cursor = to
	}
}

// PrefillSchema37 is the online half of the schema-37 upgrade. With the
// previous release still serving it builds the list indexes partition by
// partition without blocking writes, then gives every owner's project-less
// log its project. The previous release reads a project's logs through the
// fallback that already matched those rows, so it sees no change. It records
// when it started, so the stopped step only revisits what was written since;
// running it twice is harmless.
func PrefillSchema37(ctx context.Context, core, telemetry *gorm.DB) error {
	if telemetry == nil || telemetry.Dialector.Name() != "postgres" {
		return errors.New("schema 37 prefill needs the PostgreSQL Telemetry database")
	}
	started := time.Now().UTC()
	session := schema33Session(ctx, telemetry)
	if err := ensureLogListIndexes(session, true); err != nil {
		return err
	}
	if err := backfillLogProjectIDs(core.WithContext(ctx), session, math.MinInt64); err != nil {
		return err
	}
	return session.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "scope"}}, DoUpdates: clause.AssignmentColumns([]string{"version", "applied_at"})}).
		Create(&SchemaVersion{Scope: logProjectPrefillMarker, Version: int(started.Unix() / 3600), AppliedAt: started}).Error
}

// migrateSchema37Telemetry is the stopped-writer step. After a prefill it
// finds the indexes built and backfills only rows written since the prefill
// began, less a day for late writes; without one it does all of it.
func migrateSchema37Telemetry(db *gorm.DB) error {
	return runOneTimeMigration(db, "telemetry_log_lists_v37", func() error {
		session := schema33Session(context.Background(), db)
		if err := ensureLogListIndexes(session, false); err != nil {
			return err
		}
		from := int64(math.MinInt64)
		var prefill SchemaVersion
		if err := session.Where("scope = ?", logProjectPrefillMarker).Limit(1).Find(&prefill).Error; err != nil {
			return err
		}
		if prefill.Scope != "" {
			from = (int64(prefill.Version)*3600 - 86400) * 1000
		}
		return backfillLogProjectIDs(coreDB, session, from)
	})
}

// attributeEventsToOwnedProjects gives a log that arrives without a project
// the project its user owns, the one the console shows it in, before the
// writer opens its transaction. Account logs are written this way, and
// events a previous release queued before schema 37 still carry no project;
// both would otherwise be outside every project's logs. Each user owns at
// most one project. A batch with no such log costs nothing.
func attributeEventsToOwnedProjects(events []relayResultEvent) error {
	users := map[int]bool{}
	for _, event := range events {
		if log := event.ConsumeLog; log != nil && log.ProjectID == 0 && log.UserID > 0 {
			users[log.UserID] = true
		} else if outcome := event.RoutingOutcome; log == nil && outcome != nil && (outcome.ProjectID == nil || *outcome.ProjectID == 0) && outcome.UserID != nil && *outcome.UserID > 0 {
			users[*outcome.UserID] = true
		}
	}
	core := CoreDB()
	if len(users) == 0 || core == nil || !core.Migrator().HasTable(&Project{}) {
		return nil
	}
	ids := make([]int, 0, len(users))
	for id := range users {
		ids = append(ids, id)
	}
	var owners []struct {
		ID          int
		OwnerUserID int
	}
	if err := core.Model(&Project{}).Select("id", "owner_user_id").Where("owner_user_id IN ?", ids).Scan(&owners).Error; err != nil {
		return fmt.Errorf("attribute logs to projects: %w", err)
	}
	projects := make(map[int]int, len(owners))
	for _, owner := range owners {
		projects[owner.OwnerUserID] = owner.ID
	}
	for i, event := range events {
		if log := event.ConsumeLog; log != nil && log.ProjectID == 0 && projects[log.UserID] > 0 {
			copy := *log
			copy.ProjectID = projects[log.UserID]
			events[i].ConsumeLog = &copy
		} else if outcome := event.RoutingOutcome; log == nil && outcome != nil && (outcome.ProjectID == nil || *outcome.ProjectID == 0) && outcome.UserID != nil && projects[*outcome.UserID] > 0 {
			copy := *outcome
			project := projects[*outcome.UserID]
			copy.ProjectID = &project
			events[i].RoutingOutcome = &copy
		}
	}
	return nil
}
