package model

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestPostgresStreamMetricsBackfillAndOverviewBudget(t *testing.T) {
	core, db := postgresTelemetryFixture(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(core.AutoMigrate(&TopUp{}, &SignupAttribution{}))
	must(migrateTelemetryPartitions(db))
	must(migrateRoutingFactColumns(db))
	at := time.Now().UTC().Truncate(time.Hour).Add(-6 * time.Hour)
	must(db.Exec(`INSERT INTO logs(request_ts,public_id,request_id,created_at,type,ro_request_id,ro_outcome_at,
	ro_user_id,ro_status_code,ro_stream_aborted,ro_was_streaming,ro_ttft_ms,ro_actual_output_tokens,ro_output_span_ms,
	ro_decision_id,rd_id,rd_resolved_model,ro_channel_id,ro_final_group)
	SELECT (extract(epoch FROM stamp)*1000)::bigint,'p'||i,'r'||i,extract(epoch FROM stamp)::bigint,2,'r'||i,stamp,
	CASE WHEN i%10=0 THEN 9 ELSE 7 END,CASE WHEN i%10=1 THEN 500 ELSE 200 END,i%10=2,i%10=3,
	CASE WHEN i%10=4 THEN NULL ELSE 123 END,CASE WHEN i%10=5 THEN 1 WHEN i%10=6 THEN 9999 ELSE 100 END,
	CASE WHEN i%10=7 THEN 0 ELSE 1000 END,i,i,'m',7,'stable'
	FROM (SELECT i,?::timestamptz+i*interval '30 ms' AS stamp FROM generate_series(1,100000) i) s`, at).Error)
	must(db.Exec("ANALYZE logs").Error)
	seedOverviewHours(t, db, DashboardUsageHourlyTotal{ScopeUserID: 0, BucketHour: at.Unix(), AmountMicrousd: 111, TTFTSamples: 99})
	must(db.Create(&RouteHealthHourly{Hour: at.Unix(), ModelName: "m", Lane: "stable", ChannelID: 7, Kind: ChannelHealthKindTraffic, Samples: 1}).Error)
	start := time.Now()
	must(migrateStreamMetrics(db))
	t.Logf("100k outcomes, dashboard and route backfill %v", time.Since(start))
	must(migrateStreamMetrics(db))
	var total DashboardUsageHourlyTotal
	must(db.Where("scope_user_id=0 AND bucket_hour=?", at.Unix()).First(&total).Error)
	acc := newOverviewAccumulator()
	acc.add(total)
	got := acc.result()
	if total.AmountMicrousd != 111 || total.TTFTSamples != 70000 || acc.speed.Bins.total() != 60000 || got.P50OutputTPS == nil || !healthFigureNear(*got.P50OutputTPS, 100) || got.P95TTFTMs == nil || !healthFigureNear(*got.P95TTFTMs, 123) {
		t.Fatalf("backfill %+v %+v", total, got)
	}
	overview, err := BuildOverviewContext(t.Context(), OverviewRequest{Platform: true, Start: at.Unix(), End: at.Unix() + 3600, Bucket: OverviewBucketHour})
	must(err)
	if overview.Totals.P50OutputTPS == nil || *overview.Totals.P50OutputTPS != *got.P50OutputTPS || overview.Previous.P50OutputTPS != nil {
		t.Fatal(overview.Totals)
	}
	var route RouteHealthHourly
	must(db.Where("hour=?", at.Unix()).First(&route).Error)
	metrics := route.StreamMetrics()
	if metrics.Speed != acc.speed || metrics.ttft.total() != total.TTFTSamples || route.Samples != 100000 || route.Interrupted != 10000 {
		t.Fatalf("route %+v", route)
	}

	// Hidden reasoning: the first output was the answer, so half of each
	// reply never arrived inside the span. The rebuild measures the answer.
	must(db.Exec("UPDATE logs SET ro_reasoning_tokens = 50, ro_answer_ttft_ms = ro_ttft_ms").Error)
	must(RebuildStreamSpeeds(t.Context(), db))
	must(db.Where("hour=?", at.Unix()).First(&route).Error)
	rebuilt := route.StreamMetrics()
	if p50 := rebuilt.Speed.P50(); p50 == nil || !healthFigureNear(*p50, 50) || rebuilt.Speed.Bins.total() != 60000 || route.Samples != 100000 {
		t.Fatalf("rebuilt route %+v", route)
	}
	must(db.Where("scope_user_id=0 AND bucket_hour=?", at.Unix()).First(&total).Error)
	acc = newOverviewAccumulator()
	acc.add(total)
	if got := acc.result(); got.P50OutputTPS == nil || !healthFigureNear(*got.P50OutputTPS, 50) || total.AmountMicrousd != 111 {
		t.Fatalf("rebuilt overview %+v %+v", total, got)
	}
	var progress SchemaVersion
	must(db.Where("scope = ?", streamSpeedRebuild).First(&progress).Error)
	must(db.Exec("UPDATE logs SET ro_reasoning_tokens = NULL, ro_answer_ttft_ms = NULL").Error)
	must(db.Where("scope = ?", streamSpeedRebuild).Delete(&SchemaVersion{}).Error)
	must(RebuildStreamSpeeds(t.Context(), db))
	must(db.Where("scope_user_id=0 AND bucket_hour=?", at.Unix()).First(&total).Error)
	acc = newOverviewAccumulator()
	acc.add(total)

	// An incremental write into a rebuilt hour must merge both distributions.
	must(db.Transaction(func(tx *gorm.DB) error {
		return recordHourlyUsageTx(tx, nil, &RoutingOutcome{RequestID: "late", OutcomeAt: at.Add(time.Minute), UserID: new(7), StatusCode: new(200), TTFTMs: new(0), ActualOutputTokens: new(90), OutputSpanMs: new(900)})
	}))
	must(db.First(&total, total.ID).Error)
	acc = newOverviewAccumulator()
	acc.add(total)
	if total.TTFTSamples != 70001 || acc.speed.Bins.total() != 60001 {
		t.Fatal(total)
	}

	// Compare the prior projection with SELECT * over the same sixty days
	// (current and previous) and unrelated scopes. No log scan or disk spill.
	must(db.Exec(`INSERT INTO dashboard_usage_hourly_totals(bucket_hour,scope_user_id,ttft_buckets,output_tps_buckets)
	SELECT ?::bigint-h*3600,scope,?,? FROM generate_series(1,1440) h CROSS JOIN generate_series(0,99) scope`,
		at.Unix(), *total.TTFTBuckets, total.OutputTPSBuckets).Error)
	must(db.Exec("ANALYZE dashboard_usage_hourly_totals").Error)
	for _, before := range []bool{true, false} {
		q := db.Session(&gorm.Session{DryRun: true}).Where("scope_user_id = ? AND bucket_hour >= ? AND bucket_hour < ?", 0, at.Unix()-1440*3600, at.Unix())
		if before {
			q = q.Omit("OutputTPSBuckets")
		}
		stmt := q.Find(&[]DashboardUsageHourlyTotal{}).Statement
		var times []float64
		for range 5 {
			var raw string
			must(db.Raw("EXPLAIN (ANALYZE,BUFFERS,FORMAT JSON) "+stmt.SQL.String(), stmt.Vars...).Scan(&raw).Error)
			var plans []struct {
				Execution float64 `json:"Execution Time"`
				Plan      struct {
					Type    string `json:"Node Type"`
					Rows    int    `json:"Actual Rows"`
					Removed int    `json:"Rows Removed by Filter"`
					Hits    int    `json:"Shared Hit Blocks"`
					Reads   int    `json:"Shared Read Blocks"`
					Spill   int    `json:"Temp Written Blocks"`
				}
			}
			must(json.Unmarshal([]byte(raw), &plans))
			p := plans[0].Plan
			if p.Rows != 1440 || p.Removed > 1 || p.Spill != 0 || p.Type == "Seq Scan" {
				t.Fatal(raw)
			}
			times = append(times, plans[0].Execution)
			if len(times) == 5 {
				sort.Float64s(times)
				t.Logf("before=%t 144k totals median=%.3fms %+v", before, times[2], p)
			}
		}
	}
}

func TestPostgresSchema49PrefillResumesAndFinishesChangedHours(t *testing.T) {
	_, db := postgresTelemetryFixture(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(migrateTelemetryPartitions(db))
	must(migrateRoutingFactColumns(db))
	now := time.Now().UTC().Truncate(time.Hour)
	old, late, replaced := now.Add(-18*time.Hour), now.Add(-10*time.Hour), now.Add(-6*time.Hour)
	insert := func(at time.Time, id int) error {
		return db.Exec(`INSERT INTO logs(request_ts,public_id,request_id,created_at,type,ro_request_id,ro_outcome_at,
			ro_user_id,ro_status_code,ro_was_streaming,ro_ttft_ms,ro_actual_output_tokens,ro_output_span_ms,
			ro_decision_id,rd_id,rd_resolved_model,ro_channel_id,ro_final_group)
			SELECT ?::bigint*1000,'p'||i,'r'||i,?,2,'r'||i,?,7,200,false,150,90,1000,i,i,'m',7,'stable'
			FROM (SELECT ?::bigint AS i) s`, at.Unix(), at.Unix(), at, id).Error
	}
	for i, at := range []time.Time{old, late, replaced} {
		must(insert(at, i+1))
		seedOverviewHours(t, db, DashboardUsageHourlyTotal{BucketHour: at.Unix(), ScopeUserID: 0, AmountMicrousd: 111, OutcomeCount: 1})
		must(db.Create(&RouteHealthHourly{Hour: at.Unix(), ModelName: "m", ChannelID: 7, Lane: "stable", Kind: ChannelHealthKindTraffic, Samples: 1}).Error)
	}
	// No observations remain for this older finalized total.
	expired := old.Add(-24 * time.Hour)
	seedOverviewHours(t, db, DashboardUsageHourlyTotal{BucketHour: expired.Unix(), ScopeUserID: 0, TTFTSamples: 77, OutcomeCount: 77, UpdatedAt: expired})
	// Model the old release, including the counters it still serves.
	removeReasoningKindColumns(t, db)
	must(db.Exec("ALTER TABLE dashboard_usage_hourly_totals DROP COLUMN output_tps_buckets").Error)
	must(db.Exec("ALTER TABLE route_health_hourly DROP COLUMN speed_hist, ADD COLUMN output_tokens bigint NOT NULL DEFAULT 99, ADD COLUMN decode_ms bigint NOT NULL DEFAULT 777").Error)
	must(db.Exec("ALTER TABLE channel_probe_result DROP COLUMN output_span_ms").Error)
	must(db.Create(&SchemaVersion{Scope: schemaVersionLog, Version: 48, AppliedAt: now}).Error)
	// Abort the second batch after the first one's checkpoint commits.
	must(db.Exec("ALTER TABLE dashboard_usage_hourly_totals ADD CONSTRAINT fail_batch CHECK (bucket_hour <> ? OR ttft_samples=0)", late.Unix()).Error)
	if err := PrefillSchema49(t.Context(), db); err == nil || !strings.Contains(err.Error(), "fail_batch") {
		t.Fatalf("expected second batch failure, got %v", err)
	}
	var marker SchemaVersion
	must(db.Where("scope=?", streamMetricsPrefill).Take(&marker).Error)
	if int64(marker.Version)*3600 != old.Add(6*time.Hour).Unix() {
		t.Fatal(marker)
	}
	type summary struct {
		TTFT, Tokens, Decode             int64
		DashboardRevision, RouteRevision string
		Speed                            *string
	}
	read := func(at time.Time) summary {
		var row summary
		must(db.Raw(`SELECT d.ttft_samples AS ttft,d.xmin::text AS dashboard_revision,r.xmin::text AS route_revision,
		r.output_tokens AS tokens,r.decode_ms AS decode,r.speed_hist AS speed
		FROM dashboard_usage_hourly_totals d JOIN route_health_hourly r ON r.hour=d.bucket_hour
		WHERE d.scope_user_id=0 AND d.bucket_hour=?`, at.Unix()).Scan(&row).Error)
		return row
	}
	first := read(old)
	if first.TTFT != 1 || first.Tokens != 99 || first.Decode != 777 || first.Speed == nil || *first.Speed == "" || read(late).Speed != nil {
		t.Fatal(first, read(late))
	}
	must(db.Exec("ALTER TABLE dashboard_usage_hourly_totals DROP CONSTRAINT fail_batch").Error)
	// A separate connection can write the open hour before a batch commits.
	wrote := false
	must(db.Callback().Create().Before("gorm:create").Register("test:old_writer", func(tx *gorm.DB) {
		if !wrote && tx.Statement.Table == "schema_versions" {
			wrote = true
			tx.AddError(insert(now, 4))
		}
	}))
	must(PrefillSchema49(t.Context(), db))
	if !wrote || !db.Migrator().HasColumn(&ChannelProbeResult{}, "output_span_ms") {
		t.Fatal("missing concurrent write or probe column")
	}
	must(PrefillSchema49(t.Context(), db))
	var version int
	must(db.Raw("SELECT version FROM schema_versions WHERE scope=?", schemaVersionLog).Scan(&version).Error)
	if version != 48 || read(now).TTFT != 0 || read(late).TTFT != 1 || read(replaced).TTFT != 1 {
		t.Fatal("prefill crossed the version or open-hour boundary")
	}
	// An old incremental merge leaves the new speed column untouched. An
	// old worker's replacement of a different route hour resets it to NULL.
	must(insert(late, 5))
	must(db.Exec("UPDATE dashboard_usage_hourly_totals SET outcome_count=2,updated_at=now() WHERE bucket_hour=? AND scope_user_id=0", late.Unix()).Error)
	must(db.Exec("UPDATE route_health_hourly SET speed_hist=NULL WHERE hour=?", replaced.Unix()).Error)
	must(migrateStreamMetrics(db))
	must(migrateStreamMetrics(db))
	must(PrefillSchema49(t.Context(), db))
	var samples int64
	must(db.Raw("SELECT ttft_samples FROM dashboard_usage_hourly_totals WHERE bucket_hour=? AND scope_user_id=0", expired.Unix()).Scan(&samples).Error)
	if samples != 77 {
		t.Fatal("erased finalized history", samples)
	}
	if got := read(old); got.DashboardRevision != first.DashboardRevision || got.RouteRevision != first.RouteRevision {
		t.Fatal("unchanged batch rebuilt", first, got)
	}
	for at, count := range map[time.Time]int64{old: 1, late: 2, replaced: 1, now: 1} {
		var total DashboardUsageHourlyTotal
		must(db.Where("scope_user_id=0 AND bucket_hour=?", at.Unix()).Take(&total).Error)
		acc := newOverviewAccumulator()
		acc.add(total)
		row := read(at)
		if row.Speed == nil {
			t.Fatal("missing route speed", at)
		}
		speed := decodeRouteHealthHistogram(*row.Speed)
		if row.TTFT != count || speed.total() != count || acc.speed.Bins.total() != count || (at != now && total.AmountMicrousd != 111) {
			t.Fatal(at, row, total)
		}
	}
}
