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
	if stat.MedianTTFTMs == nil || *stat.MedianTTFTMs != 1000 {
		t.Fatalf("median ttft = %v, want 1000 (buffered requests left out)", stat.MedianTTFTMs)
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
	if err := db.Where("bucket_hour = ?", h).Delete(&DashboardUsageHourlyTotal{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("bucket_hour = ?", h).Delete(&DashboardUsageHourlySlice{}).Error; err != nil {
		t.Fatal(err)
	}
	if fallback := read("true"); !reflect.DeepEqual(want, fallback) {
		t.Fatalf("incomplete coverage: %+v", fallback)
	}

}
