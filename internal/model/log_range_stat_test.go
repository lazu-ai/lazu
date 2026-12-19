package model

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
)

func TestAdminLogsRangeStatCoversTheRange(t *testing.T) {
	_, logDB := newLedgerTestDBs(t)
	streamed, buffered := true, false
	ttft := func(ms int) *int { return &ms }
	cached := func(n int) *int { return &n }
	rows := []Log{
		// The window before [7200, 14399].
		{UserId: 5, Type: LogTypeConsume, CreatedAt: 3600, AmountMicrousd: 40},
		{UserId: 5, Type: LogTypeConsume, CreatedAt: 7200, AmountMicrousd: 100, PromptTokens: 1000,
			RoutingOutcome: LogRoutingOutcome{WasStreaming: &streamed, TTFTMs: ttft(800), CachedInputTokens: cached(250)}},
		{UserId: 5, Type: LogTypeConsume, CreatedAt: 7300, AmountMicrousd: 50, PromptTokens: 1000,
			RoutingOutcome: LogRoutingOutcome{WasStreaming: &streamed, TTFTMs: ttft(1200), CachedInputTokens: cached(250)}},
		{UserId: 5, Type: LogTypeConsume, CreatedAt: 10900, AmountMicrousd: 30,
			RoutingOutcome: LogRoutingOutcome{WasStreaming: &buffered, TTFTMs: ttft(9000)}},
		{UserId: 5, Type: LogTypeError, CreatedAt: 11000},
		{UserId: 6, Type: LogTypeConsume, CreatedAt: 7200, AmountMicrousd: 999},
	}
	if err := logDB.Create(&rows).Error; err != nil {
		t.Fatalf("seed logs: %v", err)
	}

	stat, err := AdminLogsRangeStat(AdminLogFilter{UserID: 5, Start: 7200, End: 14399})
	if err != nil {
		t.Fatalf("AdminLogsRangeStat: %v", err)
	}
	if stat.AmountMicrousd != 180 || stat.RequestCount != 3 || stat.ErrorCount != 1 {
		t.Fatalf("totals = %d / %d requests / %d errors, want 180 / 3 / 1", stat.AmountMicrousd, stat.RequestCount, stat.ErrorCount)
	}
	if stat.PreviousAmountMicrousd == nil || *stat.PreviousAmountMicrousd != 40 {
		t.Fatalf("previous = %v, want 40", stat.PreviousAmountMicrousd)
	}
	if stat.CacheHitRatio != 0.25 {
		t.Fatalf("cache hit = %v, want 0.25", stat.CacheHitRatio)
	}
	if stat.MedianTTFTMs == nil || *stat.MedianTTFTMs != 1200 {
		t.Fatalf("median ttft = %v, want 1200 (aggregated streams included)", stat.MedianTTFTMs)
	}
	if len(stat.Series) != 2 || stat.Series[0].Bucket != 7200 || stat.Series[0].AmountMicrousd != 150 || stat.Series[1].Bucket != 10800 {
		t.Fatalf("series = %#v, want hour buckets 7200 (150) and 10800", stat.Series)
	}
}

func TestPostgresRangeStatSlices(t *testing.T) {
	db := routingQueryPostgresFixture(t)
	old := common.UsingPostgreSQL
	common.UsingPostgreSQL = true
	t.Cleanup(func() { common.UsingPostgreSQL = old })
	ctx := context.Background()
	h := time.Now().UTC().Truncate(time.Hour).Add(-4 * time.Hour).Unix()
	for i, offset := range []int64{-4000, -200, 0, 5, 3601, 7200, 7500} {
		for _, project := range []int{42, 43} {
			id := fmt.Sprintf("stat-%d-%d", i, project)
			kind := LogTypeConsume
			if offset == 3601 {
				kind = LogTypeError
			}
			row := Log{PublicID: id, RequestID: id, RequestTS: (h + offset) * 1000, CreatedAt: h + offset, UserId: 7, ProjectID: project, TokenId: 3, Type: kind, AmountMicrousd: 123, PromptTokens: 45}
			if offset != 3601 && offset != 0 {
				row.ClientFramework = "cli"
			}
			if err := db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := rebuildUsageSlices(ctx, db, time.Unix(h-7200, 0), time.Unix(h+7200, 0)); err != nil {
		t.Fatal(err)
	}
	for _, hour := range []int64{h - 7200, h - 3600, h, h + 3600} {
		if err := db.Create(&DashboardUsageHourlyTotal{BucketHour: hour, ScopeUserID: dashboardRollupScopeGlobal}).Error; err != nil {
			t.Fatal(err)
		}
	}
	access := ProjectLogAccess{Project: Project{ID: 42}, Viewer: ProjectMember{ProjectID: 42, UserID: 7, Status: ProjectMemberActive, Role: ProjectRoleMember}, TokenID: 3}
	read := func(enabled string) []LogRangeStat {
		t.Helper()
		t.Setenv("DASHBOARD_ROLLUP_ENABLED", enabled)
		admin, err := AdminLogsRangeStatContext(ctx, AdminLogFilter{Start: h - 201, End: h + 7200})
		if err != nil {
			t.Fatal(err)
		}
		project, err := ProjectLogsRangeStatContext(ctx, access, ProjectLogFilter{Start: h - 201, End: h + 7200})
		if err != nil {
			t.Fatal(err)
		}
		if len(project.Series) != 4 || project.Series[2].RequestCount != 0 || project.Series[2].ErrorCount != 1 {
			t.Fatalf("failure-only bucket %+v", project)
		}
		for _, client := range []string{"", "__none__", "cli"} {
			for _, report := range []LogReport{
				AdminLogReport(AdminLogFilter{Start: h - 201, End: h + 7200, Client: client}),
				ProjectLogReport(access, ProjectLogFilter{Start: h - 201, End: h + 7200, Client: client}),
			} {
				stat, err := report.stat(ctx)
				if err != nil {
					t.Fatal(err)
				}
				n := int64(1)
				dims := []string{"model", "key", "client"}
				if report.access == nil {
					n = 2
					dims = append(dims, "user", "channel")
				}
				if client == "__none__" && (stat.RequestCount != n || stat.ErrorCount != n) || client == "cli" && (stat.RequestCount != 3*n || stat.ErrorCount != 0) {
					t.Fatalf("client=%s %+v", client, stat)
				}
				for _, dim := range dims {
					d, err := report.Dashboard(ctx, dim)
					if err != nil {
						t.Fatal(err)
					}
					if d.Totals.RequestCount != stat.RequestCount || d.Totals.ErrorCount != stat.ErrorCount || d.Totals.AmountMicrousd != int64(stat.AmountMicrousd) {
						t.Fatalf("%s/%s: %+v vs %+v", dim, client, d, stat)
					}
				}
				if report.access != nil {
					facets, err := report.Facets(ctx)
					if err != nil {
						t.Fatal(err)
					}
					if client == "__none__" && (len(facets.Clients) != 1 || facets.Clients[0].Name != "" || facets.Clients[0].Count != 2) {
						t.Fatal(facets)
					}
				}
			}
		}
		return []LogRangeStat{admin, project}
	}
	want := read("false")
	got := read("true")
	if want[0].RequestCount != 8 || want[1].RequestCount != 4 || want[1].ErrorCount != 1 || !reflect.DeepEqual(want, got) {
		t.Fatalf("want %+v got %+v", want, got)
	}
	if got[1].PreviousAmountMicrousd == nil || *got[1].PreviousAmountMicrousd != 123 {
		t.Fatalf("previous period: %+v", got[1])
	}
	// A corrected closed hour must be visible even with an old totals marker.
	if err := db.Model(&DashboardUsageHourlySlice{}).Where("bucket_hour=? AND project_id=? AND client=?", h, 42, "cli").Update("amount_microusd", 500).Error; err != nil {
		t.Fatal(err)
	}
	if updated := read("true"); updated[1].AmountMicrousd != want[1].AmountMicrousd+377 {
		t.Fatalf("stale slice read %+v", updated)
	}
	if err := db.Model(&DashboardUsageHourlyTotal{}).Where("bucket_hour=?", h).Update("request_count", 4).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("bucket_hour=?", h).Delete(&DashboardUsageHourlySlice{}).Error; err != nil {
		t.Fatal(err)
	}
	if fallback := read("true"); !reflect.DeepEqual(want, fallback) {
		t.Fatalf("marker without slices: %+v", fallback)
	}
	if err := db.Where("bucket_hour = ?", h).Delete(&DashboardUsageHourlyTotal{}).Error; err != nil {
		t.Fatal(err)
	}
	if fallback := read("true"); !reflect.DeepEqual(want, fallback) {
		t.Fatalf("incomplete coverage: %+v", fallback)
	}

}

func TestPostgresLogReportPlans(t *testing.T) {
	t.Setenv("DASHBOARD_ROLLUP_ENABLED", "true")
	t.Setenv("LAZU_LOG_PARTITION_PRUNING", "true")
	db, access, start, _ := projectLogPagePostgresFixture(t)
	old, retention := common.UsingPostgreSQL, common.LogRetentionDays
	common.UsingPostgreSQL, common.LogRetentionDays = true, 100
	t.Cleanup(func() { common.UsingPostgreSQL, common.LogRetentionDays = old, retention })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(migrateUsageExports(db))
	must(db.Exec(`INSERT INTO logs(id,public_id,request_ts,created_at,project_id,user_id,type,client_framework,model_name,amount_microusd)
 SELECT i,'report_'||i,(?::bigint+i%86400)*1000,?::bigint+i%86400,42,1,CASE WHEN i%100=0 THEN 5 ELSE 2 END,
 CASE WHEN i%600=0 THEN 'rare' WHEN i%7=0 THEN NULL WHEN i%3=0 THEN '' ELSE 'cli' END,'m',7 FROM generate_series(1,60000) i`, start, start).Error)
	must(db.Exec(`INSERT INTO dashboard_usage_hourly_slices(bucket_hour,project_id,user_id,log_type,client,model_name,request_count,amount_microusd)
 SELECT created_at-created_at%3600,project_id,user_id,type,COALESCE(client_framework,''),model_name,COUNT(*),SUM(amount_microusd)
 FROM logs WHERE created_at>=? AND created_at<? GROUP BY 1,2,3,4,5,6`, start, start+86400).Error)
	must(db.Exec("ANALYZE logs").Error)
	must(db.Exec("ANALYZE dashboard_usage_hourly_slices").Error)
	ctx := t.Context()
	r := ProjectLogReport(access, ProjectLogFilter{Start: start, End: start + 16*3600 - 1})
	parts, err := r.parts(ctx, r.filter.Start, r.filter.End)
	must(err)
	if len(parts) != 1 || !parts[0].hourly {
		t.Fatal("expected covered hours")
	}
	raw := logPart{query: r.raw(ctx, r.filter.Start, r.filter.End)}
	for _, p := range []logPart{raw, parts[0]} {
		q := p.grouped("client")
		measureLogQuery(t, db, fmt.Sprintf("client slices=%t", p.hourly), q, 3)
		if p.hourly && logRowsRead(explainLogPage(t, db, q)) > 120 {
			t.Fatal("excessive slice scan")
		}
	}
	sparse := AdminLogFilter{Client: "rare", Start: start, End: start + 86400 - 1}
	q := newestLogPage(sparse.raw(), 0, 5).Select("logs.id,logs.created_at")
	measureLogQuery(t, db, "rare client", q, 5)
	if n := logRowsRead(explainLogPage(t, db, q)); n > 10 {
		t.Fatalf("sparse client read %v", n)
	}
	for _, tag := range []string{"", "cli", "__none__", "rare"} {
		r = ProjectLogReport(access, ProjectLogFilter{Start: start, End: start + 16*3600 - 1, Client: tag})
		t.Setenv("DASHBOARD_ROLLUP_ENABLED", "false")
		want, err := r.Dashboard(ctx, "client")
		must(err)
		t.Setenv("DASHBOARD_ROLLUP_ENABLED", "true")
		got, err := r.Dashboard(ctx, "client")
		must(err)
		job := UsageExport{UserID: 1, ProjectID: 42, ExportParams: ExportParams{Content: "day", Scope: "self", StartAt: start, EndAt: r.filter.End + 1, Filters: ExportFilters{Client: tag}}}
		reader, err := job.Reader(ctx)
		must(err)
		var count int64
		must(reader.Summary(job.StartAt, job.EndAt, func(v ExportTotals) { count += v.Requests }, func([]Log) error { t.Fatal("unexpected raw read"); return nil }))
		if count != got.Totals.RequestCount+got.Totals.ErrorCount {
			t.Fatalf("export %q: %d vs %+v", tag, count, got.Totals)
		}
		if got.Totals != want.Totals || len(got.ByClient) != len(want.ByClient) {
			t.Fatalf("%q raw=%+v slice=%+v", tag, want, got)
		}
	}
}
