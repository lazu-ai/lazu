package model

import (
	"encoding/json"
	"math"
	"testing"
)

func TestOutputTokensPerSecond(t *testing.T) {
	for _, tc := range []struct {
		tokens, span int64
		want         float64
	}{
		{0, 50, 0}, {1, 20, 0}, {2, 0, 0}, {2, -1, 0}, {2, 1, 2000}, {100, 3000, 100.0 / 3},
	} {
		got, ok := OutputTokensPerSecond(tc.tokens, tc.span)
		if ok != (tc.want != 0) || math.Abs(got-tc.want) > 1e-8 {
			t.Fatal(tc, got, ok)
		}
	}
}

func TestLogMeasuredStreamFields(t *testing.T) {
	client, zero, span, tokens := false, 0, 3000, 100
	row := Log{CompletionTokens: 12, RoutingOutcome: LogRoutingOutcome{WasStreaming: &client, TTFTMs: &zero, OutputSpanMs: &span, ActualOutputTokens: &tokens}}
	check := func(ttft, tps string) {
		t.Helper()
		if err := row.AfterFind(nil); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(ProjectLogView{Log: row})
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(data, &fields) != nil || string(fields["ttft_ms"]) != ttft || string(fields["output_tps"]) != tps || string(fields["is_stream"]) != "false" {
			t.Fatal(string(data), err)
		}
	}
	check("0", "33.3")
	row.RoutingOutcome.ActualOutputTokens = nil
	check("0", "4")
	row.RoutingOutcome.ActualOutputTokens = &zero
	check("0", "null")
	row.RoutingOutcome = LogRoutingOutcome{}
	check("null", "null")
}

func TestOverviewPoolsMeasuredSpeedsAcrossHours(t *testing.T) {
	acc := newOverviewAccumulator()
	if acc.result().P50OutputTPS != nil {
		t.Fatal("missing speed became zero")
	}
	for _, tokens := range [][]int{{10000}, {100, 100, 100, 1}} {
		var total dashboardRollupTotalAccumulator
		for _, n := range tokens {
			o := dashboardRollupOutcomeRow{StatusCode: new(200), TTFTMs: new(0), ActualOutputTokens: &n, OutputSpanMs: new(1000)}
			if err := dashboardAddOutcomeMetricsToTotal(&total, o); err != nil {
				t.Fatal(err)
			}
			o.StatusCode = new(500)
			o.ActualOutputTokens = new(9999)
			if err := dashboardAddOutcomeMetricsToTotal(&total, o); err != nil {
				t.Fatal(err)
			}
		}
		if total.TTFTSamples != int64(len(tokens)) {
			t.Fatal(total.TTFTSamples)
		}
		acc.add(DashboardUsageHourlyTotal{OutputTPSBuckets: total.Speed.dashboardBuckets()})
	}
	got := acc.result()
	if got.P50OutputTPS == nil || !healthFigureNear(*got.P50OutputTPS, 100) {
		t.Fatal(got)
	}
}
