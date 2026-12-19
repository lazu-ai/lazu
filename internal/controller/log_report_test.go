package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
)

func TestLogReportHTTP(t *testing.T) {
	db, user, project, _ := setupDashboardContextControllerDB(t)
	for i, kind := range []int{model.LogTypeConsume, model.LogTypeError, model.LogTypeRefund} {
		row := model.Log{UserId: user.Id, ProjectID: project.ID, CreatedAt: int64(3601 + i), Type: kind, ClientFramework: "cli", ModelName: "model", AmountMicrousd: 11, TokenId: 7, TokenName: "token", Username: user.Username}
		if kind == model.LogTypeConsume {
			row.RoutingOutcome = model.LogRoutingOutcome{WasStreaming: new(false), TTFTMs: new(270), ActualOutputTokens: new(125), OutputSpanMs: new(2000)}
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	role := common.RoleRootUser
	get := func(fn gin.HandlerFunc, query string, status int) json.RawMessage {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/?start_timestamp=1&end_timestamp=7200&"+query, nil)
		c.Set("role", role)
		c.Set("id", user.Id)
		fn(c)
		var body struct {
			Success bool
			Data    json.RawMessage
		}
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Success != (status == 200) {
			t.Fatalf("%s: %d %s", query, w.Code, w.Body)
		}
		return body.Data
	}
	for _, dim := range []string{"model", "key", "user", "channel", "client"} {
		raw := get(GetUserDashboardUsage, "view="+dim+"&client=cli", 200)
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || len(fields) != 2 || fields["totals"] == nil || fields["by_"+dim] == nil {
			t.Fatalf("%s: %s", dim, raw)
		}
	}
	for _, self := range []bool{false, true} {
		list, stat, facets := GetAllLogs, GetLogsStat, GetLogFacets
		if self {
			role = common.RoleCommonUser
			list, stat, facets = GetUserLogs, GetLogsSelfStat, GetSelfLogFacets
			for _, dim := range []string{"user", "users", "channel"} {
				get(GetUserDashboardUsage, "scope=global&view="+dim, 403)
			}
		}
		for _, tc := range []struct {
			query, name            string
			requests, failed, cost int64
		}{
			{"client=cli", "cli", 1, 2, 11}, {"client=__none__", "", 1, 0, 7}, {"client=cli&status=failed", "cli", 0, 2, 0}, {"client=cli&type=2", "cli", 1, 0, 11},
		} {
			var page struct{ Items []json.RawMessage }
			var strip model.LogRangeStat
			var d model.DashboardUsage
			var names model.LogFacets
			for _, read := range []struct {
				fn  gin.HandlerFunc
				out interface{}
			}{
				{list, &page}, {stat, &strip}, {GetUserDashboardUsage, &d}, {facets, &names},
			} {
				if err := json.Unmarshal(get(read.fn, tc.query, 200), read.out); err != nil {
					t.Fatal(err)
				}
			}
			if int64(len(page.Items)) != tc.requests+tc.failed || strip.RequestCount != tc.requests || strip.ErrorCount != tc.failed || int64(strip.AmountMicrousd) != tc.cost || len(strip.Series) != 1 || strip.Series[0].ErrorCount != tc.failed {
				t.Fatalf("%s %d %+v", tc.query, len(page.Items), strip)
			}
			if tc.query == "client=cli&type=2" {
				var fields map[string]json.RawMessage
				if json.Unmarshal(page.Items[0], &fields) != nil || string(fields["ttft_ms"]) != "270" || string(fields["output_tps"]) != "62.5" || string(fields["is_stream"]) != "false" {
					t.Fatalf("self=%v row=%s", self, page.Items[0])
				}
			}
			if d.Totals.RequestCount != tc.requests || d.Totals.ErrorCount != tc.failed || d.Totals.AmountMicrousd != tc.cost || len(d.ByClient) != 1 || d.ByClient[0].Name != tc.name || self && (len(d.ByUser) > 0 || len(d.ByChannel) > 0) {
				t.Fatalf("%s %+v", tc.query, d)
			}
			if len(names.Clients) != 1 || names.Clients[0].Name != tc.name || names.Clients[0].Count != tc.requests+tc.failed {
				t.Fatal(names)
			}
		}
		var full model.DashboardUsage
		if raw := get(GetUserDashboardUsage, "", 200); json.Unmarshal(raw, &full) != nil || len(full.ByClient) != 2 || full.Totals.RequestCount != 2 || full.Totals.ErrorCount != 2 || full.Totals.AmountMicrousd != 18 {
			t.Fatalf("%s", raw)
		}
	}
}

func TestLogReportExplicit120DayWindow(t *testing.T) {
	db, user, project, _ := setupDashboardContextControllerDB(t)
	old := common.LogRetentionDays
	common.LogRetentionDays = 180
	t.Cleanup(func() { common.LogRetentionDays = old })
	end := time.Now().Unix() - 60
	start := end - 120*86400
	for i, at := range []int64{start - 1, start, start + 86400, end, end + 1} {
		row := model.Log{PublicID: fmt.Sprintf("window-%d", i), UserId: user.Id, ProjectID: project.ID, Type: model.LogTypeConsume, CreatedAt: at, ModelName: "fixture"}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, self := range []bool{false, true} {
		role, list, stat, facets := common.RoleRootUser, GetAllLogs, GetLogsStat, GetLogFacets
		if self {
			role, list, stat, facets = common.RoleCommonUser, GetUserLogs, GetLogsSelfStat, GetSelfLogFacets
		}
		get := func(handler gin.HandlerFunc, query string, out interface{}) {
			t.Helper()
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/?"+query, nil)
			c.Set("id", user.Id)
			c.Set("role", role)
			handler(c)
			var body struct {
				Success bool
				Data    json.RawMessage
			}
			if json.Unmarshal(w.Body.Bytes(), &body) != nil || !body.Success || json.Unmarshal(body.Data, out) != nil {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		}
		query := fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", start, end)
		var page struct{ Total int64 }
		var strip model.LogRangeStat
		var names model.LogFacets
		get(list, query, &page)
		get(stat, query, &strip)
		get(facets, query, &names)
		if page.Total != 3 || strip.RequestCount != page.Total || len(names.Models) != 1 || names.Models[0].Count != page.Total {
			t.Fatalf("self=%t list=%d stat=%d models=%+v", self, page.Total, strip.RequestCount, names.Models)
		}
		for _, view := range []string{"", "&view=model"} {
			var dashboard model.DashboardUsage
			get(GetUserDashboardUsage, query+view, &dashboard)
			if dashboard.Totals.RequestCount != page.Total || len(dashboard.ByModel) != 1 || dashboard.ByModel[0].RequestCount != page.Total {
				t.Fatalf("self=%t view=%s dashboard=%+v", self, view, dashboard)
			}
		}
		var defaultStat model.LogRangeStat
		get(stat, "", &defaultStat)
		if defaultStat.RequestCount != 2 {
			t.Fatalf("default window: %+v", defaultStat)
		}
	}
}
