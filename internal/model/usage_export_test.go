package model

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestUsageExportQueue(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&UsageExport{}); err != nil {
		t.Fatal(err)
	}
	j := UsageExport{UserID: 1, Source: "manual", ExportParams: ExportParams{Content: "rows", Scope: "self", Columns: []string{"time"}, Filters: ExportFilters{Model: "abc"}}}
	same, other := j, j
	other.UserID = 2
	for _, p := range []*UsageExport{&j, &same, &other} {
		if err := EnqueueUsageExport(db, p); err != nil {
			t.Fatal(err)
		}
	}
	if !same.Deduplicated || j.ID != same.ID || other.ID == j.ID || same.Filters.Model != "abc" {
		t.Fatal(j, same, other)
	}
	claimed, err := ClaimUsageExport(db, time.Now().Unix())
	if err != nil || claimed.ID != j.ID {
		t.Fatal(claimed, err)
	}
	if err := j.ChangeState(db, false); err != nil {
		t.Fatal(err)
	}
	if err := claimed.ChangeState(db, false); err != ErrExportState {
		t.Fatal(err)
	}
	next, err := ClaimUsageExport(db, time.Now().Unix())
	if err != nil || next.ID != other.ID {
		t.Fatal(next, err)
	}
}

func TestPostgresUsageExport(t *testing.T) {
	t.Setenv("LAZU_LOG_PARTITION_PRUNING", "true")
	db, _, start, end := projectLogPagePostgresFixture(t)
	core := CoreDB()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(core.AutoMigrate(&UsageExport{}, &UsageExportSchedule{}))
	must(db.Exec(`INSERT INTO logs(id,public_id,request_ts,created_at,project_id,user_id,type,model_name,amount_microusd)
 SELECT i,'export_'||i,CASE WHEN i=1 THEN 0 ELSE (?::bigint+i%3600)*1000 END,?::bigint+i%3600,
 CASE WHEN i<=100 THEN 42 ELSE 43 END, CASE WHEN i<=100 THEN 1 ELSE 2 END,
 CASE WHEN i=2 THEN 6 WHEN i=3 THEN 5 ELSE 2 END,'m',1 FROM generate_series(1,60000) i`, start, start).Error)
	must(db.Exec("UPDATE logs SET ro_ttft_ms=0,ro_actual_output_tokens=250,completion_tokens=1,ro_output_span_ms=2000,ro_reasoning_kind='summary',ro_answer_ttft_ms=1000,ro_reasoning_tokens=150 WHERE id=1").Error)
	must(db.Exec("ANALYZE logs").Error)
	old := allLogsQuery(0, start, end-1, "", "", 1, "", 0, "", ResolvedLogMatch{}).Where("logs.project_id = ?", 42)
	measureLogQuery(t, db, "previous", newestLogPage(old, 0, 2000).Select("logs.id,logs.created_at,logs.model_name,logs.amount_microusd"), 100)
	must(migrateUsageExports(db))
	must(migrateUsageExports(db))
	must(db.Exec("ANALYZE logs").Error)
	must(db.Exec(`INSERT INTO dashboard_usage_hourly_slices(bucket_hour,project_id,user_id,log_type,model_name,request_count,amount_microusd)
 SELECT ?,project_id,user_id,type,model_name,COUNT(*),SUM(amount_microusd) FROM logs WHERE type IN (2,5) AND created_at>=? AND created_at<? GROUP BY project_id,user_id,type,model_name`, start, start, end).Error)
	j := UsageExport{UserID: 1, ProjectID: 42, Source: "manual", ExportParams: ExportParams{StartAt: start, EndAt: end, Scope: "self", Content: "rows", Format: "csv", Timezone: "UTC", Columns: []string{"time"}}}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func(job UsageExport) {
			defer wg.Done()
			if err := EnqueueUsageExport(core, &job); err != nil {
				t.Error(err)
			}
		}(j)
	}
	wg.Wait()
	ids := make(chan int64, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := ClaimUsageExport(core, start)
			if err != nil {
				t.Error(err)
			}
			if got.ID != 0 {
				ids <- got.ID
			}
		}()
	}
	wg.Wait()
	if len(ids) != 1 {
		t.Fatalf("claims=%d", len(ids))
	}
	r, err := j.Reader(context.Background())
	must(err)
	estimate, err := r.Estimate()
	must(err)
	if estimate.Rows != 100 {
		t.Fatal(estimate)
	}
	count := 0
	measured := false
	must(r.Pages(start, end, func(rows []Log) error {
		count += len(rows)
		for _, row := range rows {
			if row.Id == 1 {
				measured = row.TTFTMs != nil && *row.TTFTMs == 0 && row.OutputTPS != nil && *row.OutputTPS == 100
			}
		}
		return nil
	}))
	if count != 100 || !measured {
		t.Fatal(count)
	}
	var requests, failed int64
	must(r.Summary(start, end, func(a ExportTotals) { requests += a.Requests; failed += a.Failed }, func(rows []Log) error {
		for _, row := range rows {
			if row.Type != LogTypeRefund {
				t.Fatal("unexpected raw summary read")
			}
			requests++
			failed++
		}
		return nil
	}))
	if requests != 100 || failed != 2 {
		t.Fatal(requests, failed)
	}
	q := newestLogPage(r.raw(start, end), 0, 2000).Select(exportLogColumns)
	measureLogQuery(t, db, "export", q, 100)
	if n := logRowsRead(explainLogPage(t, db, q)); n > 300 {
		t.Fatalf("sparse page read %g", n)
	}

	j.Content = "day_model"
	j.Filters = ExportFilters{Status: "failed", ModelMatch: "m"}
	filtered, err := j.Reader(t.Context())
	must(err)
	stats, err := filtered.Estimate()
	must(err)
	if stats.Rows != 1 {
		t.Fatalf("day_model estimate %+v", stats)
	}
	var groups []ExportTotals
	must(filtered.Summary(start, end, func(a ExportTotals) { groups = append(groups, a) }, func(rows []Log) error {
		if len(rows) > 0 {
			t.Fatal("unexpected raw rows")
		}
		return nil
	}))
	if len(groups) != 1 || groups[0].Failed != 2 || groups[0].Requests != 2 || groups[0].Model != "m" {
		t.Fatalf("failed groups %+v", groups)
	}
	// Slices do not say why a request was refused, so a rejection is counted
	// from the requests, for every content.
	j.Filters = ExportFilters{Result: "rejected", Reason: "unknown"}
	rejected, err := j.Reader(t.Context())
	must(err)
	stats, err = rejected.Estimate()
	must(err)
	if stats.Rows != 1 || stats.EarliestSummaryAt != stats.EarliestRowsAt {
		t.Fatalf("rejected estimate %+v", stats)
	}
	count = 0
	must(rejected.Summary(start, end, func(ExportTotals) { t.Fatal("unexpected slice") }, func(rows []Log) error { count += len(rows); return nil }))
	if count != 1 {
		t.Fatalf("rejected rows %d", count)
	}
	// A manager's export covers the team, in the requests and in the slices.
	must(core.AutoMigrate(&ProjectMember{}))
	must(core.Where("project_id = ?", 43).Delete(&ProjectMember{}).Error)
	must(core.Create(&ProjectMember{ProjectID: 43, UserID: 1, Role: ProjectRoleAdmin, Status: ProjectMemberActive}).Error)
	team := j
	team.ProjectID, team.Content, team.Filters = 43, "rows", ExportFilters{Team: true}
	teamReader, err := team.Reader(t.Context())
	must(err)
	stats, err = teamReader.Estimate()
	must(err)
	if stats.Rows != 59900 {
		t.Fatalf("team estimate %+v", stats)
	}
	count = 0
	must(teamReader.Pages(start, end, func(rows []Log) error { count += len(rows); return nil }))
	if count != 59900 {
		t.Fatalf("team rows %d", count)
	}
	measureLogQuery(t, db, "rejected", newestLogPage(rejected.raw(start, end), 0, 2000).Select(exportLogColumns), 1)
	team.Filters.Result, team.Filters.Reason = "rejected", "rate_limit"
	teamReader, err = team.Reader(t.Context())
	must(err)
	measureLogQuery(t, db, "team rejected", newestLogPage(teamReader.raw(start, end), 0, 2000).Select(exportLogColumns), 0)

	// Rewritten and missing hours must be visible to a rerun.
	must(db.Model(&DashboardUsageHourlySlice{}).Where("bucket_hour = ? AND user_id = ? AND log_type = 2", start, 1).Update("amount_microusd", 30).Error)
	var cost int64
	must(r.Summary(start, end, func(a ExportTotals) { cost += a.Cost }, func([]Log) error { return nil }))
	if cost != 32 {
		t.Fatal(cost)
	}
	must(db.Where("bucket_hour = ?", start).Delete(&DashboardUsageHourlySlice{}).Error)
	count = 0
	must(r.Summary(start, end, func(a ExportTotals) { t.Fatal("unexpected slice") }, func(rows []Log) error { count += len(rows); return nil }))
	if count != 100 {
		t.Fatalf("missing-hour fallback %d", count)
	}
}

func measureLogQuery(t *testing.T, db *gorm.DB, label string, q *gorm.DB, expected int) {
	t.Helper()
	dry := q.Session(&gorm.Session{DryRun: true}).Find(&[]Log{})
	var timings []float64
	for range 5 {
		var raw string
		if err := db.Raw("EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+dry.Statement.SQL.String(), dry.Statement.Vars...).Scan(&raw).Error; err != nil {
			t.Fatal(err)
		}
		var plans []struct {
			Time float64 `json:"Execution Time"`
			Plan struct {
				Rows  int `json:"Actual Rows"`
				Hits  int `json:"Shared Hit Blocks"`
				Read  int `json:"Shared Read Blocks"`
				Spill int `json:"Temp Written Blocks"`
			}
		}
		if err := json.Unmarshal([]byte(raw), &plans); err != nil {
			t.Fatal(err)
		}
		p := plans[0]
		timings = append(timings, p.Time)
		if p.Plan.Rows != expected || p.Plan.Spill != 0 {
			t.Fatal(p)
		}
		if len(timings) == 5 {
			slices.Sort(timings)
			t.Logf("%s median=%.3fms rows=%d shared=%d spill=%d max scan=%.0f", label, timings[2], p.Plan.Rows, p.Plan.Hits+p.Plan.Read, p.Plan.Spill, logRowsRead(explainLogPage(t, db, q)))
		}
	}
}

func TestUsageExportSQLitePreviewLimit(t *testing.T) {
	_, db := newLedgerTestDBs(t)
	if err := db.AutoMigrate(&Log{}, &DashboardUsageHourlySlice{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<3619)
 INSERT INTO logs(id,public_id,request_ts,request_id,user_id,type,created_at,model_name)
 SELECT n,'p'||n,n,'r'||n,1,2,n,'test' FROM seq`).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		content   string
		end, rows int64
		capped    bool
	}{
		{"rows", 2000, 1999, false}, {"rows", 2001, 2000, true}, {"rows", 3620, 2000, true},
		{"day", 3620, 1, false}, {"day_model", 3620, 1, true}, {"day_model", 2000, 1, false},
	} {
		j := UsageExport{UserID: 1, ExportParams: ExportParams{StartAt: 1, EndAt: tc.end, Scope: "self", Timezone: "UTC", Content: tc.content}}
		reader, err := j.Reader(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		got, err := reader.Estimate()
		if err != nil || got.Rows != tc.rows || got.RowsAtLeast != tc.capped {
			t.Fatalf("%+v: got %+v, err %v", tc, got, err)
		}
	}
}

// Capture the actual statements Pages executes. A bound on returned rows
// alone cannot catch a sparse filter walking the entire history.
func TestPostgresUsageExportSparseWindows(t *testing.T) {
	t.Setenv("LAZU_LOG_PARTITION_PRUNING", "true")
	db, _, start, _ := projectLogPagePostgresFixture(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(migrateUsageExports(db))
	const daily = 40000
	const days = 8
	end := start + days*secondsInDay
	// One late admission lives in a different partition. Every day also
	// has a matching event exactly on the lower boundary.
	must(db.Exec(`INSERT INTO logs(id,public_id,request_ts,created_at,user_id,type,model_name,token_name,content)
 SELECT i,'sparse_'||i,CASE WHEN i=500 THEN 0 ELSE at*1000 END,at,1,
 CASE WHEN i%100=0 THEN 5 ELSE 2 END,
 CASE WHEN i%500=0 THEN 'rare' ELSE 'common' END,
 CASE WHEN i%1000=0 THEN 'tkn-rare' ELSE 'common' END,repeat('x',80)
 FROM (SELECT i,?::bigint+((i-1)/40000)*86400+(i%40000)*2 AS at
 FROM generate_series(1,320000) i) fixture`, start).Error)
	must(db.Exec("ANALYZE logs").Error)
	var statements []string
	must(db.Callback().Query().After("gorm:query").Register("test:export-window", func(tx *gorm.DB) {
		if len(tx.Statement.Selects) == 1 && tx.Statement.Selects[0] == exportLogColumns {
			statements = append(statements, db.Dialector.Explain(tx.Statement.SQL.String(), tx.Statement.Vars...))
		}
	}))
	for _, tc := range []struct {
		name   string
		filter ExportFilters
		count  int
	}{
		{"model", ExportFilters{Model: "rare"}, 640},
		{"key", ExportFilters{Token: "tkn-rare"}, 320},
		{"failed", ExportFilters{Status: "failed"}, 3200},
	} {
		j := UsageExport{ExportParams: ExportParams{Scope: "global", Content: "rows", StartAt: start, EndAt: end, Filters: tc.filter}}
		reader, err := j.Reader(t.Context())
		must(err)
		var want []int
		must(orderLogsNewestFirst(reader.raw(start, end)).Pluck("logs.id", &want).Error)
		if len(want) != tc.count {
			t.Fatalf("%s: baseline count %d", tc.name, len(want))
		}
		before := newestLogPage(reader.raw(start, end), 0, exportPageSize).Select(exportLogColumns)
		measureLogQuery(t, db, tc.name+" unbounded first", before, min(exportPageSize, len(want)))
		t.Logf("%s unbounded total scanned=%.0f", tc.name, exportRowsScanned(t, db, before))
		var got []int
		statements = nil
		must(reader.Pages(start, end, func(rows []Log) error {
			for _, row := range rows {
				got = append(got, row.Id)
			}
			return nil
		}))
		if !slices.Equal(got, want) || len(statements) != days || reader.ScannedSeconds != end-start {
			t.Fatalf("%s: rows=%d statements=%d scanned=%d", tc.name, len(got), len(statements), reader.ScannedSeconds)
		}
		for i, sql := range statements {
			q := db.Raw(sql)
			if scanned := exportRowsScanned(t, db, q); scanned > daily+10 {
				t.Fatalf("%s window %d read %.0f rows", tc.name, i, scanned)
			}
			if i == 0 || i == days-1 {
				measureLogQuery(t, db, tc.name+" bounded", q, tc.count/days)
				t.Logf("%s bounded window=%d total scanned=%.0f", tc.name, i, exportRowsScanned(t, db, q))
			}
		}
	}
}

func TestUsageExportWindowEdges(t *testing.T) {
	_, db := newLedgerTestDBs(t)
	if err := db.AutoMigrate(&Log{}); err != nil {
		t.Fatal(err)
	}
	const from int64 = 101
	const to = from + 2*secondsInDay + 17
	// The newest window has a tie spanning pages, followed by an empty
	// window and a partial one. Both outer sentinels must be excluded.
	if err := db.Exec(`WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<2005)
 INSERT INTO logs(id,public_id,request_ts,request_id,user_id,type,created_at)
 SELECT n,'p'||n,n,'r'||n,1,2,CASE n WHEN 1 THEN ? WHEN 2 THEN ? WHEN 3 THEN ? WHEN 2005 THEN ? ELSE ? END FROM seq`,
		from-1, from, from+16, to, to-secondsInDay).Error; err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"rows", "day"} {
		job := UsageExport{UserID: 1, ExportParams: ExportParams{Scope: "self", Content: content, StartAt: from, EndAt: to}}
		r, err := job.Reader(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var sizes []int
		var progress []int64
		next := 2004
		visit := func(rows []Log) error {
			sizes = append(sizes, len(rows))
			progress = append(progress, r.ScannedSeconds)
			for _, row := range rows {
				if row.Id != next {
					t.Fatalf("got %d want %d", row.Id, next)
				}
				next--
			}
			return nil
		}
		if content == "rows" {
			err = r.Pages(from, to, visit)
		} else {
			err = r.Summary(from, to, func(ExportTotals) { t.Fatal("unexpected rollup") }, visit)
		}
		if err != nil || next != 1 || !slices.Equal(sizes, []int{2000, 1, 0, 2}) || !slices.Equal(progress, []int64{0, secondsInDay, 2 * secondsInDay, to - from}) {
			t.Fatalf("%s: sizes=%v progress=%v next=%d err=%v", content, sizes, progress, next, err)
		}
	}
}

// EXPLAIN reports per-worker averages. Include both ordinary and late
// branches and multiply filtered rows by their loop counts as well.
func exportRowsScanned(t *testing.T, db *gorm.DB, q *gorm.DB) float64 {
	t.Helper()
	var scanned float64
	for _, node := range explainLogPage(t, db, q) {
		if _, table := node["Relation Name"]; !table {
			continue
		}
		rows, _ := node["Actual Rows"].(float64)
		removed, _ := node["Rows Removed by Filter"].(float64)
		rechecked, _ := node["Rows Removed by Index Recheck"].(float64)
		loops, _ := node["Actual Loops"].(float64)
		scanned += (rows + removed + rechecked) * loops
	}
	return scanned
}
