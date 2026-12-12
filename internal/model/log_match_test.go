package model

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	gormsqlite "github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestLogMatchScoreCases(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "log_match_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []struct {
			Query, Candidate string
			Score            int
		}
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	for _, c := range file.Cases {
		if got := LogMatchScore(c.Query, c.Candidate); got != c.Score {
			t.Errorf("LogMatchScore(%q, %q) = %d, want %d", c.Query, c.Candidate, got, c.Score)
		}
	}
}

func TestLogMatchFiltersAndFailureStatus(t *testing.T) {
	db, err := gorm.Open(gormsqlite.Open(filepath.Join(t.TempDir(), "match.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	previous := ConfiguredTelemetryDB()
	SetTelemetryDB(db)
	t.Cleanup(func() { SetTelemetryDB(previous); sqlDB, _ := db.DB(); _ = sqlDB.Close() })
	if err := db.AutoMigrate(&Log{}); err != nil {
		t.Fatal(err)
	}
	rows := []Log{
		{ProjectID: 7, UserId: 1, Type: LogTypeConsume, ModelName: "claude-sonnet-5-5", TokenId: 11, TokenName: "ci-batch", ChannelId: 3, CreatedAt: 1_800_000_001},
		{ProjectID: 7, UserId: 1, Type: LogTypeError, ModelName: "claude-opus-5-5", TokenId: 11, TokenName: "ci-batch", ChannelId: 3, CreatedAt: 1_800_000_002},
		{ProjectID: 7, UserId: 1, Type: LogTypeRefund, ModelName: "video-model", TokenId: 12, TokenName: "studio", ChannelId: 4, CreatedAt: 1_800_000_003},
		{ProjectID: 7, UserId: 1, Type: LogTypeConsume, ModelName: "gpt-6-cobalt", TokenId: 12, TokenName: "studio", ChannelId: 4, CreatedAt: 1_800_000_004},
	}
	for i := range rows {
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	access := ProjectLogAccess{
		Project: Project{ID: 7, OwnerUserID: 1},
		Viewer:  ProjectMember{ProjectID: 7, UserID: 1, Role: ProjectRoleOwner, Status: ProjectMemberActive},
	}
	ctx := context.Background()
	count := func(filter ProjectLogFilter, m LogMatch) int64 {
		t.Helper()
		filter.RequestOnly = filter.Type == LogTypeUnknown
		match, err := ResolveProjectLogMatchContext(ctx, access, filter, m)
		if err != nil {
			t.Fatal(err)
		}
		filter.Match = match
		var n int64
		if err := ProjectLogsQuery(access, filter).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(ProjectLogFilter{}, LogMatch{Model: "cs"}); n != 1 {
		t.Fatalf("initials cs matched %d rows, want only claude-sonnet-5-5", n)
	}
	if n := count(ProjectLogFilter{}, LogMatch{Model: "claude"}); n != 2 {
		t.Fatalf("prefix claude matched %d rows, want 2", n)
	}
	if n := count(ProjectLogFilter{}, LogMatch{Key: "stu"}); n != 2 {
		t.Fatalf("key stu matched %d rows, want 2", n)
	}
	if n := count(ProjectLogFilter{}, LogMatch{Any: "ci"}); n != 2 {
		t.Fatalf("any ci matched %d rows, want the ci-batch rows", n)
	}
	if n := count(ProjectLogFilter{}, LogMatch{Model: "zzz"}); n != 0 {
		t.Fatalf("a pattern matching nothing kept %d rows, want none", n)
	}
	if n := count(ProjectLogFilter{}, LogMatch{Any: "zzz"}); n != 0 {
		t.Fatalf("any pattern matching nothing kept %d rows, want none", n)
	}
	if n := count(ProjectLogFilter{Type: LogTypeError}, LogMatch{}); n != 2 {
		t.Fatalf("失败 matched %d rows, want the error and the refund", n)
	}
	if n := count(ProjectLogFilter{Type: LogTypeConsume}, LogMatch{}); n != 2 {
		t.Fatalf("成功 matched %d rows, want 2", n)
	}
	facets, err := ProjectLogFacetsContext(ctx, access, ProjectLogFilter{})
	if err != nil || len(facets.Models) != 4 || len(facets.Keys) != 2 || facets.Users != nil || facets.Channels != nil {
		t.Fatalf("facets = %+v, err %v", facets, err)
	}
}

func TestResolveLogMatchChannelByNumber(t *testing.T) {
	r := resolveLogMatch(LogMatch{Channel: "#47"}, logMatchCandidates{channels: []LogFacet{{ID: "47", Name: "Example"}, {ID: "4", Name: "Other"}}})
	if r.channels == nil || len(*r.channels) != 1 || (*r.channels)[0] != 47 {
		t.Fatalf("channels = %v", r.channels)
	}
}
