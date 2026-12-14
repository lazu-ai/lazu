package model

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestOpenRouterID(t *testing.T) {
	for name, want := range map[string]string{
		"claude-opus-5-5":          "anthropic/claude-opus-5.5",
		"gpt-6.3-astra":            "openai/gpt-6.3-astra",
		"gemini-4-neon":            "google/gemini-4-neon",
		"claude-opus-5-5-20261010": "anthropic/claude-opus-5-5-20261010",
		"gpt-6.3-astra:batch":      "", "other/gpt-6.3-astra": "", "local-model": "",
	} {
		if got := openRouterID(name); got != want {
			t.Errorf("%s maps to %q, want %q", name, got, want)
		}
	}
}

// Reduced /api/v1/models response, including a variant before the exact id.
const benchmarkFixture = `{"data":[
 {"id":"openai/gpt-6.3-astra:batch","benchmarks":{"artificial_analysis":{"coding_index":99}}},
 {"id":"other/gpt-6.3-astra","benchmarks":{"artificial_analysis":{"coding_index":98}}},
 {"id":"openai/gpt-6.3-astra","benchmarks":{
 "artificial_analysis":{"intelligence_index":64,"coding_index":null,"legal_index":59,"engineering_index":68},
 "design_arena":[{"arena":"agents","category":"codetovideo","elo":1494,"win_rate":86.7,"rank":1}]}},
 {"id":"google/gemini-4-neon","benchmarks":{"artificial_analysis":{"coding_index":null}}},
 {"id":"anthropic/claude-opus-5.5"}
]}`

func TestBenchmarkSnapshotDailyClaimAndFailure(t *testing.T) {
	db := setupChannelHealthTestDB(t)
	if err := db.AutoMigrate(&Model{}, &BenchmarkSnapshot{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"gpt-6.3-astra", "gemini-4-neon", "claude-opus-5-5"} {
		if err := db.Create(&Model{ModelName: name, NameRule: NameRuleExact}).Error; err != nil {
			t.Fatal(err)
		}
	}
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "" {
			t.Error("expected unauthenticated GET")
		}
		switch hits.Add(1) {
		case 1:
			fmt.Fprint(w, benchmarkFixture)
		case 2:
			w.WriteHeader(503)
		case 3:
			fmt.Fprint(w, `{"data":[]}`)
		default:
			fmt.Fprint(w, `{"data":[`)
		}
	}))
	defer server.Close()
	now := time.Date(2026, 12, 13, 3, 0, 0, 0, time.UTC)
	for range 2 {
		if err := syncBenchmarks(t.Context(), server.URL, now); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 1 {
		t.Fatal("duplicate daily fetch")
	}
	before, err := CatalogBenchmarks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	b := before["gpt-6.3-astra"]
	if len(before) != 1 || b == nil || b.Source != "openrouter" || b.AsOf != "2026-12-13T03:00:00Z" || len(b.ArtificialAnalysis) != 3 || b.ArtificialAnalysis["intelligence_index"] != 64 || len(b.DesignArena) != 1 || b.DesignArena[0].WinRate != 86.7 || b.DesignArena[0].Rank != 1 {
		t.Fatalf("invalid snapshot: %+v", b)
	}
	for day := 1; day <= 3; day++ {
		if err := syncBenchmarks(t.Context(), server.URL, now.AddDate(0, 0, day)); err == nil {
			t.Fatal("failed fetch accepted")
		}
		after, err := CatalogBenchmarks(t.Context())
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("changed snapshot after failure: %v %v", after, err)
		}
	}
}
