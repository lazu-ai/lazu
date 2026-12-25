package model

import (
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Optional integration check. Only a disposable, explicitly named database is
// accepted; never migrate a developer's application database or production.
func TestAgentSessionPostgresIntegrity(t *testing.T) {
	dsn := os.Getenv("LAZU_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("LAZU_TEST_POSTGRES_DSN not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	var name string
	if err := db.Raw("SELECT current_database()").Scan(&name).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(name, "lazu_audit_test_") {
		t.Fatal("refusing a non-disposable database")
	}
	previous, previousLog := coreDB, telemetryDB
	coreDB, telemetryDB = db, db
	t.Cleanup(func() { coreDB, telemetryDB = previous, previousLog })
	if err := db.AutoMigrate(&AgentSession{}, &AgentSessionMessage{}, &AgentSessionThread{}, &AgentSessionModel{}, &Log{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	old := now.AddDate(0, 0, -181)
	rows := []AgentSession{
		{PublicID: "pg-one", UserID: 42, SessionID: "pg-1", Source: "codex", RequestCount: 2, AmountMicrousd: 100, StartedAt: old.Unix(), LastAt: old.Unix() + 10, FirstMessagePreview: "expired"},
		{PublicID: "pg-two", UserID: 42, SessionID: "pg-2", Source: "codex", RequestCount: 4, AmountMicrousd: 300, StartedAt: now.Unix(), LastAt: now.Unix() + 30},
		{PublicID: "pg-other", UserID: 43, SessionID: "pg-other", Source: "codex", RequestCount: 100, AmountMicrousd: 9999, StartedAt: now.Unix(), LastAt: now.Unix()},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	message := AgentSessionMessage{SessionPK: rows[0].ID, Content: "expired", CreatedAt: old}
	if err := db.Create(&message).Error; err != nil {
		t.Fatal(err)
	}
	_, total, summary, err := ListAgentSessions(t.Context(), AgentSessionQuery{UserID: 42, Num: 1})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || summary.AmountMicrousd != 400 || summary.MedianAmount == nil || *summary.MedianAmount != 200 || *summary.MedianRequests != 3 || *summary.MedianDuration != 20 {
		t.Fatalf("incorrect aggregate: %+v", summary)
	}
	if err := PurgeAgentSessionContent(now.AddDate(0, 0, -180)); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&AgentSessionMessage{}).Count(&count)
	if count != 0 {
		t.Fatal("expired content retained")
	}
	var row AgentSession
	if err := db.First(&row, rows[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.FirstMessagePreview != "" || row.AmountMicrousd != 100 {
		t.Fatal("retention did not preserve only accounting")
	}
}

func TestPostgresAgentSessionFacets(t *testing.T) {
	core, db := postgresTelemetryFixture(t)
	checkAgentSessionFacets(t, core, db)

	// Keep most sessions outside the window and on a different account.
	if err := db.Exec(`INSERT INTO agent_sessions (public_id, user_id, session_id, source, started_at, last_at)
		SELECT 'history-' || i, 10, 'history-' || i, 'agent', 1, 2 FROM generate_series(1, 20000) i`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("ANALYZE agent_sessions").Error; err != nil {
		t.Fatal(err)
	}
	var statements []string
	if err := db.Callback().Row().After("gorm:row").Register("test:session-facet-plans", func(tx *gorm.DB) {
		statements = append(statements, tx.Dialector.Explain(tx.Statement.SQL.String(), tx.Statement.Vars...))
	}); err != nil {
		t.Fatal(err)
	}
	q := AgentSessionQuery{UserID: 4, Start: 100, End: 200, Keyword: "find"}
	got, err := q.Facets(t.Context())
	if err != nil || got.Results.Total != 7 || len(statements) != 4 {
		t.Fatalf("results=%+v aggregate reads=%d err=%v", got.Results, len(statements), err)
	}
	for _, statement := range statements {
		var plan []string
		if err := db.Raw("EXPLAIN (ANALYZE, BUFFERS) " + statement).Scan(&plan).Error; err != nil {
			t.Fatal(err)
		}
		t.Logf("%s\n%s", statement, strings.Join(plan, "\n"))
	}
}
