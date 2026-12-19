package model

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/pkg/billing"
	"gorm.io/gorm"
)

// Slices answer from latency histograms; everything else must match the raw
// view-join queries exactly. A bucket midpoint is within 9.6% of its values,
// and PERCENTILE_CONT interpolates between neighbours, so allow 20% + 10 ms.
func requireUsageSliceLatency(t *testing.T, label string, want, got []DashboardUsageDimensionRow) {
	t.Helper()
	if len(want) != len(got) {
		return // the DeepEqual below reports the difference
	}
	for i := range want {
		if math.Abs(want[i].P95LatencyMs-got[i].P95LatencyMs) > 0.2*want[i].P95LatencyMs+10 {
			t.Fatalf("%s row %d p95 %v, raw %v", label, i, got[i].P95LatencyMs, want[i].P95LatencyMs)
		}
		if math.Abs(want[i].AvgLatencyMs-got[i].AvgLatencyMs) > 1e-9*math.Max(1, want[i].AvgLatencyMs) {
			t.Fatalf("%s row %d avg %v, raw %v", label, i, got[i].AvgLatencyMs, want[i].AvgLatencyMs)
		}
		got[i].P95LatencyMs, got[i].AvgLatencyMs = want[i].P95LatencyMs, want[i].AvgLatencyMs
	}
}

func requireSameUsage(t *testing.T, want, got interface{}) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		a, _ := json.Marshal(want)
		b, _ := json.Marshal(got)
		t.Fatalf("slices differ from the raw read\nraw=%s\nslices=%s", a, b)
	}
}

// legacyAdminDashboardUserRows is the raw filtered user tab before slices.
func legacyAdminDashboardUserRows(filters DashboardUsageLogFilters, start, end int64) ([]DashboardUsageDimensionRow, error) {
	window := normalizeDashboardUsageWindow(start, end)
	userNameExpr := "COALESCE(NULLIF(logs.username, ''), 'unknown')"
	tx := dashboardUsageBaseQuery(window)
	limit := 50
	if filters.UserID > 0 {
		tx = tx.Where("logs.user_id = ?", filters.UserID)
		limit = 1
	} else if filters.Username != "" {
		tx = tx.Where("logs.username = ?", filters.Username)
		limit = 1
	}
	if filters.Group != "" {
		tx = tx.Where(`logs."group" = ?`, filters.Group)
	}
	if filters.ChannelID > 0 {
		tx = tx.Where("logs.channel_id = ?", filters.ChannelID)
	}
	groupExpr := "logs.user_id, " + userNameExpr
	if filters.UserID > 0 {
		userNameExpr = "MAX(" + userNameExpr + ")"
		groupExpr = "logs.user_id"
	}
	return legacyScanDashboardUsageRows(tx, "logs.user_id", userNameExpr, groupExpr, limit)
}

func legacyOverviewClientRows(start, end int64) ([]overviewClientRow, error) {
	var rows []overviewClientRow
	err := TelemetryDB().Model(&Log{}).
		Select("COALESCE(NULLIF(client_framework, ''), 'unknown') AS client, COUNT(DISTINCT user_id) AS users, COUNT(*) AS reqs, "+
			"COALESCE(SUM(prompt_tokens + completion_tokens), 0) AS tokens, COALESCE(SUM(amount_microusd), 0) AS amount").
		Where("type = ? AND created_at >= ? AND created_at < ?", LogTypeConsume, start, end).
		Group("COALESCE(NULLIF(client_framework, ''), 'unknown')").Scan(&rows).Error
	sort.Slice(rows, func(i, j int) bool { return rows[i].Client < rows[j].Client })
	return rows, err
}

func TestPostgresUsageSlicesMatchRawReads(t *testing.T) {
	db, access, start, end := dashboardProjectionPostgresFixture(t)
	// Slices fold each log with the outcomes the raw reads join to it, so a
	// request with two outcome copies counts twice in both, but the client mix
	// reads logs alone. Production has no such request (2026-10-16: no request
	// id on two log rows' outcomes); drop the fixture's.
	if err := db.Exec("DELETE FROM logs WHERE request_id IN ('duplicate-json-physical', 'mismatched-json-id')").Error; err != nil {
		t.Fatal(err)
	}
	// Spread the fixture over the facts the slices key on.
	if err := db.Exec(`UPDATE logs SET "group" = CASE WHEN user_id % 2 = 0 THEN 'agent' ELSE 'stable' END,
		channel_id = user_id % 3 + 1,
		client_framework = CASE user_id % 3 WHEN 0 THEN 'claude-code' WHEN 1 THEN '' ELSE 'codex' END`).Error; err != nil {
		t.Fatal(err)
	}
	// Rejected requests count toward the project's error total only.
	for i := 0; i < 4; i++ {
		row := Log{PublicID: fmt.Sprintf("log_rejected_%d", i), RequestID: fmt.Sprintf("rejected-%d", i), RequestTS: (start + 40 + int64(i)) * 1000,
			CreatedAt: start + 40 + int64(i)*1500, Type: LogTypeError, UserId: 2 + i%2, TokenId: 5, ModelName: "model-01", ProjectID: 42, PayerUserID: 1}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	first := dashboardRollupHour(start) - 3*3600
	if err := rebuildUsageSlices(context.Background(), db, time.Unix(first, 0), time.Unix(dashboardRollupHour(end)+4*3600, 0)); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&DashboardUsageHourlySlice{}).Count(&count).Error; err != nil || count == 0 {
		t.Fatalf("no slices built: %d %v", count, err)
	}
	hour := dashboardRollupHour(start)
	windows := []struct {
		name     string
		from, to int64
	}{
		{"partial-hours-read-raw", start, end},
		{"whole-hours-read-slices", hour - 3600, hour + 2*3600 - 1},
		{"mixed", start + 300, hour + 3*3600 - 1},
		{"empty", end + 100000, end + 100100},
	}
	accesses := map[string]ProjectLogAccess{"manager": access}
	member := access
	member.Viewer.Role, member.Viewer.UserID = ProjectRoleMember, 2
	accesses["member"] = member
	actor := access
	actorID := 3
	actor.ActorID = &actorID
	accesses["actor"] = actor
	token := access
	token.TokenID = 5
	accesses["token"] = token
	stranger := access
	stranger.Viewer.ProjectID = 7
	accesses["foreign-viewer"] = stranger
	for _, window := range windows {
		t.Run(window.name, func(t *testing.T) {
			for name, scoped := range accesses {
				want, err := legacyBuildProjectDashboardUsage(scoped, window.from, window.to)
				if err != nil {
					t.Fatal(err)
				}
				got, err := BuildProjectDashboardUsageContext(context.Background(), scoped, window.from, window.to)
				if err != nil {
					t.Fatal(err)
				}
				if len(want.ByUser) == 0 && len(got.ByUser) == 0 {
					want.ByUser, got.ByUser = nil, nil
				}
				if want.TimeSeries == nil {
					want.TimeSeries = []DashboardUsageTimeRow{}
				}
				requireUsageSliceLatency(t, name+" by model", want.ByModel, got.ByModel)
				requireUsageSliceLatency(t, name+" by key", want.ByKey, got.ByKey)
				requireUsageSliceLatency(t, name+" by user", want.ByUser, got.ByUser)
				requireSameUsage(t, want, got)
				if name == "manager" && window.name != "empty" && (got.Totals.RequestCount == 0 || got.Totals.ErrorCount == 0 && window.name != "mixed") {
					t.Fatalf("%s window read nothing: %+v", window.name, got.Totals)
				}
			}
			for _, filters := range []DashboardUsageLogFilters{
				{UserID: 2}, {Username: "user-03"}, {Group: "agent"}, {ChannelID: 2}, {Group: "stable", ChannelID: 3}, {UserID: 99999},
			} {
				want, err := legacyAdminDashboardUserRows(filters, window.from, window.to)
				if err != nil {
					t.Fatal(err)
				}
				got, err := BuildAdminDashboardUserRowsContext(context.Background(), filters, window.from, window.to)
				if err != nil {
					t.Fatal(err)
				}
				if len(want) == 0 && len(got) == 0 {
					continue
				}
				requireUsageSliceLatency(t, fmt.Sprintf("users %+v", filters), want, got)
				requireSameUsage(t, want, got)
			}
			ctx := context.Background()
			raw := dashboardUsageBaseQuery(normalizeDashboardUsageWindow(window.from, window.to))
			models := []string{"model-01", "model-02"}
			name := "COALESCE(NULLIF(logs.model_name, ''), 'unknown')"
			wantModels, err := scanDashboardUsageRows(raw.Session(&gorm.Session{}).Where("logs.model_name IN ?", models), "0", name, name, len(models))
			if err != nil {
				t.Fatal(err)
			}
			gotModels, err := BuildAdminDashboardModelRowsContext(ctx, models, window.from, window.to)
			if err != nil {
				t.Fatal(err)
			}
			if len(wantModels) > 0 || len(gotModels) > 0 {
				requireUsageSliceLatency(t, "model spend", wantModels, gotModels)
				requireSameUsage(t, wantModels, gotModels)
			}
			channels := []int{2, 3}
			wantChannels, err := scanDashboardUsageRows(raw.Session(&gorm.Session{}).Where("logs.channel_id IN ?", channels), "logs.channel_id", "''", "logs.channel_id", len(channels))
			if err != nil {
				t.Fatal(err)
			}
			gotChannels, err := BuildAdminDashboardChannelRowsContext(ctx, channels, window.from, window.to)
			if err != nil {
				t.Fatal(err)
			}
			if len(wantChannels) > 0 || len(gotChannels) > 0 {
				requireUsageSliceLatency(t, "channel spend", wantChannels, gotChannels)
				requireSameUsage(t, wantChannels, gotChannels)
			}
			want, err := legacyOverviewClientRows(window.from, window.to+1)
			if err != nil {
				t.Fatal(err)
			}
			got, err := overviewClientRowsFromSlicesContext(context.Background(), window.from, window.to+1)
			if err != nil {
				t.Fatal(err)
			}
			sort.Slice(got, func(i, j int) bool { return got[i].Client < got[j].Client })
			if len(want) == 0 && len(got) == 0 {
				return
			}
			requireSameUsage(t, want, got)
		})
	}
}

// The batched consumer and a rebuild from the log must produce the same
// slices, and a replayed batch must not count twice.
func TestPostgresUsageSliceWriterMatchesRebuild(t *testing.T) {
	_, db := postgresTelemetryFixture(t)
	if err := migrateTelemetryPartitions(db); err != nil {
		t.Fatal(err)
	}
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = oldRedis })
	events := []relayResultEvent{}
	for i := 0; i < 6; i++ {
		event := telemetryFixture(common.GenerateRequestID())
		log := *event.ConsumeLog
		log.ClientFramework, log.Group = []string{"codex", "claude-code"}[i%2], "stable"
		cached, upstream, gross, status := 3*i, 0.0001*float64(i+1), 0.00005, 200+300*(i%2)
		outcome := *event.RoutingOutcome
		outcome.CachedInputTokens, outcome.UpstreamCostUSD, outcome.GrossMarginUSD, outcome.StatusCode = &cached, &upstream, &gross, &status
		if i == 5 {
			log.Type = LogTypeError
			log.AmountMicrousd = billing.MicroUSD(0)
		}
		event.ConsumeLog, event.RoutingOutcome = &log, &outcome
		events = append(events, event)
	}
	for replay := 0; replay < 2; replay++ {
		if err := persistRelayResultBatch(events); err != nil {
			t.Fatal(err)
		}
	}
	read := func() []DashboardUsageHourlySlice {
		var rows []DashboardUsageHourlySlice
		if err := db.Order("log_type, client").Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		for i := range rows {
			rows[i].ID = 0
			rows[i].LatencyBuckets = strings.ReplaceAll(rows[i].LatencyBuckets, " ", "")
		}
		return rows
	}
	written := read()
	if len(written) != 3 || written[0].RequestCount+written[1].RequestCount != 5 || written[2].LogType != LogTypeError {
		t.Fatalf("writer slices: %+v", written)
	}
	now := time.Now().UTC()
	if err := rebuildUsageSlices(context.Background(), db, now.Add(-2*time.Hour), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	rebuilt := read()
	for i := range rebuilt {
		// The rebuild sums dollars in SQL row order; compare to the microdollar.
		if i < len(written) && math.Abs(rebuilt[i].UpstreamCostUSD-written[i].UpstreamCostUSD) < 1e-12 {
			rebuilt[i].UpstreamCostUSD = written[i].UpstreamCostUSD
		}
		if i < len(written) && math.Abs(rebuilt[i].GrossMarginUSD-written[i].GrossMarginUSD) < 1e-12 {
			rebuilt[i].GrossMarginUSD = written[i].GrossMarginUSD
		}
	}
	requireSameUsage(t, written, rebuilt)
}

// Reading a partial hour must stay on the hour's own logs.
func TestPostgresUsageSliceEdgesStayBounded(t *testing.T) {
	db, access, start, _ := dashboardProjectionPostgresFixture(t)
	if err := rebuildUsageSlices(context.Background(), db, time.Unix(dashboardRollupHour(start)-3*3600, 0), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var statements []string
	record := func(tx *gorm.DB) { statements = append(statements, tx.Statement.SQL.String()) }
	if err := db.Callback().Query().After("gorm:query").Register("test:slice-sql", record); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Row().After("gorm:row").Register("test:slice-row-sql", record); err != nil {
		t.Fatal(err)
	}
	hour := dashboardRollupHour(start)
	if _, err := BuildProjectDashboardUsageContext(context.Background(), access, hour-3600, hour+3*3600-1); err != nil {
		t.Fatal(err)
	}
	if len(statements) == 0 {
		t.Fatal("no statement observed")
	}
	for _, sql := range statements {
		if strings.Contains(sql, "FROM logs") || strings.Contains(sql, `FROM "logs"`) {
			t.Fatalf("a whole-hour window read the log: %s", sql)
		}
	}
}

// The online prefill builds closed hours and records where it stopped; the
// stopped-writer step builds the rest once.
func TestPostgresSchema34PrefillThenStep(t *testing.T) {
	db, _, start, _ := dashboardProjectionPostgresFixture(t)
	// A request in the current hour, which only the schema step may build.
	if err := db.Create(&Log{PublicID: "log_live", RequestID: "live", RequestTS: time.Now().UnixMilli(), CreatedAt: time.Now().Unix(), Type: LogTypeConsume, UserId: 1, ModelName: "live", AmountMicrousd: 5, ProjectID: 42}).Error; err != nil {
		t.Fatal(err)
	}
	count := func() int64 {
		var n int64
		if err := db.Model(&DashboardUsageHourlySlice{}).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := PrefillSchema34(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var marker SchemaVersion
	if err := db.Where("scope = ?", usageSlicesPrefillMarker).First(&marker).Error; err != nil {
		t.Fatal(err)
	}
	var live int64
	if err := db.Model(&DashboardUsageHourlySlice{}).Where("model_name = ?", "live").Count(&live).Error; err != nil || live != 0 {
		t.Fatalf("prefill built a young hour: %d %v", live, err)
	}
	prefilled := count()
	for i := 0; i < 2; i++ {
		if err := migrateSchema34Telemetry(db); err != nil {
			t.Fatal(err)
		}
	}
	stepped := count()
	if err := db.Model(&DashboardUsageHourlySlice{}).Where("model_name = ?", "live").Count(&live).Error; err != nil || live != 1 {
		t.Fatalf("schema step left the current hour: %d %v", live, err)
	}
	if stepped < prefilled+1 {
		t.Fatalf("schema step lost prefilled slices: %d -> %d", prefilled, stepped)
	}
	// The result equals one rebuild of everything.
	if err := rebuildUsageSlices(context.Background(), db, time.Unix(dashboardRollupHour(start)-6*3600, 0), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if rebuilt := count(); rebuilt != stepped {
		t.Fatalf("prefill + step built %d slices, a full rebuild %d", stepped, rebuilt)
	}
}

// A media job's charge is written outside the batched consumer; it must land
// in the same slice a rebuild would give it, outcome join included.
func TestPostgresUsageSliceStableLogMatchesRebuild(t *testing.T) {
	_, db := postgresTelemetryFixture(t)
	if err := migrateTelemetryPartitions(db); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	write := func(i int) {
		t.Helper()
		requestID := common.GenerateRequestID()
		upstream, status := 0.002*float64(i+1), 200
		outcome := RoutingOutcome{RequestID: requestID, OutcomeAt: now.Add(-time.Duration(i) * time.Minute), UpstreamCostUSD: &upstream, StatusCode: &status}
		if err := db.Table("routing_outcome_legacy").Create(&outcome).Error; err != nil {
			t.Fatal(err)
		}
		log := &Log{RequestID: requestID, Type: LogTypeConsume, CreatedAt: now.Add(-time.Duration(i) * time.Minute).Unix(), UserId: 9, ProjectID: 3, TokenId: 4, ModelName: "video-model", AmountMicrousd: billing.MicroUSD(1000 * (i + 1))}
		if err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(log).Error; err != nil {
				return err
			}
			return recordUsageSlicesForLogTx(tx, log)
		}); err != nil {
			t.Fatal(err)
		}
	}
	write(0)
	write(1)
	read := func() []DashboardUsageHourlySlice {
		var rows []DashboardUsageHourlySlice
		if err := db.Order("bucket_hour").Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		for i := range rows {
			rows[i].ID = 0
			rows[i].LatencyBuckets = strings.ReplaceAll(rows[i].LatencyBuckets, " ", "")
		}
		return rows
	}
	written := read()
	var requests, amount int64
	for _, row := range written {
		requests += row.RequestCount
		amount += row.AmountMicrousd
	}
	if requests != 2 || amount != 3000 {
		t.Fatalf("stable slices: %+v", written)
	}
	if err := rebuildUsageSlices(context.Background(), db, now.Add(-2*time.Hour), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	rebuilt := read()
	for i := range rebuilt {
		if i < len(written) && math.Abs(rebuilt[i].UpstreamCostUSD-written[i].UpstreamCostUSD) < 1e-12 {
			rebuilt[i].UpstreamCostUSD = written[i].UpstreamCostUSD
		}
	}
	requireSameUsage(t, written, rebuilt)
}

// Compare the exact worker and model page reads with their raw populations
// on a busy hour. Empty or cheaper-but-incomplete results must fail too.
func TestPostgresBusyHourBudget(t *testing.T) {
	_, db := postgresTelemetryFixture(t)
	if err := migrateTelemetryPartitions(db); err != nil {
		t.Fatal(err)
	}
	if err := migrateRoutingFactColumns(db); err != nil {
		t.Fatal(err)
	}
	if err := cacheValidatedSchemaVersion(db, schemaVersionLog); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LAZU_LOG_PARTITION_PRUNING", "true")
	ctx := context.Background()
	start := time.Now().UTC().Truncate(time.Hour)
	end := start.Add(time.Hour)
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO telemetry_channels(id,name,status) VALUES(7,'test',1)")
	exec(`INSERT INTO logs(request_ts,public_id,request_id,created_at,type,model_name,channel_id,user_id,amount_microusd,prompt_tokens,completion_tokens,
 ro_request_id,ro_outcome_at,ro_decision_id,ro_status_code,ro_final_group,ro_channel_id,ro_total_duration_ms,ro_ttft_ms,ro_answer_ttft_ms,
 ro_actual_output_tokens,ro_was_streaming,ro_output_span_ms,ro_max_stall_ms,ro_upstream_cost_usd,ro_gross_margin_usd,ro_cached_input_tokens,
 rd_id,rd_request_id,rd_decision_at,rd_is_primary,rd_user_id,rd_prompt_hash,rd_session_id,rd_resolved_model,routing_outcome_json)
 SELECT (extract(epoch FROM stamp)*1000)::bigint,'p'||i,'r'||i,floor(extract(epoch FROM stamp))::bigint,2,'busy',7,5,11,12,13,
 'r'||i,stamp,i,CASE WHEN i%11=0 THEN 500 ELSE 200 END,'stable',7,i%4700,i%410,i%410,300,i%2=0,100+i%1900,i%321,
 0.0001,0.0002,20,i,'r'||i,stamp,true,5,'p'||(i%123),'same','busy','{}'
 FROM (SELECT i,?::timestamptz+i*interval '40 ms' stamp FROM generate_series(0,89999) i) x`, start)
	exec("SET TIME ZONE 'UTC'")
	// Match the schema-33 database default even on a fresh fixture.
	exec("SET jit=off")
	exec("SET max_parallel_workers_per_gather=0")
	exec(`CREATE INDEX logs_late_outcome ON logs(ro_outcome_at) WHERE ro_outcome_at IS NOT NULL AND (request_ts IS NULL OR request_ts < (extract(epoch from ro_outcome_at AT TIME ZONE 'UTC') * 1000) - 86400000 OR request_ts > (extract(epoch from ro_outcome_at AT TIME ZONE 'UTC') * 1000) + 86400000)`)
	exec("CREATE INDEX logs_late_created ON logs(created_at) WHERE " + logDateExceptionSQL)
	exec("ANALYZE logs")
	var oldH, newH, oldU, newU []time.Duration

	filter := func(q *gorm.DB) *gorm.DB { return q.Where("logs.model_name IN ?", []string{"busy"}) }
	read := usageSliceRead{logTypes: []int{LogTypeConsume}, withOutcome: true, raw: filter}
	for i := 0; i < 3; i++ {
		events, args, ok := channelHealthEventsCTE(db, start, end)
		if !ok {
			t.Fatal("missing events")
		}
		var raw []routeHealthEvent
		at := time.Now()
		if err := db.Raw("WITH events AS ("+events+") SELECT e.*,c.name AS channel_name FROM events e LEFT JOIN telemetry_channels c ON e.channel_id=c.id", args...).Scan(&raw).Error; err != nil {
			t.Fatal(err)
		}
		want := aggregateRouteHealthEvents(raw)
		oldH = append(oldH, time.Since(at))
		at = time.Now()
		got, err := computeHealthInterval(db, start, end)
		newH = append(newH, time.Since(at))
		if err != nil || len(raw) != 90000 || !reflect.DeepEqual(want, got) {
			t.Fatalf("health %v: %v / %v", err, want, got)
		}
		at = time.Now()
		read.spendEdge = false
		base, err := loadUsageSlicesContext(ctx, read, start.Unix()+1, end.Unix()-1)
		oldU = append(oldU, time.Since(at))
		if err != nil || len(base) != 1 || base[0].RequestCount != 89950 {
			t.Fatalf("raw spend %v %v", base, err)
		}
		at = time.Now()
		read.spendEdge = true
		compact, err := loadUsageSlicesContext(ctx, read, start.Unix()+1, end.Unix()-1)
		newU = append(newU, time.Since(at))
		if err != nil || len(compact) != len(base) {
			t.Fatalf("spend %v %v", compact, err)
		}
		for j := range base {
			var a, b usageSliceGroup
			a.add(&base[j], true)
			b.add(&compact[j], true)
			if !reflect.DeepEqual(a.result(), b.result()) || !reflect.DeepEqual(a.latency, b.latency) {
				t.Fatalf("different spend %+v %+v", a.result(), b.result())
			}
		}
	}
	median := func(d []time.Duration) time.Duration {
		sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
		return d[1]
	}
	t.Logf("health %v -> %v, spend %v -> %v", median(oldH), median(newH), median(oldU), median(newU))
	at := time.Now()
	if err := BackfillRoutingQuality(ctx, start, start.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := db.Raw("SELECT COUNT(*) FROM logs WHERE ro_user_retried_within_5min AND NOT ro_user_switched_model").Scan(&n).Error; err != nil || n != 7501 {
		t.Fatalf("quality %v %d", err, n)
	}
	t.Logf("quality 7501: %v", time.Since(at))
	if median(newH) > median(oldH) || median(newU) > median(oldU) || median(newH) > 2*time.Second || median(newU) > 2*time.Second || time.Since(at) > 5*time.Second {
		t.Fatal("busy hour exceeded the relative or absolute budget")
	}
}

// A snapshot can live on a different carrier. If the physical log has no
// outcome, both the separate snapshot and unsuppressed history count.
func TestPostgresSpendEdgeCarriers(t *testing.T) {
	db, _, start, end := dashboardProjectionPostgresFixture(t)
	// Mix a dense run of current keys with the fixture's legacy and
	// off-row outcomes. Include an unrelated snapshot inside the range,
	// plus a second carrier for a selected key outside the time window.
	prefix := strings.TrimSuffix(spendKeyAt(start+50), strings.Repeat("0", 16))
	if err := db.Exec(`INSERT INTO logs(request_ts,public_id,request_id,created_at,type,model_name,channel_id,amount_microusd,
		ro_request_id,ro_status_code,ro_total_duration_ms,ro_cached_input_tokens)
		SELECT ?::bigint+i,'edge-'||i,?::text||lpad(i::text,16,'0'),?,2,
			CASE WHEN i=10 THEN 'excluded' ELSE 'dense' END,7,3,
			?::text||lpad(i::text,16,'0'),200,i,i%23 FROM generate_series(1,300) i`,
		(start+50)*1000, prefix, start+50, prefix).Error; err != nil {
		t.Fatal(err)
	}
	// One admission outside the range must still participate in the
	// uniqueness check, even though the charge is inside the hour.
	if err := db.Exec(`UPDATE logs SET request_id='old-id',ro_request_id='old-id' WHERE public_id='edge-2'`).Error; err != nil {
		t.Fatal(err)
	}
	check := func(from, to int64, filter func(*gorm.DB) *gorm.DB) {
		t.Helper()
		read := usageSliceRead{logTypes: []int{LogTypeConsume}, withOutcome: true, raw: filter}
		want, err := loadUsageSlicesContext(context.Background(), read, from, to)
		if err != nil {
			t.Fatal(err)
		}
		read.spendEdge = true
		got, err := loadUsageSlicesContext(context.Background(), read, from, to)
		if err != nil {
			t.Fatal(err)
		}
		requireSameUsage(t, want, got)
	}
	dense := func(q *gorm.DB) *gorm.DB { return q.Where("logs.model_name = ?", "dense") }
	check(start, end+1, dense)
	for i, key := range []string{"old-id", prefix + "0000000000000001"} {
		if err := db.Exec(`INSERT INTO logs(request_ts,public_id,request_id,created_at,type,ro_request_id,ro_status_code,ro_total_duration_ms)
			VALUES (?, ?, ?, ?, 2, ?, 500, 700)`, (start-172800)*1000+int64(i), fmt.Sprintf("extra-%d", i),
			fmt.Sprintf("other-%d", i), start-172800, key).Error; err != nil {
			t.Fatal(err)
		}
		check(start, end+1, dense)
	}
	for _, window := range [][2]int64{{start, end + 1}, {start, start + 1}, {start + 17, start + 3617}} {
		check(window[0], window[1], func(q *gorm.DB) *gorm.DB { return q.Where("logs.model_name <> ?", "excluded") })
	}
}
