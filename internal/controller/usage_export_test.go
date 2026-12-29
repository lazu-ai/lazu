package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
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
		if err := db.Create(&model.Log{Id: i, PublicID: string(rune('a' + i)), UserId: i, ProjectID: project.ID, Username: []string{"", "mine", "teammate"}[i], Type: model.LogTypeConsume, CreatedAt: 100}).Error; err != nil {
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
	// User 1 owns the project, so the export covers its other member too.
	if result := call(EstimateUsageExport, 1, body, 200); !strings.Contains(result, `"rows":2`) || !strings.Contains(result, `"rows_at_least":false`) {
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
	if !strings.Contains(file, "mine") || !strings.Contains(file, "teammate") || strings.Contains(file, "excluded") {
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

// An export holds exactly the requests its owner's log lists under the same
// member, Key and rejection, and never more than the owner may read.
func TestUsageExportMatchesTheProjectLog(t *testing.T) {
	db := setupMediaJobControllerTestDB(t)
	if err := db.AutoMigrate(&model.UsageExport{}, &model.UsageExportSchedule{}, &model.Token{}, &model.Log{}, &model.DashboardUsageHourlySlice{}); err != nil {
		t.Fatal(err)
	}
	oldLogs := model.ConfiguredTelemetryDB()
	model.SetTelemetryDB(db)
	model.EnsureColumnNamesInitialized()
	oldPath, oldStore := common.AppConfig.Data.Dir, common.AppConfig.ArtifactStorage
	common.AppConfig.Data.Dir = t.TempDir()
	common.AppConfig.ArtifactStorage.Enable = false
	t.Cleanup(func() {
		model.SetTelemetryDB(oldLogs)
		common.AppConfig.Data.Dir, common.AppConfig.ArtifactStorage = oldPath, oldStore
	})
	t.Setenv("PROJECTS_ENABLED", "true")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const owner, admin, member, suspended, outsider = 41, 42, 43, 44, 45
	users := map[int]string{}
	for id := owner; id <= outsider; id++ {
		must(db.Create(&model.User{Id: id, Username: "u" + strconv.Itoa(id), Role: common.RoleCommonUser, Status: common.UserStatusEnabled}).Error)
		var user model.User
		must(db.First(&user, id).Error)
		users[id] = user.PublicID
	}
	var project, other model.Project
	must(db.Where("owner_user_id = ?", owner).First(&project).Error)
	must(db.Where("owner_user_id = ?", outsider).First(&other).Error)
	must(db.Model(&project).Update("upgraded_at", time.Now().Unix()).Error)
	for _, m := range []model.ProjectMember{
		{ProjectID: project.ID, UserID: admin, Role: model.ProjectRoleAdmin, Status: model.ProjectMemberActive},
		{ProjectID: project.ID, UserID: member, Role: model.ProjectRoleMember, Status: model.ProjectMemberActive},
		{ProjectID: project.ID, UserID: suspended, Role: model.ProjectRoleMember, Status: model.ProjectMemberSuspended},
	} {
		must(db.Create(&m).Error)
	}
	keys := map[int]string{}
	for _, id := range []int{owner, member, suspended} {
		token := model.Token{UserId: id, ProjectID: project.ID, Name: "same name", Key: "export-fixture-" + strconv.Itoa(id), Status: common.TokenStatusEnabled}
		must(db.Create(&token).Error)
		must(db.First(&token, token.Id).Error)
		keys[id] = token.PublicID
		for n, row := range []model.Log{
			{Type: model.LogTypeConsume},
			{Type: model.LogTypeConsume, Other: `{"effort_clamped":true}`},
			{Type: model.LogTypeError, RejectionReason: "rate_limit"},
			{Type: model.LogTypeError, RejectionReason: "model_denied"},
			{Type: model.LogTypeRefund},
		} {
			row.PublicID = strconv.Itoa(id) + "-" + strconv.Itoa(n)
			row.RequestID, row.UserId, row.TokenId, row.TokenName = row.PublicID, id, token.Id, token.Name
			row.ProjectID, row.CreatedAt, row.ModelName = project.ID, 100+int64(n), "m"
			must(db.Create(&row).Error)
		}
	}
	must(db.Create(&model.Log{PublicID: "foreign", RequestID: "foreign", UserId: outsider, ProjectID: other.ID, Type: model.LogTypeError, RejectionReason: "rate_limit", CreatedAt: 100}).Error)

	call := func(fn gin.HandlerFunc, user int, method, target, body string, params ...gin.Param) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(method, target, strings.NewReader(body))
		c.Set("id", user)
		c.Set("role", common.RoleCommonUser)
		c.Params = params
		fn(c)
		return w
	}
	export := func(filters map[string]any) string {
		all := map[string]any{"project_id": project.PublicID}
		maps.Copy(all, filters)
		data, err := json.Marshal(map[string]any{"start_at": 100, "end_at": 200, "timezone": "UTC", "format": "csv", "content": "rows", "scope": "self", "columns": []string{"request_id"}, "filters": all})
		must(err)
		return string(data)
	}
	for _, tc := range []struct {
		name    string
		user    int
		filters map[string]any
		rows    int
	}{
		{"owner reads the team", owner, nil, 15},
		{"admin reads the team", admin, nil, 15},
		{"member reads own", member, nil, 5},
		{"member cannot ask for the team", member, map[string]any{"team": true}, 5},
		{"suspended reads own", suspended, nil, 5},
		{"owner, one member", owner, map[string]any{"user_id": users[member]}, 5},
		{"owner, own requests", owner, map[string]any{"user_id": users[owner]}, 5},
		{"admin, one Key among equal names", admin, map[string]any{"token_id": keys[member]}, 5},
		{"rejected", owner, map[string]any{"result": "rejected"}, 6},
		{"rejected for one reason", owner, map[string]any{"result": "rejected", "reason": "rate_limit"}, 3},
		{"member, Key, rejection", owner, map[string]any{"user_id": users[member], "token_id": keys[member], "result": "rejected", "reason": "rate_limit"}, 1},
		{"member's own rejections", member, map[string]any{"user_id": users[member], "token_id": keys[member], "result": "rejected"}, 2},
		{"suspended, own Key", suspended, map[string]any{"token_id": keys[suspended]}, 5},
		{"lowered effort", owner, map[string]any{"effort_clamped": true}, 3},
		{"nothing matches", owner, map[string]any{"result": "rejected", "reason": "unknown"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := url.Values{"project_id": {project.PublicID}, "start_timestamp": {"100"}, "end_timestamp": {"199"}, "page_size": {"100"}}
			for name, value := range tc.filters {
				if name != "team" {
					query.Set(name, fmt.Sprint(value))
				}
			}
			w := call(GetUserLogs, tc.user, http.MethodGet, "/api/log/self?"+query.Encode(), "")
			var list struct {
				Data struct {
					Items []struct {
						RequestID string `json:"request_id"`
					}
				}
			}
			if json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Data.Items) != tc.rows {
				t.Fatalf("list has %d rows, want %d: %s", len(list.Data.Items), tc.rows, w.Body)
			}
			body := export(tc.filters)
			if w = call(EstimateUsageExport, tc.user, http.MethodPost, "/", body); !strings.Contains(w.Body.String(), fmt.Sprintf(`"rows":%d,`, tc.rows)) {
				t.Fatalf("estimate, want %d: %s", tc.rows, w.Body)
			}
			var got struct{ Data model.UsageExport }
			w = call(CreateUsageExport, tc.user, http.MethodPost, "/", body)
			if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Data.PublicID == "" {
				t.Fatal(w.Body)
			}
			if err := service.RunUsageExport(t.Context()); err != nil {
				t.Fatal(err)
			}
			w = call(DownloadUsageExport, tc.user, http.MethodGet, "/", "", gin.Param{Key: "id", Value: got.Data.PublicID})
			if lines := strings.Count(w.Body.String(), "\n"); w.Code != http.StatusOK || lines != tc.rows+1 {
				t.Fatalf("file has %d lines, want %d: %s", lines, tc.rows+1, w.Body)
			}
			for _, item := range list.Data.Items {
				if !strings.Contains(w.Body.String(), item.RequestID) {
					t.Fatalf("file lacks %s: %s", item.RequestID, w.Body)
				}
			}
		})
	}
	for _, tc := range []struct {
		name    string
		user    int
		filters map[string]any
		status  int
	}{
		{"another member", member, map[string]any{"user_id": users[owner]}, 403},
		{"another member's Key", member, map[string]any{"token_id": keys[owner]}, 403},
		{"suspended, another Key", suspended, map[string]any{"token_id": keys[member]}, 403},
		{"not a member", owner, map[string]any{"user_id": users[outsider]}, 404},
		{"unknown Key", owner, map[string]any{"token_id": "key_missing"}, 404},
		{"unknown result", owner, map[string]any{"result": "accepted"}, 400},
	} {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			for _, fn := range []gin.HandlerFunc{EstimateUsageExport, CreateUsageExport} {
				if w := call(fn, tc.user, http.MethodPost, "/", export(tc.filters)); w.Code != tc.status {
					t.Fatalf("got %d, want %d: %s", w.Code, tc.status, w.Body)
				}
			}
		})
	}

	// A manager who loses the role can neither finish nor collect the team's file.
	create := func(filters map[string]any) model.UsageExport {
		var got struct{ Data model.UsageExport }
		w := call(CreateUsageExport, admin, http.MethodPost, "/", export(filters))
		if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Data.PublicID == "" {
			t.Fatal(w.Body)
		}
		return got.Data
	}
	ready := create(map[string]any{"model_name": "m"})
	must(service.RunUsageExport(t.Context()))
	queued := create(map[string]any{"user_id": users[member]})
	must(db.Model(&model.ProjectMember{}).Where("project_id = ? AND user_id = ?", project.ID, admin).Update("role", model.ProjectRoleMember).Error)
	if w := call(DownloadUsageExport, admin, http.MethodGet, "/", "", gin.Param{Key: "id", Value: ready.PublicID}); w.Code != http.StatusForbidden {
		t.Fatalf("demoted manager downloaded the team's file: %d", w.Code)
	}
	if err := service.RunUsageExport(t.Context()); !errors.Is(err, model.ErrProjectForbidden) {
		t.Fatalf("demoted manager's export ran: %v", err)
	}
	var job model.UsageExport
	must(db.Where("public_id = ?", queued.PublicID).First(&job).Error)
	if job.Status != "failed" || job.StorageKey != "" {
		t.Fatalf("%+v", job)
	}
}
