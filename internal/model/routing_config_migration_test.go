package model

import (
	"fmt"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func routingMigrationFixture(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	prepareRoutingMigrationFixture(t, db)
	return db
}

func prepareRoutingMigrationFixture(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.AutoMigrate(&SchemaVersion{}, &Channel{}, &Ability{}, &Token{}, &ModelSellPrice{}, &PricePlan{}, &RouteHealthState{}, &RouteObservation{}, &RouteObservationCheck{}, &Option{}); err != nil {
		t.Fatal(err)
	}
}

func TestRoutingConfigMigrationPreservesEffectiveRoutes(t *testing.T) {
	checkRoutingConfigMigration(t, routingMigrationFixture(t))
}

func TestPostgresRoutingConfigMigrationPreservesEffectiveRoutes(t *testing.T) {
	core, _ := migrationReviewPostgresStores(t)
	prepareRoutingMigrationFixture(t, core)
	checkRoutingConfigMigration(t, core)
}

func checkRoutingConfigMigration(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, statement := range []string{
		`INSERT INTO channels(id,public_id,key,weight,"group") VALUES (1,'channel-1','test',0,'direct'),(2,'channel-2','test',10,'cheap')`,
		`INSERT INTO abilities("group",model,channel_id,enabled,role,priority,weight) VALUES ('direct','m',1,true,'primary',7,0),('direct','m',2,true,'backup',-5,70),('cheap','m',2,true,'inventory',0,0)`,
		`INSERT INTO options(key,value) VALUES ('ChannelLanes','[{"slug":"direct","name":"stable label","price_ratio":75},{"slug":"cheap","name":"agent label","price_ratio":60}]')`,
		`INSERT INTO tokens(id,"group",vendor_groups,model_lanes) VALUES (1,'cheap','{"vend":{"primary_group":"direct"}}','{"m":"eco"}')`,
		`INSERT INTO route_health_state(lane,model_name,channel_id,state) VALUES ('direct','m',1,'retreat')`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := migrateRoutingConfig(db); err != nil {
			t.Fatal(err)
		}
	}
	var rows []Ability
	if err := db.Order("channel_id, priority").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Group != "stable" || rows[0].Weight != 10 || *rows[0].Priority != 7 ||
		rows[1].Role != AbilityRoleBackup || rows[1].Weight != 80 || *rows[1].Priority != -5 ||
		rows[2].Group != "agent" || rows[2].Weight != 10 || rows[2].Role != AbilityRoleInventory {
		t.Fatalf("migration changed route policy: %+v", rows)
	}
	var token Token
	if err := db.First(&token, 1).Error; err != nil || token.Group != "agent" || token.VendorGroups["vend"] != "stable" || token.ModelLanes["m"] != "agent" {
		t.Fatalf("key policy changed: %s %v %v (%v)", token.Group, token.VendorGroups, token.ModelLanes, err)
	}
	var health RouteHealthState
	if err := db.First(&health).Error; err != nil || health.Lane != "stable" || health.State != "retreat" {
		t.Fatalf("breaker state changed: %+v (%v)", health, err)
	}
}

func TestRoutingConfigMigrationRejectsAliasCollisionsAtomically(t *testing.T) {
	db := routingMigrationFixture(t)
	if err := db.Exec(`INSERT INTO abilities("group",model,channel_id,enabled,role,weight) VALUES ('direct','m',1,true,'primary',0),('stable','m',1,true,'primary',70)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateRoutingConfig(db); err == nil {
		t.Fatal("conflicting aliases migrated without review")
	}
	var rows []Ability
	if err := db.Order("weight").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Group != "direct" || rows[0].Weight != 0 || rows[1].Weight != 70 {
		t.Fatalf("failed migration partially changed data: %+v", rows)
	}
	var count int64
	if err := db.Model(&SchemaVersion{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("failed migration left a marker: %d (%v)", count, err)
	}
}

func TestZeroWeightPrimaryNeverTakesBackupTraffic(t *testing.T) {
	db := setupChannelHealthTestDB(t)
	for _, statement := range []string{
		`INSERT INTO channels(id,public_id,key,status,weight,"group") VALUES (1,'channel-1','test',1,10,'stable'),(2,'channel-2','test',1,10,'stable')`,
		`INSERT INTO abilities("group",model,channel_id,enabled,role,priority,weight) VALUES ('stable','m',1,true,'primary',0,0),('stable','m',2,true,'backup',0,10)`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	channel, err := GetRandomSatisfiedChannel(ChannelLaneStable, "m", 0)
	if err != nil || channel == nil || channel.Id != 2 {
		t.Fatalf("backup did not take over: %+v (%v)", channel, err)
	}
	if err := db.Model(&Ability{}).Where("channel_id = ?", 2).Update("weight", 0).Error; err != nil {
		t.Fatal(err)
	}
	if channel, err := GetRandomSatisfiedChannel(ChannelLaneStable, "m", 0); err != nil || channel != nil {
		t.Fatalf("zero-only pool did not stay empty: %+v (%v)", channel, err)
	}
}
