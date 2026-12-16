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
	"github.com/lazu-ai/lazu/internal/dto"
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
	fact := usage.Fact{PromptTokens: 5, MissingCostDimensions: []string{"input"}, ProviderReceipt: &usage.OpenRouterReceipt{QuoteVersion: "book", PolicyVersion: "pool", GenerationID: "gen-1", FundingFeeBPS: 550, Source: "estimate"}}
	row := &relayConsumeLogEvent{OpenRouterCandidates: []dto.EndpointQuote{{Provider: "Compute C", Tag: "compute/variant"}}, ChannelID: 7, Type: LogTypeConsume, UsageFact: fact.JSONString(), AmountMicrousd: 300, OpenRouterKeyIndex: &idx}
	// A second send reused the channel with a different key. Only its
	// estimate can be replaced by the final receipt.
	row.Other = `{"untouched":9007199254740999,"admin_info":{"dispatches":[{"sequence":1,"channel_id":7,"http_status":400,"cost_state":"rejected"},{"sequence":2,"channel_id":7,"key_index":2,"http_status":200,"cost_state":"estimated","cost_usd":1,"future_field":"keep"}]}}`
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
	sends := gjson.Get(row.Other, "admin_info.dispatches")
	if sends.Get("1.cost_state").String() != "reported" || sends.Get("1.cost_usd").Float() != .000211 ||
		sends.Get("0.cost_state").String() != "rejected" || sends.Get("0.cost_usd").Exists() ||
		sends.Get("1.future_field").String() != "keep" || gjson.Get(row.Other, "untouched").Int() != 9007199254740999 {
		t.Fatalf("inconsistent late receipt: %s", row.Other)
	}
	stored, ok := usage.ParseFact(row.UsageFact)
	if !ok || calls != 1 || row.AmountMicrousd != 300 || *row.UpstreamCost != 211 || *row.GrossMargin != 89 || *out.UpstreamCostUSD != .000211 || *out.GrossMarginUSD != .000089 || *stored.ProviderCostUSD != .000211 || stored.ProviderReceipt.QuoteVersion != "book" || stored.ProviderReceipt.PolicyVersion != "pool" || stored.ProviderReceipt.Quote == nil || stored.ProviderReceipt.Quote.Tag != "compute/variant" || stored.ProviderReceipt.Source != "generation" || stored.ProviderReceipt.Provider != "Compute C" || len(stored.MissingCostDimensions) > 0 {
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

func TestOpenRouterSnapshotSelection(t *testing.T) {
	price, discount := 0.5, 0.4
	quote := dto.EndpointQuote{Tag: "vendor/variant", Provider: "Vendor", Input: &price, Output: &price, Discount: &discount}
	capture := usage.NewOpenRouterCapture(1, 550).WithQuotes(dto.EndpointQuoteBook{Version: "v", Policy: "p", Endpoints: []dto.EndpointQuote{quote}})
	capture.Observe(`{"provider":"Vendor","id":"gen-sample"}`)
	r := capture.Snapshot()
	fact := usage.Fact{PromptTokens: 100, CompletionTokens: 100, ProviderReceipt: r}
	cost, ok, _ := quoteUpstreamCost(RecordConsumeLogParams{}, fact, time.Time{})
	if !ok || cost != 0.000106 || r.Quote.Tag != quote.Tag || r.QuoteVersion != "v" || r.PolicyVersion != "p" {
		t.Fatal(cost, ok, r)
	}
	if _, ok := r.EstimateText(0, 1, 1); ok {
		t.Fatal("missing cache rate became free")
	}
	r.MatchProvider([]dto.EndpointQuote{quote, quote})
	if _, ok, _ := quoteUpstreamCost(RecordConsumeLogParams{}, fact, time.Time{}); ok || r.Quote != nil {
		t.Fatal("ambiguous rate")
	}
	r.SetCharge(gjson.Parse("0.01"), gjson.Result{}, "response")
	if cost, ok, _ := quoteUpstreamCost(RecordConsumeLogParams{}, fact, time.Time{}); !ok || cost != 0.01055 {
		t.Fatal(cost, ok)
	}
	if strings.Contains(fact.JSONString(), quote.Tag) {
		t.Fatal("leaked unmatched candidates")
	}
}

func TestOutageCeilingUsesExactCachedRow(t *testing.T) {
	previous, _ := activePricingSnapshot.Load().(*pricingSnapshot)
	enabled := common.PricingSnapshotEnabled
	t.Cleanup(func() { activePricingSnapshot.Store(previous); common.PricingSnapshotEnabled = enabled })
	common.PricingSnapshotEnabled = true
	input, output, cache := 0.25, 1.0, 0.1
	row := ProviderCostPrice{ModelName: "fixture", ChannelID: 12, InputPerMtok: &input, OutputPerMtok: &output, CacheReadPerMtok: &cache}
	installPricingRegistry(pricingRegistry{ProviderCosts: []ProviderCostPrice{row}})
	cap := dto.OutageCeiling{Input: input, Output: output, Cache: cache}
	now := time.Now()
	if !WithinOutageCeiling("fixture", 12, cap, now) || WithinOutageCeiling("other", 12, cap, now) || WithinOutageCeiling("fixture", 11, cap, now) {
		t.Fatal("backup scope")
	}
	cap.Cache = .01
	if WithinOutageCeiling("fixture", 12, cap, now) {
		t.Fatal("ignored cache ceiling")
	}
}

func TestOpenRouterExpiredQuoteDoesNotFallThrough(t *testing.T) {
	c := usage.NewOpenRouterCapture(1, 0).WithQuotes(dto.EndpointQuoteBook{Version: "old", ValidUntil: 1, Endpoints: []dto.EndpointQuote{{Provider: "A", Tag: "a"}}})
	c.Observe(`{"provider":"A"}`)
	if r := c.Snapshot(); r.Quote != nil || r.QuoteVersion != "old" || len(r.Candidates) != 0 {
		t.Fatal("expired quote")
	}
}
func TestOutageCostCalendar(t *testing.T) {
	input, output, cache := 1., 2., .5
	p := ProviderCostPrice{ModelName: "deepseek-v4-flash", Provider: "deepseek", InputPerMtok: &input, OutputPerMtok: &output, CacheReadPerMtok: &cache}
	limit := dto.OutageCeiling{Input: input, Output: output, Cache: cache}
	at := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	if withinBackupPrice(p, limit, at) || !withinBackupPrice(p, limit, at.Add(2*time.Hour)) {
		t.Fatal("cost calendar bypassed")
	}
	p.CacheReadPerMtok = nil
	if withinBackupPrice(p, limit, at.Add(2*time.Hour)) {
		t.Fatal("unknown cache price")
	}
}

func TestDispatchReceiptScope(t *testing.T) {
	const raw = `{"admin_info":{"dispatches":[{"sequence":1,"channel_id":7,"http_status":200,"cost_state":"pending"}]}}`
	for _, other := range []string{"", "{}", `{"admin_info":{"dispatches":[]}}`, strings.Replace(raw, `"channel_id":7`, `"channel_id":6`, 1), strings.Replace(raw, `"sequence":1`, `"sequence":2`, 1), strings.Replace(raw, "pending", "rejected", 1), strings.Replace(raw, "pending", "reported", 1)} {
		row := relayConsumeLogEvent{ChannelID: 7, Other: other}
		row.recordDispatchReceipt(0, .25)
		if row.Other != other {
			t.Fatalf("unexpected rewrite of %q", other)
		}
	}
	row := relayConsumeLogEvent{ChannelID: 7, Other: raw}
	row.recordDispatchReceipt(2, .25)
	if row.Other != raw {
		t.Fatal("wrong key slot")
	}
	row.recordDispatchReceipt(0, 0)
	last := gjson.Get(row.Other, "admin_info.dispatches.0")
	if last.Get("cost_state").String() != "reported" || last.Get("cost_usd").Raw != "0" {
		t.Fatalf("lost explicit zero debit %s", row.Other)
	}
}
