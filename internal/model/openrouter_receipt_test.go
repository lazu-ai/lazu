package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/usage"
	"github.com/tidwall/gjson"
	"gorm.io/gorm"
)

type generationTransport func(*http.Request) (*http.Response, error)

func (f generationTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestOpenRouterReceiptPreservesChargeAndRedaction(t *testing.T) {
	withRelayResultQueueTestFlags(t)
	c := newRelayResultQueueTestContext()
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	MarkRelayResultFlushExpected(c)
	capture := usage.NewOpenRouterCapture(5, 550)
	capture.Observe(`{"id":"gen-fixture","provider":"Compute B","usage":{"cost":0.0001,"cost_details":{"upstream_inference_cost":3}}}`)
	common.SetContextKey(c, constant.ContextKeyOpenRouterReceipt, capture)
	RecordConsumeLog(c, 7, RecordConsumeLogParams{ChannelId: 5, ModelName: "example", PromptTokens: 10, CompletionTokens: 5, AmountMicrousd: 90, LineItems: "customer"})
	raw, _ := c.Get(relayResultConsumeLogContextKey)
	row := raw.(relayConsumeLogEvent)
	if row.AmountMicrousd != 90 || row.LineItems != "customer" || row.OpenRouterKeyIndex != nil || row.UpstreamCost == nil || *row.UpstreamCost != 106 || *row.GrossMargin != -16 {
		t.Fatalf("bad receipt: %+v", row)
	}
	fact, ok := usage.ParseFact(row.UsageFact)
	if !ok || fact.ProviderReceipt.Provider != "Compute B" || *fact.CustomerCostUSD != .00009 || *fact.ProviderCostUSD != .000106 {
		t.Fatalf("bad fact: %s", row.UsageFact)
	}
	customer := row.toLog()
	redactCustomerLog(&customer)
	b, _ := json.Marshal(customer)
	for _, forbidden := range []string{"Compute B", "gen-fixture", "provider_receipt", "provider_cost", "gross_margin"} {
		if strings.Contains(string(b), forbidden) {
			t.Fatalf("customer saw %s", forbidden)
		}
	}
}

func TestOpenRouterGenerationBeforeRollup(t *testing.T) {
	idx := 2
	fact := usage.Fact{PromptTokens: 5, MissingCostDimensions: []string{"input"}, ProviderReceipt: &usage.OpenRouterReceipt{GenerationID: "gen-1", FundingFeeBPS: 550, Source: "estimate"}}
	row := &relayConsumeLogEvent{ChannelID: 7, Type: LogTypeConsume, UsageFact: fact.JSONString(), AmountMicrousd: 300, OpenRouterKeyIndex: &idx}
	out := &RoutingOutcome{}
	batch := []relayResultEvent{{ConsumeLog: row, RoutingOutcome: out}}
	client := &http.Client{Transport: generationTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://openrouter.ai/api/v1/generation?id=gen-1" || req.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("bad generation request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":{"id":"gen-1","total_cost":0.0002,"provider_name":"Compute C"}}`))}, nil
	})}
	calls := 0
	lookup := func(ctx context.Context, id, index int, r *usage.OpenRouterReceipt) bool {
		calls++
		if _, ok := ctx.Deadline(); !ok || id != 7 || index != 2 {
			t.Error("wrong lookup context")
		}
		return fetchGeneration(ctx, client, "fixture", r)
	}
	resolveOpenRouterReceipts(context.Background(), batch, lookup)
	resolveOpenRouterReceipts(context.Background(), batch, lookup)
	stored, ok := usage.ParseFact(row.UsageFact)
	if !ok || calls != 1 || row.AmountMicrousd != 300 || *row.UpstreamCost != 211 || *row.GrossMargin != 89 || *out.UpstreamCostUSD != .000211 || *out.GrossMarginUSD != .000089 || *stored.ProviderCostUSD != .000211 || stored.ProviderReceipt.Source != "generation" || stored.ProviderReceipt.Provider != "Compute C" || len(stored.MissingCostDimensions) > 0 {
		t.Fatalf("receipt mismatch %s", row.UsageFact)
	}
}

func TestOpenRouterMissingAndZero(t *testing.T) {
	capture := usage.NewOpenRouterCapture(8, 550)
	for _, data := range []string{`{"id":"gen-2","usage":{"cost":null}}`, `{"usage":{"cost":-1}}`, `{"usage":{"cost":"0.01"}}`} {
		capture.Observe(data)
		if !capture.Snapshot().NeedsLookup() {
			t.Fatalf("treated invalid cost as actual: %s", data)
		}
	}
	r := capture.Snapshot()
	for _, response := range []string{`{"data":{"id":"gen-3","total_cost":1}}`, `{"data":{"id":"gen-2","total_cost":null}}`, `<html>`} {
		client := &http.Client{Transport: generationTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
		})}
		if fetchGeneration(context.Background(), client, "fixture", r) {
			t.Fatal("accepted wrong receipt")
		}
	}
	idx := 0
	cost := int64(123)
	raw := usage.Fact{PromptTokens: 1, ProviderReceipt: r}.JSONString()
	row := &relayConsumeLogEvent{Type: LogTypeConsume, UsageFact: raw, UpstreamCost: &cost, OpenRouterKeyIndex: &idx}
	resolveOpenRouterReceipts(context.Background(), []relayResultEvent{{ConsumeLog: row}}, func(context.Context, int, int, *usage.OpenRouterReceipt) bool { return false })
	if row.UsageFact != raw || *row.UpstreamCost != 123 {
		t.Fatal("failed lookup lost estimate")
	}
	capture.Observe(`{"response":{"id":"gen-2","provider":"Compute D","usage":{"cost":0}}}`)
	r = capture.Snapshot()
	if v, ok, _ := quoteUpstreamCost(RecordConsumeLogParams{}, usage.Fact{ProviderReceipt: r}, time.Time{}); !ok || v != 0 || r.NeedsLookup() || r.Provider != "Compute D" {
		t.Fatal("explicit zero must supersede price sheet")
	}
}

func TestOpenRouterReceiptRollupReplay(t *testing.T) {
	_, db := isolatedTelemetryStores(t)
	event := telemetryFixture(common.GenerateRequestID())
	row := event.ConsumeLog
	estimated := int64(99)
	row.UpstreamCost = &estimated
	row.OpenRouterKeyIndex = new(int)
	capture := usage.NewOpenRouterCapture(3, 0)
	capture.Observe(`{"id":"gen-fallback"}`)
	row.UsageFact = usage.Fact{PromptTokens: 4, CompletionTokens: 6, ProviderReceipt: capture.Snapshot()}.JSONString()
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	var batch relayWriterBatch
	if err = batch.decode(RelayEventTypeRelayResult, string(raw)); err != nil {
		t.Fatal(err)
	}
	resolveOpenRouterReceipts(context.Background(), batch.results, func(_ context.Context, _, _ int, r *usage.OpenRouterReceipt) bool {
		charge := 0.00005
		r.ChargedUSD = &charge
		r.Source = "generation"
		return true
	})
	for i := 0; i < 2; i++ {
		if _, err = persistRelayWriterBatch(batch); err != nil {
			t.Fatal(err)
		}
	}
	var total DashboardUsageHourlyTotal
	if err = db.Where("scope_user_id = 0").First(&total).Error; err != nil {
		t.Fatal(err)
	}
	if total.RequestCount != 1 || total.CostSampleCount != 1 || total.AmountMicrousd != 123 || total.UpstreamMicrousd != 50 || total.GrossMicrousd != 73 {
		t.Fatalf("wrong hourly cost after replay: %+v", total)
	}
	var log Log
	if err = db.First(&log).Error; err != nil {
		t.Fatal(err)
	}
	if *log.UpstreamCostMicrousd != 50 || *log.GrossMarginMicrousd != 73 || *log.RoutingOutcome.UpstreamCostUSD != .00005 {
		t.Fatal("stored receipt and routing columns disagree")
	}
}

func TestOpenRouterIsolatedWriterKeepsResolvedCost(t *testing.T) {
	first := telemetryFixture(common.GenerateRequestID())
	second := telemetryFixture(common.GenerateRequestID())
	messages := []redis.XMessage{
		writerTestMessage(t, "1-0", RelayEventTypeRelayResult, first),
		writerTestMessage(t, "2-0", RelayEventTypeRequestDiagnostics, RequestDiagnosticsEvent{RequestID: first.ConsumeLog.RequestID}),
		writerTestMessage(t, "3-0", RelayEventTypeRelayResult, second),
	}
	var batch relayWriterBatch
	for _, m := range messages {
		if err := batch.decode(m.Values["type"].(string), m.Values["payload"].(string)); err != nil {
			t.Fatal(err)
		}
	}
	resolved := int64(211)
	batch.results[1].ConsumeLog.UpstreamCost = &resolved
	results := batch.resultsByMessage(messages)
	if len(results) != 2 || results["1-0"].ConsumeLog.RequestID != first.ConsumeLog.RequestID ||
		results["3-0"].ConsumeLog.RequestID != second.ConsumeLog.RequestID || *results["3-0"].ConsumeLog.UpstreamCost != resolved {
		t.Fatal("isolating a bad message lost the resolved cost or applied it to the wrong request")
	}
}

func TestOpenRouterLookupKeyScope(t *testing.T) {
	oldCache, oldChannels := common.MemoryCacheEnabled, channelsIDM
	defer func() { common.MemoryCacheEnabled, channelsIDM = oldCache, oldChannels }()
	common.MemoryCacheEnabled = true
	base := "https://openrouter.ai/api"
	channel := &Channel{Id: 4, BaseURL: &base, Status: common.ChannelStatusEnabled, Key: "first\nsecond", ChannelInfo: ChannelInfo{IsMultiKey: true}}
	channelsIDM = map[int]*Channel{4: channel}
	if generationKey(context.Background(), 4, 1) != "second" {
		t.Fatal("lost selected key slot")
	}
	if generationKey(context.Background(), 4, 2) != "" {
		t.Fatal("substituted missing credential")
	}
	channel.Status = common.ChannelStatusManuallyDisabled
	if generationKey(context.Background(), 4, 0) != "" {
		t.Fatal("disabled channel")
	}
	channel.Status = common.ChannelStatusEnabled
	base = "https://openrouter.ai.example.org/api"
	if generationKey(context.Background(), 4, 0) != "" {
		t.Fatal("foreign origin")
	}
	base = "https://openrouter.ai/api"
	proxy := `{"proxy":"http://localhost"}`
	channel.Setting = &proxy
	if generationKey(context.Background(), 4, 0) != "" {
		t.Fatal("bypassed egress policy")
	}
}

func TestOpenRouterKeySlotAfterRetry(t *testing.T) {
	withRelayResultQueueTestFlags(t)
	for _, multi := range []bool{true, false} {
		c := newRelayResultQueueTestContext()
		MarkRelayResultFlushExpected(c)
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, multi)
		common.SetContextKey(c, constant.ContextKeyChannelMultiKeyIndex, 2)
		if !queueConsumeLogForRelayResult(c, &Log{ChannelId: 5, Type: LogTypeConsume}, &usage.OpenRouterReceipt{GenerationID: "gen-123"}) {
			t.Fatal("receipt was not queued")
		}
		raw, _ := c.Get(relayResultConsumeLogContextKey)
		idx := raw.(relayConsumeLogEvent).OpenRouterKeyIndex
		if idx == nil || (multi && *idx != 2) || (!multi && *idx != 0) {
			t.Fatalf("wrong key slot after retry, multi=%v", multi)
		}
	}
}

func TestPostgresOpenRouterLookupBudget(t *testing.T) {
	core, _ := postgresTelemetryFixture(t)
	previous := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = previous })
	if err := core.Exec(`INSERT INTO channels (id,public_id,name,key,base_url,status)
        SELECT n,'fixture-'||n,'fixture','fixture','https://openrouter.ai/api',
        CASE WHEN n=7890 THEN 1 ELSE 2 END FROM generate_series(1,10000) n`).Error; err != nil {
		t.Fatal(err)
	}
	if err := core.Exec("ANALYZE channels").Error; err != nil {
		t.Fatal(err)
	}
	var statement string
	reads := 0
	if err := core.Callback().Query().After("gorm:query").Register("test:receipt-key", func(q *gorm.DB) {
		reads++
		statement = q.Dialector.Explain(q.Statement.SQL.String(), q.Statement.Vars...)
	}); err != nil {
		t.Fatal(err)
	}
	if key := generationKey(context.Background(), 7890, 0); key != "fixture" || reads != 1 {
		t.Fatalf("unexpected key lookup: reads=%d", reads)
	}
	for i := 0; i < 5; i++ {
		var plan string
		if err := core.Raw("EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) " + statement).Row().Scan(&plan); err != nil {
			t.Fatal(err)
		}
		root := gjson.Get(plan, "0.Plan")
		rows := root.Get("Actual Rows").Int()
		buffers := root.Get("Shared Hit Blocks").Int() + root.Get("Shared Read Blocks").Int()
		t.Logf("lookup: %.3f ms, rows=%d buffers=%d", gjson.Get(plan, "0.Execution Time").Float(), rows, buffers)
		if rows != 1 || buffers > 12 || !strings.Contains(plan, "Index Scan") || root.Get("Temp Written Blocks").Int() != 0 {
			t.Fatalf("unbounded lookup %s", plan)
		}
	}
}
