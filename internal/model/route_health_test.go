package model

import (
	"context"
	"math"
	"reflect"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
)

func TestRouteHealthHistogramStaysWithinTenPercent(t *testing.T) {
	for _, value := range []int64{10, 11, 37, 100, 250, 999, 1000, 4321, 60_000, 400_000} {
		var h routeHealthHistogram
		h.add(value)
		got := h.quantile(0.5)
		if math.Abs(got-float64(value)) > 0.1*float64(value) {
			t.Errorf("value %d read back as %.1f", value, got)
		}
		round := decodeRouteHealthHistogram(h.encode())
		if round != h {
			t.Errorf("value %d did not survive encoding: %q", value, h.encode())
		}
	}
	var empty routeHealthHistogram
	if empty.quantile(0.95) != 0 || empty.encode() != "" {
		t.Fatal("an empty histogram reads as zero and encodes as nothing")
	}
	// Rank semantics match the SQL: the first rank r with r >= n*fraction.
	var h routeHealthHistogram
	for i := 0; i < 19; i++ {
		h.add(100)
	}
	h.add(10_000)
	if got := h.quantile(0.95); !healthFigureNear(got, 100) {
		t.Fatalf("p95 of 19×100 and 1×10000 = %.1f, want the 19th value", got)
	}
	h.add(10_000)
	if got := h.quantile(0.95); !healthFigureNear(got, 10_000) {
		t.Fatalf("p95 of 19×100 and 2×10000 = %.1f, want the tail", got)
	}
}

func seedRouteHealthOutcome(t *testing.T, requestID string, at time.Time, channel int, status int, duration int) {
	t.Helper()
	db := CoreDB()
	decision := RoutingDecision{ID: stableRoutingDecisionID(requestID), RequestID: requestID, DecisionAt: at, IsPrimary: true,
		RequestedModel: "rollup-model", ResolvedModel: "rollup-model", StrategyName: "test"}
	if err := db.Create(&decision).Error; err != nil {
		t.Fatal(err)
	}
	outcome := RoutingOutcome{RequestID: requestID, OutcomeAt: at, DecisionID: decision.ID, ChannelID: &channel,
		FinalGroup: ChannelLaneStable, StatusCode: &status, TotalDurationMs: &duration}
	if err := db.Create(&outcome).Error; err != nil {
		t.Fatal(err)
	}
}

func routeHealthSnapshotOf(w RouteHealthWindow, since time.Time) ([]ChannelHealthEvidenceRow, []ChannelHealthBucketRow, []ChannelHealthPercentileRow) {
	evidence := w.Evidence()
	for i := range evidence {
		evidence[i].LastEvidenceAt = ChannelHealthTime{}
	}
	buckets := w.Buckets(since, 7200, 84, true)
	for i := range buckets {
		buckets[i].LastEvidenceAt = ChannelHealthTime{}
	}
	return evidence, buckets, w.Percentiles(RouteHealthPopulation{})
}

// Reading stored hours must give exactly what computing them from raw facts
// gives, and a page must keep working when the rollup task is not running.
func TestRouteHealthRollupMatchesLiveComputation(t *testing.T) {
	db := setupChannelHealthTestDB(t)
	if err := db.Create(&Channel{Id: 31, Name: "rollup-upstream", Status: common.ChannelStatusEnabled}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	since := now.Truncate(2 * time.Hour).Add(2 * time.Hour).Add(-7 * 24 * time.Hour)
	for i := 0; i < 40; i++ {
		status := 200
		if i%7 == 0 {
			status = 502
		}
		seedRouteHealthOutcome(t, "rollup-"+time.Duration(i).String(), now.Add(-time.Duration(i)*97*time.Minute), 31, status, 300+i*40)
	}
	ctx := context.Background()

	live, err := LoadRouteHealthWindow(ctx, since, now)
	if err != nil || len(live.Rows) == 0 {
		t.Fatalf("live window: %+v %v", live.Rows, err)
	}
	if err := RefreshRouteHealthRollup(ctx, now); err != nil {
		t.Fatal(err)
	}
	var stored int64
	db.Model(&RouteHealthHourly{}).Count(&stored)
	if stored == 0 {
		t.Fatal("refresh stored no hours")
	}
	read, err := LoadRouteHealthWindow(ctx, since, now)
	if err != nil {
		t.Fatal(err)
	}
	liveEvidence, liveBuckets, livePercentiles := routeHealthSnapshotOf(live, since)
	readEvidence, readBuckets, readPercentiles := routeHealthSnapshotOf(read, since)
	if !reflect.DeepEqual(liveEvidence, readEvidence) || !reflect.DeepEqual(liveBuckets, readBuckets) || !reflect.DeepEqual(livePercentiles, readPercentiles) {
		t.Fatalf("stored hours differ from live computation\nlive=%+v\nread=%+v", liveEvidence, readEvidence)
	}
	if liveEvidence[0].RequestCount != 40 || liveEvidence[0].ErrorCount != 6 {
		t.Fatalf("evidence = %+v, want 40 requests with 6 failures", liveEvidence[0])
	}

	// A request answered after the last refresh is invisible only while the
	// rollup is fresh; once it is stale the reader computes that hour itself.
	seedRouteHealthOutcome(t, "rollup-late", now.Add(-time.Second), 31, 200, 999)
	fresh, err := LoadRouteHealthWindow(ctx, since, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := fresh.Evidence()[0].RequestCount; got != 40 {
		t.Fatalf("fresh rollup served %d requests, want the 40 it computed", got)
	}
	if err := db.Model(&RouteHealthRollupState{}).Where("name = ?", routeHealthStateName).
		Update("refreshed_at_ms", now.Add(-10*time.Minute).UnixMilli()).Error; err != nil {
		t.Fatal(err)
	}
	stale, err := LoadRouteHealthWindow(ctx, since, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := stale.Evidence()[0].RequestCount; got != 41 {
		t.Fatalf("stale rollup served %d requests, want the late one computed live", got)
	}
	// With no rollup state at all every hour is computed live.
	if err := db.Where("1 = 1").Delete(&RouteHealthRollupState{}).Error; err != nil {
		t.Fatal(err)
	}
	none, err := LoadRouteHealthWindow(ctx, since, now)
	if err != nil || none.Evidence()[0].RequestCount != 41 {
		t.Fatalf("no rollup state: %+v %v", none.Evidence(), err)
	}
}

// A verdict rewritten after the fact (a media job that failed after its 202)
// is corrected by recomputing its hour, not by a compensating write.
func TestRouteHealthRollupFollowsRewrittenVerdicts(t *testing.T) {
	db := setupChannelHealthTestDB(t)
	if err := db.Create(&Channel{Id: 32, Name: "media-upstream", Status: common.ChannelStatusEnabled}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	at := now.Add(-20 * time.Minute)
	seedRouteHealthOutcome(t, "media-job", at, 32, 202, 1500)
	ctx := context.Background()
	if err := RefreshRouteHealthRollup(ctx, now); err != nil {
		t.Fatal(err)
	}
	failed, failedTrue := 502, true
	if err := db.Model(&RoutingOutcome{}).Where("request_id = ?", "media-job").
		Updates(map[string]interface{}{"status_code": failed, "health_failed": failedTrue, "error_code": "upstream_error"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := RefreshRouteHealthRollup(ctx, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var rows []RouteHealthHourly
	if err := db.Where("channel_id = ?", 32).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Samples != 1 || rows[0].Failures != 1 {
		t.Fatalf("rows = %+v, want the one request counted once, as failed", rows)
	}
}

func TestRouteHealthRefreshSchedulesDeepPassesAndRetention(t *testing.T) {
	db := setupChannelHealthTestDB(t)
	now := time.Now().UTC()
	old := RouteHealthHourly{Hour: routeHealthHourOf(now.Add(-40 * 24 * time.Hour)), ModelName: "old", Lane: ChannelLaneStable, ChannelID: 1, Kind: ChannelHealthKindTraffic, Samples: 1}
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := RefreshRouteHealthRollup(ctx, now); err != nil {
		t.Fatal(err)
	}
	state, found, err := RouteHealthRollupStatus(ctx)
	if err != nil || !found || state.ThroughHour != routeHealthHourOf(now) || state.DeepRefreshedAtMs != now.UnixMilli() {
		t.Fatalf("state = %+v found=%v err=%v", state, found, err)
	}
	var kept int64
	db.Model(&RouteHealthHourly{}).Where("model_name = ?", "old").Count(&kept)
	if kept != 0 {
		t.Fatal("hours past retention survived a deep pass")
	}
	later := now.Add(5 * time.Minute)
	if err := RefreshRouteHealthRollup(ctx, later); err != nil {
		t.Fatal(err)
	}
	state, _, _ = RouteHealthRollupStatus(ctx)
	if state.DeepRefreshedAtMs != now.UnixMilli() || state.RefreshedAtMs != later.UnixMilli() {
		t.Fatalf("a refresh five minutes later must stay shallow: %+v", state)
	}
}

func TestRouteHealthPercentilesLeaveOutAttemptsAndParkedRoutes(t *testing.T) {
	encode := func(values ...int64) string {
		var h routeHealthHistogram
		for _, v := range values {
			h.add(v)
		}
		return h.encode()
	}
	window := RouteHealthWindow{Rows: []RouteHealthHourly{
		{Hour: 3600, ModelName: "m", Lane: "stable", ChannelID: 1, Kind: ChannelHealthKindTraffic, Samples: 2, DurationHist: encode(100, 100)},
		{Hour: 3600, ModelName: "m", Lane: "stable", ChannelID: 1, Kind: RouteHealthKindAttempt, Samples: 5, DurationHist: encode(9000, 9000, 9000, 9000, 9000)},
		{Hour: 3600, ModelName: "m", Lane: "stable", ChannelID: 2, Kind: ChannelHealthKindTraffic, Samples: 5, DurationHist: encode(9000, 9000, 9000, 9000, 9000)},
	}}
	rows := window.Percentiles(RouteHealthPopulation{Current: map[string]bool{ChannelHealthCellKey("m", "stable", 1): true}})
	if len(rows) != 1 || !healthFigureNear(rows[0].P95LatencyMs, 100) {
		t.Fatalf("percentiles = %+v, want only channel 1's answers", rows)
	}
	channels := window.ChannelPercentiles(nil)
	sort.Slice(channels, func(i, j int) bool { return channels[i].ChannelId < channels[j].ChannelId })
	if len(channels) != 2 || !healthFigureNear(channels[0].P95LatencyMs, 9000) {
		t.Fatalf("upstream percentiles = %+v, want channel 1's attempts counted", channels)
	}
}

func TestChartWindowPoolsHourlySamples(t *testing.T) {
	var rows []RouteHealthHourly
	for i, n := range []int{200, 99, 1} {
		var h routeHealthHistogram
		var speed OutputSpeedHistogram
		for range n {
			speed.Add([]int64{1000, 50, 2}[i], 1000)
			h.add([]int64{9999, 100, 1000}[i])
		}
		rows = append(rows, RouteHealthHourly{ModelName: "test", Lane: "stable", Hour: int64(i+1) * 3600, TTFTHist: h.encode(), SpeedHist: speed.Bins.encode()})
	}
	got := (RouteHealthWindow{Rows: rows}).Percentiles(RouteHealthPopulation{ChartSince: 7200})[0]
	if got.Recent.TTFTP95Ms > 150 || got.Recent.TTFTP50Ms < 90 || !healthFigureNear(got.Recent.OutputTPS, 50) || got.TTFTP50Ms < 9000 {
		t.Fatalf("unexpected chart stats: %+v", got)
	}
}

func TestPostgresIncrementalHealthDiagnostics(t *testing.T) {
	db := routingQueryPostgresFixture(t)
	if err := cacheValidatedSchemaVersion(db, schemaVersionLog); err != nil {
		t.Fatal(err)
	}
	ctx := ChannelHealthAnalysisContext(context.Background())
	now := time.Now().UTC().Truncate(time.Hour).Add(57 * time.Minute)
	start := now.Truncate(time.Hour).Add(-3 * time.Hour)
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO telemetry_channels (id,name,status) VALUES (7,'example',1)")
	exec("INSERT INTO routing_decision_legacy (id,request_id,decision_at,is_primary,strategy_name,requested_model,resolved_model) VALUES (31,'d',?,true,'baseline','m','m')", start)
	for i, minute := range []int{5, 25, 65, 125, 185, 236} {
		at := start.Add(time.Duration(minute) * time.Minute)
		exec("INSERT INTO channel_probe_result (request_ts,id,model_name,lane,channel_id,probed_at,success,latency_ms,skipped,error_message) VALUES (0,?,'m','stable',7,?,?,200,false,'test')", i+1, at, i == 2)
		exec("INSERT INTO routing_outcome_legacy (request_id,outcome_at,decision_id,channel_id,final_group,status_code,error_code) VALUES (?, ?,31,7,'stable',400,'bad_request_body')", strconv.Itoa(i), at)
	}
	from := start.Add(10 * time.Minute)
	read := func() ([]ChannelHealthRejectedRow, []ChannelHealthProbeStreak) {
		t.Helper()
		rejected, err := QueryChannelHealthRejectedContext(ctx, from, now)
		if err != nil {
			t.Fatal(err)
		}
		probes, err := QueryChannelHealthProbeStreaksContext(ctx, from)
		if err != nil {
			t.Fatal(err)
		}
		return rejected, probes
	}
	wantR, wantP := read()
	if len(wantR) != 1 || wantR[0].Count != 5 || len(wantP) != 1 || wantP[0].ConsecutiveFailures != 3 {
		t.Fatalf("raw %v %v", wantR, wantP)
	}
	state := RouteHealthRollupState{Name: routeHealthStateName, ThroughHour: start.Unix()}
	if err := db.Create(&state).Error; err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO route_health_diagnostics(hour,checked) VALUES (?,0)", start.Add(-31*24*time.Hour).Unix())
	for i := 0; i < 2; i++ {
		if err := RefreshRouteHealthRollup(ctx, now.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
		gotR, gotP := read()
		if !reflect.DeepEqual(wantR, gotR) || !reflect.DeepEqual(wantP, gotP) {
			t.Fatalf("diagnostics %v %v vs %v %v", gotR, gotP, wantR, wantP)
		}
	}
	var count int64
	if err := db.Model(&routeHealthDiagnostic{}).Where("hour < ?", now.Add(-30*24*time.Hour).Truncate(time.Hour).Unix()).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("cleanup %d %v", count, err)
	}
	var stored []RouteHealthHourly
	if err := db.Where("hour >= ?", start.Unix()).Find(&stored).Error; err != nil {
		t.Fatal(err)
	}
	sortRouteHealthRows(stored)
	raw, err := ComputeRouteHealthHours(ctx, start, now)
	if err != nil || len(raw) == 0 || !reflect.DeepEqual(stored, raw) {
		t.Fatalf("hourly %v vs %v: %v", stored, raw, err)
	}
	exec("DELETE FROM route_health_diagnostics WHERE hour=?", start.Add(time.Hour).Unix())
	gotR, gotP := read()
	if !reflect.DeepEqual(wantR, gotR) || !reflect.DeepEqual(wantP, gotP) {
		t.Fatal("gap changed evidence")
	}
	// A late success resets a streak even if its hour was already closed.
	exec("INSERT INTO channel_probe_result (request_ts,id,model_name,lane,channel_id,probed_at,success,latency_ms,skipped) VALUES (0,42,'m','stable',7,?,true,200,false)", start.Add(160*time.Minute))
	exec("UPDATE routing_outcome_legacy SET error_code='' WHERE request_id='3'")
	if err := RefreshRouteHealthRollup(ctx, now.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	gotR, gotP = read()
	if len(gotR) != 1 || gotR[0].Count != 4 || len(gotP) != 1 || gotP[0].ConsecutiveFailures != 2 {
		t.Fatalf("late facts: %v %v", gotR, gotP)
	}
	// Stop the worker and change a covered hour: readers must use raw evidence.
	exec("UPDATE route_health_rollup_state SET refreshed_at_ms=0")
	exec("UPDATE routing_outcome_legacy SET error_code='' WHERE request_id='4'")
	gotR, _ = read()
	if len(gotR) != 1 || gotR[0].Count != 3 {
		t.Fatalf("stalled worker served stale rejections: %+v", gotR)
	}

}

func TestHealthRepairCadence(t *testing.T) {
	now := time.Now().UTC()
	h := routeHealthHourOf(now)
	seen := map[int64]int64{}
	for i := int64(1); i < 48; i++ {
		seen[h-i*3600] = now.UnixMilli()
	}
	seen[h-50*3600] = -1
	for _, tc := range []struct {
		after time.Duration
		count int
	}{{0, 1}, {5 * time.Minute, 2}, {15 * time.Minute, 3}, {23 * time.Hour, 3}, {24 * time.Hour, 4}} {
		got := healthRepairs(h, now.Add(tc.after), seen)
		if len(got) != tc.count || got[min(tc.count-1, 2)] != h-50*3600 {
			t.Fatalf("%v: %v", tc, got)
		}
	}
}

// Both paths run on the same server and data. Use the median to tolerate
// scheduler noise. A fast but incomplete answer must still fail.
func TestPostgresHealthReadBudget(t *testing.T) {
	db := routingQueryPostgresFixture(t)
	if err := cacheValidatedSchemaVersion(db, schemaVersionLog); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	end := time.Now().UTC().Truncate(time.Hour)
	start := end.Add(-24 * time.Hour)
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO channel_probe_result(request_ts,id,model_name,lane,channel_id,probed_at,success,skipped,error_message) SELECT 0,i,'m','stable',1+i%200,?::timestamptz-i*interval '800 milliseconds',i%31<>0,false,'timeout' FROM generate_series(1,100000) i", end)
	exec("CREATE INDEX probe_time_budget ON channel_probe_result(probed_at)")
	exec("ANALYZE channel_probe_result")
	exec("INSERT INTO routing_decision_legacy (id,request_id,decision_at,is_primary,strategy_name,requested_model,resolved_model) VALUES (31,'d',?,true,'baseline','m','m')", start)
	exec("INSERT INTO routing_outcome_legacy(request_id,outcome_at,decision_id,channel_id,final_group,status_code,error_code) SELECT i::text,?::timestamptz-i*interval '800 milliseconds',31,7,'stable',400,'bad_request_body' FROM generate_series(1,100000) i", end)
	exec("CREATE INDEX outcome_time_budget ON routing_outcome_legacy(outcome_at)")
	exec("ANALYZE routing_outcome_legacy")
	exec("INSERT INTO route_health_rollup_state(name,through_hour,refreshed_at_ms) VALUES (?,?,?)", routeHealthStateName, end.Unix(), time.Now().UnixMilli())
	for h := start; h.Before(end); h = h.Add(time.Hour) {
		if err := storeDiagnostic(ctx, db, h.Unix(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	var raw, warm []time.Duration
	for i := 0; i < 3; i++ {
		a := time.Now()
		rows, err := rawProbeStreaks(ctx, start, time.Time{})
		if err != nil || len(rows) != 200 {
			t.Fatalf("baseline %d %v", len(rows), err)
		}
		raw = append(raw, time.Since(a))
		a = time.Now()
		got, err := QueryChannelHealthProbeStreaksContext(ctx, start)
		warm = append(warm, time.Since(a))
		if err != nil || len(got) != len(rows) {
			t.Fatalf("covered %d %v", len(got), err)
		}
		want := map[int]ChannelHealthProbeStreak{}
		for _, r := range rows {
			want[r.ChannelID] = r.ChannelHealthProbeStreak
		}
		for _, r := range got {
			if want[r.ChannelID] != r {
				t.Fatal(r)
			}
		}
	}
	for _, v := range [][]time.Duration{raw, warm} {
		sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	}
	t.Logf("100k probes raw=%v covered=%v", raw, warm)
	if warm[1] > 500*time.Millisecond || warm[1]*2 > raw[1] {
		t.Fatal("covered median exceeded budget")
	}

	raw, warm = nil, nil
	for i := 0; i < 3; i++ {
		a := time.Now()
		rows, err := rawHealthRejected(ctx, start, end)
		if err != nil || len(rows) != 1 || rows[0].Count != 100000 {
			t.Fatalf("baseline %v %v", rows, err)
		}
		raw = append(raw, time.Since(a))
		a = time.Now()
		got, err := QueryChannelHealthRejectedContext(ctx, start, end)
		warm = append(warm, time.Since(a))
		if err != nil || !reflect.DeepEqual(got, rows) {
			t.Fatalf("covered %v %v", got, err)
		}
	}
	for _, v := range [][]time.Duration{raw, warm} {
		sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	}
	t.Logf("100k rejected raw=%v covered=%v", raw, warm)
	if warm[1] > 500*time.Millisecond || warm[1]*2 > raw[1] {
		t.Fatal("covered rejection median exceeded budget")
	}
}
