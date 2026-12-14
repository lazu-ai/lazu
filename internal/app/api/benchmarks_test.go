package api

import "testing"

func TestBenchmarkSyncSwitch(t *testing.T) {
	t.Setenv("OPENROUTER_BENCHMARK_SYNC_ENABLED", "")
	if !benchmarkSyncEnabled() {
		t.Fatal("expected daily sync by default")
	}
	t.Setenv("OPENROUTER_BENCHMARK_SYNC_ENABLED", "off")
	if benchmarkSyncEnabled() {
		t.Fatal("disabled sync would start")
	}
}
