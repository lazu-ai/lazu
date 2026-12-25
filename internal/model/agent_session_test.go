package model

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	usagepkg "github.com/lazu-ai/lazu/internal/usage"
	"github.com/lazu-ai/lazu/pkg/billing"
	"gorm.io/gorm"
)

func TestRecordSessionActivityFoldsRequestsThreadsAndErrorsIntoOneSession(t *testing.T) {
	db := withPricingTestDB(t, "agent_session_record")
	if err := db.AutoMigrate(&AgentSession{}, &AgentSessionThread{}, &AgentSessionModel{}, &AgentSessionMessage{}); err != nil {
		t.Fatalf("migrate session tables: %v", err)
	}
	previousLogDB := telemetryDB
	telemetryDB = db
	t.Cleanup(func() { telemetryDB = previousLogDB })
	owner := User{Username: "session-owner"}
	if err := db.Create(&owner).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}

	base := Log{UserId: owner.Id, TokenId: 9, TokenName: "laptop", SessionID: "sess-abc", SessionSource: "claude-code",
		ClientFramework: "claude-code", ClientVersion: "2.1.0"}
	main := base
	main.Type, main.RequestID, main.CreatedAt = LogTypeConsume, "req-main", 1_000
	main.ModelName, main.PromptTokens, main.CompletionTokens, main.AmountMicrousd = "claude-sonnet", 100, 20, billing.MicroUSD(500)
	main.SessionFirstMessage = "  Fix the   flaky login test\nand explain why  "
	subagent := base
	subagent.Type, subagent.RequestID, subagent.CreatedAt = LogTypeConsume, "req-sub", 1_060
	subagent.ModelName, subagent.PromptTokens, subagent.CompletionTokens, subagent.AmountMicrousd = "claude-haiku", 40, 10, billing.MicroUSD(50)
	subagent.ThreadID, subagent.ParentThreadID, subagent.RequestKind = "agent-1", "", "subagent"
	failed := base
	failed.Type, failed.RequestID, failed.CreatedAt = LogTypeError, "req-err", 1_120
	failed.ModelName, failed.Content = "claude-sonnet", "upstream overloaded\nstack detail"

	for _, step := range []struct {
		log    Log
		failed bool
	}{{main, false}, {subagent, false}, {failed, true}} {
		entry := step.log
		if err := recordSessionActivity(&entry, step.failed); err != nil {
			t.Fatalf("record %s: %v", entry.RequestID, err)
		}
		// The detail view reads the request rows back from the log.
		if err := telemetryDB.Create(&entry).Error; err != nil {
			t.Fatalf("seed log %s: %v", entry.RequestID, err)
		}
	}

	var sessions []AgentSession
	if err := db.Find(&sessions).Error; err != nil {
		t.Fatalf("load sessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("expected one session, got %d", len(sessions))
	}
	s := sessions[0]
	if s.RequestCount != 3 || s.ErrorCount != 1 || s.SubagentRequests != 1 || s.ThreadCount != 1 {
		t.Fatalf("counters: requests=%d errors=%d subagent_requests=%d threads=%d", s.RequestCount, s.ErrorCount, s.SubagentRequests, s.ThreadCount)
	}
	if s.StartedAt != 1_000 || s.LastAt != 1_120 || s.AmountMicrousd != 550 || s.PromptTokens != 140 || s.CompletionTokens != 30 {
		t.Fatalf("totals: %+v", s)
	}
	if s.FirstMessagePreview != "Fix the flaky login test and explain why" || s.Client != "claude-code" || s.Source != "claude-code" {
		t.Fatalf("identity/preview: %+v", s)
	}
	if s.LastErrorAt != 1_120 || s.StatsVersion != 1 {
		t.Fatalf("last error / stats version: %+v", s)
	}

	items, total, summary, err := ListAgentSessions(t.Context(), AgentSessionQuery{UserID: owner.Id, Num: 20})
	if err != nil {
		t.Fatalf("ListAgentSessions: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].PublicID != s.PublicID || items[0].Tokens != 170 {
		t.Fatalf("list: total=%d items=%+v", total, items)
	}
	var modelRequests int64
	for _, m := range items[0].Models {
		modelRequests += m.RequestCount
	}
	if len(items[0].Models) != 2 || modelRequests != 2 {
		t.Fatalf("failed requests must not count toward model use: %+v", items[0].Models)
	}
	if summary.Sessions != 1 || summary.Subagents != 1 || summary.RequestCount != 3 || summary.FailedSessions != 1 ||
		summary.MedianDuration == nil || *summary.MedianDuration != 120 {
		t.Fatalf("summary: %+v", summary)
	}
	if others, otherTotal, _, err := ListAgentSessions(t.Context(), AgentSessionQuery{UserID: owner.Id + 1, Num: 20}); err != nil || otherTotal != 0 || len(others) != 0 {
		t.Fatalf("another account saw this session: total=%d err=%v", otherTotal, err)
	}

	detail, err := GetAgentSessionDetailPage(owner.Id, s.PublicID, 0, 0)
	if err != nil {
		t.Fatalf("GetAgentSessionDetail: %v", err)
	}
	if detail.FirstMessage != main.SessionFirstMessage {
		t.Fatalf("first message = %q", detail.FirstMessage)
	}
	if len(detail.Threads) != 2 || detail.Threads[0].Kind != "main" || detail.Threads[0].RequestCount != 2 || detail.Threads[0].ErrorCount != 1 ||
		detail.Threads[1].ThreadID != "agent-1" || detail.Threads[1].Kind != "subagent" || detail.Threads[1].RequestCount != 1 {
		t.Fatalf("threads: %+v", detail.Threads)
	}
	if !detail.RequestsRetained || !detail.RequestsComplete || len(detail.Requests) != 3 {
		t.Fatalf("requests: retained=%v %+v", detail.RequestsRetained, detail.Requests)
	}
	if r := detail.Requests[0]; r.RequestID != "req-main" || r.Kind != "main" || r.Failed {
		t.Fatalf("first request: %+v", r)
	}
	if r := detail.Requests[2]; r.RequestID != "req-err" || !r.Failed || r.Error != "upstream overloaded" {
		t.Fatalf("failed request: %+v", r)
	}
	if _, err := GetAgentSessionDetailPage(owner.Id+1, s.PublicID, 0, 0); err == nil {
		t.Fatal("another account opened this session")
	}
	adminView, err := GetAgentSessionDetailPage(0, s.PublicID, 0, 0)
	if err != nil || adminView.Username != owner.Username {
		t.Fatalf("admin read: %+v %v", adminView, err)
	}
}

func TestRecordSessionActivityIgnoresRequestsWithoutSession(t *testing.T) {
	db := withPricingTestDB(t, "agent_session_ignore")
	if err := db.AutoMigrate(&AgentSession{}, &AgentSessionThread{}, &AgentSessionModel{}, &AgentSessionMessage{}); err != nil {
		t.Fatalf("migrate session tables: %v", err)
	}
	RecordSessionActivity(&Log{UserId: 1, SessionID: "  "}, false)
	RecordSessionActivity(&Log{UserId: 0, SessionID: "s"}, false)
	RecordSessionActivity(nil, false)
	var count int64
	if err := db.Model(&AgentSession{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("sessions=%d err=%v, want none", count, err)
	}
}

func quoteJSON(t *testing.T, official int64, dimensions ...string) string {
	t.Helper()
	quote := billing.QuoteResult{}
	for _, dimension := range dimensions {
		quote.LineItems = append(quote.LineItems, billing.LineItem{Dimension: dimension})
	}
	if official > 0 {
		quote.Official = &billing.OfficialComparison{TotalMicrousd: billing.MicroUSD(official)}
	}
	raw, err := json.Marshal(quote)
	if err != nil {
		t.Fatalf("marshal quote: %v", err)
	}
	return string(raw)
}

func TestSessionOfficialPriceMatchesTheReceiptGate(t *testing.T) {
	cases := []struct {
		name      string
		lineItems string
		charged   int64
		want      int64
		ok        bool
	}{
		{"fair comparison", quoteJSON(t, 1_000, "input"), 400, 1_000, true},
		{"no official price", quoteJSON(t, 0, "input"), 400, 0, false},
		{"minimum charge", quoteJSON(t, 1_000, "minimum_charge"), 400, 0, false},
		{"nothing charged", quoteJSON(t, 1_000, "input"), 0, 0, false},
		{"catalogue in the wrong unit", quoteJSON(t, 20_001, "input"), 1_000, 0, false},
		{"exactly 20x", quoteJSON(t, 20_000, "input"), 1_000, 20_000, true},
		{"no receipt", "", 400, 0, false},
	}
	for _, c := range cases {
		got, ok := sessionOfficialPrice(c.lineItems, c.charged)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: got (%d, %v), want (%d, %v)", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestSessionLogLane(t *testing.T) {
	cases := []struct {
		group, other, want string
	}{
		{"agent", "", sessionLaneAgent},
		{"stable", "", sessionLaneStable},
		{"Stable", `{"lane_requested":"stable"}`, sessionLaneStable},
		{"cheap", "", ""},
		{"stable", `{"lane_requested":"agent"}`, sessionLaneFallback},
		{"default", "", ""},
	}
	for _, c := range cases {
		if got := sessionLogLane(&Log{Group: c.group, Other: c.other}); got != c.want {
			t.Errorf("group=%q other=%q: got %q, want %q", c.group, c.other, got, c.want)
		}
	}
}

func TestAgentSessionOfficialLanesAndStatus(t *testing.T) {
	db := withPricingTestDB(t, "agent_session_official")
	if err := db.AutoMigrate(&AgentSession{}, &AgentSessionThread{}, &AgentSessionModel{}, &AgentSessionMessage{}); err != nil {
		t.Fatalf("migrate session tables: %v", err)
	}
	previousLogDB := telemetryDB
	telemetryDB = db
	t.Cleanup(func() { telemetryDB = previousLogDB })

	base := Log{UserId: 7, TokenName: "laptop", SessionID: "sess-x", SessionSource: "codex", ModelName: "gpt-x"}
	logs := []struct {
		log    Log
		failed bool
	}{}
	add := func(mutate func(*Log), failed bool) {
		entry := base
		mutate(&entry)
		logs = append(logs, struct {
			log    Log
			failed bool
		}{entry, failed})
	}
	add(func(l *Log) {
		l.Type, l.CreatedAt, l.AmountMicrousd, l.Group = LogTypeConsume, 100, billing.MicroUSD(400), "agent"
		l.LineItems = quoteJSON(t, 1_000, "input")
	}, false)
	add(func(l *Log) { l.Type, l.CreatedAt = LogTypeError, 150 }, true)
	add(func(l *Log) {
		l.Type, l.CreatedAt, l.AmountMicrousd, l.Group = LogTypeConsume, 200, billing.MicroUSD(600), "stable"
		l.Other = `{"lane_requested":"agent"}`
	}, false)
	for _, step := range logs {
		entry := step.log
		if err := recordSessionActivity(&entry, step.failed); err != nil {
			t.Fatalf("record: %v", err)
		}
		if err := db.Create(&entry).Error; err != nil {
			t.Fatalf("seed log: %v", err)
		}
	}
	// Requests without a session id are grouped by Key under source "token";
	// they are not agent sessions and stay out of the list.
	token := Log{UserId: 7, SessionID: "token-9-20260930", SessionSource: "token", Type: LogTypeConsume, CreatedAt: 120,
		ModelName: "gpt-x", AmountMicrousd: billing.MicroUSD(999)}
	if err := recordSessionActivity(&token, false); err != nil {
		t.Fatalf("record token group: %v", err)
	}

	items, total, summary, err := ListAgentSessions(t.Context(), AgentSessionQuery{UserID: 7, Num: 20})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].SessionID != "sess-x" {
		t.Fatalf("token-grouped requests leaked into the list: total=%d %+v", total, items)
	}
	s := items[0]
	if s.OfficialMicrousd != 1_000 || s.ComparedMicrousd != 400 || s.AmountMicrousd != 1_000 {
		t.Fatalf("official comparison: %+v", s.AgentSession)
	}
	if s.LastErrorAt != 150 || s.LastAt != 200 {
		t.Fatalf("a session that failed and then carried on is not failed: %+v", s.AgentSession)
	}
	if summary.FailedSessions != 0 || summary.AmountMicrousd != 1_000 || summary.OfficialMicrousd != 1_000 {
		t.Fatalf("summary: %+v", summary)
	}
	if len(s.Models) != 1 || s.Models[0].AgentRequests != 1 || s.Models[0].FallbackRequests != 1 || s.Models[0].StableRequests != 0 {
		t.Fatalf("lanes: %+v", s.Models)
	}
	if _, failedTotal, _, _ := ListAgentSessions(t.Context(), AgentSessionQuery{UserID: 7, Num: 20, OnlyFailed: true}); failedTotal != 0 {
		t.Fatalf("only-failed matched a session that recovered")
	}
	if _, withFailures, _, _ := ListAgentSessions(t.Context(), AgentSessionQuery{UserID: 7, Num: 20, Result: "failed"}); withFailures != 1 {
		t.Fatalf("result=failed missed a session with a failed request")
	}
	if _, clean, _, _ := ListAgentSessions(t.Context(), AgentSessionQuery{UserID: 7, Num: 20, Result: "ok"}); clean != 0 {
		t.Fatalf("result=ok matched a session with a failed request")
	}
	if len(s.Segments) != 1 || s.Segments[0] != (AgentSessionSegment{Start: 100, End: 200}) {
		t.Fatalf("calls 50 s apart are one segment: %+v", s.Segments)
	}

	detail, err := GetAgentSessionDetailPage(7, s.PublicID, 0, 0)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if r := detail.Requests[0]; r.Lane != sessionLaneAgent || r.OfficialMicrousd != 1_000 {
		t.Fatalf("first request: %+v", r)
	}
	if r := detail.Requests[2]; r.Lane != sessionLaneFallback || r.OfficialMicrousd != 0 {
		t.Fatalf("last request: %+v", r)
	}

	// A session recorded before v16 is refolded from its logs.
	if err := db.Model(&AgentSession{}).Where("id = ?", s.ID).Updates(map[string]any{
		"official_microusd": 0, "compared_microusd": 0, "last_error_at": 0, "stats_version": 0}).Error; err != nil {
		t.Fatalf("reset: %v", err)
	}
	if err := db.Model(&AgentSessionModel{}).Where("session_pk = ?", s.ID).Updates(map[string]any{
		"official_microusd": 0, "compared_microusd": 0, "agent_requests": 0, "fallback_requests": 0}).Error; err != nil {
		t.Fatalf("reset models: %v", err)
	}
	if err := backfillAgentSessionStats(db, db); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	var refolded AgentSession
	if err := db.First(&refolded, s.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if refolded.OfficialMicrousd != 1_000 || refolded.ComparedMicrousd != 400 || refolded.LastErrorAt != 150 || refolded.StatsVersion != 1 {
		t.Fatalf("backfill: %+v", refolded)
	}
	var model AgentSessionModel
	if err := db.Where("session_pk = ?", s.ID).First(&model).Error; err != nil {
		t.Fatalf("reload model: %v", err)
	}
	if model.AgentRequests != 1 || model.FallbackRequests != 1 || model.OfficialMicrousd != 1_000 {
		t.Fatalf("backfill model: %+v", model)
	}
}

func TestAgentSessionRequestPaginationAndRetentionCoverage(t *testing.T) {
	db := withPricingTestDB(t, "session_pagination")
	if err := db.AutoMigrate(&AgentSession{}, &AgentSessionThread{}, &AgentSessionModel{}, &AgentSessionMessage{}); err != nil {
		t.Fatal(err)
	}
	previous := telemetryDB
	telemetryDB = db
	t.Cleanup(func() { telemetryDB = previous })
	session := AgentSession{PublicID: "pagination", UserID: 42, SessionID: "same-time", StartedAt: 100, LastAt: 100, RequestCount: 2001}
	if err := db.Create(&session).Error; err != nil {
		t.Fatal(err)
	}
	logs := make([]Log, 2001)
	for i := range logs {
		logs[i] = Log{UserId: 42, SessionID: session.SessionID, CreatedAt: 100, Type: LogTypeConsume, RequestID: fmt.Sprintf("request-%d", i)}
	}
	if err := db.CreateInBatches(logs, 100).Error; err != nil {
		t.Fatal(err)
	}
	// Rows beyond the cursor in other accounts or sessions must stay excluded.
	foreign := []Log{{UserId: 43, SessionID: session.SessionID, CreatedAt: 100, Type: LogTypeConsume, RequestID: "other-user"}, {UserId: 42, SessionID: "another-session", CreatedAt: 100, Type: LogTypeConsume, RequestID: "other-session"}}
	if err := db.Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	first, err := GetAgentSessionDetailPage(42, session.PublicID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Requests) != 2000 || first.RequestsAvailable != 2001 || first.RequestsComplete || first.NextRequestCursor == "" {
		t.Fatalf("unexpected coverage: %+v", first)
	}
	var at int64
	var id int
	if _, err := fmt.Sscanf(first.NextRequestCursor, "%d:%d", &at, &id); err != nil {
		t.Fatal(err)
	}
	last, err := GetAgentSessionDetailPage(42, session.PublicID, at, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(last.Requests) != 1 || last.Requests[0].RequestID != "request-2000" || last.NextRequestCursor != "" {
		t.Fatalf("last page: %+v", last)
	}
	if _, err := GetAgentSessionDetailPage(43, session.PublicID, at, id); err == nil {
		t.Fatal("another account read a later page")
	}
	if err := db.Delete(&Log{}, logs[0].Id).Error; err != nil {
		t.Fatal(err)
	}
	partial, err := GetAgentSessionDetailPage(42, session.PublicID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if partial.RequestsComplete || partial.NextRequestCursor != "" || partial.RequestsAvailable != 2000 {
		t.Fatal("retained subset reported as complete")
	}

}

func TestAgentSessionListIdentityAndMissingLogs(t *testing.T) {
	core, db := isolatedTelemetryStores(t)
	owner := User{Id: 7, Username: "session-owner"}
	if err := core.Create(&owner).Error; err != nil {
		t.Fatal(err)
	}
	session := AgentSession{UserID: owner.Id, SessionID: "expired", StartedAt: 100, LastAt: 300000, RequestCount: 2}
	if err := db.Create(&session).Error; err != nil {
		t.Fatal(err)
	}
	for _, q := range []AgentSessionQuery{{Num: 20}, {UserID: owner.Id, Num: 20}, {Self: true, UserID: owner.Id, Num: 20}} {
		items, _, _, err := ListAgentSessions(t.Context(), q)
		if err != nil || len(items) != 1 {
			t.Fatalf("list %+v: %+v err=%v", q, items, err)
		}
		encoded, err := json.Marshal(items[0])
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(encoded, &fields); err != nil {
			t.Fatal(err)
		}
		if string(fields["segments"]) != "[]" {
			t.Fatalf("missing logs must not turn the session span into work: %s", encoded)
		}
		if q.Self {
			if fields["user_id"] != nil || fields["username"] != nil {
				t.Fatalf("self response includes operator fields: %s", encoded)
			}
		} else if items[0].UserID != owner.Id || items[0].Username != owner.Username {
			t.Fatalf("operator identity missing for %+v: %s", q, encoded)
		}
	}
}

func TestAgentSessionSegmentsOverflowPreservesCompleteSessions(t *testing.T) {
	_, db := isolatedTelemetryStores(t)
	// Most rows have the same completion time. A short session straddles
	// the cutoff, and another account reuses the busy session's id.
	seedBusy := func(id string, at int64) {
		t.Helper()
		if err := db.Exec(`WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n < ?)
			INSERT INTO logs (user_id, session_id, type, created_at, use_time)
			SELECT 7, ?, ?, ?, 1 FROM seq`, agentSessionSegmentScan+1, id, LogTypeConsume, at).Error; err != nil {
			t.Fatal(err)
		}
	}
	seedBusy("busy", 1000)
	logs := []Log{
		{UserId: 7, SessionID: "early", Type: LogTypeConsume, CreatedAt: 100, UseTime: 10},
		{UserId: 7, SessionID: "spanning", Type: LogTypeConsume, CreatedAt: 200, UseTime: 4},
		{UserId: 7, SessionID: "spanning", Type: LogTypeError, CreatedAt: 1000, UseTime: 5},
		{UserId: 8, SessionID: "busy", Type: LogTypeConsume, CreatedAt: 1500, UseTime: 20},
	}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatal(err)
	}
	items := []AgentSessionListItem{
		{AgentSession: AgentSession{UserID: 7, SessionID: "busy", StartedAt: 1000, LastAt: 1000}},
		{AgentSession: AgentSession{UserID: 7, SessionID: "early", StartedAt: 100, LastAt: 100}},
		{AgentSession: AgentSession{UserID: 7, SessionID: "spanning", StartedAt: 200, LastAt: 1000}},
		{AgentSession: AgentSession{UserID: 8, SessionID: "busy", StartedAt: 1500, LastAt: 1500}},
	}
	reads := 0
	if err := db.Callback().Row().Before("gorm:row").Register("test:segment-reads", func(*gorm.DB) { reads++ }); err != nil {
		t.Fatal(err)
	}
	check := func(want [][]AgentSessionSegment) {
		t.Helper()
		reads = 0
		if err := attachAgentSessionSegments(t.Context(), items); err != nil {
			t.Fatal(err)
		}
		if reads != 2 {
			t.Fatalf("segment reads=%d, want one scan and one retry", reads)
		}
		for i, item := range items {
			if !reflect.DeepEqual(item.Segments, want[i]) {
				t.Fatalf("user %d session %s: got %#v want %#v", item.AgentSession.UserID, item.SessionID, item.Segments, want[i])
			}
		}
	}
	early := []AgentSessionSegment{{Start: 90, End: 100}}
	spanning := []AgentSessionSegment{{Start: 196, End: 200}, {Start: 995, End: 1000}}
	check([][]AgentSessionSegment{{}, early, spanning, {{Start: 1480, End: 1500}}})

	// A second overflow must not trigger another scan or report a partial
	// segment. The spanning session now finishes before the second cutoff.
	seedBusy("another", 1100)
	items = append(items, AgentSessionListItem{AgentSession: AgentSession{UserID: 7, SessionID: "another", StartedAt: 1100, LastAt: 1100}})
	check([][]AgentSessionSegment{{}, early, spanning, {}, {}})
}

func TestAgentSessionSegmentsSplitOnLongStops(t *testing.T) {
	_, db := newLedgerTestDBs(t)
	if err := db.AutoMigrate(&AgentSession{}, &AgentSessionThread{}, &AgentSessionModel{}, &AgentSessionMessage{}); err != nil {
		t.Fatalf("migrate sessions: %v", err)
	}
	// Two calls a minute apart, then a stop of almost a day, then one more.
	for _, at := range []struct{ created, use int }{{1000, 10}, {1060, 20}, {85000, 5}} {
		entry := Log{UserId: 9, SessionID: "sess-gap", SessionSource: "claude-code", Type: LogTypeConsume, CreatedAt: int64(at.created), UseTime: at.use, ModelName: "m"}
		if err := recordSessionActivity(&entry, false); err != nil {
			t.Fatalf("record: %v", err)
		}
		if err := db.Create(&entry).Error; err != nil {
			t.Fatalf("seed log: %v", err)
		}
	}
	items, _, _, err := ListAgentSessions(t.Context(), AgentSessionQuery{UserID: 9, Num: 20})
	if err != nil || len(items) != 1 {
		t.Fatalf("list: %v %+v", err, items)
	}
	want := []AgentSessionSegment{{Start: 990, End: 1060}, {Start: 84995, End: 85000}}
	if got := items[0].Segments; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("segments = %+v, want %+v", got, want)
	}
}

// Anthropic usage logs prompt tokens without the cache, other providers with
// it. A session that mixes them still sums input the same way, so its cache
// reads never exceed its input.
func TestRecordSessionActivityCountsAnthropicCacheInPromptTokens(t *testing.T) {
	db := withPricingTestDB(t, "agent_session_cache_mix")
	if err := db.AutoMigrate(&AgentSession{}, &AgentSessionThread{}, &AgentSessionModel{}, &AgentSessionMessage{}); err != nil {
		t.Fatalf("migrate session tables: %v", err)
	}
	previousLogDB := telemetryDB
	telemetryDB = db
	t.Cleanup(func() { telemetryDB = previousLogDB })
	owner := User{Username: "cache-mix-owner"}
	if err := db.Create(&owner).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}

	tokens := func(name string, quantity int64) usagepkg.DimensionUsage {
		return usagepkg.DimensionUsage{Name: name, Quantity: quantity, Unit: usagepkg.UnitToken}
	}
	base := Log{UserId: owner.Id, SessionID: "sess-cache-mix", SessionSource: "claude-code", Type: LogTypeConsume}
	claude := base
	claude.RequestID, claude.CreatedAt, claude.ModelName = "req-claude", 1_000, "claude-opus"
	claude.PromptTokens, claude.CompletionTokens = 2, 376
	claude.UsageFact = usagepkg.Fact{ProviderFamily: "anthropic", PromptTokens: 2, CompletionTokens: 376, Dimensions: []usagepkg.DimensionUsage{
		tokens(usagepkg.DimensionInput, 2), tokens(usagepkg.DimensionCacheRead, 166_751), tokens(usagepkg.DimensionCacheWrite5m, 3_841), tokens(usagepkg.DimensionOutput, 376),
	}}.JSONString()
	openai := base
	openai.RequestID, openai.CreatedAt, openai.ModelName = "req-openai", 1_060, "gpt-5"
	openai.PromptTokens, openai.CompletionTokens = 10_000, 100
	openai.ThreadID, openai.RequestKind = "agent-1", "subagent"
	openai.UsageFact = usagepkg.Fact{ProviderFamily: "openai", PromptTokens: 10_000, CompletionTokens: 100, Dimensions: []usagepkg.DimensionUsage{
		tokens(usagepkg.DimensionInput, 2_000), tokens(usagepkg.DimensionCacheRead, 8_000), tokens(usagepkg.DimensionOutput, 100),
	}}.JSONString()
	logs := []Log{claude, openai}
	if err := telemetryDB.Transaction(func(tx *gorm.DB) error { return recordSessionBatchTx(tx, logs) }); err != nil {
		t.Fatalf("fold session batch: %v", err)
	}
	if err := telemetryDB.Create(&logs).Error; err != nil {
		t.Fatalf("seed logs: %v", err)
	}

	const claudeInput = 2 + 166_751 + 3_841
	var s AgentSession
	if err := db.First(&s).Error; err != nil {
		t.Fatalf("load session: %v", err)
	}
	if s.PromptTokens != claudeInput+10_000 || s.CachedTokens != 166_751+8_000 || s.CompletionTokens != 476 {
		t.Fatalf("session tokens: prompt=%d cached=%d completion=%d", s.PromptTokens, s.CachedTokens, s.CompletionTokens)
	}
	if s.CachedTokens > s.PromptTokens {
		t.Fatalf("cache reads %d exceed input %d", s.CachedTokens, s.PromptTokens)
	}
	var threads []AgentSessionThread
	if err := db.Order("thread_id").Find(&threads).Error; err != nil {
		t.Fatalf("load threads: %v", err)
	}
	if len(threads) != 2 || threads[0].PromptTokens != claudeInput || threads[1].PromptTokens != 10_000 {
		t.Fatalf("threads: %+v", threads)
	}
	var models []AgentSessionModel
	if err := db.Order("model_name").Find(&models).Error; err != nil {
		t.Fatalf("load models: %v", err)
	}
	if len(models) != 2 || models[0].Tokens != claudeInput+376 || models[1].Tokens != 10_100 {
		t.Fatalf("models: %+v", models)
	}

	detail, err := GetAgentSessionDetailPage(owner.Id, s.PublicID, 0, 0)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if len(detail.Requests) != 2 || detail.Requests[0].PromptTokens != claudeInput || detail.Requests[0].CachedTokens != 166_751 ||
		detail.Requests[1].PromptTokens != 10_000 || detail.Requests[1].CachedTokens != 8_000 {
		t.Fatalf("detail requests: %+v", detail.Requests)
	}
}

func TestAgentSessionLaneCountField(t *testing.T) {
	payload, err := json.Marshal(AgentSessionModel{AgentRequests: 4})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil {
		t.Fatal(err)
	}
	if _, old := fields["eco_requests"]; old || string(fields["agent_requests"]) != "4" {
		t.Fatalf("agent request count must have one response field: %s", payload)
	}
}

func TestAgentSessionFacets(t *testing.T) {
	core, db := isolatedTelemetryStores(t)
	checkAgentSessionFacets(t, core, db)
}

func checkAgentSessionFacets(t *testing.T, core, db *gorm.DB) {
	t.Helper()
	users := []User{{Id: 4, Username: "owner"}, {Id: 2, Username: "former"}}
	if err := core.Create(&users).Error; err != nil {
		t.Fatal(err)
	}
	if err := core.Delete(&users[1]).Error; err != nil {
		t.Fatal(err)
	}

	// Each variant changes one filter. The default row straddles the start
	// of the window, with its last request exactly on the boundary.
	base := AgentSession{UserID: 4, Source: "agent", TokenName: "dev", StartedAt: 90, LastAt: 100,
		ErrorCount: 1, LastErrorAt: 100, FirstMessagePreview: "find this"}
	rows := make([]AgentSession, 13)
	for i := range rows {
		rows[i] = base
		rows[i].SessionID = fmt.Sprintf("session-%d", i)
	}
	rows[1].UserID = 2
	rows[2].UserID = 9 // No corresponding account.
	rows[3].Client = "codex"
	rows[4].TokenName = "build"
	rows[5].TokenName = ""
	rows[6].LastErrorAt = 99
	rows[7].ErrorCount, rows[7].LastErrorAt = 0, 0
	rows[8].Source = "token"
	rows[9].LastAt = 99
	rows[10].StartedAt, rows[10].LastAt, rows[10].LastErrorAt = 200, 210, 210
	rows[11].FirstMessagePreview = "different"
	rows[12].FirstMessagePreview, rows[12].SessionID = "", "find-by-id"
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	q := AgentSessionQuery{UserID: 4, Client: "none", TokenName: "dev", OnlyFailed: true, Result: "failed",
		Start: 100, End: 200, Keyword: "find", Num: 1}
	check := func(q AgentSessionQuery, want AgentSessionFacets) {
		t.Helper()
		got, err := q.Facets(t.Context())
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("facets for %+v: got %+v, want %+v, err=%v", q, got, want, err)
		}
	}
	want := AgentSessionFacets{
		Users: AgentSessionFacetGroup{Total: 4, Items: []AgentSessionFacetItem{
			{ID: 4, Name: "owner", Count: 2}, {ID: 2, Name: "former", Count: 1}, {ID: 9, Count: 1},
		}},
		Clients: AgentSessionFacetGroup{Total: 3, Items: []AgentSessionFacetItem{{Name: "", Count: 2}, {Name: "codex", Count: 1}}},
		Keys:    AgentSessionFacetGroup{Total: 4, Items: []AgentSessionFacetItem{{Name: "dev", Count: 2}, {Name: "build", Count: 1}}},
		Results: AgentSessionResults{Total: 4, LastFailed: 2, Failed: 3, OK: 1},
	}
	check(q, want)
	q.Self = true
	want.Users = AgentSessionFacetGroup{Total: 2, Items: []AgentSessionFacetItem{}}
	check(q, want)

	for _, tc := range []struct {
		onlyFailed bool
		result     string
		total      int64
		lastFailed int64
	}{
		{false, "", 4, 2}, {true, "", 2, 2}, {false, "failed", 3, 2}, {false, "ok", 1, 0},
	} {
		q.OnlyFailed, q.Result = tc.onlyFailed, tc.result
		facets, err := q.Facets(t.Context())
		if err != nil || facets.Users.Total != tc.total || facets.Results != want.Results {
			t.Fatalf("result filter for %+v: got %+v err=%v", q, facets, err)
		}
		items, total, summary, err := ListAgentSessions(t.Context(), q)
		if err != nil || total != tc.total || summary.Sessions != total || summary.FailedSessions != tc.lastFailed ||
			len(items) != 1 || items[0].Client != "" {
			t.Fatalf("list for %+v: total=%d summary=%+v items=%+v err=%v", q, total, summary, items, err)
		}
	}
	q.Client, q.OnlyFailed, q.Result = "codex", false, ""
	items, total, summary, err := ListAgentSessions(t.Context(), q)
	if err != nil || total != 1 || summary.Sessions != 1 || len(items) != 1 || items[0].Client != "codex" {
		t.Fatalf("ordinary client: total=%d summary=%+v items=%+v err=%v", total, summary, items, err)
	}
	q.Self, q.Keyword = false, "absent"
	empty := AgentSessionFacetGroup{Items: []AgentSessionFacetItem{}}
	check(q, AgentSessionFacets{Users: empty, Clients: empty, Keys: empty})
}

func TestAgentSessionFacetLimitKeepsFullTotals(t *testing.T) {
	_, db := isolatedTelemetryStores(t)
	var rows []AgentSession
	for i := 501; i > 0; i-- {
		name := fmt.Sprintf("item-%03d", i)
		rows = append(rows, AgentSession{UserID: i, SessionID: name, Client: name, TokenName: name})
	}
	// The most common Key has no name and must not consume a menu slot.
	for i := 0; i < 2; i++ {
		rows = append(rows, AgentSession{UserID: 502, SessionID: fmt.Sprint(i), Client: ""})
	}
	if err := db.CreateInBatches(rows, 50).Error; err != nil {
		t.Fatal(err)
	}
	got, err := (AgentSessionQuery{}).Facets(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range []AgentSessionFacetGroup{got.Users, got.Clients, got.Keys} {
		if group.Total != 503 || len(group.Items) != 500 {
			t.Fatalf("total=%d items=%d", group.Total, len(group.Items))
		}
	}
	if got.Users.Items[0].ID != 502 || got.Users.Items[499].ID != 499 ||
		got.Clients.Items[0].Name != "" || got.Clients.Items[499].Name != "item-499" ||
		got.Keys.Items[0].Name != "item-001" || got.Keys.Items[499].Name != "item-500" {
		t.Fatal("facet cutoff did not follow descending count then ascending id or name")
	}
}
