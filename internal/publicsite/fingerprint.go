package publicsite

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

const fingerprintPath = "/models/fingerprint"

func (c Catalog) fingerprintHref(locale string) string {
	if c.FingerprintBankBuiltAt == "" {
		return ""
	}
	return LocalizedPath(fingerprintPath, locale)
}

func (fp *FingerprintView) hasVerdict() bool {
	if fp != nil {
		for _, lane := range fp.Lanes {
			switch lane.State {
			case "consistent", "inconclusive", "inconsistent":
				return true
			}
		}
	}
	return false
}

type FingerprintPage struct {
	Title, Lede      string
	ModelCount       int
	Every            string
	BankBuiltAt      string
	Counts           FingerprintCounts
	Makers           []FingerprintMaker
	Command          string
	JSONHref, MDHref string
}

type FingerprintCounts struct {
	Consistent   int `json:"consistent"`
	Inconclusive int `json:"inconclusive"`
	Inconsistent int `json:"inconsistent"`
	Pending      int `json:"pending"`
	Uncovered    int `json:"uncovered"`
}

func (counts *FingerprintCounts) add(state string) {
	switch state {
	case "consistent":
		counts.Consistent++
	case "inconclusive":
		counts.Inconclusive++
	case "inconsistent":
		counts.Inconsistent++
	case "pending":
		counts.Pending++
	case "uncovered":
		counts.Uncovered++
	}
}

type FingerprintMaker struct {
	Slug, Name, Logo string
	Models           []FingerprintRow
}

type FingerprintRow struct {
	ID, Href                    string
	Stable, Agent               *FingerprintLaneView
	CheckedAt, CheckedAtRFC3339 string
	History                     []string
}

func BuildFingerprintPage(catalog Catalog, locale string) FingerprintPage {
	n, suffix := catalog.FingerprintEveryHours, "Hours"
	if n%24 == 0 {
		n, suffix = n/24, ""
	}
	page := FingerprintPage{
		Title:       T(locale, "fpo.title"),
		Lede:        T(locale, "fpo.lede", T(locale, "fpo.interval"+suffix, n)),
		Every:       T(locale, "fpo.every"+suffix, n),
		BankBuiltAt: catalog.FingerprintBankBuiltAt,
		Command:     fingerprintCommand("<model>"),
		JSONHref:    fingerprintPath + ".json", MDHref: fingerprintPath + ".md",
	}
	for _, group := range GroupByMaker(catalog.Models) {
		maker := FingerprintMaker{Slug: group.Slug, Name: MakerName(group.Maker, locale), Logo: MakerLogo(group.Maker)}
		for _, m := range group.Models {
			if m.Fingerprint == nil {
				continue
			}
			row := FingerprintRow{ID: m.ID, Href: LocalizedPath(ModelPath(m), locale)}
			for _, lane := range m.Fingerprint.Lanes {
				lane.Label = laneLabel(Lane{Key: lane.Key}, locale)
				switch lane.Key {
				case "stable":
					row.Stable = &lane
				case "agent":
					row.Agent = &lane
				default:
					continue
				}
				page.Counts.add(lane.State)
				// All snapshot times use UTC and whole seconds.
				if lane.CheckedAtRFC3339 > row.CheckedAtRFC3339 {
					row.CheckedAt, row.CheckedAtRFC3339 = lane.CheckedAt, lane.CheckedAtRFC3339
				}
			}
			if row.Stable == nil && row.Agent == nil {
				continue
			}
			row.History = worstHistory(row.Stable, row.Agent)
			maker.Models = append(maker.Models, row)
			page.ModelCount++
		}
		if len(maker.Models) > 0 {
			page.Makers = append(page.Makers, maker)
		}
	}
	return page
}

// worstHistory is the one strip a row shows for both lanes: each round takes
// the lane that did worse, so an Agent mismatch is never hidden by Stable.
func worstHistory(lanes ...*FingerprintLaneView) []string {
	rank := map[string]int{"consistent": 1, "inconclusive": 2, "inconsistent": 3}
	var out []string
	for _, lane := range lanes {
		if lane == nil {
			continue
		}
		if out == nil {
			out = slices.Clone(lane.History)
			continue
		}
		for i, state := range lane.History {
			if i < len(out) && rank[state] > rank[out[i]] {
				out[i] = state
			}
		}
	}
	return out
}

func RenderFingerprintPage(catalog Catalog, locale string) ([]byte, error) {
	page := BuildFingerprintPage(catalog, locale)
	meta := NewMeta(locale, "models", fingerprintPath, T(locale, "fpo.metaTitle"), T(locale, "fpo.metaDesc"))
	meta.BodyClass = appBodyClass
	meta.MachineLinks = []MachineLink{
		{Type: "application/json", Href: SiteOrigin + page.JSONHref},
		{Type: "text/markdown", Href: SiteOrigin + page.MDHref},
	}
	meta.SetJSONLD(map[string]any{
		"@context": "https://schema.org",
		"@graph": []any{
			breadcrumb(
				[2]string{"Lazu", SiteOrigin + LocalizedPath("/", locale)},
				[2]string{T(locale, "model.breadcrumb"), SiteOrigin + LocalizedPath("/models", locale)},
				[2]string{page.Title, meta.Canonical},
			),
			map[string]any{
				"@type": "Dataset", "name": page.Title, "description": meta.Description,
				"url": meta.Canonical, "dateModified": catalog.UpdatedAt.UTC().Format(time.RFC3339),
				"distribution": map[string]string{"@type": "DataDownload", "encodingFormat": "application/json", "contentUrl": SiteOrigin + page.JSONHref},
			},
		},
	})
	return Render("fingerprint.gohtml", meta, page)
}

func FingerprintJSON(catalog Catalog) ([]byte, error) {
	type entry struct {
		ID    string                `json:"id"`
		Maker string                `json:"maker"`
		URL   string                `json:"url"`
		Lanes []FingerprintLaneView `json:"lanes"`
	}
	page := BuildFingerprintPage(catalog, "en")
	models := make([]entry, 0, page.ModelCount)
	for _, maker := range page.Makers {
		for _, row := range maker.Models {
			m := entry{ID: row.ID, Maker: maker.Name, URL: SiteOrigin + row.Href}
			for _, lane := range []*FingerprintLaneView{row.Stable, row.Agent} {
				if lane != nil {
					m.Lanes = append(m.Lanes, *lane)
				}
			}
			models = append(models, m)
		}
	}
	return json.Marshal(struct {
		Counts      FingerprintCounts `json:"counts"`
		BankBuiltAt string            `json:"bank_built_at"`
		EveryHours  int               `json:"every_hours"`
		UpdatedAt   string            `json:"updated_at"`
		Models      []entry           `json:"models"`
	}{page.Counts, page.BankBuiltAt, catalog.FingerprintEveryHours, catalog.UpdatedAt.UTC().Format(time.RFC3339), models})
}

func FingerprintMarkdown(catalog Catalog) string {
	page := BuildFingerprintPage(catalog, "en")
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n%s\n\n%s · %s · %s\n", page.Title, page.Lede, page.Every, T("en", "fp.ref", page.BankBuiltAt), UpdatedLabel(catalog.UpdatedAt))
	label := func(lane *FingerprintLaneView) string {
		if lane == nil {
			return "—"
		}
		return T("en", "fp.state."+lane.State)
	}
	for _, maker := range page.Makers {
		fmt.Fprintf(&b, "\n## %s\n\n| Model | Stable | Agent | Last checked | History (oldest first) |\n|---|---|---|---|---|\n", maker.Name)
		for _, row := range maker.Models {
			fmt.Fprintf(&b, "| [%s](%s) | %s | %s | %s | %s |\n", row.ID, SiteOrigin+row.Href, label(row.Stable), label(row.Agent), dash(row.CheckedAtRFC3339), dash(strings.Join(row.History, " · ")))
		}
	}
	return b.String()
}
