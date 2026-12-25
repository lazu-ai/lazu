package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/model"
	"gorm.io/gorm"
)

func TestProjectLogControllersPassRequestContextToReads(t *testing.T) {
	db := setupMediaJobControllerTestDB(t)
	if err := db.AutoMigrate(&model.Log{}); err != nil {
		t.Fatal(err)
	}
	old := model.ConfiguredTelemetryDB()
	model.SetTelemetryDB(db)
	t.Cleanup(func() { model.SetTelemetryDB(old) })
	user := model.User{Id: 601, Username: "log-context-owner"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	type contextKey struct{}
	for _, test := range []struct {
		name    string
		handler gin.HandlerFunc
	}{
		{"page-count", GetUserLogs}, {"search-page", SearchUserLogs},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.WithValue(context.Background(), contextKey{}, "request-context"))
			defer cancel()
			seen := false
			callback := "test:log-context-" + test.name
			if err := db.Callback().Query().Before("gorm:query").Register(callback, func(tx *gorm.DB) {
				if tx.Statement.Table == "logs" {
					seen = tx.Statement.Context.Value(contextKey{}) == "request-context"
					cancel()
				}
			}); err != nil {
				t.Fatal(err)
			}
			defer db.Callback().Query().Remove(callback)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/log/self?page=1&page_size=5", nil).WithContext(ctx)
			c.Set("id", user.Id)
			test.handler(c)
			if !seen || recorder.Code == http.StatusOK {
				t.Fatalf("log read ignored canceled request context: seen=%t status=%d", seen, recorder.Code)
			}
		})
	}
}

func TestAgentSessionFacetRequestContextAndReadBudget(t *testing.T) {
	db := setupMediaJobControllerTestDB(t)
	if err := db.AutoMigrate(&model.AgentSession{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	if err := db.Create(&model.AgentSession{UserID: 7, SessionID: "sample", StartedAt: now - 2*86400, LastAt: now - 2*86400}).Error; err != nil {
		t.Fatal(err)
	}
	type contextKey struct{}
	ctx := context.WithValue(t.Context(), contextKey{}, true)
	var reads int
	record := func(tx *gorm.DB) {
		reads++
		if tx.Statement.Context.Value(contextKey{}) != true {
			t.Errorf("%s read lost the request context", tx.Statement.Table)
		}
	}
	if err := db.Callback().Row().Before("gorm:row").Register("test:facet-aggregates", record); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Before("gorm:query").Register("test:facet-queries", record); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		handler   gin.HandlerFunc
		window    string
		wantReads int
	}{
		{GetLogSessionFacets, "7d", 5},  // Four groups and one account lookup.
		{GetLogSessionFacets, "24h", 4}, // No accounts to look up.
		{GetSelfLogSessionFacets, "7d", 3},
	} {
		reads = 0
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(ctx, http.MethodGet, "/?range="+tc.window+"&keyword=sample&client=none&result=ok", nil)
		c.Set("id", 7)
		tc.handler(c)
		if w.Code != http.StatusOK || reads != tc.wantReads {
			t.Fatalf("range=%s reads=%d want=%d status=%d body=%s", tc.window, reads, tc.wantReads, w.Code, w.Body)
		}
	}
}
