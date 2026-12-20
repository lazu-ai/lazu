package model

import (
	"sync"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/internal/dto"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func removeReasoningKindColumns(t *testing.T, db *gorm.DB) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// Recreate the schema 49 projection without the new final column.
	parsed, err := schema.Parse(&RoutingOutcome{}, &sync.Map{}, schema.NamingStrategy{})
	must(err)
	if last := parsed.Fields[len(parsed.Fields)-1]; last.DBName != "reasoning_kind" {
		t.Fatalf("unexpected last field %s", last.DBName)
	}
	parsed.Fields = parsed.Fields[:len(parsed.Fields)-1]
	must(db.Exec("DROP VIEW routing_outcome").Error)
	must(db.Exec("ALTER TABLE logs DROP COLUMN ro_reasoning_kind").Error)
	must(db.Exec("ALTER TABLE channel_probe_result DROP COLUMN reasoning_kind").Error)
	must(db.Exec("ALTER TABLE routing_outcome_legacy DROP COLUMN reasoning_kind").Error)
	must(db.Exec(routingFactViewSQL(routingOutcomeLayout(), parsed)).Error)
}

func TestPostgresSchema50ReasoningKind(t *testing.T) {
	_, db := postgresTelemetryFixture(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(migrateTelemetryPartitions(db))
	must(migrateRoutingFactColumns(db))

	removeReasoningKindColumns(t, db)
	must(db.Create(&SchemaVersion{Scope: schemaVersionLog, Version: 49}).Error)
	at := time.Now().UTC().Truncate(time.Hour).Add(-6 * time.Hour)
	oldWrite := func(id string) {
		must(db.Exec(`INSERT INTO logs(request_ts,public_id,request_id,created_at,ro_request_id,ro_outcome_at)
			VALUES (?,?,?,?,?,?)`, at.UnixMilli(), id, id, at.Unix(), id, at).Error)
		must(db.Exec(`INSERT INTO channel_probe_result(request_ts,model_name,probed_at) VALUES (?,?,?)`, at.UnixMilli(), id, at).Error)
	}
	oldWrite("before")
	must(migrateTelemetrySchema(db))
	oldWrite("during")
	must(migrateRoutingOutcomeView(db))
	must(migrateRoutingOutcomeView(db))
	var count int64
	must(db.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_schema=current_schema()
		AND (table_name,column_name) IN (('logs','ro_reasoning_kind'),('channel_probe_result','reasoning_kind'))
		AND is_nullable='YES' AND column_default IS NULL`).Scan(&count).Error)
	if count != 2 {
		t.Fatal("expected two nullable columns without defaults", count)
	}
	for _, table := range []string{"routing_outcome", "channel_probe_result"} {
		must(db.Table(table).Where("reasoning_kind IS NULL").Count(&count).Error)
		if count != 2 {
			t.Fatal(table, "old writers lost NULL", count)
		}
	}
	checkOutputSpeedSamples(t, db)
}

func TestPostgresReasoningSpeedRebuild(t *testing.T) {
	_, db := postgresTelemetryFixture(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(migrateTelemetryPartitions(db))
	must(migrateRoutingFactColumns(db))
	at := time.Now().UTC().Truncate(time.Hour).Add(-6 * time.Hour)
	for i, kind := range []dto.ReasoningKind{dto.ReasoningFull, dto.ReasoningHidden} {
		id := string(kind)
		d := RoutingDecision{ID: int64(i + 1), RequestID: id, DecisionAt: at, ResolvedModel: "fixture"}
		o := RoutingOutcome{RequestID: id, OutcomeAt: at, DecisionID: d.ID, ChannelID: new(7), FinalGroup: ChannelLaneStable,
			StatusCode: new(200), ActualOutputTokens: new(100), TTFTMs: new(200), AnswerTTFTMs: new(1100), OutputSpanMs: new(1000), ReasoningKind: &kind}
		p := ChannelProbeResult{ModelName: "fixture", ProbedAt: at, Lane: ChannelLaneStable, ChannelId: 7, Success: true, Modality: "text",
			TTFTMs: 200, AnswerTTFTMs: 1100, OutputSpanMs: new(1000), OutputTokens: 100, ReasoningKind: &kind}
		if kind == dto.ReasoningFull {
			o.ReasoningTokens = new(90)
			p.ReasoningTokens = 90
		} else {
			// A missing projection would otherwise swap the two samples.
			o.ActualOutputTokens = new(700)
			p.OutputTokens = 700
		}
		must(persistRoutingSnapshot(id, at, &d, &o))
		must(db.Create(&p).Error)
		must(recordHourlyUsageTx(db, nil, &o))
		var view RoutingOutcome
		must(db.Where("request_id=?", id).First(&view).Error)
		if view.ReasoningKind == nil || *view.ReasoningKind != kind {
			t.Fatal("view lost kind", id)
		}
	}
	var want OutputSpeedHistogram
	want.Add(100, 1000)
	checkDashboard := func() {
		t.Helper()
		var total DashboardUsageHourlyTotal
		must(db.Where("scope_user_id=0 AND bucket_hour=?", at.Unix()).First(&total).Error)
		acc := newOverviewAccumulator()
		acc.add(total)
		if acc.speed != want || total.TTFTSamples != 2 {
			t.Fatalf("unexpected dashboard samples %+v", total)
		}
	}
	checkDashboard()
	must(RefreshDashboardUsageRollupHour(t.Context(), at.Unix()))
	checkDashboard()
	must(db.Create(&RouteHealthHourly{Hour: at.Unix(), ModelName: "fixture", Lane: ChannelLaneStable, ChannelID: 7, Kind: ChannelHealthKindTraffic, Samples: 2}).Error)
	must(RebuildStreamSpeeds(t.Context(), db))
	checkDashboard()
	var routes []RouteHealthHourly
	must(db.Where("hour=?", at.Unix()).Find(&routes).Error)
	if len(routes) != 2 {
		t.Fatalf("expected traffic and probes, got %+v", routes)
	}
	for _, r := range routes {
		if r.StreamMetrics().Speed != want {
			t.Fatalf("unexpected %s speed %+v", r.Kind, r)
		}
	}
}
