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
	"gorm.io/gorm"
)

func TestAdminAuditLogEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.AdminAuditLog{}, &model.TokenAuditLog{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prevDB := model.CoreDB()
	model.SetCoreDB(db)
	t.Cleanup(func() {
		model.SetCoreDB(prevDB)
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	if err := db.Create(&model.AdminAuditLog{
		PublicID:      "aud_ctrl_1",
		ActorID:       1,
		ActorUsername: "jessy",
		ActorRole:     common.RoleRootUser,
		Action:        "user.quota.adjust",
		TargetType:    "user",
		TargetID:      "usr_1",
		TargetName:    "acme-team",
		DiffSummary:   model.AdminAuditDiffJSON(map[string]any{"balance": "42"}, map[string]any{"balance": "242"}),
		SourceIP:      "203.0.113.18",
		CreatedAt:     time.Now().UTC(),
	}).Error; err != nil {
		t.Fatalf("seed audit log: %v", err)
	}

	router := gin.New()
	router.GET("/api/admin/audit-logs", AdminListAuditLogs)
	router.GET("/api/admin/audit-logs/export", AdminExportAuditLogs)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/admin/audit-logs?category=admin&p=1&page_size=20", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/admin/audit-logs status=%d body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Success bool                     `json:"success"`
		Data    model.AuditLogListResult `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !payload.Success || payload.Data.Total != 1 || len(payload.Data.Items) != 1 || payload.Data.Items[0].AuditID != "aud_ctrl_1" {
		t.Fatalf("unexpected payload: %+v", payload)
	}

	expRec := httptest.NewRecorder()
	expReq := httptest.NewRequest(http.MethodGet, "/api/admin/audit-logs/export?category=admin", nil)
	router.ServeHTTP(expRec, expReq)
	if expRec.Code != http.StatusOK {
		t.Fatalf("GET /api/admin/audit-logs/export status=%d", expRec.Code)
	}
	if !strings.Contains(expRec.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("unexpected content-type: %s", expRec.Header().Get("Content-Type"))
	}
	if !strings.Contains(expRec.Body.String(), "aud_ctrl_1") {
		t.Fatalf("export missing row: %s", expRec.Body.String())
	}
}
