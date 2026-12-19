package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

type testExportStore struct {
	cleanupStorage
	bytes.Buffer
}

func (s *testExportStore) Put(_ context.Context, _ string, r io.Reader, _ string) error {
	s.Reset()
	_, err := io.Copy(&s.Buffer, r)
	return err
}

func exportFixture(t *testing.T) (*gorm.DB, *testExportStore) {
	t.Helper()
	db := setupUserFileCleanupTest(t)
	prev := model.ConfiguredTelemetryDB()
	model.SetTelemetryDB(db)
	t.Cleanup(func() { model.SetTelemetryDB(prev) })
	if err := db.AutoMigrate(&model.UsageExport{}, &model.UsageExportSchedule{}, &model.Log{}, &model.DashboardUsageHourlySlice{}, &model.Project{}, &model.ProjectMember{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Project{ID: 1, OwnerUserID: 1, Name: "test"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ProjectMember{ProjectID: 1, UserID: 1, Status: model.ProjectMemberActive, Role: model.ProjectRoleOwner}).Error; err != nil {
		t.Fatal(err)
	}
	oldStore := common.AppConfig.ArtifactStorage
	t.Cleanup(func() { common.AppConfig.ArtifactStorage = oldStore })
	common.AppConfig.ArtifactStorage.Enable = true
	cfg := &common.AppConfig.ArtifactStorage.S3
	cfg.Bucket, cfg.AccessKeyID, cfg.SecretAccessKey = "fixture", "fixture", "fixture"
	store := new(testExportStore)
	t.Cleanup(SetUserFileStorageClientForTest(store))
	return db, store
}

func exportFixtureJob() model.UsageExport {
	return model.UsageExport{UserID: 1, ProjectID: 1, Source: "manual", Language: "zh", ExportParams: model.ExportParams{StartAt: 100, EndAt: 200, Timezone: "UTC", Content: "rows", Scope: "self", Format: "csv", Columns: []string{"time", "request_id", "cost_usd"}}}
}

func TestUsageExportCompleteLargeCSVAndCleanup(t *testing.T) {
	db, store := exportFixture(t)
	if err := db.Exec(`WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<50001)
 INSERT INTO logs(id,public_id,request_ts,request_id,user_id,project_id,type,created_at,amount_microusd)
 SELECT n, 'p'||n,n,'r'||n,1,1,2,123,123 FROM seq`).Error; err != nil {
		t.Fatal(err)
	}
	j := exportFixtureJob()
	if err := model.EnqueueUsageExport(db, &j); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := RunUsageExport(ctx); err != nil {
		t.Fatal(err)
	}
	var got model.UsageExport
	if err := db.First(&got, j.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.RowCount != 50001 || got.Status != "ready" || got.ExpiresAt-got.FinishedAt != 86400 || got.Bytes != int64(store.Len()) {
		t.Fatalf("%+v", got)
	}
	rows, err := csv.NewReader(bytes.NewReader(store.Bytes())).ReadAll()
	if err != nil || len(rows) != 50002 || rows[0][0] != "\ufeff时间" || rows[1][1] != "r50001" || rows[50001][1] != "r1" || rows[1][2] != "0.000123" {
		t.Fatalf("csv rows=%d err=%v", len(rows), err)
	}
	if err = CleanupUsageExports(ctx, got.ExpiresAt); err != nil {
		t.Fatal(err)
	}
	if len(store.deleted) != 1 || store.deleted[0] != got.StorageKey {
		t.Fatal(store.deleted)
	}
	var user model.User
	if db.First(&user, 1).Error != nil || user.StorageBytesUsed != 100 {
		t.Fatal("quota changed")
	}
}

func TestUsageExportCancellationAndWorkbook(t *testing.T) {
	db, _ := exportFixture(t)
	if err := db.Exec(`WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<2001)
 INSERT INTO logs(id,public_id,request_ts,request_id,user_id,project_id,type,created_at,amount_microusd)
 SELECT n,'p'||n,n,'r'||n,1,1,2,123,123 FROM seq`).Error; err != nil {
		t.Fatal(err)
	}
	j := exportFixtureJob()
	if err := model.EnqueueUsageExport(db, &j); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := db.Callback().Query().After("gorm:query").Register("cancel-first-page", func(tx *gorm.DB) {
		if tx.Statement.Table == "logs" && tx.RowsAffected == 2000 {
			if err := j.ChangeState(db, false); err != nil {
				t.Fatal(err)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := RunUsageExport(ctx); err != nil {
		t.Fatal(err)
	}
	var got model.UsageExport
	if db.First(&got, j.ID).Error != nil || got.Status != "cancelled" || got.StorageKey != "" {
		t.Fatalf("%+v", got)
	}
	db.Callback().Query().Remove("cancel-first-page")
	j.Content = "day_model"
	j.Format = "xlsx"
	reader, err := j.Reader(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	var w exportFile
	if err = w.render(&out, j, reader, func(int64) error { return nil }); err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(&out)
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	rows, err := book.GetRows("Sheet1")
	if err != nil || len(rows) != 2 || rows[1][2] != "2001" || rows[1][7] != "0.246123" {
		t.Fatalf("%v %v", rows, err)
	}
}

func TestUsageExportMonthlyCatchupAndTimeout(t *testing.T) {
	db, _ := exportFixture(t)
	loc := model.ExportZone()
	start := time.Date(2026, 2, 15, 10, 0, 0, 0, loc)
	s := model.UsageExportSchedule{UserID: 1, Enabled: true, Content: "day", Format: "csv"}
	if err := model.SaveExportSchedule(db, s, start); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := ScheduleUsageExports(db, start.AddDate(0, 1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	var jobs []model.UsageExport
	if err := db.Find(&jobs).Error; err != nil || len(jobs) != 1 || jobs[0].Source != "monthly" || jobs[0].EndAt-jobs[0].StartAt != 28*86400 {
		t.Fatalf("%+v %v", jobs, err)
	}
	j, err := model.ClaimUsageExport(db, 100)
	if err != nil {
		t.Fatal(err)
	}
	if err = CleanupUsageExports(context.Background(), 2000); err != nil {
		t.Fatal(err)
	}
	var failed model.UsageExport
	if db.First(&failed, j.ID).Error != nil || failed.ErrorCode != "timeout" {
		t.Fatal(failed)
	}
	if err = failed.ChangeState(db, true); err != nil {
		t.Fatal(err)
	}
	next, err := model.ClaimUsageExport(db, 2001)
	if err != nil || next.ID != j.ID || next.Progress != 0 || next.Attempt == j.Attempt || next.ErrorCode != "" {
		t.Fatal(next, err)
	}
	if !errors.Is(model.ExportChanged(j.Running(db).Update("progress", 80)), model.ErrExportState) {
		t.Fatal("stale attempt won")
	}
}

func TestUsageExportFields(t *testing.T) {
	l := model.Log{Type: model.LogTypeConsume, Other: `{"ttft_ms":21,"answer_span_ms":2000,"reasoning_effort":"high"}`, LineItems: `[{"dimension":"cache_read","quantity":12},{"dimension":"cache_write_5m","quantity":6}]`, CompletionTokens: 3, AmountMicrousd: -1}
	if got := exportValues(&l, []string{"output_tps"}, time.UTC, common.MailEN); got[0] != "" {
		t.Fatalf("answer span used as output span: %v", got)
	}
	tokens, span := 6, 4000
	l.RoutingOutcome.ActualOutputTokens, l.RoutingOutcome.OutputSpanMs = &tokens, &span
	row := exportValues(&l, strings.Fields("cache_read_tokens cache_write_tokens ttft_ms output_tps reasoning_effort cost_usd"), time.UTC, common.MailEN)
	if strings.Join(row, ",") != "12,6,21,1.5,high,-0.000001" {
		t.Fatal(row)
	}
}

func TestUsageExportMonthlyReadyAndLimits(t *testing.T) {
	db, _ := exportFixture(t)
	now := time.Date(2026, 4, 1, 8, 0, 0, 0, model.ExportZone())
	s := model.UsageExportSchedule{UserID: 1, Enabled: true, Content: "day", Format: "csv"}
	if err := model.SaveExportSchedule(db, s, now); err != nil {
		t.Fatal(err)
	}
	if err := ScheduleUsageExports(db, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := RunUsageExport(t.Context()); err != nil {
		t.Fatal(err)
	}
	var j model.UsageExport
	if err := db.First(&j).Error; err != nil || j.Status != "ready" || j.RowCount != 31 || j.ExpiresAt-j.FinishedAt != 30*86400 {
		t.Fatal(j, err)
	}
	w := exportFile{count: model.MaxUsageExportRows}
	if err := w.add([]string{"overflow"}); !errors.Is(err, errExportLimit) {
		t.Fatal(err)
	}
}

func TestUsageExportHistoryGap(t *testing.T) {
	db, _ := exportFixture(t)
	j := exportFixtureJob()
	if err := db.Create(&model.DashboardUsageHourlySlice{BucketHour: 0, ProjectID: 1, UserID: 1, LogType: model.LogTypeConsume, RequestCount: 1, LastUsedAt: 120}).Error; err != nil {
		t.Fatal(err)
	}
	if err := model.EnqueueUsageExport(db, &j); err != nil {
		t.Fatal(err)
	}
	if err := RunUsageExport(t.Context()); !errors.Is(err, model.ErrExportHistory) {
		t.Fatal(err)
	}
	var got model.UsageExport
	if err := db.First(&got).Error; err != nil || got.ErrorCode != "history_unavailable" || got.Status != "failed" {
		t.Fatal(got, err)
	}
}

func TestUsageExportPrivateDirectory(t *testing.T) {
	old, pg := common.AppConfig, common.UsingPostgreSQL
	t.Cleanup(func() { common.AppConfig = old; common.UsingPostgreSQL = pg })
	common.UsingPostgreSQL = true
	common.AppConfig.Data.Dir = t.TempDir()
	common.AppConfig.ArtifactStorage.Enable = true
	common.AppConfig.ArtifactStorage.S3.Bucket = ""
	if !localExportStorage() {
		t.Fatal("incomplete S3 configuration must use private storage")
	}
	src, err := os.CreateTemp(t.TempDir(), "source")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	key := localExportPrefix + "fixture"
	if err := putExport(t.Context(), key, src, "csv"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(common.AppConfig.Data.Dir, "usage-exports", "fixture")
	for _, p := range []string{path, filepath.Dir(path)} {
		info, err := os.Stat(p)
		if err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatalf("private path: %v %v", info, err)
		}
	}
	if err := DeleteUsageObject(t.Context(), key); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("object still present: %v", err)
	}
}
