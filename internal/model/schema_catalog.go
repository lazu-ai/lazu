package model

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"sync"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

type schemaCatalogue struct{ columns map[string]map[string]bool }

var validatedSchemaCatalogues sync.Map // *sql.DB -> immutable catalogue
var validatedSchemaVersions sync.Map   // schemaValidationKey -> validated version

type schemaValidationKey struct {
	pool  *sql.DB
	scope string
}

func schemaVersionAlreadyValidated(db *gorm.DB, scope string) bool {
	if db.Dialector.Name() != "postgres" {
		return false // embedded fixtures can change their schema between calls
	}
	pool, err := db.DB()
	if err != nil {
		return false
	}
	_, ok := validatedSchemaVersions.Load(schemaValidationKey{pool, scope})
	return ok
}

func cacheValidatedSchemaVersion(db *gorm.DB, scope string) error {
	if err := refreshValidatedSchemaCatalogue(db); err != nil {
		return err
	}
	pool, err := db.DB()
	if err == nil && db.Dialector.Name() == "postgres" {
		validatedSchemaVersions.Store(schemaValidationKey{pool, scope}, SchemaVersionCurrent)
	}
	return err
}

// Schema validation checks the migration version first, then takes one
// catalogue snapshot. Runtime readiness checks never issue metadata SQL.
// Explicit migrations remove the snapshot before changing any schema.
func refreshValidatedSchemaCatalogue(db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" {
		return nil
	}
	raw, err := db.DB()
	if err != nil {
		return err
	}
	var rows []struct{ TableName, ColumnName string }
	if err := db.Raw("SELECT table_name,column_name FROM information_schema.columns WHERE table_schema = current_schema()").Scan(&rows).Error; err != nil {
		return err
	}
	result := &schemaCatalogue{columns: map[string]map[string]bool{}}
	for _, row := range rows {
		if result.columns[row.TableName] == nil {
			result.columns[row.TableName] = map[string]bool{}
		}
		result.columns[row.TableName][row.ColumnName] = true
	}
	validatedSchemaCatalogues.Store(raw, result)
	return nil
}
func invalidateSchemaCatalogue(db *gorm.DB) {
	if db == nil {
		return
	}
	if raw, err := db.DB(); err == nil {
		validatedSchemaCatalogues.Delete(raw)
		validatedSchemaVersions.Range(func(key, _ interface{}) bool {
			if key.(schemaValidationKey).pool == raw {
				validatedSchemaVersions.Delete(key)
			}
			return true
		})
	}
}
func cachedSchemaObject(db *gorm.DB, table string) (map[string]bool, bool) {
	raw, err := db.DB()
	if err != nil {
		return nil, false
	}
	value, ok := validatedSchemaCatalogues.Load(raw)
	if !ok {
		return nil, false
	}
	if parts := strings.Split(table, "."); len(parts) > 1 {
		table = parts[len(parts)-1]
	}
	return value.(*schemaCatalogue).columns[strings.Trim(table, `"`)], true
}

// ValidateStoreSchemaModels verifies that every table and migrated column
// declared by the compiled Core and Telemetry models (including registered
// extensions) exists in the configured databases. It is strictly read-only and
// lets deployment preflight checks catch schema drift even when schema_versions
// already matches SchemaVersionCurrent.
func ValidateStoreSchemaModels(ctx context.Context, core, telemetry *gorm.DB) error {
	if err := validateModelsInStore(ctx, "Core", core, coreSchemaModels()); err != nil {
		return err
	}
	if telemetry != nil {
		if err := validateModelsInStore(ctx, "Telemetry", telemetry, telemetrySchemaModels()); err != nil {
			return err
		}
	}
	return nil
}

func validateModelsInStore(ctx context.Context, storeName string, db *gorm.DB, models []interface{}) error {
	if db == nil {
		return fmt.Errorf("configured %s database is not initialized", storeName)
	}
	db = db.WithContext(ctx)

	var pgColumns map[string]map[string]bool
	if db.Dialector.Name() == "postgres" {
		var rows []struct{ TableName, ColumnName string }
		if err := db.Raw("SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = current_schema()").Scan(&rows).Error; err != nil {
			return fmt.Errorf("inspect configured %s schema columns: %w", storeName, err)
		}
		pgColumns = make(map[string]map[string]bool)
		for _, row := range rows {
			if pgColumns[row.TableName] == nil {
				pgColumns[row.TableName] = make(map[string]bool)
			}
			pgColumns[row.TableName][row.ColumnName] = true
		}
	}

	namer := db.NamingStrategy
	if namer == nil {
		namer = schema.NamingStrategy{}
	}
	cache := &sync.Map{}
	missingSet := make(map[string]struct{})

	for _, m := range models {
		parsed, err := schema.Parse(m, cache, namer)
		if err != nil {
			return fmt.Errorf("parse %s model %T: %w", storeName, m, err)
		}
		if pgColumns != nil {
			cols, ok := pgColumns[parsed.Table]
			if !ok {
				missingSet[parsed.Table] = struct{}{}
				continue
			}
			for _, field := range parsed.Fields {
				if field.DBName == "" || field.IgnoreMigration {
					continue
				}
				if !cols[field.DBName] {
					missingSet[parsed.Table+"."+field.DBName] = struct{}{}
				}
			}
			continue
		}

		migrator := db.Migrator()
		if !migrator.HasTable(parsed.Table) {
			missingSet[parsed.Table] = struct{}{}
			continue
		}
		for _, field := range parsed.Fields {
			if field.DBName == "" || field.IgnoreMigration {
				continue
			}
			if !migrator.HasColumn(m, field.DBName) {
				missingSet[parsed.Table+"."+field.DBName] = struct{}{}
			}
		}
	}

	if len(missingSet) == 0 {
		return nil
	}
	missing := make([]string, 0, len(missingSet))
	for item := range missingSet {
		missing = append(missing, item)
	}
	sort.Strings(missing)
	const maxReported = 12
	summary := strings.Join(missing, ", ")
	if len(missing) > maxReported {
		summary = fmt.Sprintf("%s (+%d more)", strings.Join(missing[:maxReported], ", "), len(missing)-maxReported)
	}
	return fmt.Errorf("configured %s schema is missing expected tables/columns: %s", storeName, summary)
}
