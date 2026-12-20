package model

import (
	"strings"
	"sync"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// AutoMigrate adds the two nullable text columns, without defaults. The
// version 50 projection includes the version 47 output span for upgrades
// from older releases. Append fields so existing readers retain their column
// order. Old writers omit the kind and their samples keep the old rule.
func migrateRoutingOutcomeView(db *gorm.DB) error {
	if db.Dialector.Name() != "postgres" || !db.Migrator().HasTable("routing_outcome_legacy") {
		return nil
	}
	return runOneTimeMigration(db, "telemetry_reasoning_kind_v50", func() error {
		parsed, err := schema.Parse(&RoutingOutcome{}, &sync.Map{}, schema.NamingStrategy{})
		if err != nil {
			return err
		}
		return db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SET LOCAL lock_timeout = '3s'").Error; err != nil {
				return err
			}
			projection := routingFactViewSQL(routingOutcomeLayout(), parsed)
			return tx.Exec(strings.Replace(projection, "CREATE VIEW ", "CREATE OR REPLACE VIEW ", 1)).Error
		})
	})
}
