package publicsite

import (
	"fmt"
	"html/template"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
)

// SiteOrigin is the public origin every canonical URL is built on.
var SiteOrigin = "https://lazu.ai"

func init() { common.OnAppConfigLoaded(applySiteConfig) }

// applySiteConfig points the public site at this deployment: site.web_origin
// and site.api_origin when configured, otherwise the console's own origin.
// The lazu.ai defaults above only remain in tests that never load config.
func applySiteConfig() {
	SiteOrigin = common.SiteWebOrigin()
	if origin := common.AppConfig.Site.WebOrigin; origin != "" {
		SiteOrigin = origin
	}
	APIOrigin = SiteOrigin
	if origin := common.SiteAPIOrigin(); origin != "" {
		APIOrigin = origin
	}
}

// APIOrigin is the gateway base URL the code samples call.
var APIOrigin = "https://api.lazu.ai"

// ModelPath is the bare path of a model page (/models/anthropic/claude-opus-5-5).
func ModelPath(model Model) string {
	return "/models/" + MakerSlug(model.Maker) + "/" + model.ID
}

// ----- lane view -----------------------------------------------------------

type LaneView struct {
	Key       string
	Label     string
	Off       bool
	OffText   string
	MarkText  string
	MarkKind  string // "list" | "off" | "official"
	Price     string // hero figure
	Unit      string
	OutText   string // "· $20.00 out"
	StatusDot string // success | warning | danger | neutral
	Uptime    string
	Bars      []Bar
	Figures   string

	// Detail table cells.
	Input      string
	Output     string
	CacheRead  string
	CacheWrite string
	Flat       string // per-call / per-second price

	// C1 card dual micro-price cells when this lane has a long-context tier.
	HasTier       bool
	TierThreshold string
	TierMult      string
	TierCompact   string
	BasePair      string
	LongPair      string
	BaseUnitLabel string
}

// EcoHarness is the agent tool a maker's agent lane is meant for. The agent
// lane runs on third-party subscription pools that serve that tool's official
// client, so it is only recommended inside it.
func EcoHarness(model Model) string {
	switch strings.ToLower(model.Maker) {
	case "anthropic":
		return "Claude Code"
	case "openai":
		return "Codex"
	case "google":
		return "Antigravity"
	}
	return ""
}

// onLaneCount is how many lanes the model is sold on.
func onLaneCount(model Model) int {
	count := 0
	for _, lane := range Lanes(model) {
		if LaneOn(lane) {
			count++
		}
	}
	return count
}

// laneName is what the model page calls a lane: the lane's own name, or the
// model's when the model sells on one lane only and there is nothing to
// choose between.
func laneName(lane Lane, model Model, locale string) string {
	if onLaneCount(model) == 1 && LaneOn(lane) {
		return DisplayName(model.ID)
	}
	return laneLabel(lane, locale)
}

func laneLabel(lane Lane, locale string) string {
	if lane.Key == "agent" {
		return T(locale, "lane.agent")
	}
	if lane.Key != "" && lane.Key != "stable" {
		return lane.Key
	}
	return T(locale, "lane.stable")
}

func statusDot(status string) string {
	switch status {
	case "operational":
		return "success"
	case "degraded":
		return "warning"
	case "outage":
		return "danger"
	}
	return "neutral"
}

func buildLane(lane Lane, model Model, locale string) LaneView {
	view := LaneView{Key: lane.Key, Label: laneLabel(lane, locale)}
	if !LaneOn(lane) {
		view.Off = true
		view.OffText = T(locale, "lane.off")
		return view
	}
	list := LaneList(lane, model)
	if ratio, ok := OfficialRatio(lane, model); ok {
		switch {
		case ratio > 0.995 && ratio < 1.005:
			view.MarkKind, view.MarkText = "list", T(locale, "mark.list")
		case ratio < 1:
			view.MarkKind, view.MarkText = "off", T(locale, "mark.off", int(roundHalf((1-ratio)*100)))
		}
	}
	switch {
	case list.PerCall != nil:
		view.Price, view.Unit = Money(*list.PerCall), T(locale, "unit.call")
		view.Flat = MoneyShort(*list.PerCall)
		if p := laneImagePrices(lane, model); p != nil {
			view.Unit = "/ " + T(locale, "unit.image")
			if p.HighResolutionOutputUSD != nil {
				view.Price += "+"
				view.Flat += "+"
			}
		}
	case list.PerSecond != nil:
		view.Price, view.Unit = Money(*list.PerSecond), T(locale, "unit.second")
		view.Flat = MoneyShort(*list.PerSecond)
		if p := laneVideoPrices(lane, model); p != nil && len(p.ResolutionSecondUSD) > 1 {
			// The cheapest tier, marked as a starting price as image tiers are.
			view.Price += "+"
			view.Flat += "+"
		}
	case list.Input != nil:
		view.Price, view.Unit = Money(*list.Input), T(locale, "unit.in")
		if list.Output != nil {
			view.OutText = fmt.Sprintf("· %s %s", Money(*list.Output), T(locale, "unit.out"))
		}
	case list.Output != nil:
		view.Price, view.Unit = Money(*list.Output), T(locale, "unit.outHero")
	}
	if list.Input != nil {
		view.Input = MoneyShort(*list.Input)
	}
	if list.Output != nil {
		view.Output = MoneyShort(*list.Output)
	}
	if tier := LaneTier(lane, model); tier != nil && list.PerCall == nil && list.PerSecond == nil && list.Input != nil {
		tierIn, tierOut, _, _ := TierPrices(tier, list, nil, nil)
		basePair := MoneyShort(*list.Input)
		longPair := ""
		if tierIn != nil {
			longPair = MoneyShort(*tierIn)
		}
		unitLabel := T(locale, "unit.inShort")
		if list.Output != nil {
			basePair += " / " + MoneyShort(*list.Output)
			unitLabel = T(locale, "unit.inOut")
		}
		if tierOut != nil && longPair != "" {
			longPair += " / " + MoneyShort(*tierOut)
		}
		if basePair != "" && longPair != "" {
			compact, full := TierMultipliers(list.Input, list.Output, tierIn, tierOut)
			view.HasTier = true
			view.TierThreshold = TierThreshold(tier.Threshold)
			view.TierMult = full
			view.TierCompact = compact
			view.BasePair = basePair
			view.LongPair = longPair
			view.BaseUnitLabel = unitLabel
		}
	}
	read, write := LaneCache(lane, model)
	if read != nil {
		view.CacheRead = MoneyShort(*read)
	}
	if write != nil {
		view.CacheWrite = MoneyShort(*write) + " (5m)"
	}
	p := lane.Pricing
	if p == nil && lane.Key == "stable" {
		p = model.Pricing
	}
	if p != nil {
		view.CacheWrite = cacheWriteLabel(write, firstOf(p.CacheWrite30mPerMillion, p.CacheWrite30m), firstOf(p.CacheWrite12hPerMillion, p.CacheWrite12h))
	}
	view.StatusDot = statusDot(LaneStatus(lane.Health))
	view.Uptime = Uptime(lane.Health)
	view.Bars = Bars(lane.Health, locale)
	var figures []string
	if lane.Health != nil {
		if ms := lane.Health.LatencyP95Ms; ms > 0 {
			if ms >= 1000 {
				figures = append(figures, fmt.Sprintf("p95 %.2fs", ms/1000))
			} else {
				figures = append(figures, fmt.Sprintf("p95 %dms", int(ms+0.5)))
			}
		}
		if tps := lane.Health.OutputTPS; tps != nil && *tps > 0 {
			figures = append(figures, fmt.Sprintf("%.0f tok/s", *tps))
		}
	}
	view.Figures = "—"
	if len(figures) > 0 {
		view.Figures = strings.Join(figures, " · ")
	}
	return view
}

func roundHalf(value float64) float64 { return float64(int(value + 0.5)) }

// ----- catalog page ----------------------------------------------------------

// ModelKind places a model under one of the catalog's tabs.
func ModelKind(model Model) string {
	for _, modality := range model.OutputModalities {
		switch modality {
		case "video", "image", "embedding", "decision":
			return modality
		}
	}
	return "text"
}

// makerLogos maps a maker to its vendored mark in
// apps/web/src/brand/assets/providers; public-site.css draws it. A maker
// without one gets the neutral tile (no letter avatars, per that README).
var makerLogos = map[string]string{
	"openai": "openai", "anthropic": "anthropic", "google": "google",
	"deepseek": "deepseek", "alibaba": "alibaba-cloud", "qwen": "alibaba-cloud",
	"minimax": "minimax", "bytedance": "bytedance", "meta": "meta", "xai": "xai",
	"mistral": "mistral-ai", "moonshot": "moonshot-ai", "zhipu": "zhipu-ai",
	"baai": "baai",
}

// MakerLogo is the logo class suffix of a maker, "" for the neutral tile.
func MakerLogo(maker string) string { return makerLogos[MakerSlug(maker)] }

// LaneCells is one lane's figures in a catalog row. A model without an
// Agent lane shows its Stable figures under the Agent toggle too.
type LaneCells struct {
	InBand, OutBand, Tier string
	Label                 string
	Input                 string
	Output                string
	Latency               string
	Throughput            string
	Uptime                string
	Tone                  string // success | warning | danger | neutral

	// Raw values for client-side sorting; -1 when unknown.
	InSort      float64
	UptimeSort  float64
	TPSSort     float64
	LatencySort float64
}

type ModelRow struct {
	ID          string
	Href        string
	Name        string // "OpenAI: GPT-6.3 Astra"
	ShortName   string // "GPT-6.3 Astra"
	MakerName   string
	MakerSlug   string
	Logo        string
	Kind        string
	Description string
	IsNew       bool
	Save        string // Agent lane saving against the list price, "-82%"
	Stable      LaneCells
	Agent       LaneCells
	Context     string
	Released    string // "2d ago"
	ReleasedAt  string // ISO date for <time>
	ReleasedSec int64

	// Facet values, space separated, read by the filter script.
	Modalities string
	Lanes      string
	Caps       string
	CtxBand    string

	Search string
}

type Tab struct {
	Key   string
	Label string
	Count int
}

type FacetOption struct {
	StableCount int
	Value       string
	Label       string
	Count       int
}

type Facet struct {
	Key     string
	Label   string
	Open    bool
	Options []FacetOption
}

type VendorChip struct {
	Slug  string
	Name  string
	Logo  string
	Count int
}

type ModelsPage struct {
	FingerprintHref string

	Title     string
	Summary   string
	UpdatedAt string
	Total     int
	Tabs      []Tab
	Facets    []Facet
	Vendors   []VendorChip
	Rows      []ModelRow
	JSONHref  string
	MDHref    string
	Compare   string
	KeyHref   string
}

func laneCells(lane Lane, model Model, locale string) LaneCells {
	cells := LaneCells{Label: laneLabel(lane, locale), Input: "—", Output: "—", Latency: "—", Throughput: "—", Uptime: "—", Tone: "neutral",
		InSort: -1, UptimeSort: -1, TPSSort: -1, LatencySort: -1}
	list := LaneList(lane, model)
	switch {
	case list.PerSecond != nil:
		// Per-second and per-call prices do not sort against token prices;
		// they stay unranked and go last.
		cells.Output = T(locale, "row.from", MoneyShort(*list.PerSecond)) + "/s"
	case list.PerCall != nil:
		unit := T(locale, "row.perCall")
		if laneImagePrices(lane, model) != nil {
			unit = T(locale, "row.perImage")
		}
		cells.Output = MoneyShort(*list.PerCall) + unit
	default:
		if list.Input != nil {
			cells.Input = MoneyShort(*list.Input)
			cells.InSort = *list.Input
			cells.InBand = band(*list.Input, []float64{1, 5}, []string{"lt1", "1to5", "gt5"})
		}
		if list.Output != nil {
			cells.Output = MoneyShort(*list.Output)
			cells.OutBand = band(*list.Output, []float64{5, 20}, []string{"lt5", "5to20", "gt20"})
		}
	}
	health := lane.Health
	if LaneTier(lane, model) != nil {
		cells.Tier = "yes"
	}
	cells.Tone = statusDot(LaneStatus(health))
	cells.Uptime = Uptime(health)
	if !health.Measured() {
		cells.Tone = "neutral"
		return cells
	}
	if health.Availability != nil {
		cells.UptimeSort = *health.Availability
	}
	// The column is first-token time; whole-request latency is a different
	// figure, so a lane without a TTFT sample shows a dash.
	latency := 0.0
	if health.TTFTP50Ms != nil {
		latency = *health.TTFTP50Ms
	}
	if latency > 0 {
		cells.Latency = Seconds(latency)
		cells.LatencySort = latency
	}
	if tps := health.OutputTPS; tps != nil && *tps > 0 && ModelKind(model) == "text" {
		cells.Throughput = fmt.Sprintf("%.0f tok/s", *tps)
		cells.TPSSort = *tps
	}
	return cells
}

// Seconds formats a millisecond figure the way the tables read it: 1.66s,
// 0.48s, 44s.
func Seconds(ms float64) string {
	if ms >= 10_000 {
		return fmt.Sprintf("%.0fs", ms/1000)
	}
	return fmt.Sprintf("%.2fs", ms/1000)
}

// Ago is a release date relative to now: "2d ago", "3mo ago".
func Ago(released time.Time, now time.Time, locale string) string {
	days := int(now.Sub(released).Hours() / 24)
	switch {
	case days < 1:
		return T(locale, "ago.today")
	case days < 30:
		return T(locale, "ago.days", days)
	case days < 365:
		return T(locale, "ago.months", days/30)
	}
	return T(locale, "ago.years", days/365)
}

func band(value float64, edges []float64, names []string) string {
	if value < 0 {
		return ""
	}
	for index, edge := range edges {
		if value < edge {
			return names[index]
		}
	}
	return names[len(names)-1]
}

var capabilityKeys = []struct{ key, cap string }{
	{"tools", "supports_function_calling"},
	{"vision", "supports_vision"},
	{"reasoning", "supports_reasoning"},
	{"schema", "supports_response_schema"},
	{"caching", "supports_prompt_caching"},
	{"search", "supports_web_search"},
}

func buildRow(model Model, locale string, now time.Time) ModelRow {
	maker := MakerName(model.Maker, locale)
	short := DisplayName(model.ID)
	row := ModelRow{
		ID:          model.ID,
		Href:        LocalizedPath(ModelPath(model), locale),
		Name:        maker + ": " + short,
		ShortName:   short,
		MakerName:   maker,
		MakerSlug:   MakerSlug(model.Maker),
		Logo:        MakerLogo(model.Maker),
		Kind:        ModelKind(model),
		Description: DescriptionOf(model, locale),
		IsNew:       model.IsNewRelease,
		Context:     "—",
		Released:    "—",
	}
	if window := TokenWindow(model.ContextLength); window != "" && row.Kind != "image" && row.Kind != "video" {
		row.Context = strings.ToUpper(window)
	}
	if date := ReleaseDate(model); date != "" {
		if at, err := time.Parse("2006-01-02", date); err == nil {
			row.Released = Ago(at, now, locale)
			row.ReleasedAt = date
			row.ReleasedSec = at.Unix()
		}
	}
	var lanes []string
	var stable, agent *Lane
	for _, lane := range Lanes(model) {
		if !LaneOn(lane) {
			continue
		}
		lane := lane
		lanes = append(lanes, lane.Key)
		if lane.Key == "agent" {
			agent = &lane
		} else if stable == nil {
			stable = &lane
		}
	}
	row.Lanes = strings.Join(lanes, " ")
	if stable != nil {
		row.Stable = laneCells(*stable, model, locale)

	}
	row.Agent = row.Stable
	if agent != nil {
		row.Agent = laneCells(*agent, model, locale)
		if stable == nil {
			row.Stable = row.Agent
		}
		if ratio, ok := OfficialRatio(*agent, model); ok && ratio < 0.995 {
			row.Save = fmt.Sprintf("-%d%%", int(roundHalf((1-ratio)*100)))
		}
	}
	row.Modalities = strings.Join(model.InputModalities, " ")
	var caps []string
	for _, entry := range capabilityKeys {
		if model.Capabilities[entry.cap] {
			caps = append(caps, entry.key)
		}
	}
	row.Caps = strings.Join(caps, " ")
	if model.ContextLength > 0 && row.Context != "—" {
		row.CtxBand = band(float64(model.ContextLength), []float64{128_000, 400_000, 1_000_000}, []string{"lt128k", "128k", "400k", "1m"})
	}
	row.Search = strings.ToLower(model.ID + " " + short + " " + maker + " " + model.Family)
	return row
}

func countBy(rows []ModelRow, field func(ModelRow) string, value string) int {
	count := 0
	for _, row := range rows {
		for _, item := range strings.Fields(field(row)) {
			if item == value {
				count++
				break
			}
		}
	}
	return count
}

// BuildModelsPage lays out the catalog for a locale: one row per model,
// in the catalog's maker order, newest first within the page's default sort.
func BuildModelsPage(catalog Catalog, locale string) ModelsPage {
	now := catalog.UpdatedAt
	if now.IsZero() {
		now = time.Now()
	}
	page := ModelsPage{
		FingerprintHref: catalog.fingerprintHref(locale),

		Title:     T(locale, "models.title"),
		Summary:   T(locale, "models.summary", len(catalog.Models)),
		UpdatedAt: catalog.UpdatedAt.UTC().Format("2006-01-02 15:04") + " UTC",
		Total:     len(catalog.Models),
		JSONHref:  "/models.json",
		MDHref:    "/models.md",
		Compare:   LocalizedPath("/compare", locale),
		KeyHref:   "/console/token",
	}
	for _, group := range GroupByMaker(catalog.Models) {
		page.Vendors = append(page.Vendors, VendorChip{Slug: group.Slug, Name: MakerName(group.Maker, locale), Logo: MakerLogo(group.Maker), Count: len(group.Models)})
		for _, model := range group.Models {
			page.Rows = append(page.Rows, buildRow(model, locale, now))
		}
	}
	sort.SliceStable(page.Rows, func(i, j int) bool { return page.Rows[i].ReleasedSec > page.Rows[j].ReleasedSec })

	page.Tabs = append(page.Tabs, Tab{Key: "", Label: T(locale, "models.all"), Count: len(page.Rows)})
	for _, kind := range []string{"text", "image", "video", "embedding", "decision"} {
		count := countBy(page.Rows, func(row ModelRow) string { return row.Kind }, kind)
		if count > 0 {
			page.Tabs = append(page.Tabs, Tab{Key: kind, Label: T(locale, "kind."+kind), Count: count})
		}
	}

	facet := func(key string, open bool, field func(ModelRow) string, values ...string) {
		out := Facet{Key: key, Label: T(locale, "facet."+key), Open: open}
		for _, value := range values {
			if count := countBy(page.Rows, field, value); count > 0 {
				out.Options = append(out.Options, FacetOption{Value: value, Label: T(locale, "facet."+key+"."+value), Count: count})
			}
		}
		if len(out.Options) > 0 {
			page.Facets = append(page.Facets, out)
		}
	}
	facet("modality", true, func(row ModelRow) string { return row.Modalities }, "text", "image", "video", "audio", "pdf")
	facet("lane", true, func(row ModelRow) string { return row.Lanes }, "stable", "agent")
	if index := len(page.Facets) - 1; index >= 0 && page.Facets[index].Key == "lane" {
		if low, high, ok := saveRange(page.Rows); ok {
			for option := range page.Facets[index].Options {
				if page.Facets[index].Options[option].Value == "agent" {
					page.Facets[index].Options[option].Label = T(locale, "facet.lane.agentRange", low, high)
				}
			}
		}
	}
	facet("caps", false, func(row ModelRow) string { return row.Caps }, "tools", "vision", "reasoning", "schema", "caching", "search")
	facet("ctx", false, func(row ModelRow) string { return row.CtxBand }, "128k", "400k", "1m")
	laneFacet := func(key string, field func(LaneCells) string, values ...string) {
		out := Facet{Key: key, Label: T(locale, "facet."+key)}
		for _, value := range values {
			a := countBy(page.Rows, func(r ModelRow) string { return field(r.Agent) }, value)
			b := countBy(page.Rows, func(r ModelRow) string { return field(r.Stable) }, value)
			if a+b > 0 {
				out.Options = append(out.Options, FacetOption{Value: value, Label: T(locale, "facet."+key+"."+value), Count: a, StableCount: b})
			}
		}
		if len(out.Options) > 0 {
			page.Facets = append(page.Facets, out)
		}
	}
	laneFacet("in", func(c LaneCells) string { return c.InBand }, "lt1", "1to5", "gt5")
	laneFacet("out", func(c LaneCells) string { return c.OutBand }, "lt5", "5to20", "gt20")
	laneFacet("tier", func(c LaneCells) string { return c.Tier }, "yes")
	return page
}

func topMakers(groups []MakerGroup, locale string, limit int) []string {
	names := make([]string, 0, limit)
	for _, group := range groups {
		if len(names) == limit {
			break
		}
		names = append(names, MakerName(group.Maker, locale))
	}
	return names
}

// saveRange is the smallest and largest Agent-lane saving in the catalog.
func saveRange(rows []ModelRow) (low, high int, ok bool) {
	for _, row := range rows {
		var value int
		if _, err := fmt.Sscanf(row.Save, "-%d%%", &value); err != nil {
			continue
		}
		if !ok || value < low {
			low = value
		}
		if !ok || value > high {
			high = value
		}
		ok = true
	}
	return low, high, ok
}

// ----- model page -------------------------------------------------------------

type Fact struct {
	Label string
	Value string
	Mono  bool
	Big   bool
}

type PriceRow struct {
	Label             string
	Chip              string
	ChipKind          string
	Muted             bool
	Input             string
	Output            string
	CacheRead         string
	CacheWrite        string
	Flat              string
	Uptime            string
	Bars              []Bar
	HasTier           bool
	TierThreshold     string
	TierSub           string
	LongInput         string
	LongInputMult     string
	LongOutput        string
	LongOutputMult    string
	LongCacheRead     string
	LongCacheReadMult string
	LongCacheWrite    string
}

type Sample struct {
	ID       string
	Label    string
	Code     template.HTML
	Raw      string
	Selected bool
}

var safeFingerprintArgument = regexp.MustCompile(`^[A-Za-z0-9._/:@%+=,-]+$`)

func fingerprintCommand(id string) string {
	// The copied command uses the reader's own key and lane settings.
	quote := func(value string) string {
		if safeFingerprintArgument.MatchString(value) {
			return value
		}
		return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
	}
	return fmt.Sprintf(`npx lmfpd@latest -b %s -k "$LAZU_API_KEY" -m %s -a cc`, quote(APIOrigin+"/v1"), quote(id))
}

type FingerprintView struct {
	BankBuiltAt string                `json:"bank_built_at"`
	EveryHours  int                   `json:"every_hours"`
	Lanes       []FingerprintLaneView `json:"lanes"`
}
type FingerprintLaneView struct {
	Key              string   `json:"lane"`
	Label            string   `json:"-"`
	State            string   `json:"state"`
	Closest          string   `json:"closest"`
	CheckedAt        string   `json:"-"`
	CheckedAtRFC3339 string   `json:"checked_at,omitempty"`
	CheckedDate      string   `json:"-"`
	History          []string `json:"history"`
}

type FAQ struct {
	Q string
	A string
}

type Related struct {
	ID     string
	Href   string
	Date   string
	Prices string
	Row    ModelRow
}

type ModelPage struct {
	ID             string
	Name           string
	MakerName      string
	MakerHref      string
	Eyebrow        string
	IsNew          bool
	Lede           template.HTML
	Description    string
	Facts          []Fact
	PerImage       bool
	PerToken       bool
	HasCache       bool
	HasTier        bool
	ImagePriceRows []ImagePriceRow
	VideoPriceRows []ImagePriceRow
	PriceRows      []PriceRow
	PricesNote     string
	Updated        string
	JSONHref       string
	MDHref         string
	Capabilities   []string
	Efforts        []string
	Unsupported    []string
	Endpoint       string
	Samples        []Sample
	SampleNote     template.HTML
	// IsVideo marks a model called through the video job API; DocsLabel
	// names the guide its DocsHref points at ("" reads "Full integration docs").
	IsVideo            bool
	DocsLabel          string
	DocsHref           string
	FingerprintHref    string
	FingerprintCommand string

	Fingerprint *FingerprintView
	FAQs        []FAQ
	Related     []Related
	AgentPrompt string
	Actions     []ModelAction

	// S1 layout.
	Logo     string
	LaneRows []LaneSummary
	// SingleLane: the model sells on one lane only, so the page names the
	// model where it would name the lane, and draws no lane colour key.
	SingleLane bool
	Charts     []ChartView
	Bench      *BenchView
	Context    string
	MaxOutput  string
	Endpoints  string
	Released   string
}

var capabilityOrder = []string{
	"supports_function_calling", "supports_vision", "supports_reasoning", "supports_response_schema",
	"supports_prompt_caching", "supports_pdf_input", "supports_web_search", "supports_audio_input",
	"supports_video_input", "supports_audio_output", "supports_computer_use", "supports_parallel_function_calling",
}

// Capabilities lists the model's capability labels in a stable order.
func Capabilities(model Model, locale string) []string {
	var out []string
	for _, key := range capabilityOrder {
		if model.Capabilities[key] {
			out = append(out, T(locale, "cap."+strings.TrimPrefix(key, "supports_")))
		}
	}
	return out
}

func modalities(values []string, locale string) string {
	words := make([]string, 0, len(values))
	for _, value := range values {
		label := T(locale, "modality."+strings.ToLower(value))
		if strings.HasPrefix(label, "modality.") {
			label = value
		}
		words = append(words, label)
	}
	return strings.Join(words, " · ")
}

func endpointPaths(model Model) string {
	seen := map[string]bool{}
	var paths []string
	for _, endpoint := range model.SupportedEndpoints {
		if endpoint.Path == "" || seen[endpoint.Path] {
			continue
		}
		seen[endpoint.Path] = true
		paths = append(paths, endpoint.Path)
	}
	return strings.Join(paths, " · ")
}

// DefaultEndpoint is the endpoint the samples call.
func DefaultEndpoint(model Model) Endpoint {
	for _, endpoint := range model.SupportedEndpoints {
		if endpoint.Type == model.DefaultEndpointType {
			return endpoint
		}
	}
	if len(model.SupportedEndpoints) > 0 {
		return model.SupportedEndpoints[0]
	}
	return Endpoint{Type: "openai", Path: "/v1/chat/completions", Method: "POST"}
}

func findLane(model Model, key string) (Lane, bool) {
	for _, lane := range Lanes(model) {
		if lane.Key == key && LaneOn(lane) {
			return lane, true
		}
	}
	return Lane{}, false
}

func bold(value string) string { return "<b>" + template.HTMLEscapeString(value) + "</b>" }
func code(value string) string {
	return `<span class="lazu-site-mono">` + template.HTMLEscapeString(value) + "</span>"
}

func buildLede(model Model, locale string) template.HTML {
	makerName := MakerName(model.Maker, locale)
	stable, hasStable := findLane(model, "stable")
	agent, hasAgent := findLane(model, "agent")
	var sentence string
	escape := template.HTMLEscapeString
	if hasStable {
		list := LaneList(stable, model)
		switch {
		case list.Input != nil && list.Output != nil:
			officialNote := ""
			if model.OfficialInput > 0 && sameMoney(*list.Input, model.OfficialInput) &&
				(model.OfficialOutput <= 0 || sameMoney(*list.Output, model.OfficialOutput)) {
				officialNote = escape(T(locale, "model.ledeOfficial", makerName))
			}
			if hasAgent {
				agentList := LaneList(agent, model)
				if agentList.Input != nil && agentList.Output != nil {
					cheaper := ""
					if *list.Input > 0 && *agentList.Input < *list.Input {
						cheaper = escape(T(locale, "model.ledeCheaper", int(roundHalf((1 - *agentList.Input / *list.Input)*100))))
					}
					sentence = fmt.Sprintf(escape(T(locale, "model.ledeTokens", "%s", "%s", "%s", "%s", "%s", "%s", "%s")),
						code(model.ID), bold(MoneyShort(*list.Input)), bold(MoneyShort(*list.Output)), officialNote,
						bold(MoneyShort(*agentList.Input)), bold(MoneyShort(*agentList.Output)), cheaper)
					break
				}
			}
			sentence = fmt.Sprintf(escape(T(locale, "model.ledeStableOnly", "%s", "%s", "%s", "%s")),
				code(model.ID), bold(MoneyShort(*list.Input)), bold(MoneyShort(*list.Output)), officialNote)
		case list.PerCall != nil:
			view := buildLane(stable, model, locale)
			sentence = fmt.Sprintf(escape(T(locale, "model.ledeFlat", "%s", "%s")), code(model.ID), bold(view.Flat+" "+view.Unit))
		case list.PerSecond != nil:
			sentence = fmt.Sprintf(escape(T(locale, "model.ledeFlat", "%s", "%s")), code(model.ID), bold(MoneyShort(*list.PerSecond)+" "+T(locale, "unit.second")))
		}
	}
	specs := ""
	window, output := TokenWindow(model.ContextLength), TokenWindow(model.MaxOutputTokens)
	if window != "" && output != "" {
		supports := ""
		if caps := Capabilities(model, locale); len(caps) > 0 {
			if len(caps) > 4 {
				caps = caps[:4]
			}
			supports = T(locale, "model.ledeSupports", Join(locale, caps))
		}
		specs = escape(T(locale, "model.ledeSpecs", window, output, supports))
		if locale == "en" {
			specs = strings.TrimSpace(specs)
			if sentence != "" {
				specs = " " + specs
			}
		}
	}
	if hasAgent && sentence != "" {
		if harness := EcoHarness(model); harness != "" {
			sentence += escape(T(locale, "model.ledeEco", harness))
		}
	}
	return template.HTML(sentence + specs)
}

func sameMoney(a, b float64) bool {
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff < 0.0005
}

func relatedPrices(model Model, locale string) string {
	stable, hasStable := findLane(model, "stable")
	agent, hasAgent := findLane(model, "agent")
	pair := func(lane Lane) string {
		list := LaneList(lane, model)
		switch {
		case list.Input != nil && list.Output != nil:
			return MoneyShort(*list.Input) + " / " + MoneyShort(*list.Output)
		case list.PerCall != nil:
			view := buildLane(lane, model, locale)
			return view.Flat + " " + view.Unit
		case list.PerSecond != nil:
			return MoneyShort(*list.PerSecond) + " " + T(locale, "unit.second")
		}
		return "—"
	}
	if hasStable && hasAgent {
		return T(locale, "related.prices", pair(stable), pair(agent))
	}
	if hasStable {
		return T(locale, "related.pricesStable", pair(stable))
	}
	if hasAgent {
		return pair(agent)
	}
	return ""
}

// RelatedModels are same-maker, same-family models, newest first.
func RelatedModels(catalog Catalog, model Model, limit int) []Model {
	var out []Model
	for _, other := range catalog.Models {
		if other.ID == model.ID || MakerSlug(other.Maker) != MakerSlug(model.Maker) {
			continue
		}
		if model.Family != "" && other.Family != model.Family {
			continue
		}
		out = append(out, other)
	}
	sort.SliceStable(out, func(i, j int) bool { return ReleaseDate(out[i]) > ReleaseDate(out[j]) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// BuildModelPage lays out one model for a locale.
func BuildModelPage(catalog Catalog, model Model, locale string, docsBase string) ModelPage {
	makerName := MakerName(model.Maker, locale)
	path := ModelPath(model)
	page := ModelPage{
		FingerprintHref: catalog.fingerprintHref(locale),

		ID:          model.ID,
		Name:        DisplayName(model.ID),
		MakerName:   makerName,
		MakerHref:   LocalizedPath("/models", locale) + "#" + MakerSlug(model.Maker),
		IsNew:       model.IsNewRelease,
		Lede:        buildLede(model, locale),
		Description: DescriptionOf(model, locale),
		Updated:     T(locale, "prices.updated", catalog.UpdatedAt.Format("2006-01-02 15:04")+" UTC"),
		PricesNote:  T(locale, "prices.note"),
		JSONHref:    path + ".json",
		MDHref:      path + ".md",
		DocsHref:    docsBase,
		Actions:     modelPageActions(model, locale),
	}
	if date := ReleaseDate(model); date != "" {
		page.Eyebrow = T(locale, "model.eyebrow", makerName, date)
	} else {
		page.Eyebrow = T(locale, "model.eyebrowNoDate", makerName)
	}

	if window := TokenWindow(model.ContextLength); window != "" {
		page.Facts = append(page.Facts, Fact{Label: T(locale, "fact.context"), Value: window, Big: true})
	}
	if output := TokenWindow(model.MaxOutputTokens); output != "" {
		page.Facts = append(page.Facts, Fact{Label: T(locale, "fact.maxOutput"), Value: output, Big: true})
	}
	if model.KnowledgeCutoff != "" {
		page.Facts = append(page.Facts, Fact{Label: T(locale, "fact.cutoff"), Value: model.KnowledgeCutoff, Big: true})
	}
	if input := modalities(model.InputModalities, locale); input != "" {
		page.Facts = append(page.Facts, Fact{Label: T(locale, "fact.input"), Value: input})
	}
	if output := modalities(model.OutputModalities, locale); output != "" {
		page.Facts = append(page.Facts, Fact{Label: T(locale, "fact.output"), Value: output})
	}
	if paths := endpointPaths(model); paths != "" {
		page.Facts = append(page.Facts, Fact{Label: T(locale, "fact.endpoints"), Value: paths, Mono: true})
	}

	// Price rows: the maker's official price (when the table knows it), then
	// each lane with its week. Long-context tiers stack cleanly inside the
	// same row (D3) so readers scan both ranges without extra sub-rows.
	lanes := Lanes(model)
	page.PerToken = true
	for _, lane := range lanes {
		list := LaneList(lane, model)
		if list.Input == nil && list.Output == nil && (list.PerCall != nil || list.PerSecond != nil) {
			page.PerToken = false
		}
	}
	tiered := false
	var primaryTierThreshold int64
	var primaryTierMult string
	// The official price has no row of its own (the lede states it); its
	// long-context tier still sets the tier note.
	if tier := model.OfficialTier; page.PerToken && model.OfficialInput > 0 && tier != nil && tier.Threshold > 0 {
		base := ListPrice{Input: &model.OfficialInput}
		if model.OfficialOutput > 0 {
			base.Output = &model.OfficialOutput
		}
		tiered = true
		primaryTierThreshold = tier.Threshold
		_, primaryTierMult = TierMultipliers(base.Input, base.Output, tier.Input, tier.Output)
	}
	for _, lane := range lanes {
		view := buildLane(lane, model, locale)
		page.ImagePriceRows = append(page.ImagePriceRows, ImagePriceRows(laneImagePrices(lane, model), locale)...)
		if len(page.VideoPriceRows) == 0 {
			page.VideoPriceRows = VideoPriceRows(laneVideoPrices(lane, model), locale)
		}
		page.PerImage = page.PerImage || laneImagePrices(lane, model) != nil
		row := PriceRow{Label: laneName(lane, model, locale), Uptime: view.Uptime, Bars: view.Bars,
			Input: dash(view.Input), Output: dash(view.Output), CacheRead: dash(view.CacheRead),
			CacheWrite: dash(view.CacheWrite), Flat: dash(view.Flat)}
		if view.Off {
			row.Chip, row.ChipKind = view.OffText, "muted"
			row.Uptime = "—"
			row.Bars = nil
		}
		list := LaneList(lane, model)
		if !view.Off && model.OfficialInput > 0 && list.Input != nil {
			ratio := *list.Input / model.OfficialInput
			// A lane at the official price needs no mark; only a saving does.
			if ratio <= 0.995 {
				row.Chip, row.ChipKind = T(locale, "mark.off", int(roundHalf((1-ratio)*100))), "ink"
			}
		} else if !view.Off && view.MarkKind == "off" {
			row.Chip, row.ChipKind = view.MarkText, "ink"
		}
		if view.CacheRead != "" || view.CacheWrite != "" {
			page.HasCache = true
		}
		if tier := LaneTier(lane, model); tier != nil && !view.Off && page.PerToken {
			read, write := LaneCache(lane, model)
			applyTierToRow(&row, tier, list, read, write, false, locale)
			tiered = true
			if primaryTierThreshold == 0 {
				primaryTierThreshold = tier.Threshold
				tierIn, tierOut, _, _ := TierPrices(tier, list, read, write)
				_, primaryTierMult = TierMultipliers(list.Input, list.Output, tierIn, tierOut)
			}
		}
		page.PriceRows = append(page.PriceRows, row)
	}
	page.HasTier = tiered
	if tiered {
		threshold := TierThreshold(primaryTierThreshold)
		page.PricesNote += " " + T(locale, "prices.tierDualNote", threshold, threshold) + " " + T(locale, "prices.tierNote")
		tierVal := ">" + threshold
		if primaryTierMult != "" {
			tierVal += " (" + primaryTierMult + ")"
		}
		// Insert tier threshold right after Context & Max output in the Facts strip.
		insertAt := len(page.Facts)
		if insertAt > 2 {
			insertAt = 2
		}
		tierFact := Fact{Label: T(locale, "fact.tierThreshold"), Value: tierVal, Big: true}
		page.Facts = append(page.Facts[:insertAt], append([]Fact{tierFact}, page.Facts[insertAt:]...)...)
	}

	page.Capabilities = Capabilities(model, locale)
	if model.ReasoningOptions != nil {
		page.Efforts = model.ReasoningOptions.Efforts
	}
	page.Unsupported = model.UnsupportedParams

	endpoint := DefaultEndpoint(model)
	method := strings.ToUpper(strings.TrimSpace(endpoint.Method))
	if method == "" {
		method = "POST"
	}
	page.Endpoint = method + " " + endpoint.Path
	for index, language := range SampleLanguages {
		raw := BuildSnippet(language.Key, endpoint, model.ID, APIOrigin)
		page.Samples = append(page.Samples, Sample{
			ID: "sample-" + language.Key, Label: language.Label, Raw: raw,
			Code: Highlight(raw, language.Key), Selected: index == 0,
		})
	}
	page.SampleNote = template.HTML(fmt.Sprintf(template.HTMLEscapeString(T(locale, "sample.note", "%s", "%s")),
		code("base_url"), code(APIOrigin+"/v1")))

	native := ""
	if endpoint.Type != "openai" && endpoint.Path != "" && endpoint.Type != "" {
		native = T(locale, "faq.sdkNative", endpointLabel(endpoint.Type), endpoint.Path)
	}
	page.FAQs = []FAQ{
		{Q: T(locale, "faq.lanesQ"), A: T(locale, "faq.lanesA")},
		{Q: T(locale, "faq.sdkQ", model.ID), A: strings.TrimSpace(T(locale, "faq.sdkA", model.ID, native))},
		{Q: T(locale, "faq.billingQ"), A: T(locale, "faq.billingA")},
	}
	if IsVideoEndpoint(endpoint) {
		// A video is a job billed by the second, not a chat call billed by the
		// token: the note, the guide and the questions say how it really works.
		page.IsVideo = true
		page.SampleNote = template.HTML(template.HTMLEscapeString(T(locale, "sample.noteVideo")))
		page.DocsLabel = T(locale, "sample.docsVideo")
		page.DocsHref = docsBase + "/" + VideoGuideSlug(model.ID)
		page.FAQs = []FAQ{
			{Q: T(locale, "faq.videoHowQ", model.ID), A: T(locale, "faq.videoHowA")},
			{Q: T(locale, "faq.videoSdkQ"), A: T(locale, "faq.videoSdkA")},
			{Q: T(locale, "faq.videoBillingQ"), A: T(locale, "faq.videoBillingA")},
		}
	}
	if model.Fingerprint.hasVerdict() {
		fp := *model.Fingerprint
		fp.Lanes = append([]FingerprintLaneView(nil), fp.Lanes...)
		for i, lane := range fp.Lanes {
			fp.Lanes[i].Label = laneLabel(Lane{Key: lane.Key}, locale)
		}
		page.Fingerprint = &fp
		page.FingerprintCommand = fingerprintCommand(model.ID)
		page.FAQs = append([]FAQ{{Q: T(locale, "fp.faq.q", model.ID), A: T(locale, "fp.faq.a")}}, page.FAQs...)
	}
	for _, other := range RelatedModels(catalog, model, 3) {
		page.Related = append(page.Related, Related{
			ID: other.ID, Href: LocalizedPath(ModelPath(other), locale),
			Date: ReleaseDate(other), Prices: relatedPrices(other, locale),
			Row: buildRow(other, locale, catalog.UpdatedAt),
		})
	}
	page.AgentPrompt = T(locale, "model.agentPrompt", SiteOrigin+page.MDHref, model.ID)
	page.Logo = MakerLogo(model.Maker)
	page.LaneRows = buildLaneSummaries(model, locale)
	page.SingleLane = onLaneCount(model) == 1
	page.Charts = buildCharts(model, locale)
	page.Bench = buildBench(model, locale)
	page.Context = strings.ToUpper(TokenWindow(model.ContextLength))
	page.MaxOutput = strings.ToUpper(TokenWindow(model.MaxOutputTokens))
	page.Endpoints = endpointPaths(model)
	page.Released = ReleaseDate(model)
	return page
}

func dash(value string) string {
	if value == "" {
		return "—"
	}
	return value
}

// UpdatedLabel is the time the catalog was read, for "updated" stamps.
func UpdatedLabel(at time.Time) string { return at.UTC().Format("2006-01-02 15:04") + " UTC" }

// applyTierToRow attaches D3 dual-stack long-context pricing onto a PriceRow.
func applyTierToRow(row *PriceRow, tier *ContextTier, base ListPrice, read, write *float64, muted bool, locale string) {
	input, output, cacheRead, cacheWrite := TierPrices(tier, base, read, write)
	money := func(value *float64) string {
		if value == nil {
			return ""
		}
		return MoneyShort(*value)
	}
	threshold := TierThreshold(tier.Threshold)
	_, fullMult := TierMultipliers(base.Input, base.Output, input, output)
	row.HasTier = true
	row.TierThreshold = threshold
	if muted {
		row.TierSub = T(locale, "prices.tierOfficialSub", threshold, threshold)
	} else if fullMult != "" {
		row.TierSub = T(locale, "prices.tierLaneSub", fullMult)
	} else {
		row.TierSub = T(locale, "prices.tierLaneSubPlain")
	}
	row.LongInput = money(input)
	row.LongOutput = money(output)
	row.LongCacheRead = money(cacheRead)
	row.LongCacheWrite = cacheWriteLabel(cacheWrite, tier.CacheWrite30m, tier.CacheWrite12h)
	if !muted {
		row.LongInputMult = SingleMultiplier(base.Input, input)
		row.LongOutputMult = SingleMultiplier(base.Output, output)
		row.LongCacheReadMult = SingleMultiplier(read, cacheRead)
	}
}

// ModelAction is an extra button on a model page, after "Get an API key".
type ModelAction struct {
	Href  string
	Label string
}

var modelActionBuilders []func(model Model, locale string) *ModelAction

// RegisterModelAction adds a button that extensions offer on model pages;
// the builder returns nil for models it does not apply to.
func RegisterModelAction(build func(model Model, locale string) *ModelAction) {
	modelActionBuilders = append(modelActionBuilders, build)
}

func modelPageActions(model Model, locale string) []ModelAction {
	var actions []ModelAction
	for _, build := range modelActionBuilders {
		if action := build(model, locale); action != nil {
			actions = append(actions, *action)
		}
	}
	return actions
}

// cacheWriteLabel keeps the lifetime next to each independently billed price.
func cacheWriteLabel(short, medium, long *float64) string {
	var parts []string
	for _, item := range []struct {
		value *float64
		ttl   string
	}{{short, "5m"}, {medium, "30m"}, {long, "12h"}} {
		if item.value != nil {
			parts = append(parts, MoneyShort(*item.value)+" ("+item.ttl+")")
		}
	}
	return strings.Join(parts, " / ")
}

// ----- model page: lanes, charts, benchmarks (S1 board 03, palette D) ----------

// LaneSummary is one row of the lane comparison table at the top of a model
// page. List prices are the maker's, shown struck through on a lane that
// sells below them.
type LaneSummary struct {
	Key        string
	Label      string
	Input      string
	Output     string
	ListInput  string
	ListOutput string
	Flat       string
	Save       string
	Long       string // "$16.00 / $60.00" past the long-context threshold
	TTFT       string
	Speed      string
	Uptime     string
	Tone       string
}

// ChartLine is one lane's series in a chart, drawn as an SVG path whose gaps
// are buckets without samples.
type ChartLine struct {
	Lane  string // public lane identifier
	Label string
	Path  string
	Alt   string // the P95 path of the TTFT chart
	Avg   string
	P95   string
}

type ChartTick struct {
	Y     float64
	Label string
}

type ChartView struct {
	Key    string // uptime | ttft | speed
	Title  string
	Lines  []ChartLine
	Ticks  []ChartTick
	HasAlt bool
	// P50: the legend's figure is the median, not a mean.
	P50 bool
}

type BenchScore struct {
	Label string
	Value string
	Width string // bar width, "64%"
}

type ArenaEntry struct {
	Label string
	Elo   string
	Rank  string
	Win   string
}

type BenchView struct {
	Scores []BenchScore
	Arena  []ArenaEntry
	AsOf   string
}

const (
	chartWidth   = 300.0
	chartHeight  = 112.0
	chartLeft    = 36.0
	chartRight   = 296.0
	chartTop     = 8.0
	chartBottom  = 100.0
	chartSeconds = 72 * 60 * 60
)

func lastBuckets(health *Health) []HealthBucket {
	if health == nil {
		return nil
	}
	seconds := health.BucketSeconds
	if seconds <= 0 {
		seconds = 7200
	}
	count := max(1, chartSeconds/seconds)
	stride := max(1, health.Chart72h.BucketSeconds/seconds)
	// A coarse sample occupies the last slot of each group in the catalog.
	// Preserve actual missing samples while skipping the padding slots.
	buckets := health.Buckets[max(0, len(health.Buckets)-count):]
	if stride > 1 {
		samples := make([]HealthBucket, 0, len(buckets)/stride)
		for i := stride - 1; i < len(buckets); i += stride {
			samples = append(samples, buckets[i])
		}
		return samples
	}
	return buckets
}

// chartPath draws values (nil = gap) over the plot box for the domain lo..hi.
func chartPath(values []*float64, lo, hi float64) string {
	if hi <= lo || len(values) == 0 {
		return ""
	}
	step := (chartRight - chartLeft) / float64(max(len(values)-1, 1))
	var b strings.Builder
	pen := false
	for index, value := range values {
		if value == nil {
			pen = false
			continue
		}
		v := math.Max(lo, math.Min(hi, *value))
		x := chartLeft + float64(index)*step
		y := chartBottom - (v-lo)/(hi-lo)*(chartBottom-chartTop)
		if pen {
			fmt.Fprintf(&b, "L%.1f %.1f", x, y)
		} else {
			fmt.Fprintf(&b, "M%.1f %.1f", x, y)
			// A round-capped segment draws an isolated measurement as a dot.
			if index+1 == len(values) || values[index+1] == nil {
				b.WriteString("h0.01")
			}
			pen = true
		}
	}
	return b.String()
}

func seriesOf(health *Health, pick func(HealthBucket) *float64) []*float64 {
	buckets := lastBuckets(health)
	values := make([]*float64, len(buckets))
	for index, bucket := range buckets {
		if bucket.Source == "none" {
			continue
		}
		values[index] = pick(bucket)
	}
	return values
}

func bounds(series ...[]*float64) (lo, hi float64, ok bool) {
	for _, values := range series {
		for _, value := range values {
			if value == nil {
				continue
			}
			if !ok || *value < lo {
				lo = *value
			}
			if !ok || *value > hi {
				hi = *value
			}
			ok = true
		}
	}
	return lo, hi, ok
}

func tickY(value, lo, hi float64) float64 {
	return chartBottom - (value-lo)/(hi-lo)*(chartBottom-chartTop)
}

func buildCharts(model Model, locale string) []ChartView {
	type laneSeries struct {
		lane   Lane
		uptime []*float64
		p50    []*float64
		p95    []*float64
		speed  []*float64
	}
	var lanes []laneSeries
	for _, lane := range Lanes(model) {
		if !LaneOn(lane) || lane.Health == nil {
			continue
		}
		percent := func(bucket HealthBucket) *float64 {
			if bucket.SuccessRate == nil {
				return nil
			}
			value := *bucket.SuccessRate * 100
			return &value
		}
		lanes = append(lanes, laneSeries{
			lane:   lane,
			uptime: seriesOf(lane.Health, percent),
			p50:    seriesOf(lane.Health, func(bucket HealthBucket) *float64 { return bucket.TTFTP50Ms }),
			p95:    seriesOf(lane.Health, func(bucket HealthBucket) *float64 { return bucket.TTFTP95Ms }),
			speed:  seriesOf(lane.Health, func(bucket HealthBucket) *float64 { return bucket.OutputTPS }),
		})
	}
	var charts []ChartView

	// Uptime: 100% at the top, the floor drops to the lowest bucket.
	var uptimes [][]*float64
	for _, lane := range lanes {
		uptimes = append(uptimes, lane.uptime)
	}
	if lo, _, ok := bounds(uptimes...); ok {
		floor := math.Min(95, math.Floor(lo))
		chart := ChartView{Key: "uptime", Title: T(locale, "chart.uptime")}
		mid := (floor + 100) / 2
		for _, tick := range []float64{100, mid, floor} {
			chart.Ticks = append(chart.Ticks, ChartTick{Y: tickY(tick, floor, 100), Label: strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.1f", tick), "0"), ".") + "%"})
		}
		for _, lane := range lanes {
			chart.Lines = append(chart.Lines, ChartLine{Lane: lane.lane.Key, Label: laneName(lane.lane, model, locale), Path: chartPath(lane.uptime, floor, 100), Avg: Uptime(&Health{Availability: lane.lane.Health.Chart72h.Availability})})
		}
		charts = append(charts, chart)
	}

	// First-token time, P50 with P95 behind the toggle, both on one scale.
	var ttfts [][]*float64
	for _, lane := range lanes {
		ttfts = append(ttfts, lane.p50, lane.p95)
	}
	if _, hi, ok := bounds(ttfts...); ok && ModelKind(model) == "text" {
		top := hi * 1.15
		chart := ChartView{Key: "ttft", Title: T(locale, "chart.ttft"), HasAlt: true}
		for _, tick := range []float64{top, top / 2, 0} {
			chart.Ticks = append(chart.Ticks, ChartTick{Y: tickY(tick, 0, top), Label: fmt.Sprintf("%.1fs", tick/1000)})
		}
		for _, lane := range lanes {
			avg := "—"
			if health := lane.lane.Health.Chart72h; health.TTFTP50Ms != nil && *health.TTFTP50Ms > 0 {
				avg = Seconds(*health.TTFTP50Ms)
			}
			p95 := "—"
			if v := lane.lane.Health.Chart72h.TTFTP95Ms; v != nil && *v > 0 {
				p95 = Seconds(*v)
			}
			chart.Lines = append(chart.Lines, ChartLine{Lane: lane.lane.Key, Label: laneName(lane.lane, model, locale),
				P95: p95, Path: chartPath(lane.p50, 0, top), Alt: chartPath(lane.p95, 0, top), Avg: avg})
		}
		charts = append(charts, chart)
	}

	var speeds [][]*float64
	for _, lane := range lanes {
		speeds = append(speeds, lane.speed)
	}
	if lo, hi, ok := bounds(speeds...); ok && ModelKind(model) == "text" {
		bottom, top := math.Max(0, lo*0.8), hi*1.1
		if top <= bottom {
			top = bottom + 1
		}
		chart := ChartView{Key: "speed", Title: T(locale, "chart.speed"), P50: true}
		for _, tick := range []float64{top, (top + bottom) / 2, bottom} {
			chart.Ticks = append(chart.Ticks, ChartTick{Y: tickY(tick, bottom, top), Label: fmt.Sprintf("%.0f", tick)})
		}
		for _, lane := range lanes {
			avg := "—"
			if tps := lane.lane.Health.Chart72h.OutputTPS; tps != nil && *tps > 0 {
				avg = fmt.Sprintf("%.0f tok/s", *tps)
			}
			chart.Lines = append(chart.Lines, ChartLine{Lane: lane.lane.Key, Label: laneName(lane.lane, model, locale), Path: chartPath(lane.speed, bottom, top), Avg: avg})
		}
		charts = append(charts, chart)
	}
	return charts
}

func buildLaneSummaries(model Model, locale string) []LaneSummary {
	official := listPriceOf(model.Pricing)
	var rows []LaneSummary
	for _, lane := range Lanes(model) {
		if !LaneOn(lane) {
			continue
		}
		cells := laneCells(lane, model, locale)
		row := LaneSummary{Key: lane.Key, Label: laneName(lane, model, locale), Input: cells.Input, Output: cells.Output,
			TTFT: cells.Latency, Speed: cells.Throughput, Uptime: cells.Uptime, Tone: cells.Tone, Long: "—"}
		list := LaneList(lane, model)
		if list.Input == nil && list.Output == nil {
			row.Flat = cells.Output
		}
		if ratio, ok := OfficialRatio(lane, model); ok && ratio < 0.995 {
			row.Save = fmt.Sprintf("-%d%%", int(roundHalf((1-ratio)*100)))
			if official.Input != nil && list.Input != nil {
				row.ListInput = MoneyShort(*official.Input)
			}
			if official.Output != nil && list.Output != nil {
				row.ListOutput = MoneyShort(*official.Output)
			}
		}
		if tier := LaneTier(lane, model); tier != nil && list.Input != nil {
			tierIn, tierOut, _, _ := TierPrices(tier, list, nil, nil)
			if tierIn != nil {
				row.Long = MoneyShort(*tierIn)
				if tierOut != nil {
					row.Long += " / " + MoneyShort(*tierOut)
				}
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// benchIndexOrder is the fixed set of Artificial Analysis indices a model page shows.
var benchIndexOrder = []string{"intelligence_index", "engineering_index", "strategy_and_ops_index"}

func buildBench(model Model, locale string) *BenchView {
	bench := model.Benchmarks
	if bench == nil || (len(bench.ArtificialAnalysis) == 0 && len(bench.DesignArena) == 0) {
		return nil
	}
	view := &BenchView{AsOf: bench.AsOf}
	if at, err := time.Parse(time.RFC3339, bench.AsOf); err == nil {
		view.AsOf = at.UTC().Format("2006-01-02")
	}
	// The same three indices on every model, so cards compare across pages.
	keys := make([]string, 0, len(benchIndexOrder))
	for _, key := range benchIndexOrder {
		if _, ok := bench.ArtificialAnalysis[key]; ok {
			keys = append(keys, key)
		}
	}
	for _, key := range keys {
		value := bench.ArtificialAnalysis[key]
		label := T(locale, "bench.aa."+key)
		if label == "bench.aa."+key {
			label = strings.ReplaceAll(strings.TrimSuffix(key, "_index"), "_", " ")
		}
		view.Scores = append(view.Scores, BenchScore{Label: label, Value: fmt.Sprintf("%.0f", value),
			Width: fmt.Sprintf("%.0f%%", math.Max(0, math.Min(100, value)))})
	}
	arena := append([]DesignArenaEntry(nil), bench.DesignArena...)
	sort.SliceStable(arena, func(i, j int) bool {
		if arena[i].Rank != arena[j].Rank {
			return arena[i].Rank < arena[j].Rank
		}
		return arena[i].Elo > arena[j].Elo
	})
	for _, entry := range arena {
		view.Arena = append(view.Arena, ArenaEntry{
			Label: T(locale, "bench.arena."+entry.Arena) + " · " + arenaCategory(entry.Category),
			Elo:   fmt.Sprintf("%.0f", entry.Elo), Rank: fmt.Sprintf("#%d", entry.Rank), Win: fmt.Sprintf("%.1f%%", entry.WinRate),
		})
	}
	return view
}

var arenaCategories = map[string]string{
	"codetovideo": "Code to video", "codeart": "Code art", "fullstack": "Full-stack", "webapps": "Web apps",
	"gamedev": "Game dev", "3d": "3D", "pdf": "PDF", "spreadsheet": "Spreadsheet", "svg": "SVG",
	"uicomponents": "UI components", "dataviz": "Data viz", "slides": "Slides", "website": "Website",
	"logo": "Logo", "video": "Video", "image": "Image", "audio": "Audio", "tts": "Text to speech",
}

func arenaCategory(key string) string {
	if label, ok := arenaCategories[key]; ok {
		return label
	}
	if key == "" {
		return "—"
	}
	return strings.ToUpper(key[:1]) + key[1:]
}
