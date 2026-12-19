package publicsite

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/internal/makerorder"
)

func loadFixture(t *testing.T) Catalog {
	t.Helper()
	body, err := os.ReadFile("testdata/models.json")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := ParseCatalog(body)
	if err != nil {
		t.Fatal(err)
	}
	return catalog
}

func TestDisplayName(t *testing.T) {
	cases := map[string]string{
		"claude-opus-5-5":           "Claude Opus 5.5",
		"claude-haiku-4-5-20251001": "Claude Haiku 4.5",
		"gpt-5.6-sol":               "GPT-5.6 Sol",
		"gpt-4o-mini":               "GPT-4o Mini",
		"gpt-5.4-nano-2026-03-17":   "GPT-5.4 Nano (2026-03-17)",
		"gemini-3.5-flash":          "Gemini 3.5 Flash",
		"deepseek-v4-flash":         "DeepSeek V4 Flash",
		"kimi-k2.6":                 "Kimi K2.6",
		"glm-5.3":                   "GLM-5.3",
		"MiniMax-M2.7":              "MiniMax-M2.7",
		"seed-2.0-pro":              "Seed 2.0 Pro",
		"seed-2.1-turbo":            "Seed 2.1 Turbo",
		"seedance-2.5":              "Seedance 2.5",
	}
	for id, want := range cases {
		if got := DisplayName(id); got != want {
			t.Errorf("DisplayName(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestModelPageCarriesPricesForCrawlers(t *testing.T) {
	catalog := loadFixture(t)
	model, ok := catalog.Find("claude-opus-5-5")
	if !ok {
		t.Fatal("fixture lacks claude-opus-5-5")
	}
	model.OfficialInput, model.OfficialOutput = 4, 20
	body, err := RenderModelPage(catalog, model, "zh")
	if err != nil {
		t.Fatal(err)
	}
	html := string(body)
	for _, want := range []string{
		`<html lang="zh-CN">`,
		`<link rel="canonical" href="https://lazu.ai/zh/models/anthropic/claude-opus-5-5" />`,
		`hreflang="x-default" href="https://lazu.ai/models/anthropic/claude-opus-5-5"`,
		`<!--# include virtual="/__chrome/header.zh.models.html" -->`,
		`<!--# include virtual="/__chrome/head.html" -->`,
		"Claude Opus 5.5",
		"$4.00", "$20.00", "$0.92", "$4.60",
		"与 Anthropic 官方价相同",
		`"@id":"https://lazu.ai/#organization"`,
		`"@type":"Product"`,
		`"image":"https://lazu.ai/og-image.png?v=9704e30193"`,
		`"@type":"FAQPage"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("model page lacks %q", want)
		}
	}
	// A lane at the official price carries no mark, and the official price
	// has no row of its own.
	for _, gone := range []string{"同官方", "Anthropic 官方价</"} {
		if strings.Contains(html, gone) {
			t.Errorf("model page still shows %q", gone)
		}
	}
}

func TestModelPageListsLongContextPrices(t *testing.T) {
	catalog := loadFixture(t)
	model, ok := catalog.Find("claude-opus-5-5")
	if !ok {
		t.Fatal("fixture lacks claude-opus-5-5")
	}
	long := func(v float64) *float64 { return &v }
	model.OfficialInput, model.OfficialOutput = 4, 20
	model.OfficialTier = &ContextTier{Threshold: 272_000, Input: long(8), Output: long(30)}
	lanes := append([]Lane(nil), Lanes(model)...)
	for index := range lanes {
		if lanes[index].Key != "stable" {
			continue
		}
		pricing := Pricing{}
		if lanes[index].Pricing != nil {
			pricing = *lanes[index].Pricing
		}
		pricing.ContextTier = &ContextTier{Threshold: 272_000, Input: long(7.25), Output: long(27.5)}
		lanes[index].Pricing = &pricing
	}
	model.Lanes = lanes

	body, err := RenderModelPage(catalog, model, "zh")
	if err != nil {
		t.Fatal(err)
	}
	html := string(body)
	for _, want := range []string{"lazu-prices__row--dual", "lazu-prices__stack", "线路 / 分段", "&gt;272K", "$7.25", "$27.50", "整单按长上下文价计费"} {
		if !strings.Contains(html, want) {
			t.Errorf("model page lacks %q", want)
		}
	}
	// The official price is stated in the lede, not as a row of its own.
	if strings.Contains(html, "Anthropic 官方价</") || strings.Contains(html, "$30.00") {
		t.Error("model page still lists the official price as a row")
	}
	if strings.Contains(html, "lazu-prices__row--tier") {
		t.Error("model page still renders legacy tier sub-rows instead of D3 dual-stack cells")
	}

	// The index lists one row per model; long-context pricing is a facet
	// there, and the prices themselves live on the model page.
	for index := range catalog.Models {
		if catalog.Models[index].ID == "claude-opus-5-5" {
			catalog.Models[index] = model
		}
	}
	indexHTML, err := RenderModelsIndex(catalog, "zh")
	if err != nil {
		t.Fatal(err)
	}
	marked := false
	for _, row := range regexp.MustCompile(`<tr data-model-row[^>]*>`).FindAllString(string(indexHTML), -1) {
		if strings.Contains(row, "claude-opus-5-5") && strings.Contains(row, `data-f-tier-stable="yes"`) {
			marked = true
		}
	}
	if !marked {
		t.Error("models index does not mark claude-opus-5-5 as long-context priced")
	}

	md := ModelMarkdown(catalog, model)
	for _, want := range []string{"input over 272k tokens | $7.25 | $27.50", "billed entirely at the long-context prices"} {
		if !strings.Contains(md, want) {
			t.Errorf("model markdown lacks %q", want)
		}
	}
	if strings.Contains(md, "official price |") || strings.Contains(md, "official, input over") {
		t.Errorf("model markdown still lists the official price as a row:\n%s", md)
	}
	raw, err := ModelJSON(catalog, model)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"threshold_tokens": 272000`) {
		t.Errorf("model json lacks the context tier: %s", raw)
	}
}

func TestModelsIndexGroupsByMaker(t *testing.T) {
	catalog := loadFixture(t)
	body, err := RenderModelsIndex(catalog, "en")
	if err != nil {
		t.Fatal(err)
	}
	html := string(body)
	for _, want := range []string{
		`<link rel="canonical" href="https://lazu.ai/models" />`,
		`data-vendor-chip="anthropic"`, `data-vendor-chip="openai"`,
		`href="/models/anthropic/claude-opus-5-5"`,
		`"@type":"CollectionPage"`,
		`<table`, `data-facet="lane"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("models index lacks %q", want)
		}
	}
}

func TestMachineSiblings(t *testing.T) {
	catalog := loadFixture(t)
	model, _ := catalog.Find("claude-opus-5-5")
	md := ModelMarkdown(catalog, model)
	if !strings.Contains(md, "| Stable | $4.00 | $20.00 |") {
		t.Errorf("markdown price table missing:\n%s", md)
	}
	doc, err := ModelJSON(catalog, model)
	if err != nil || !strings.Contains(string(doc), `"input_per_million": 0.92`) {
		t.Errorf("json lacks the agent lane: %v\n%s", err, doc)
	}
	sitemap := ModelsSitemap(catalog)
	if !strings.Contains(sitemap, "<loc>https://lazu.ai/ja/models/openai/gpt-5.6-sol</loc>") {
		t.Error("sitemap lacks a localized model page")
	}
	if strings.Contains(sitemap, "<lastmod>") {
		t.Error("sitemap invents a lastmod for models whose change date is unknown")
	}
	for index := range catalog.Models {
		if catalog.Models[index].ID == "claude-opus-5-5" {
			catalog.Models[index].LastModified = time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)
		}
	}
	sitemap = ModelsSitemap(catalog)
	for _, want := range []string{
		"<loc>https://lazu.ai/zh/models/anthropic/claude-opus-5-5</loc>\n    <lastmod>2026-09-12</lastmod>",
		"<loc>https://lazu.ai/models</loc>\n    <lastmod>2026-09-12</lastmod>",
		"<loc>https://lazu.ai/models/openai/gpt-5.6-sol</loc>\n    <xhtml:link",
	} {
		if !strings.Contains(sitemap, want) {
			t.Errorf("sitemap lacks %q", want)
		}
	}
}

func TestMoneyShort(t *testing.T) {
	cases := map[float64]string{4: "$4.00", 0.92: "$0.92", 0.046: "$0.046", 0.00375: "$0.00375", 20: "$20.00", 0.2: "$0.20"}
	for value, want := range cases {
		if got := MoneyShort(value); got != want {
			t.Errorf("MoneyShort(%v) = %q, want %q", value, got, want)
		}
	}
}

func TestDiscountLaneDisclosure(t *testing.T) {
	catalog := loadFixture(t)
	model, _ := catalog.Find("claude-opus-5-5")
	page, err := RenderModelPage(catalog, model, "zh")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Agent 专线由第三方订阅池提供，不是官方 API，只建议在 Claude Code 里使用。", "API 价格与国内调用"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("zh model page lacks %q", want)
		}
	}
	if md := ModelMarkdown(catalog, model); !strings.Contains(md, "use it only in Claude Code") {
		t.Errorf("model markdown lacks the discount-lane note:\n%s", md)
	}
}

func TestMetaDescription(t *testing.T) {
	lede := "Call x on Lazu: the stable lane costs $5 per million input tokens and $25 per million output tokens, the same as the Anthropic official price; the agent lane costs $1 / $5, 80% less. The agent lane runs on third-party subscription pools, not the official API; use it only in Claude Code. 1M context, up to 128k output tokens."
	got := metaDescription(lede, "en")
	if !strings.HasPrefix(got, "Call x on Lazu") || strings.Contains(got, "1M context") || len([]rune(got)) > 260 {
		t.Errorf("en meta = %q", got)
	}
	zh := "在 Lazu 上调用 x：稳定线路 $5 / 百万输入 token、$25 / 百万输出 token，与 Anthropic 官方价相同；Agent 专线 $1 / $5，便宜 80%。Agent 专线由第三方订阅池提供，不是官方 API，只建议在 Claude Code 里使用。1M 上下文，最长输出 128k。"
	if got := metaDescription(zh, "zh"); !strings.HasSuffix(got, "便宜 80%。") {
		t.Errorf("zh meta = %q", got)
	}
}

func TestVideoModelPageExplainsTheJobNotTheChatSDK(t *testing.T) {
	catalog := loadFixture(t)
	model, ok := catalog.Find("claude-opus-5-5")
	if !ok {
		t.Fatal("fixture lacks claude-opus-5-5")
	}
	model.ID = "seedance-2.5"
	model.SupportedEndpoints = []Endpoint{{Type: "video-generation", Path: "/v1/videos", Method: "POST"}}
	model.DefaultEndpointType = "video-generation"

	page, err := RenderModelPage(catalog, model, "zh")
	if err != nil {
		t.Fatal(err)
	}
	html := string(page)
	for _, want := range []string{"?wait=60", "/content", "/docs/zh/endpoints/seedance", "视频接入指南", "可以用 OpenAI SDK 吗？", "按生成视频的秒数"} {
		if !strings.Contains(html, want) {
			t.Errorf("video model page lacks %q", want)
		}
	}
	for _, unwanted := range []string{"也可以用 OpenAI SDK 调用", "稳定线路和 Agent 专线有什么区别？"} {
		if strings.Contains(html, unwanted) {
			t.Errorf("video model page still says %q", unwanted)
		}
	}

	md := ModelMarkdown(catalog, model)
	for _, want := range []string{"## Prices (USD per second of video)", "## How to call it", "?wait=60", "Can I use the OpenAI SDK?\n\nNot for video"} {
		if !strings.Contains(md, want) {
			t.Errorf("video model markdown lacks %q", want)
		}
	}
	for _, unwanted := range []string{"USD per million tokens", "Any OpenAI SDK works", "Per token actually used"} {
		if strings.Contains(md, unwanted) {
			t.Errorf("video model markdown still says %q", unwanted)
		}
	}
}

func TestUnmeasuredLaneShowsDashes(t *testing.T) {
	zero := 0.0
	model := Model{ID: "gpt-6.1-terra"}
	lane := Lane{Key: "stable", Health: &Health{ObservedWindow: "none", Availability: &zero, TTFTP50Ms: &zero}}
	cells := laneCells(lane, model, "en")
	if cells.Uptime != "—" || cells.Latency != "—" || cells.Tone != "neutral" {
		t.Errorf("an unmeasured lane reads as measured: %+v", cells)
	}
	if cells.UptimeSort >= 0 {
		t.Errorf("an unmeasured lane sorts by uptime: %v", cells.UptimeSort)
	}
}

func TestBenchmarksShowFixedIndices(t *testing.T) {
	model := Model{ID: "m", Benchmarks: &Benchmarks{
		Source: "openrouter", AsOf: "2026-12-13T00:00:00Z",
		ArtificialAnalysis: map[string]float64{
			"legal_index": 90, "intelligence_index": 51, "engineering_index": 55, "strategy_and_ops_index": 50,
		},
	}}
	view := buildBench(model, "en")
	if view == nil || len(view.Scores) != 3 {
		t.Fatalf("want three fixed scores, got %+v", view)
	}
	if view.Scores[0].Value != "51" || view.Scores[1].Value != "55" || view.Scores[2].Value != "50" {
		t.Errorf("scores out of the fixed order: %+v", view.Scores)
	}
	if view.AsOf != "2026-12-13" {
		t.Errorf("as-of date = %q", view.AsOf)
	}
	if buildBench(Model{ID: "none"}, "en") != nil {
		t.Error("a model without benchmarks renders a section")
	}
}

func TestCatalogLaneMetricsAndFacetsFollowPrice(t *testing.T) {
	model, _ := loadFixture(t).Find("claude-opus-5-5")
	row := buildRow(model, "en", time.Now())
	if row.Agent.InBand != "lt1" || row.Stable.InBand != "1to5" || row.Agent.OutBand != "lt5" || row.Stable.OutBand != "gt20" {
		t.Fatalf("unexpected lane facets: %+v %+v", row.Agent, row.Stable)
	}
}

func TestChartSkipsPaddingButKeepsGapsAndIsolatedSamples(t *testing.T) {
	rate := .98
	h := &Health{BucketSeconds: 7200, Buckets: make([]HealthBucket, 84)}
	h.Chart72h.BucketSeconds = 21600
	for _, i := range []int{47, 50, 53, 83} {
		h.Buckets[i] = HealthBucket{Index: i, Source: "sample", SuccessRate: &rate}
	}
	samples := seriesOf(h, func(b HealthBucket) *float64 { return b.SuccessRate })
	if len(samples) != 12 || samples[0] == nil || samples[1] == nil || samples[2] != nil {
		t.Fatalf("bad sample positions: %+v", samples)
	}
	path := chartPath(samples, 0, 1)
	if strings.Count(path, "L") != 1 || strings.Count(path, "M") != 2 || !strings.HasSuffix(path, "h0.01") {
		t.Fatal(path)
	}
}

func TestModelChartLegendUsesWindowAndQuantile(t *testing.T) {
	catalog := loadFixture(t)
	m, _ := catalog.Find("claude-opus-5-5")
	mid, tail, week := 100., 500., 800.
	h := &Health{TTFTP50Ms: &week, BucketSeconds: 7200, Buckets: []HealthBucket{{Source: "sample", TTFTP50Ms: &mid, TTFTP95Ms: &tail}}}
	h.Chart72h.TTFTP50Ms = &mid
	h.Chart72h.TTFTP95Ms = &tail
	m.Lanes[0].Health = h
	html, err := RenderModelPage(catalog, m, "en")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`data-quantile="p50">P50 <b class="lazu-site-mono">0.10s`, `data-quantile="p95">P95 <b class="lazu-site-mono">0.50s`} {
		if !strings.Contains(string(html), want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestModelsIndexVendorOrderLogoAndFilterSlugs(t *testing.T) {
	catalog := Catalog{
		Models: []Model{
			{ID: "claude-opus-5-5", Maker: "anthropic", ReleaseDate: "2026-11-01"},
			{ID: "gemini-4-neon", Maker: "google", ReleaseDate: "2026-11-18"},
			{ID: "gpt-6.3-astra", Maker: "openai", ReleaseDate: "2026-12-11"},
			{ID: "qwen3.8-max", Maker: "alibaba", ReleaseDate: "2026-10-01"},
			{ID: "BAAI/bge-m3", Maker: "baai", ReleaseDate: "2026-09-01"},
			{ID: "custom-model", Maker: "", ReleaseDate: "2026-08-01"},
		},
	}
	keys := makerorder.Default()
	var reversed Catalog
	for i := len(keys) - 1; i >= 0; i-- {
		reversed.Models = append(reversed.Models, Model{ID: keys[i], Maker: keys[i]})
	}
	page := BuildModelsPage(reversed, "zh")
	if len(page.Vendors) != len(keys) {
		t.Fatalf("unexpected vendors: %+v", page.Vendors)
	}
	for i, key := range keys {
		if page.Vendors[i].Slug != key {
			t.Fatalf("vendor %d = %q, want %q", i, page.Vendors[i].Slug, key)
		}
	}
	if MakerLogo("baai") != "baai" {
		t.Fatalf("MakerLogo(baai) = %q, want baai", MakerLogo("baai"))
	}
	body, err := RenderModelsIndex(catalog, "zh")
	if err != nil {
		t.Fatal(err)
	}
	html := string(body)
	for _, want := range []string{
		`data-vendor-chip="alibaba"`,
		`data-vendor="alibaba"`,
		`data-vendor-chip="baai"`,
		`lazu-logo--baai`,
		`data-vendor="baai"`,
		`data-vendor-chip="other"`,
		`data-vendor="other"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("models index lacks %q", want)
		}
	}
}

// A model with one live lane names that row after the model, in the page and
// its markdown, and a lane that is switched off keeps its lane name.
func TestSingleLaneUsesModelName(t *testing.T) {
	catalog := loadFixture(t)
	model, _ := catalog.Find("claude-opus-5-5")
	off := false
	var lanes []Lane
	for _, lane := range Lanes(model) {
		if lane.Key == "agent" {
			lane.Available = &off
		}
		lanes = append(lanes, lane)
	}
	if len(lanes) != 2 {
		t.Fatalf("fixture should give claude-opus-5-5 two lanes, got %d", len(lanes))
	}
	model.Lanes = lanes
	md := ModelMarkdown(catalog, model)
	name := DisplayName(model.ID)
	if !strings.Contains(md, "| "+name+" | $4.00 | $20.00 |") {
		t.Errorf("single-lane markdown does not name the row %q:\n%s", name, md)
	}
	if strings.Contains(md, "| Stable |") {
		t.Errorf("single-lane markdown still says Stable:\n%s", md)
	}
	if !strings.Contains(md, "| Agent (not enabled) |") {
		t.Errorf("switched-off lane lost its name:\n%s", md)
	}
}
