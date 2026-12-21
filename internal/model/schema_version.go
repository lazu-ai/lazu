package model

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// Version 51 adds route_fingerprint_check and fingerprint_budget to Core via AutoMigrate. No backfill.
	// Version 50 appends nullable reasoning kinds to outcomes and probes.
	// No prefill. NULL preserves historical speed samples.
	// Version 49 stores measured probe spans and hourly output speed histograms,
	// and rebuilds retained first-token and speed samples.
	// Run migrate -command schema49-prefill online before stopping writers.
	// Version 48 adds Core usage export jobs and schedules via AutoMigrate and Telemetry log
	// export and client indexes and refund slices for retained history.
	// Run migrate -command schema48-prefill online before stopping writers.
	// Version 47 adds nullable media checkpoints, cancellation and measured upstream output spans.
	// Version 46 adds permanent and time-limited text capacity overrides to users via AutoMigrate.
	// Version 45 restores the exact settlement snapshots committed by legacy waivers.
	// Version 44 adds rebuildable hourly diagnostic summaries in Telemetry.
	// Version 43 adds the shared model benchmark snapshot in Core.
	// Version 42 rewrites the lane names kept in records written before
	// version 41 and renames agent_session_models.eco_requests to
	// agent_requests. Upgrade with migrate -command schema42-prefill online
	// first.
	// Version 41 stores canonical lane names and materializes effective route weights.
	// Version 40 enforces case-insensitive active model names and redacts credential mail archives.
	// Version 39 adds explicit 30-minute and 12-hour cache-write prices,
	// including context tiers, to model_sell_prices and provider_cost_prices
	// through AutoMigrate. Existing cache prices are unchanged.
	// Version 38 adds account_deletions (one permanent record per account
	// deletion) and user_identities.released_at (an identity given up when a
	// deleted account is cleared after its restore window), both by
	// AutoMigrate.
	// Version 37 orders log lists by created_at through a (filter, created_at)
	// index each, adds the project one, and gives owners' project-less logs
	// their project, so a project's logs are exactly logs.project_id.
	// Upgrade with migrate -command schema37-prefill online first.
	// Version 36 adds models.video_capabilities and video_pricing on
	// model_sell_prices and provider_cost_prices (text JSON, added by
	// AutoMigrate), for the video gateway's per-model capability rows and
	// resolution / token / provider-cost video prices.
	// Version 35 adds project_auto_reloads (one auto-reload setting per
	// project: threshold, amount, monthly cap, saved card, pause) and
	// top_ups.auto_reload, the typed mark of an off-session reload.
	// Version 34 adds dashboard_usage_hourly_slices: hourly usage per project,
	// member, key, model, client, channel and group, written by the batched
	// consumer, for the overview's clients, the filtered user tab and project
	// usage. Upgrade with migrate -command schema34-prefill online first.
	// Version 33 turns JIT off for both databases, copies decision users onto
	// legacy routing outcomes, adds a TTFT histogram to hourly dashboard
	// totals, logs.effort_clamped (by trigger) and gateway_timing_daily.
	// Upgrade with migrate -command schema33-prefill online first.
	// Version 32 copies gateway_pre_ms/gateway_post_ms out of logs.other into
	// typed columns, kept current by a trigger, for the daily timing check.
	// Version 31 adds hourly route health rows (route_health_hourly) and their
	// rollup state, backfills thirty days and drops the materialized health
	// snapshots they replace.
	// Version 30 stores routing facts as typed log columns (ro_*, rd_*),
	// backfills them from the JSON copies and points the routing_outcome and
	// routing_decision views at them, so no reader decodes JSON per row.
	// Version 29 retires the file storage fee: drops users.storage_quota_microusd
	// and rebuilds users.storage_bytes_used from the files table.
	// Version 28 adds per-output image pricing on customer and provider price sheets.
	// Version 27 adds immutable legacy opening balances and audited settlement
	// waivers without rewriting historical charges or customer balances.
	// Version 26 separates Core/Telemetry, partitions telemetry history and
	// adds durable ledger recovery and financial continuity records.
	// Version 25 adds the self-reported source on signup_attributions.
	// Version 24 lets a sell price follow the official price: follow_official,
	// price_ratio and pinned_fields on model_sell_prices.
	// Versions 23 and 22 changed extension tables only.
	// Version 21 adds the first-answer-token time to routing outcomes and
	// probes, and reasoning tokens to probes, for answer-only decode speed.
	// Version 20 changed extension tables only.
	// Version 19 adds tokens.decision_question_generation and durable decision refunds.
	// Version 18 changed extension tables only.
	// Version 17 adds users.home_surface.
	// Version 16 adds official-price, lane and last-failure fields to agent
	// sessions and their models.
	// Version 15 drops the retired routing-research and inherited fork columns,
	// adds user lifecycle timestamps, sessions and signup attribution.
	// Version 14 adds blog posts, blog media and launch kits.
	// Version 13 adds announcement publication audiences, API changes, and release versions.
	// Version 12 records the disputed and original charge amounts for proportional reversals.
	// Version 11 adds payment reversal and dispute hold fields. Version 10
	// retired startup seeders, so rollback across that floor remains unsafe.
	SchemaVersionCurrent = 51

	schemaVersionPrimary = "primary"
	schemaVersionLog     = "log"
)

const (
	schemaUpgradeFloor       = 16
	schemaUpgradeGateRelease = "v0.7.297"
)

// checkSchemaUpgradeFloor refuses a stored schema older than this release can
// migrate from, naming the release to upgrade through.
func checkSchemaUpgradeFloor(scope string, stored int) error {
	if stored >= schemaUpgradeFloor {
		return nil
	}
	return fmt.Errorf(
		"%s schema version %d is older than version %d, the oldest this release upgrades from; upgrade to lazu %s first, then to this release",
		scope, stored, schemaUpgradeFloor, schemaUpgradeGateRelease,
	)
}

type SchemaVersion struct {
	Scope     string    `gorm:"primaryKey;size:64"`
	Version   int       `gorm:"not null"`
	AppliedAt time.Time `gorm:"not null"`
}

func migrationMode() string {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("LAZU_MIGRATION_MODE")))
	if mode == "" {
		return "auto"
	}
	return mode
}

func applyPrimarySchemaPolicy() error {
	switch migrationMode() {
	case "auto":
		return RunPrimaryMigrations()
	case "validate":
		return ValidateSchemaVersion()
	default:
		return fmt.Errorf("unsupported LAZU_MIGRATION_MODE %q: use auto or validate", migrationMode())
	}
}

func applyLogSchemaPolicy() error {
	switch migrationMode() {
	case "auto":
		return RunLogMigrations()
	case "validate":
		return validateSchemaVersion(TelemetryDB(), schemaVersionLog)
	default:
		return fmt.Errorf("unsupported LAZU_MIGRATION_MODE %q: use auto or validate", migrationMode())
	}
}

// RunPrimaryMigrations is the explicit deployment migration entrypoint. It
// serializes schema changes across API instances and records the compatible
// schema version only after every migration succeeds.
func RunPrimaryMigrations() error {
	return runSchemaMigrations(CoreDB(), schemaVersionPrimary, migrateDB)
}

func RunLogMigrations() error {
	return runSchemaMigrations(TelemetryDB(), schemaVersionLog, migrateLOGDB)
}

func runSchemaMigrations(db *gorm.DB, scope string, migrate func() error) error {
	if db == nil {
		return errors.New("database is not initialized")
	}
	invalidateSchemaCatalogue(db)
	release, err := acquireMigrationLock(db, scope)
	if err != nil {
		return err
	}
	defer release()

	versioned := false
	if db.Migrator().HasTable(&SchemaVersion{}) {
		var existing SchemaVersion
		err := db.Where("scope = ?", scope).First(&existing).Error
		if err == nil && existing.Version == SchemaVersionCurrent {
			return cacheValidatedSchemaVersion(db, scope)
		}
		if err == nil && existing.Version > SchemaVersionCurrent {
			return fmt.Errorf(
				"%s schema version %d is newer than application version %d; refusing to downgrade",
				scope,
				existing.Version,
				SchemaVersionCurrent,
			)
		}
		if err == nil {
			versioned = true
			if err := checkSchemaUpgradeFloor(scope, existing.Version); err != nil {
				return err
			}
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("read existing %s schema version: %w", scope, err)
		}
	}
	if !versioned {
		if err := checkUnversionedSchema(db, scope); err != nil {
			return err
		}
	}
	if err := db.AutoMigrate(&SchemaVersion{}); err != nil {
		return fmt.Errorf("prepare schema version table: %w", err)
	}
	if !versioned {
		// A fresh install may stop after creating users or logs. Keep its
		// starting release distinct from the marker for a completed migration.
		start := SchemaVersion{Scope: scope + "_bootstrap", Version: SchemaVersionCurrent, AppliedAt: time.Now().UTC()}
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&start).Error; err != nil {
			return err
		}
	}
	if err := migrate(); err != nil {
		return err
	}
	record := SchemaVersion{
		Scope:     scope,
		Version:   SchemaVersionCurrent,
		AppliedAt: time.Now().UTC(),
	}
	if err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "scope"}},
		DoUpdates: clause.AssignmentColumns([]string{"version", "applied_at"}),
	}).Create(&record).Error; err != nil {
		return fmt.Errorf("record %s schema version: %w", scope, err)
	}
	return cacheValidatedSchemaVersion(db, scope)
}

// Populated stores need a known upgrade origin. A split telemetry store can
// already contain logs when a previous release finished copying Core history
// but stopped before writing the final log version.
func checkUnversionedSchema(db *gorm.DB, scope string) error {
	anchor := "users"
	if scope == schemaVersionLog {
		anchor = "logs"
	}
	if !db.Migrator().HasTable(anchor) {
		return nil
	}
	if db.Migrator().HasTable(&SchemaVersion{}) {
		scopes := []string{scope + "_bootstrap"}
		if scope == schemaVersionLog {
			scopes = append(scopes, schemaVersionPrimary, "telemetry_copy_core_v24")
		}
		var markers []SchemaVersion
		if err := db.Where("scope IN ?", scopes).Find(&markers).Error; err != nil {
			return err
		}
		for _, marker := range markers {
			version := marker.Version
			if marker.Scope == "telemetry_copy_core_v24" {
				version = 26 // The store split shipped in schema 26.
			}
			if version >= schemaUpgradeFloor {
				return nil
			}
		}
	}
	return checkSchemaUpgradeFloor(scope, 0)
}

func ValidateSchemaVersion() error {
	return validateSchemaVersion(CoreDB(), schemaVersionPrimary)
}

// ValidateLogSchemaVersion verifies a separately configured log database.
// When logs share the primary database, the primary schema check is sufficient.
func ValidateLogSchemaVersion() error {
	if TelemetryDB() == nil {
		return nil
	}
	return validateSchemaVersion(TelemetryDB(), schemaVersionLog)
}

func validateSchemaVersion(db *gorm.DB, scope string) error {
	if db == nil {
		return errors.New("database is not initialized")
	}
	if schemaVersionAlreadyValidated(db, scope) {
		return nil
	}
	if !db.Migrator().HasTable(&SchemaVersion{}) {
		if err := checkUnversionedSchema(db, scope); err != nil {
			return err
		}
		return fmt.Errorf("%s schema is not initialized; run lazu-migrate before starting the service", scope)
	}
	var record SchemaVersion
	if err := db.Where("scope = ?", scope).First(&record).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if err := checkUnversionedSchema(db, scope); err != nil {
				return err
			}
			return fmt.Errorf("%s schema version is missing; run lazu-migrate", scope)
		}
		return fmt.Errorf("read %s schema version: %w", scope, err)
	}
	if err := checkSchemaUpgradeFloor(scope, record.Version); err != nil {
		return err
	}
	if record.Version != SchemaVersionCurrent {
		return fmt.Errorf(
			"%s schema version %d is incompatible with application version %d; run lazu-migrate",
			scope,
			record.Version,
			SchemaVersionCurrent,
		)
	}
	if scope == schemaVersionPrimary && !db.Migrator().HasColumn(&Announcement{}, "delivery") {
		return fmt.Errorf("%s schema is missing announcements.delivery; run lazu-migrate before starting the service", scope)
	}
	if err := validateTeamProjectSchema(db, scope); err != nil {
		return err
	}
	return cacheValidatedSchemaVersion(db, scope)
}

func acquireMigrationLock(db *gorm.DB, scope string) (func(), error) {
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("open migration lock connection: %w", err)
	}
	// Advisory locks must remain bound to one connection while GORM performs
	// the migration through the pool. Leave one transient migration connection
	// available when an operator configured a single-connection pool.
	maxOpenConnections := sqlDB.Stats().MaxOpenConnections
	if maxOpenConnections == 1 {
		sqlDB.SetMaxOpenConns(2)
	}
	restorePoolLimit := func() {
		if maxOpenConnections == 1 {
			sqlDB.SetMaxOpenConns(1)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		cancel()
		restorePoolLimit()
		return nil, fmt.Errorf("reserve migration lock connection: %w", err)
	}
	lockName := "lazu-schema-" + scope
	release := func() {
		defer cancel()
		switch db.Dialector.Name() {
		case "postgres":
			_, _ = conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock(hashtext($1))", lockName)
		}
		_ = conn.Close()
		restorePoolLimit()
	}

	switch db.Dialector.Name() {
	case "postgres":
		if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock(hashtext($1))", lockName); err != nil {
			release()
			return nil, fmt.Errorf("acquire postgres migration lock: %w", err)
		}
	}
	return release, nil
}
