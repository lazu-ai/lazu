package publicsite

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

func TestFingerprintLocales(t *testing.T) {
	if got := T("en", "fp.ref", "date"); got != "Reference library date" {
		t.Fatal(got)
	}
	for _, locale := range Locales {
		for _, key := range strings.Fields("title ref col.lane col.result col.closest col.last col.history state.consistent state.inconsistent state.inconclusive state.pending state.uncovered rerun method help.title help.body faq.q faq.a") {
			if messages[locale]["fp."+key] == "" {
				t.Errorf("%s missing fp.%s", locale, key)
			}
		}
		if !strings.Contains(T(locale, "fp.ref", "date"), "date") {
			t.Error(locale)
		}
	}
}

func TestFingerprintPublicView(t *testing.T) {
	catalog := loadFixture(t)
	m, ok := catalog.Find("claude-opus-5-5")
	if !ok {
		t.Fatal("missing fixture")
	}
	before := BuildModelPage(catalog, m, "en", "")
	raw, err := ModelJSON(catalog, m)
	if err != nil || before.Fingerprint != nil || strings.Contains(string(raw), `"fingerprint"`) || strings.Contains(ModelMarkdown(catalog, m), "## Fingerprint check") {
		t.Fatal("unexpected fingerprint", err)
	}
	m.Fingerprint = &FingerprintView{BankBuiltAt: "2026-12-18", Lanes: []FingerprintLaneView{{Key: "stable", State: "consistent", Closest: "claude-opus-5.5", CheckedAt: "2026-12-20 00:01 UTC", CheckedAtRFC3339: "2026-12-20T00:01:12Z", CheckedDate: "2026-12-20", History: strings.Fields(strings.Repeat("none ", 7) + "consistent")}}}
	for _, locale := range Locales {
		page := BuildModelPage(catalog, m, locale, "")
		want := `npx lmfpd@latest -b ` + APIOrigin + `/v1 -k "$LAZU_API_KEY" -m claude-opus-5-5 -a cc`
		if page.FingerprintCommand != want {
			t.Errorf("command: %s", page.FingerprintCommand)
		}
		html, err := RenderModelPage(catalog, m, locale)
		if err != nil || !strings.Contains(string(html), T(locale, "fp.ref", "2026-12-18")) || !strings.Contains(string(html), "2026-12-20 00:01 UTC") {
			t.Fatalf("%s HTML: %v", locale, err)
		}
		if page.Fingerprint == nil || page.Fingerprint.Lanes[0].Label != T(locale, "lane.stable") || m.Fingerprint.Lanes[0].Label != "" || len(page.FAQs) != len(before.FAQs)+1 || page.FAQs[0].Q != T(locale, "fp.faq.q", m.ID) {
			t.Fatal(locale)
		}
	}
	raw, err = ModelJSON(catalog, m)
	var doc struct {
		Fingerprint struct {
			Bank  string                       `json:"bank_built_at"`
			Lanes []map[string]json.RawMessage `json:"lanes"`
		} `json:"fingerprint"`
	}
	if err != nil || json.Unmarshal(raw, &doc) != nil || doc.Fingerprint.Bank != m.Fingerprint.BankBuiltAt || len(doc.Fingerprint.Lanes) != 1 || len(doc.Fingerprint.Lanes[0]) != 5 {
		t.Fatal(string(raw), err)
	}
	for _, key := range strings.Fields("lane state closest checked_at history") {
		if doc.Fingerprint.Lanes[0][key] == nil {
			t.Fatal(key)
		}
	}
	if got := string(doc.Fingerprint.Lanes[0]["checked_at"]); got != `"2026-12-20T00:01:12Z"` {
		t.Fatal(got)
	}
	md := ModelMarkdown(catalog, m)
	if !strings.Contains(md, "## Fingerprint check") || !strings.Contains(md, "Consistent with reference | claude-opus-5.5 | 2026-12-20T00:01:12Z") {
		t.Fatal(md)
	}
	body := mustRender(t, catalog, m)
	if !strings.Contains(string(body), "npx lmfpd") || !strings.Contains(string(body), "LAZU_API_KEY") {
		t.Fatal("missing reproduction command")
	}
	question := T("en", "fp.faq.q", m.ID)
	if !strings.Contains(md, "## Questions\n\n### "+question+"\n") {
		t.Fatal("fingerprint must be the first Markdown FAQ")
	}
	for _, script := range regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`).FindAllSubmatch(body, -1) {
		var ld struct {
			Graph []struct {
				Type      string                  `json:"@type"`
				Questions []struct{ Name string } `json:"mainEntity"`
			} `json:"@graph"`
		}
		_ = json.Unmarshal(script[1], &ld)
		for _, node := range ld.Graph {
			if node.Type == "FAQPage" {
				if len(node.Questions) == 0 || node.Questions[0].Name != question {
					t.Fatalf("unexpected first JSON-LD question: %+v", node.Questions)
				}
				return
			}
		}
	}
	t.Fatal("missing FAQPage question", question)
}

func TestFingerprintCommandQuoting(t *testing.T) {
	for _, tc := range []struct{ id, want string }{
		{"gpt-6.3-astra", "gpt-6.3-astra"},
		{"Ab9._/:@%+=,-", "Ab9._/:@%+=,-"},
		{"two words", "'two words'"},
		{"a'b", `'a'\''b'`},
		{"$name;echo", "'$name;echo'"},
	} {
		got := fingerprintCommand(tc.id)
		if want := `npx lmfpd@latest -b ` + APIOrigin + `/v1 -k "$LAZU_API_KEY" -m ` + tc.want + " -a cc"; got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestFingerprintOverview(t *testing.T) {
	catalog := loadFixture(t)
	m, ok := catalog.Find("claude-opus-5-5")
	if !ok {
		t.Fatal("missing fixture")
	}
	if BuildModelsPage(catalog, "en").FingerprintHref != "" || BuildModelPage(catalog, m, "en", "").FingerprintHref != "" || strings.Contains(ModelsMarkdown(catalog), fingerprintPath) {
		t.Fatal("disabled catalog advertises fingerprints")
	}
	catalog.FingerprintBankBuiltAt = "2026-12-18"
	catalog.FingerprintEveryHours = 168
	stable := FingerprintLaneView{Key: "stable", State: "consistent", Closest: "claude-opus-5.5", CheckedAt: "2026-12-19 12:00 UTC", CheckedAtRFC3339: "2026-12-19T12:00:00Z", History: strings.Fields("none none none none none none pending consistent")}
	agent := FingerprintLaneView{Key: "agent", State: "pending", CheckedAt: "2026-12-20 01:00 UTC", CheckedAtRFC3339: "2026-12-20T01:00:00Z", History: strings.Fields("none none none none none none none pending")}
	m.Fingerprint = &FingerprintView{BankBuiltAt: catalog.FingerprintBankBuiltAt, EveryHours: 168, Lanes: []FingerprintLaneView{stable, agent}}
	other := Model{ID: "another", Maker: "openai", Fingerprint: &FingerprintView{Lanes: []FingerprintLaneView{{Key: "stable", State: "uncovered"}}}}
	catalog.Models = []Model{m, other}
	for _, locale := range Locales {
		page := BuildFingerprintPage(catalog, locale)
		if page.ModelCount != 2 || page.Every != T(locale, "fpo.every", 7) || page.Counts != (FingerprintCounts{Consistent: 1, Pending: 1, Uncovered: 1}) || len(page.Makers) != 2 || !strings.Contains(page.Command, "-m '<model>'") {
			t.Fatalf("%s: %+v", locale, page)
		}
		for i, group := range GroupByMaker(catalog.Models) {
			maker := page.Makers[i]
			if maker.Slug != group.Slug || maker.Logo != MakerLogo(group.Maker) || len(maker.Models) != 1 {
				t.Fatal(maker)
			}
			row := maker.Models[0]
			if row.ID == m.ID && (row.Agent == nil || row.Stable == nil || row.CheckedAt != agent.CheckedAt || row.CheckedAtRFC3339 != agent.CheckedAtRFC3339 || row.History[7] != "consistent") {
				t.Fatal(row)
			}
			if row.ID == other.ID && (row.Agent != nil || row.CheckedAt != "" || row.Stable.State != "uncovered") {
				t.Fatal(row)
			}
		}
		href := LocalizedPath(fingerprintPath, locale)
		if BuildModelsPage(catalog, locale).FingerprintHref != href || BuildModelPage(catalog, m, locale, "").FingerprintHref != href || !strings.Contains(ModelsSitemap(catalog), "<loc>"+SiteOrigin+href+"</loc>") {
			t.Fatal(locale, href)
		}
		body, err := RenderFingerprintPage(catalog, locale)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`rel="canonical" href="` + SiteOrigin + href + `"`, `hreflang="x-default"`, `"@type":"Dataset"`, `"@type":"BreadcrumbList"`, `"dateModified":`, `"contentUrl":"` + SiteOrigin + page.JSONHref + `"`, T(locale, "fp.state.pending"), T(locale, "fp.state.uncovered")} {
			if !strings.Contains(string(body), want) {
				t.Errorf("%s missing %q", locale, want)
			}
		}
	}
	if !strings.Contains(ModelsMarkdown(catalog), SiteOrigin+fingerprintPath) || !strings.Contains(FingerprintMarkdown(catalog), T("en", "fp.state.uncovered")) || !strings.Contains(ModelMarkdown(catalog, m), T("en", "fp.state.pending")) {
		t.Fatal("missing Markdown results")
	}
	raw, err := FingerprintJSON(catalog)
	if err != nil || strings.Contains(string(raw), `"checked_at":""`) || !strings.Contains(string(raw), `"every_hours":168`) {
		t.Fatal(string(raw), err)
	}
	for _, state := range []string{"uncovered", "pending"} {
		other.Fingerprint.Lanes[0].State = state
		raw, err = ModelJSON(catalog, other)
		if err != nil || strings.Contains(string(raw), `"fingerprint"`) || BuildModelPage(catalog, other, "en", "").Fingerprint != nil || strings.Contains(ModelMarkdown(catalog, other), "## Fingerprint check") {
			t.Fatal(state, err)
		}
	}
	// One strip stands for both lanes: every round shows the worse of the two.
	green := &FingerprintLaneView{History: strings.Fields("none consistent consistent consistent")}
	mixed := &FingerprintLaneView{History: strings.Fields("consistent pending inconclusive inconsistent")}
	want := "consistent consistent inconclusive inconsistent"
	if got := strings.Join(worstHistory(green, mixed), " "); got != want || strings.Join(green.History, " ") != "none consistent consistent consistent" {
		t.Fatal(got, green.History)
	}
	if got := worstHistory(nil, mixed); len(got) != 4 || got[3] != "inconsistent" {
		t.Fatal(got)
	}
	catalog.FingerprintEveryHours = 36
	m.Fingerprint.Lanes = []FingerprintLaneView{agent}
	catalog.Models = []Model{m}
	page := BuildFingerprintPage(catalog, "en")
	if page.Every != T("en", "fpo.everyHours", 36) || page.Makers[0].Models[0].History[7] != "pending" {
		t.Fatal(page)
	}
}
