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
		{0, 800, 0}, {1, 800, 0}, {2, 0, 0}, {2, -1, 0}, {107, 7, 0}, {2, 499, 0}, {2, 500, 4}, {100, 3000, 100.0 / 3},
	} {
		got, ok := OutputTokensPerSecond(tc.tokens, tc.span)
		if ok != (tc.want != 0) || math.Abs(got-tc.want) > 1e-8 {
			t.Fatal(tc, got, ok)
		}
	}
}

// A reply with reasoning is measured on its answer: hidden reasoning never
// arrived inside the span, and streamed reasoning is not the answer's pace.
func TestAnswerSpeedSample(t *testing.T) {
	ms := func(v int) *int { return &v }
	db := setupChannelHealthTestDB(t)
	for _, tc := range []struct {
		name                    string
		tokens, span            int64
		reasoning, ttft, answer *int
		wantTokens, wantSpan    int64
	}{
		{"burst without reasoning", 107, 7, nil, ms(300), ms(300), 107, 7},
		{"streamed burst", 59, 12, ms(0), ms(1800), ms(1800), 59, 12},
		{"hidden reasoning", 4246, 1977, ms(4000), ms(83760), ms(83760), 246, 1977},
		{"streamed reasoning", 1000, 10000, ms(600), ms(1000), ms(7000), 400, 4000},
		{"no answer timing", 300, 3000, ms(100), ms(900), nil, 300, 3000},
		{"reasoning above count", 40, 900, ms(50), ms(500), ms(500), 0, 900},
	} {
		tokens, span := AnswerSpeedSample(tc.tokens, tc.reasoning, tc.ttft, tc.answer, tc.span)
		if tokens != tc.wantTokens || span != tc.wantSpan {
			t.Fatalf("%s: got %d/%d, want %d/%d", tc.name, tokens, span, tc.wantTokens, tc.wantSpan)
		}
		tokensSQL, spanSQL := answerSpeedSQL("t", "r", "f", "a", "s")
		var got struct{ Tokens, Span int64 }
		if err := db.Raw("SELECT "+tokensSQL+" AS tokens, "+spanSQL+" AS span FROM (SELECT ? AS t, ? AS r, ? AS f, ? AS a, ? AS s) x",
			tc.tokens, tc.reasoning, tc.ttft, tc.answer, tc.span).Scan(&got).Error; err != nil {
			t.Fatal(err)
		}
		if got.Tokens != tc.wantTokens || got.Span != tc.wantSpan {
			t.Fatalf("%s SQL: got %d/%d, want %d/%d", tc.name, got.Tokens, got.Span, tc.wantTokens, tc.wantSpan)
		}
	}
	if _, ok := OutputTokensPerSecond(AnswerSpeedSample(107, nil, nil, nil, 7)); ok {
		t.Fatal("a burst has no generation speed")
	}
	if speed, ok := OutputTokensPerSecond(AnswerSpeedSample(4246, ms(4000), ms(83760), ms(83760), 1977)); !ok || math.Abs(speed-124.43) > .01 {
		t.Fatal(speed, ok)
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
