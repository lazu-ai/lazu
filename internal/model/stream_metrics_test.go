package model

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/lazu-ai/lazu/internal/dto"
	"gorm.io/gorm"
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

func TestOutputSpeedSample(t *testing.T) {
	checkOutputSpeedSamples(t, setupChannelHealthTestDB(t))
}

func checkOutputSpeedSamples(t *testing.T, db *gorm.DB) {
	t.Helper()
	tokensSQL, spanSQL := outputSpeedSQL("k", "t", "r", "f", "a", "s")
	for _, tc := range []struct {
		name                    string
		kind                    *dto.ReasoningKind
		tokens, span            int64
		reasoning, ttft, answer *int
		wantTokens, wantSpan    int64
		wantSpeed               bool
	}{
		{"plain", new(dto.ReasoningNone), 100, 1000, nil, new(300), new(300), 100, 1000, true},
		{"hidden without split", new(dto.ReasoningHidden), 4246, 1977, nil, new(83760), new(83760), 0, 1977, false},
		{"hidden with split", new(dto.ReasoningHidden), 4246, 1977, new(4000), new(83760), new(83760), 246, 1977, true},
		{"full with short answer", new(dto.ReasoningFull), 1000, 10000, new(990), new(1000), new(10900), 1000, 10000, true},
		{"full native", new(dto.ReasoningFull), 1000, 10000, new(600), new(1000), new(7000), 1000, 10000, true},
		{"full without split", new(dto.ReasoningFull), 100, 1000, nil, new(200), new(300), 100, 1000, true},
		{"summary", new(dto.ReasoningSummary), 62, 4000, new(55), new(200), new(3500), 7, 700, true},
		{"summary without timing", new(dto.ReasoningSummary), 62, 4000, new(55), new(200), nil, 0, 4000, false},
		{"summary without split", new(dto.ReasoningSummary), 62, 4000, nil, new(200), new(3500), 0, 4000, false},
		{"explicit zero", new(dto.ReasoningHidden), 100, 1000, new(0), new(300), new(300), 100, 1000, true},
		{"summary short answer", new(dto.ReasoningSummary), 62, 4000, new(55), new(200), new(3800), 7, 400, false},
		{"unknown", new(dto.ReasoningUnknown), 100, 1000, nil, new(300), new(300), 0, 1000, false},
		{"unknown with split", new(dto.ReasoningUnknown), 100, 1000, new(80), new(300), new(800), 20, 500, true},
		{"burst", new(dto.ReasoningFull), 107, 7, new(80), new(300), new(305), 107, 7, false},
		{"legacy burst", nil, 59, 12, new(0), new(1800), new(1800), 59, 12, false},
		{"legacy split", nil, 1000, 10000, new(600), new(1000), new(7000), 400, 4000, true},
		{"legacy no timing", nil, 300, 3000, new(100), new(900), nil, 300, 3000, true},
		{"legacy no split", nil, 300, 3000, nil, new(900), new(1100), 300, 3000, true},
		{"reasoning above count", nil, 40, 900, new(50), new(500), new(500), 0, 900, false},
	} {
		tokens, span := outputSpeedSample(tc.kind, tc.tokens, tc.reasoning, tc.ttft, tc.answer, tc.span)
		if _, ok := OutputTokensPerSecond(tokens, span); tokens != tc.wantTokens || span != tc.wantSpan || ok != tc.wantSpeed {
			t.Fatalf("%s: got %d/%d valid=%t, want %d/%d valid=%t", tc.name, tokens, span, ok, tc.wantTokens, tc.wantSpan, tc.wantSpeed)
		}
		var got struct{ Tokens, Span int64 }
		if err := db.Raw("SELECT "+tokensSQL+" AS tokens, "+spanSQL+" AS span FROM (SELECT CAST(? AS text) AS k, CAST(? AS bigint) AS t, CAST(? AS bigint) AS r, CAST(? AS bigint) AS f, CAST(? AS bigint) AS a, CAST(? AS bigint) AS s) x",
			tc.kind, tc.tokens, tc.reasoning, tc.ttft, tc.answer, tc.span).Scan(&got).Error; err != nil {
			t.Fatal(err)
		}
		if got.Tokens != tokens || got.Span != span {
			t.Fatalf("%s SQL: got %d/%d, Go %d/%d", tc.name, got.Tokens, got.Span, tokens, span)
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
	row.RoutingOutcome.ReasoningKind = new(dto.ReasoningHidden)
	check("0", "null")
	row.RoutingOutcome.ReasoningKind = new(dto.ReasoningFull)
	row.RoutingOutcome.ReasoningTokens = new(90)
	row.RoutingOutcome.AnswerTTFTMs = new(2950)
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
