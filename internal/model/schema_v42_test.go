package model

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestSchema42RenamesRetiredLanes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&SchemaVersion{}, &Log{}, &RoutingAttemptOutcome{}, &ChannelProbeResult{}, &RouteHealthHourly{},
		&DashboardUsageHourlySlice{}, &TokenAuditLog{}, &AdminAuditLog{}); err != nil {
		t.Fatal(err)
	}
	checkSchema42(t, db, db, func() error { return migrateSchema42Telemetry(db) })
}

func TestPostgresSchema42RenamesRetiredLanes(t *testing.T) {
	core, telemetry := postgresTelemetryFixture(t)
	if err := core.AutoMigrate(&SchemaVersion{}, &TokenAuditLog{}, &AdminAuditLog{}); err != nil {
		t.Fatal(err)
	}
	checkSchema42(t, core, telemetry, func() error {
		// Online first, as an upgrade runs it, then the stopped-writer step.
		if err := PrefillSchema42(context.Background(), telemetry); err != nil {
			return err
		}
		return migrateSchema42Telemetry(telemetry)
	})
}

// After a finished prefill the stopped step matches exact names through the
// lane indexes; it still renames what the previous release wrote since.
func TestPostgresSchema42StoppedStepAfterPrefill(t *testing.T) {
	_, telemetry := postgresTelemetryFixture(t)
	now := time.Now().UTC()
	retired := "direct"
	if err := telemetry.Create(&Log{RequestID: "before", Group: "cheap", CreatedAt: now.Unix()}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PrefillSchema42(context.Background(), telemetry); err != nil {
		t.Fatal(err)
	}
	var prefilled SchemaVersion
	if err := telemetry.Where("scope = ?", retiredLanesPrefilled).First(&prefilled).Error; err != nil {
		t.Fatalf("prefill left no record: %v", err)
	}
	if prefilled.AppliedAt.Before(now.Add(-time.Minute)) || prefilled.AppliedAt.After(time.Now().UTC()) {
		t.Fatalf("prefill record time = %s, want its start", prefilled.AppliedAt)
	}
	late := []Log{
		{RequestID: "after", Group: "eco", CreatedAt: now.Unix() + 1},
		{RequestID: "outcome", Group: "stable", CreatedAt: now.Unix() + 2, RoutingOutcome: LogRoutingOutcome{FinalGroup: &retired, OutcomeAt: &now}},
	}
	if err := telemetry.Create(&late).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateSchema42Telemetry(telemetry); err != nil {
		t.Fatal(err)
	}
	var rows []Log
	if err := telemetry.Order("request_id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, row := range rows {
		final := ""
		if row.RoutingOutcome.FinalGroup != nil {
			final = *row.RoutingOutcome.FinalGroup
		}
		got[row.RequestID] = row.Group + "/" + final
	}
	want := map[string]string{"after": "agent/", "before": "agent/", "outcome": "stable/stable"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("logs = %v, want %v", got, want)
	}
}

func checkSchema42(t *testing.T, core, telemetry *gorm.DB, migrateTelemetry func() error) {
	t.Helper()
	exec := func(db *gorm.DB, statement string, args ...any) {
		t.Helper()
		if err := db.Exec(statement, args...).Error; err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	retiredAgent := "cheap"
	logs := []Log{
		{RequestID: "a", Group: "direct", CreatedAt: 1_800_000_000},
		{RequestID: "b", Group: "cheap", CreatedAt: 1_800_000_001},
		{RequestID: "c", Group: "eco", CreatedAt: 1_800_000_002},
		{RequestID: "d", Group: "stable", CreatedAt: 1_800_000_003},
		{RequestID: "e", Group: "stable", CreatedAt: 1_800_000_004, RoutingOutcome: LogRoutingOutcome{FinalGroup: &retiredAgent}},
	}
	if err := telemetry.Create(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if err := telemetry.Create(&[]ChannelProbeResult{{RequestTS: 1, Lane: "direct", ModelName: "m"}, {RequestTS: 2, Lane: "cheap", ModelName: "m"}}).Error; err != nil {
		t.Fatal(err)
	}
	// The same hour and route under an old and the current name: one row
	// remains, holding both.
	encode := func(values ...int64) string {
		var h routeHealthHistogram
		for _, value := range values {
			h.add(value)
		}
		return h.encode()
	}
	if err := telemetry.Create(&[]RouteHealthHourly{
		{Hour: 3600, ModelName: "m", Lane: "agent", ChannelID: 1, Kind: "traffic", Samples: 2, Failures: 1, DurationHist: encode(100, 200), LastAtMs: 5},
		{Hour: 3600, ModelName: "m", Lane: "cheap", ChannelID: 1, Kind: "traffic", Samples: 3, DurationHist: encode(300, 300, 300), LastAtMs: 9},
		{Hour: 3600, ModelName: "m", Lane: "eco", ChannelID: 1, Kind: "traffic", Samples: 1, DurationHist: encode(400)},
		{Hour: 3600, ModelName: "m", Lane: "direct", ChannelID: 1, Kind: "traffic", Samples: 4},
	}).Error; err != nil {
		t.Fatal(err)
	}
	latency := func(first int64) string {
		buckets := newDashboardTTFTBuckets()
		buckets[0] = first
		return *encodeDashboardTTFTBuckets(buckets)
	}
	if err := telemetry.Create(&[]DashboardUsageHourlySlice{
		{BucketHour: 3600, LogType: 2, ModelName: "m", LogGroup: "stable", RequestCount: 1, AmountMicrousd: 10, LatencyBuckets: latency(1)},
		{BucketHour: 3600, LogType: 2, ModelName: "m", LogGroup: "direct", RequestCount: 2, AmountMicrousd: 20, LatencyBuckets: latency(2), LastUsedAt: 7},
		{BucketHour: 3600, LogType: 2, ModelName: "m", LogGroup: "cheap", RequestCount: 3, AmountMicrousd: 30},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := core.Create(&TokenAuditLog{TokenID: 1, BeforeState: `{"group":"direct","vendor_groups":{"v":"cheap"},"name":"directory"}`, AfterState: `{"group":"stable"}`}).Error; err != nil {
		t.Fatal(err)
	}
	if err := core.Create(&AdminAuditLog{PublicID: "audit-1", DiffSummary: `{"group":{"after":"direct","before":"eco"},"name":{"after":"cheap"},"routes":{"after":{"direct":["m"]}},"price":1.50,"note":"a <b> & c"}`}).Error; err != nil {
		t.Fatal(err)
	}
	exec(core, "CREATE TABLE channel_health_materialized_snapshot (id integer)")

	for range 2 {
		if err := migrateTelemetry(); err != nil {
			t.Fatal(err)
		}
		if err := migrateSchema42Core(core); err != nil {
			t.Fatal(err)
		}
	}

	var groups []string
	if err := telemetry.Model(&Log{}).Order("request_id").Pluck("group", &groups).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Join(groups, ",") != "stable,agent,agent,stable,stable" {
		t.Fatalf("log lanes = %v", groups)
	}
	var finals []string
	if err := telemetry.Model(&Log{}).Where("request_id = ?", "e").Pluck("ro_final_group", &finals).Error; err != nil || len(finals) != 1 || finals[0] != "agent" {
		t.Fatalf("routed lane = %v, %v", finals, err)
	}
	var probes []string
	if err := telemetry.Model(&ChannelProbeResult{}).Order("request_ts").Pluck("lane", &probes).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Join(probes, ",") != "stable,agent" {
		t.Fatalf("probe lanes = %v", probes)
	}

	var health []RouteHealthHourly
	if err := telemetry.Order("lane").Find(&health).Error; err != nil {
		t.Fatal(err)
	}
	if len(health) != 2 || health[0].Lane != "agent" || health[1].Lane != "stable" || health[1].Samples != 4 {
		t.Fatalf("route health rows = %+v", health)
	}
	agent := health[0]
	hist := decodeRouteHealthHistogram(agent.DurationHist)
	if agent.Samples != 6 || agent.Failures != 1 || agent.LastAtMs != 9 || hist.total() != 6 {
		t.Fatalf("merged agent hour = %+v (histogram %d)", agent, hist.total())
	}

	var slices []DashboardUsageHourlySlice
	if err := telemetry.Order("log_group").Find(&slices).Error; err != nil {
		t.Fatal(err)
	}
	if len(slices) != 2 || slices[0].LogGroup != "agent" || slices[0].RequestCount != 3 || slices[1].LogGroup != "stable" ||
		slices[1].RequestCount != 3 || slices[1].AmountMicrousd != 30 || slices[1].LastUsedAt != 7 {
		t.Fatalf("usage slices = %+v", slices)
	}
	if buckets := addUsageSliceHistogram(nil, slices[1].LatencyBuckets); buckets[0] != 3 {
		t.Fatalf("merged latency buckets = %v", buckets[:2])
	}

	var audit TokenAuditLog
	if err := core.First(&audit).Error; err != nil {
		t.Fatal(err)
	}
	if audit.BeforeState != `{"group":"stable","vendor_groups":{"v":"agent"},"name":"directory"}` {
		t.Fatalf("token audit = %s", audit.BeforeState)
	}
	var diff AdminAuditLog
	if err := core.First(&diff).Error; err != nil {
		t.Fatal(err)
	}
	if diff.DiffSummary != `{"group":{"after":"stable","before":"agent"},"name":{"after":"cheap"},"routes":{"after":{"stable":["m"]}},"price":1.50,"note":"a <b> & c"}` {
		t.Fatalf("admin audit = %s", diff.DiffSummary)
	}
	if core.Migrator().HasTable("channel_health_materialized_snapshot") {
		t.Fatal("the retired health snapshot table is still in Core")
	}
}

func TestSchema42RenamesAgentSessionRequestColumn(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE agent_session_models (id integer PRIMARY KEY, session_pk integer NOT NULL, model_name text NOT NULL, eco_requests integer NOT NULL DEFAULT 0)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO agent_session_models (id, session_pk, model_name, eco_requests) VALUES (1, 1, 'm', 5)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := renameAgentSessionRequestColumn(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&AgentSessionModel{}); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasColumn("agent_session_models", "eco_requests") {
		t.Fatal("the old column is still there")
	}
	var row AgentSessionModel
	if err := db.First(&row).Error; err != nil || row.AgentRequests != 5 {
		t.Fatalf("row = %+v, %v", row, err)
	}
}

func TestSchema42WaiverIntegrity(t *testing.T) {
	checkSchema42WaiverIntegrity(t, false)
}

func TestPostgresSchema42WaiverIntegrity(t *testing.T) {
	checkSchema42WaiverIntegrity(t, true)
}

func checkSchema42WaiverIntegrity(t *testing.T, postgres bool) {
	db := legacyWaiverFixture(t, postgres)
	ctx := context.Background()
	if err := db.AutoMigrate(&SchemaVersion{}); err != nil {
		t.Fatal(err)
	}
	originals := []string{`{"group":"direct","name":"stable"}`, `{"group":"cheap"}`, `{"group":"eco"}`, `{"group":"direct"}`}
	set := func(id int, metadata string) {
		t.Helper()
		if err := db.Model(&SettlementFailure{}).Where("id = ?", id).UpdateColumn("metadata", metadata).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i, metadata := range originals {
		legacyWaiverSource(t, db, uint(i+1))
		set(i+1, metadata)
	}
	batch := legacyWaiverBatch(t, db, 1, 2, 3)
	if _, err := ApplyLegacySettlementWaivers(ctx, db, batch); err != nil {
		t.Fatal(err)
	}
	if err := migrateSchema42Core(db); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyLegacySettlementWaivers(ctx, db); err != nil {
		t.Fatalf("upgrade changed a waived source: %v", err)
	}
	var ordinary SettlementFailure
	if err := db.First(&ordinary, 4).Error; err != nil || ordinary.Metadata != `{"group":"stable"}` {
		t.Fatalf("unprotected lane not migrated: %v", err)
	}
	// Reproduce a database that already ran the original schema 42.
	for i, metadata := range originals[:3] {
		set(i+1, renameRetiredLanesInJSONText(metadata))
	}
	if _, err := VerifyLegacySettlementWaivers(ctx, db); err == nil {
		t.Fatal("expected the old migration to break verification")
	}
	set(3, `{"group":"agent","extra":true}`)
	if err := restoreSchema42WaiverMetadata(db); err == nil {
		t.Fatal("accepted unrelated metadata changes")
	}
	var first SettlementFailure
	if err := db.First(&first, 1).Error; err != nil || first.Metadata != renameRetiredLanesInJSONText(originals[0]) {
		t.Fatal("failed repair partially committed")
	}
	set(3, renameRetiredLanesInJSONText(originals[2]))
	if err := db.Exec("UPDATE settlement_failures SET attempts = attempts + 1 WHERE id = 3").Error; err != nil {
		t.Fatal(err)
	}
	if err := restoreSchema42WaiverMetadata(db); err == nil {
		t.Fatal("metadata matched but modified source passed full verification")
	}
	if err := db.Exec("UPDATE settlement_failures SET attempts = attempts - 1 WHERE id = 3").Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := restoreSchema42WaiverMetadata(db); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := VerifyLegacySettlementWaivers(ctx, db); err != nil {
		t.Fatal(err)
	}
	if report, err := ApplyLegacySettlementWaivers(ctx, db, batch); err != nil || report.Existing != 3 {
		t.Fatalf("original audit changed: %+v %v", report, err)
	}
}
