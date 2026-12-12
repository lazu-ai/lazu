package model

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/lazu-ai/lazu/internal/common"
	"gorm.io/gorm"
)

func TestAdminAuditDiffJSONMasksSensitiveFields(t *testing.T) {
	diff := AdminAuditDiffJSON(
		map[string]any{
			"name":      "before",
			"key":       "sk-before",
			"password":  "old-password",
			"unchanged": "same",
		},
		map[string]any{
			"name":      "after",
			"key":       "sk-after",
			"password":  "new-password",
			"unchanged": "same",
		},
	)

	if strings.Contains(diff, "sk-before") || strings.Contains(diff, "sk-after") || strings.Contains(diff, "password") && strings.Contains(diff, "new-password") {
		t.Fatalf("diff leaked sensitive values: %s", diff)
	}
	if !strings.Contains(diff, "***changed***") {
		t.Fatalf("diff did not mask changed sensitive values: %s", diff)
	}
	if strings.Contains(diff, "unchanged") {
		t.Fatalf("diff should omit unchanged fields: %s", diff)
	}
	if !strings.Contains(diff, "before") || !strings.Contains(diff, "after") {
		t.Fatalf("diff should include changed non-sensitive values: %s", diff)
	}
}

func setupAuditTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&AdminAuditLog{}, &TokenAuditLog{}, &Log{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prevDB := coreDB
	prevLogDB := telemetryDB
	coreDB = db
	telemetryDB = db
	t.Cleanup(func() {
		coreDB = prevDB
		telemetryDB = prevLogDB
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func TestListAuditLogsUnifiesAdminSystemAndSecurityEvents(t *testing.T) {
	db := setupAuditTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)

	rows := []AdminAuditLog{
		{
			PublicID:      "aud_admin_1",
			ActorID:       1,
			ActorUsername: "molly",
			ActorRole:     common.RoleRootUser,
			Action:        "pricing.sell_price.upsert",
			TargetType:    "pricing_sell_price",
			TargetID:      "claude-sonnet-4-6:stable",
			TargetName:    "claude-sonnet-4-6",
			DiffSummary:   AdminAuditDiffJSON(map[string]any{"discount": 100}, map[string]any{"discount": 90}),
			SourceIP:      "198.51.100.42",
			CreatedAt:     now.Add(-2 * time.Minute),
		},
		{
			PublicID:      "aud_sys_1",
			ActorID:       0,
			ActorUsername: "system",
			ActorRole:     0,
			Action:        "system.channel.auto_bypass",
			TargetType:    "channel",
			TargetID:      "12",
			TargetName:    "OpenAI Pool #12",
			DiffSummary:   AdminAuditDiffJSON(map[string]any{"status": "enabled"}, map[string]any{"status": "auto_bypassed"}),
			SourceIP:      "127.0.0.1",
			CreatedAt:     now.Add(-3 * time.Minute),
		},
		{
			PublicID:      "aud_sec_1",
			ActorID:       1,
			ActorUsername: "jessy",
			ActorRole:     common.RoleRootUser,
			Action:        "channel.key.reveal",
			TargetType:    "channel",
			TargetID:      "chn_1",
			TargetName:    "Anthropic Stable #03",
			DiffSummary:   AdminAuditDiffJSON(map[string]any{"api_key": "old"}, map[string]any{"api_key": "new"}),
			SourceIP:      "203.0.113.18",
			CreatedAt:     now.Add(-4 * time.Minute),
		},
		{
			PublicID:      "aud_sec_fail",
			ActorID:       0,
			ActorUsername: "unknown",
			ActorRole:     0,
			Action:        "auth.login.failed",
			TargetType:    "account",
			TargetID:      "",
			TargetName:    "admin@lazu.ai",
			DiffSummary:   AdminAuditDiffJSON(nil, map[string]any{"result": "invalid_credentials"}),
			SourceIP:      "185.220.101.9",
			CreatedAt:     now.Add(-5 * time.Minute),
		},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("seed admin audits: %v", err)
	}
	tokenAudit := TokenAuditLog{
		TokenID:       7,
		TokenPublicID: "tok_7v8q3b",
		UserID:        2,
		Username:      "lin-ops",
		Action:        "token.reveal",
		BeforeState:   `{"name":"prod-claude-code"}`,
		AfterState:    `{"name":"prod-claude-code"}`,
		CreatedAt:     now.Add(-1 * time.Minute),
	}
	if err := db.Create(&tokenAudit).Error; err != nil {
		t.Fatalf("seed token audit: %v", err)
	}

	res, err := ListAuditLogs(context.Background(), AuditLogListQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListAuditLogs: %v", err)
	}
	if res.Total != 5 || res.Counts.All != 5 || res.Counts.Admin != 1 || res.Counts.System != 1 || res.Counts.Security != 3 {
		t.Fatalf("unexpected counts: total=%d counts=%+v", res.Total, res.Counts)
	}
	if res.Items[0].Action != "token.reveal" || res.Items[0].TargetName != "prod-claude-code" || res.Items[0].Status != AuditStatusSensitive {
		t.Fatalf("unexpected newest item: %+v", res.Items[0])
	}

	sysRes, err := ListAuditLogs(context.Background(), AuditLogListQuery{Category: AuditCategorySystem, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListAuditLogs system: %v", err)
	}
	if sysRes.Total != 1 || sysRes.Items[0].Action != "system.channel.auto_bypass" || sysRes.Items[0].Status != AuditStatusWarning {
		t.Fatalf("unexpected system filter result: %+v", sysRes)
	}
	// Category counts stay un-narrowed by category itself so the dropdown shows sibling counts.
	if sysRes.Counts.Admin != 1 || sysRes.Counts.Security != 3 {
		t.Fatalf("category counts should reflect all categories in window: %+v", sysRes.Counts)
	}

	blockedRes, err := ListAuditLogs(context.Background(), AuditLogListQuery{Status: AuditStatusBlocked, Page: 1, PageSize: 20})
	if err != nil || blockedRes.Total != 1 || blockedRes.Items[0].AuditID != "aud_sec_fail" {
		t.Fatalf("unexpected blocked filter result: %+v err=%v", blockedRes, err)
	}

	okRes, err := ListAuditLogs(context.Background(), AuditLogListQuery{Status: AuditStatusOK, Page: 1, PageSize: 20})
	if err != nil || okRes.Total != 4 {
		t.Fatalf("success filter should include normal, sensitive and warning actions: total=%d err=%v", okRes.Total, err)
	}
	exported, _, err := ExportAuditLogs(context.Background(), AuditLogListQuery{Status: AuditStatusOK}, 100)
	if err != nil || len(exported) != 4 {
		t.Fatalf("success CSV filter differs: count=%d err=%v", len(exported), err)
	}

	csvBytes, err := BuildAuditLogsCSV(res.Items)
	if err != nil {
		t.Fatalf("BuildAuditLogsCSV: %v", err)
	}
	if !strings.Contains(string(csvBytes), "pricing.sell_price.upsert") || !strings.Contains(string(csvBytes), "token.reveal") {
		t.Fatalf("csv missing expected events: %s", string(csvBytes))
	}
}

func TestGetAllLogsExcludesNonRequestTypesByDefault(t *testing.T) {
	db := setupAuditTestDB(t)
	now := time.Now().Unix()
	seed := []Log{
		{UserId: 1, Type: LogTypeConsume, CreatedAt: now - 10, ModelName: "gpt-5.4"},
		{UserId: 1, Type: LogTypeError, CreatedAt: now - 9, ModelName: "gpt-5.4"},
		{UserId: 1, Type: LogTypeRefund, CreatedAt: now - 8, ModelName: "veo-3.1"},
		{UserId: 1, Type: LogTypeTopup, CreatedAt: now - 7, Content: "topup"},
		{UserId: 1, Type: LogTypeManage, CreatedAt: now - 6, Content: "manage"},
		{UserId: 1, Type: LogTypeSystem, CreatedAt: now - 5, Content: "system"},
	}
	if err := db.Create(&seed).Error; err != nil {
		t.Fatalf("seed logs: %v", err)
	}
	rows, total, _, err := GetAllLogs(LogTypeUnknown, 0, 0, "", "", 0, "", 0, 20, 0, "", ResolvedLogMatch{})
	if err != nil {
		t.Fatalf("GetAllLogs: %v", err)
	}
	if total != 3 || len(rows) != 3 {
		t.Fatalf("expected 3 request logs (consume/error/refund), got total=%d len=%d", total, len(rows))
	}
	for _, r := range rows {
		if r.Type != LogTypeConsume && r.Type != LogTypeError && r.Type != LogTypeRefund {
			t.Fatalf("unexpected non-request log type %d in default usage query", r.Type)
		}
	}
}

func TestAuditQueriesIncludeEarlierMatchesAndReportTruncation(t *testing.T) {
	db := setupAuditTestDB(t)
	older := time.Now().UTC().Add(-time.Hour)
	rows := make([]AdminAuditLog, 5003)
	rows[0] = AdminAuditLog{PublicID: "aud_old_match", Action: "pricing.sell_price.upsert", ActorUsername: "target_admin", CreatedAt: older}
	rows[1] = AdminAuditLog{PublicID: "aud_next_match", Action: "pricing.sell_price.upsert", ActorUsername: "target_admin", CreatedAt: older.Add(time.Second)}
	for i := 2; i < len(rows); i++ {
		rows[i] = AdminAuditLog{Action: "channel.update", ActorUsername: "other_admin", CreatedAt: older.Add(time.Minute)}
	}
	if err := db.CreateInBatches(rows, 50).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	query := AuditLogListQuery{Actor: "target_admin", StartTimestamp: older.Unix() - 1, Page: 2, PageSize: 1}
	result, err := ListAuditLogs(ctx, query)
	if err != nil || result.Total != 2 || result.Counts.Admin != 2 || len(result.Items) != 1 || result.Items[0].AuditID != "aud_old_match" {
		t.Fatalf("existing matches must be paginated: %+v, err=%v", result, err)
	}
	for _, limit := range []int{1, 2} {
		items, truncated, err := ExportAuditLogs(ctx, query, limit)
		if err != nil || len(items) != limit || truncated != (limit == 1) || items[0].AuditID != "aud_next_match" {
			t.Fatalf("export limit=%d: %+v, truncated=%t, err=%v", limit, items, truncated, err)
		}
	}
}

func TestSuccessfulAuditFilterIncludesCompletedSensitiveAndWarningActs(t *testing.T) {
	for _, action := range []string{"pricing.sell_price.upsert", "session.view", "channel.key.reveal", "system.channel.auto_bypass"} {
		if !matchesAuditStatusFilter(classifyAuditStatus(action), "ok") {
			t.Fatalf("successful action %s excluded", action)
		}
	}
	if matchesAuditStatusFilter(classifyAuditStatus("auth.login.failed"), "ok") {
		t.Fatal("blocked login included in success filter")
	}
	if !matchesAuditStatusFilter(AuditStatusSensitive, "sensitive") || !matchesAuditStatusFilter(AuditStatusWarning, "warning") {
		t.Fatal("legacy sensitivity filters changed")
	}
}
