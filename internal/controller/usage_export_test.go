package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
	"gorm.io/gorm"
)

func TestUsageExportHTTP(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	old, logs := model.CoreDB(), model.ConfiguredTelemetryDB()
	model.SetCoreDB(db)
	model.SetTelemetryDB(db)
	t.Cleanup(func() { model.SetCoreDB(old); model.SetTelemetryDB(logs); sql, _ := db.DB(); sql.Close() })
	model.EnsureColumnNamesInitialized()
	if err := db.AutoMigrate(&model.UsageExport{}, &model.UsageExportSchedule{}, &model.User{}, &model.Project{}, &model.ProjectMember{}, &model.Log{}, &model.DashboardUsageHourlySlice{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Id: 1, Username: "export-test", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}).Error; err != nil {
		t.Fatal(err)
	}
	var project model.Project
	if err := db.First(&project).Error; err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		if err := db.Create(&model.Log{Id: i, PublicID: string(rune('a' + i)), UserId: i, ProjectID: project.ID, Username: []string{"", "mine", "private"}[i], Type: model.LogTypeConsume, CreatedAt: 100}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.Log{UserId: 1, ProjectID: project.ID, Username: "excluded", ClientFramework: "cli", Type: model.LogTypeConsume, CreatedAt: 101}).Error; err != nil {
		t.Fatal(err)
	}
	var id string
	call := func(fn gin.HandlerFunc, user int, body string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/usage/exports", strings.NewReader(body))
		c.Set("id", user)
		c.Set("role", common.RoleCommonUser)
		c.Params = gin.Params{{Key: "id", Value: id}}
		fn(c)
		if w.Code != status {
			t.Fatalf("got %d, want %d: %s", w.Code, status, w.Body)
		}
		return w.Body.String()
	}
	body := `{"start_at":100,"end_at":200,"timezone":"UTC","format":"csv","content":"rows","scope":"self","filters":{"client":"__none__"},"columns":["user","retries","channel"]}`
	call(CreateUsageExport, 1, strings.Replace(body, "self", "global", 1), 403)
	call(CreateUsageExport, 1, strings.Replace(body, "100", "99", 1), 400)
	if result := call(EstimateUsageExport, 1, body, 200); !strings.Contains(result, `"rows":1`) || !strings.Contains(result, `"rows_at_least":false`) {
		t.Fatal(result)
	}
	reply := call(CreateUsageExport, 1, body, 200)
	var got struct {
		Data model.UsageExport `json:"data"`
	}
	if json.Unmarshal([]byte(reply), &got) != nil || strings.Join(got.Data.Columns, ",") != "time,user" || got.Data.PublicID == "" {
		t.Fatal(reply)
	}
	id = got.Data.PublicID
	if !strings.Contains(call(CreateUsageExport, 1, body, 200), `"deduplicated":true`) {
		t.Fatal("not deduplicated")
	}
	if strings.Contains(call(ListUsageExports, 2, "", 200), id) {
		t.Fatal("other owner's export visible")
	}
	for _, fn := range []gin.HandlerFunc{DownloadUsageExport, CancelUsageExport, DeleteUsageExport, RetryUsageExport, RerunUsageExport} {
		call(fn, 2, "", 404)
	}
	oldPath, oldStore := common.AppConfig.Data.Dir, common.AppConfig.ArtifactStorage
	common.AppConfig.Data.Dir = t.TempDir()
	common.AppConfig.ArtifactStorage.Enable = false
	defer func() { common.AppConfig.Data.Dir = oldPath; common.AppConfig.ArtifactStorage = oldStore }()
	if err := service.RunUsageExport(t.Context()); err != nil {
		t.Fatal(err)
	}
	file := call(DownloadUsageExport, 1, "", 200)
	if !strings.Contains(file, "mine") || strings.Contains(file, "private") || strings.Contains(file, "excluded") {
		t.Fatal(file)
	}
	var job model.UsageExport
	if db.First(&job).Error != nil || job.DownloadedAt == 0 {
		t.Fatal(job)
	}
	if err := db.Model(&job).Update("expires_at", time.Now().Unix()-1).Error; err != nil {
		t.Fatal(err)
	}
	call(DownloadUsageExport, 1, "", 410)
	if strings.Contains(call(RerunUsageExport, 1, "", 200), id) {
		t.Fatal("rerun reused job")
	}
	call(DeleteUsageExport, 1, "", 200)
	call(DownloadUsageExport, 1, "", 404)
	oldZone := common.AppConfig.Upload.Timezone
	common.AppConfig.Upload.Timezone = "Asia/Tokyo"
	t.Cleanup(func() { common.AppConfig.Upload.Timezone = oldZone })
	checkSchedule := func(reply string, enabled bool) {
		t.Helper()
		var response struct {
			Data struct {
				Enabled  *bool
				Timezone string
			}
		}
		if json.Unmarshal([]byte(reply), &response) != nil || response.Data.Enabled == nil || *response.Data.Enabled != enabled || response.Data.Timezone != "Asia/Tokyo" {
			t.Fatal(reply)
		}
	}
	checkSchedule(call(GetUsageExportSchedule, 1, "", 200), false)
	checkSchedule(call(PutUsageExportSchedule, 1, `{"enabled":true,"format":"xlsx","content":"day","timezone":"UTC"}`, 200), true)
	checkSchedule(call(GetUsageExportSchedule, 1, "", 200), true)
}
