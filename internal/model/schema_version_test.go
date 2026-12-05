package model

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/lazu-ai/lazu/internal/common"
	"gorm.io/gorm"
)

func withSchemaVersionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite database: %v", err)
	}
	previousDB := coreDB
	coreDB = db
	t.Cleanup(func() { coreDB = previousDB })
	return db
}

func TestRunSchemaMigrationsWithSingleConnectionPool(t *testing.T) {
	db := withSchemaVersionTestDB(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("open SQL pool: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)

	done := make(chan error, 1)
	go func() {
		done <- runSchemaMigrations(db, schemaVersionPrimary, func() error {
			return db.Exec("CREATE TABLE single_connection_fixture (id INTEGER PRIMARY KEY)").Error
		})
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run schema migration: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("migration blocked with a single-connection pool")
	}
	if got := sqlDB.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("max open connections = %d, want restored value 1", got)
	}
}

func TestRunSchemaMigrationsRecordsCompatibleVersion(t *testing.T) {
	db := withSchemaVersionTestDB(t)
	type fixture struct {
		ID uint `gorm:"primaryKey"`
	}
	if err := runSchemaMigrations(db, schemaVersionPrimary, func() error {
		if err := db.AutoMigrate(append(teamProjectSchemaModels(), &User{}, &Token{}, &File{}, &MediaJob{}, &SpendBudget{}, &SpendBudgetAlert{}, &SpendBudgetReservation{}, &SpendBudgetCharge{}, &TopUp{}, &SettlementOutbox{}, &SettlementFailure{})...); err != nil {
			return err
		}
		return db.AutoMigrate(&fixture{}, &Announcement{})
	}); err != nil {
		t.Fatalf("run schema migration: %v", err)
	}
	if err := ValidateSchemaVersion(); err != nil {
		t.Fatalf("validate schema version: %v", err)
	}
}

func TestRunSchemaMigrationsRefusesToDowngradeNewerVersion(t *testing.T) {
	db := withSchemaVersionTestDB(t)
	if err := db.AutoMigrate(&SchemaVersion{}); err != nil {
		t.Fatalf("create schema version table: %v", err)
	}
	futureVersion := SchemaVersionCurrent + 1
	if err := db.Create(&SchemaVersion{
		Scope:   schemaVersionPrimary,
		Version: futureVersion,
	}).Error; err != nil {
		t.Fatalf("insert future schema version: %v", err)
	}

	migrationRan := false
	err := runSchemaMigrations(db, schemaVersionPrimary, func() error {
		migrationRan = true
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "refusing to downgrade") {
		t.Fatalf("expected downgrade refusal, got %v", err)
	}
	if migrationRan {
		t.Fatal("migration callback ran against a newer schema")
	}

	var record SchemaVersion
	if err := db.Where("scope = ?", schemaVersionPrimary).First(&record).Error; err != nil {
		t.Fatalf("read schema version: %v", err)
	}
	if record.Version != futureVersion {
		t.Fatalf("schema version = %d, want preserved version %d", record.Version, futureVersion)
	}
}

func TestValidateSchemaVersionRejectsMissingAndIncompatibleSchemas(t *testing.T) {
	db := withSchemaVersionTestDB(t)
	if err := ValidateSchemaVersion(); err == nil || !strings.Contains(err.Error(), "not initialized") {
		t.Fatalf("expected missing schema error, got %v", err)
	}
	if err := db.AutoMigrate(&SchemaVersion{}); err != nil {
		t.Fatalf("create schema version table: %v", err)
	}
	if err := db.Create(&SchemaVersion{Scope: schemaVersionPrimary, Version: SchemaVersionCurrent + 1}).Error; err != nil {
		t.Fatalf("insert schema version: %v", err)
	}
	if err := ValidateSchemaVersion(); err == nil || !strings.Contains(err.Error(), "incompatible") {
		t.Fatalf("expected incompatible schema error, got %v", err)
	}
}

func TestValidateSchemaVersionRejectsPreviousSchema(t *testing.T) {
	db := withSchemaVersionTestDB(t)
	if err := db.AutoMigrate(&SchemaVersion{}); err != nil {
		t.Fatalf("create schema version table: %v", err)
	}
	if err := db.Create(&SchemaVersion{
		Scope:   schemaVersionPrimary,
		Version: SchemaVersionCurrent - 1,
	}).Error; err != nil {
		t.Fatalf("insert previous schema version: %v", err)
	}
	if err := ValidateSchemaVersion(); err == nil || !strings.Contains(err.Error(), "incompatible") {
		t.Fatalf("expected previous schema to be incompatible, got %v", err)
	}
}

func TestPR380DefaultMigrationInitializesFreshDatabase(t *testing.T) {
	t.Setenv("LAZU_MIGRATION_MODE", "")
	withSchemaVersionTestDB(t)
	oldPG, oldSQLite := common.UsingPostgreSQL, common.UsingSQLite
	oldGroup, oldKey, oldTrue, oldFalse, oldLogGroup, oldLogKey := commonGroupCol, commonKeyCol, commonTrueVal, commonFalseVal, logGroupCol, logKeyCol
	common.UsingPostgreSQL, common.UsingSQLite = false, true
	initCol()
	t.Cleanup(func() {
		common.UsingPostgreSQL, common.UsingSQLite = oldPG, oldSQLite
		commonGroupCol, commonKeyCol, commonTrueVal, commonFalseVal, logGroupCol, logKeyCol = oldGroup, oldKey, oldTrue, oldFalse, oldLogGroup, oldLogKey
	})
	if err := applyPrimarySchemaPolicy(); err != nil {
		t.Fatal(err)
	}
	if err := ValidateSchemaVersion(); err != nil {
		t.Fatal(err)
	}
}

func TestRunSchemaMigrationsRefusesSchemaBelowUpgradeFloor(t *testing.T) {
	db := withSchemaVersionTestDB(t)
	if err := db.AutoMigrate(&SchemaVersion{}); err != nil {
		t.Fatalf("create schema version table: %v", err)
	}
	if err := db.Create(&SchemaVersion{Scope: schemaVersionPrimary, Version: 15}).Error; err != nil {
		t.Fatalf("insert old schema version: %v", err)
	}
	migrationRan := false
	err := runSchemaMigrations(db, schemaVersionPrimary, func() error {
		migrationRan = true
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "upgrade to lazu v0.7.297 first") || !strings.Contains(err.Error(), "version 15") {
		t.Fatalf("expected the upgrade floor refusal, got %v", err)
	}
	if migrationRan {
		t.Fatal("migration callback ran below the upgrade floor")
	}
}

func TestRunSchemaMigrationsAllowsFreshDatabaseAndFloor(t *testing.T) {
	// A fresh database has no version row: nothing to upgrade from.
	fresh := withSchemaVersionTestDB(t)
	if err := runSchemaMigrations(fresh, schemaVersionPrimary, func() error { return nil }); err != nil {
		t.Fatalf("fresh database: %v", err)
	}
	if err := checkSchemaUpgradeFloor(schemaVersionPrimary, 16); err != nil {
		t.Fatalf("a schema at the floor upgrades: %v", err)
	}
}

func TestUnversionedLegacyDatabaseRequiresGate(t *testing.T) {
	db := withSchemaVersionTestDB(t)
	if err := db.Exec("CREATE TABLE users (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	for _, run := range []func() error{ValidateSchemaVersion, RunPrimaryMigrations} {
		err := run()
		if err == nil || !strings.Contains(err.Error(), schemaUpgradeGateRelease) || db.Migrator().HasTable(&SchemaVersion{}) {
			t.Fatalf("unversioned legacy store: %v", err)
		}
	}
}

func TestInterruptedFreshSchemaCanResumeWithoutOpeningLegacyUpgrade(t *testing.T) {
	db := withSchemaVersionTestDB(t)
	interrupted := errors.New("interrupted")
	err := runSchemaMigrations(db, schemaVersionPrimary, func() error {
		if err := db.Exec("CREATE TABLE users (id integer primary key)").Error; err != nil {
			return err
		}
		return interrupted
	})
	if !errors.Is(err, interrupted) {
		t.Fatalf("first run: %v", err)
	}
	var completed int64
	if err := db.Model(&SchemaVersion{}).Where("scope = ?", schemaVersionPrimary).Count(&completed).Error; err != nil || completed != 0 {
		t.Fatalf("incomplete migration recorded as complete: %d, %v", completed, err)
	}
	if err := runSchemaMigrations(db, schemaVersionPrimary, func() error { return nil }); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

type schemaCheckProbeV1 struct {
	ID       uint   `gorm:"primaryKey"`
	Name     string `gorm:"type:varchar(64);not null;default:''"`
	Computed int64  `gorm:"->;-:migration"`
}

func (schemaCheckProbeV1) TableName() string { return "schema_check_probe" }

type schemaCheckProbeV2 struct {
	ID       uint   `gorm:"primaryKey"`
	Name     string `gorm:"type:varchar(64);not null;default:''"`
	ExtraCol string `gorm:"type:varchar(32);not null;default:''"`
	Computed int64  `gorm:"->;-:migration"`
}

func (schemaCheckProbeV2) TableName() string { return "schema_check_probe" }

func TestValidateModelsInStoreDetectsDriftAndSkipsIgnoredMigrationFields(t *testing.T) {
	db := withSchemaVersionTestDB(t)
	ctx := context.Background()

	if err := validateModelsInStore(ctx, "Core", db, []interface{}{&schemaCheckProbeV1{}}); err == nil || !strings.Contains(err.Error(), "schema_check_probe") {
		t.Fatalf("expected missing table error, got %v", err)
	}
	if err := db.AutoMigrate(&schemaCheckProbeV1{}); err != nil {
		t.Fatalf("migrate v1: %v", err)
	}
	// Computed has -:migration and is absent from the database; validation must pass.
	if err := validateModelsInStore(ctx, "Core", db, []interface{}{&schemaCheckProbeV1{}}); err != nil {
		t.Fatalf("expected v1 validation to pass, got %v", err)
	}
	// Adding a migrated column without running migration must fail naming table.column.
	if err := validateModelsInStore(ctx, "Core", db, []interface{}{&schemaCheckProbeV2{}}); err == nil || !strings.Contains(err.Error(), "schema_check_probe.extra_col") {
		t.Fatalf("expected missing column schema_check_probe.extra_col, got %v", err)
	}
}

func TestValidateStoreSchemaModelsPassesAfterAutoMigrate(t *testing.T) {
	core := withSchemaVersionTestDB(t)
	telemetry, err := gorm.Open(sqlite.Open("file:"+strings.ReplaceAll(t.Name(), "/", "_")+"_telemetry?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open telemetry sqlite: %v", err)
	}
	if err := core.AutoMigrate(coreSchemaModels()...); err != nil {
		t.Fatalf("migrate core models: %v", err)
	}
	if err := telemetry.AutoMigrate(telemetrySchemaModels()...); err != nil {
		t.Fatalf("migrate telemetry models: %v", err)
	}
	if err := ValidateStoreSchemaModels(context.Background(), core, telemetry); err != nil {
		t.Fatalf("expected full migrated schema to validate, got %v", err)
	}
}
