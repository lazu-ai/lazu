package controller

import (
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/httperr"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/publicsite"
)

const (
	fingerprintHistoryRounds  = 8
	fingerprintLookbackRounds = 10
)

// A mismatch survives incomplete coverage. Agreement is only as recent
// as the oldest supporting check across all serving routes.
func fingerprintLane(routes []model.FingerprintRoute, ref string) (state, closest string, at time.Time) {
	if ref == "" {
		return "uncovered", "", time.Time{}
	}
	var oldest, newest, mismatch time.Time
	pending, consistent := false, true
	for _, r := range routes {
		if r.CheckedAt == nil || r.State == "" {
			pending = true
			continue
		}
		t := r.CheckedAt.UTC()
		if t.After(newest) {
			newest = t
		}
		if oldest.IsZero() || t.Before(oldest) {
			oldest = t
		}
		if r.State != model.FingerprintConsistent {
			consistent = false
		}
		if r.State == model.FingerprintInconsistent && t.After(mismatch) {
			mismatch, closest = t, r.ClosestID
		}
	}
	switch {
	case !mismatch.IsZero():
		return model.FingerprintInconsistent, closest, mismatch
	case pending || newest.IsZero():
		return "pending", "", newest
	case consistent:
		return model.FingerprintConsistent, ref, oldest
	default:
		return model.FingerprintInconclusive, "", newest
	}
}

// Round ends are spaced backwards from the snapshot time. The latest
// route verdict supplies the current round, even if it predates the window.
type fingerprintTimeline struct {
	now      time.Time
	interval time.Duration
	checks   map[string][]*model.RouteFingerprintCheck
}

func (timeline fingerprintTimeline) history(routes []model.FingerprintRoute, ref, current string) []string {
	history := make([]string, fingerprintHistoryRounds)
	for i := range history {
		history[i] = "none"
	}
	if ref == "" {
		return history
	}
	history[len(history)-1] = current
	asOf := make([]model.FingerprintRoute, len(routes))
	remaining := make([][]*model.RouteFingerprintCheck, len(routes))
	for i, route := range routes {
		remaining[i] = timeline.checks[route.Key()]
	}
	// Advance each route independently. Rows are in (checked_at, id)
	// order, so a correction wins even when its timestamp is unchanged.
	for i := 0; i < len(history)-1; i++ {
		end := timeline.now.Add(-time.Duration(len(history)-1-i) * timeline.interval)
		for j, route := range routes {
			if route.CheckedAt != nil && !route.CheckedAt.After(end) {
				asOf[j] = route
				continue
			}
			rows := remaining[j]
			for len(rows) > 0 && !rows[0].CheckedAt.After(end) {
				asOf[j].State, asOf[j].CheckedAt = rows[0].State, &rows[0].CheckedAt
				rows = rows[1:]
			}
			remaining[j] = rows
		}
		if state, _, at := fingerprintLane(asOf, ref); !at.IsZero() {
			history[i] = state
		}
	}
	return history
}

// The caller holds publicCatalogCache's lock. Only the sanitized copy is
// cached alongside the base catalog, so a root read cannot publish results.
func fingerprintCatalog(catalog publicsite.Catalog, bank *fingerprintBank, now time.Time) (publicsite.Catalog, error) {
	hours := common.AppConfig.SourceChecks.FingerprintEveryHours
	if hours <= 0 {
		hours = 24
	}
	cached := publicCatalogCache.fingerprints
	if publicCatalogCache.bankDir == common.AppConfig.SourceChecks.FingerprintBankDir && cached.FingerprintEveryHours == hours && cached.UpdatedAt.Equal(catalog.UpdatedAt) {
		return cached, nil
	}
	built, err := time.Parse(time.RFC3339, bank.built)
	if err != nil {
		return publicsite.Catalog{}, err
	}
	routes, err := model.LoadFingerprintRoutes(nil)
	if err != nil {
		return publicsite.Catalog{}, err
	}
	names := make(map[string]bool, len(catalog.Models))
	for _, m := range catalog.Models {
		names[m.ID] = true
	}
	groups := make(map[string][]model.FingerprintRoute)
	timeline := fingerprintTimeline{now: now, interval: time.Duration(hours) * time.Hour, checks: make(map[string][]*model.RouteFingerprintCheck)}
	for _, route := range routes {
		if name, ok := channelHealthCatalogName(names, route.ModelName); ok {
			key := model.ChannelHealthLaneKey(name, route.Lane)
			groups[key] = append(groups[key], route)
			if route.CheckedAt != nil {
				timeline.checks[route.Key()] = nil
			}
		}
	}
	if len(timeline.checks) > 0 {
		rows, err := model.FingerprintChecksBetween(now.Add(-fingerprintLookbackRounds*timeline.interval), now.Add(-timeline.interval))
		if err != nil {
			return publicsite.Catalog{}, err
		}
		for i := range rows {
			row := &rows[i]
			key := model.ChannelHealthCellKey(row.ModelName, row.Lane, row.ChannelId)
			if _, serving := timeline.checks[key]; serving {
				timeline.checks[key] = append(timeline.checks[key], row)
			}
		}
	}
	catalog.Models = slices.Clone(catalog.Models)
	catalog.FingerprintBankBuiltAt = built.UTC().Format(time.DateOnly)
	catalog.FingerprintEveryHours = hours
	for i, m := range catalog.Models {
		if publicsite.ModelKind(m) != "text" {
			continue
		}
		ref, _ := bank.fingerprintReferenceID(m.ID)
		view := &publicsite.FingerprintView{BankBuiltAt: catalog.FingerprintBankBuiltAt, EveryHours: hours}
		for _, lane := range publicsite.Lanes(m) {
			group := groups[model.ChannelHealthLaneKey(m.ID, lane.Key)]
			if !publicsite.LaneOn(lane) || len(group) == 0 {
				continue
			}
			state, closest, at := fingerprintLane(group, ref)
			v := publicsite.FingerprintLaneView{Key: lane.Key, State: state, Closest: closest,
				History: timeline.history(group, ref, state)}
			if !at.IsZero() {
				v.CheckedAt = publicsite.UpdatedLabel(at)
				v.CheckedDate = at.Format(time.DateOnly)
				v.CheckedAtRFC3339 = at.Format(time.RFC3339)
			}
			view.Lanes = append(view.Lanes, v)
		}
		if len(view.Lanes) > 0 {
			catalog.Models[i].Fingerprint = view
		}
	}
	publicCatalogCache.fingerprints = catalog
	publicCatalogCache.bankDir = common.AppConfig.SourceChecks.FingerprintBankDir
	return catalog, nil
}

func publicFingerprints(c *gin.Context, locale, format string) {
	if !common.AppConfig.SourceChecks.FingerprintPublic || (locale != "en" && format != "") {
		publicNotFound(c, locale)
		return
	}
	bank, _ := configuredFingerprintBank()
	if bank == nil {
		publicNotFound(c, locale)
		return
	}
	catalog, err := catalogWithBank(bank)
	if err != nil {
		publicSiteError(c, err)
		return
	}
	switch format {
	case ".md":
		c.Header("Cache-Control", "public, max-age=60")
		c.Data(http.StatusOK, "text/markdown; charset=utf-8", []byte(publicsite.FingerprintMarkdown(catalog)))
	case ".json":
		doc, err := publicsite.FingerprintJSON(catalog)
		if err != nil {
			publicSiteError(c, err)
			return
		}
		c.Header("Cache-Control", "public, max-age=60")
		c.Data(http.StatusOK, "application/json; charset=utf-8", doc)
	default:
		body, err := publicsite.RenderFingerprintPage(catalog, locale)
		if err != nil {
			publicSiteError(c, err)
			return
		}
		writePublicHTML(c, http.StatusOK, body)
	}
}

type userFingerprintLane struct {
	State     string   `json:"state"`
	Closest   string   `json:"closest"`
	CheckedAt string   `json:"checked_at,omitempty"`
	History   []string `json:"history"`
}

type userFingerprints struct {
	Enabled     bool                                      `json:"enabled"`
	Public      bool                                      `json:"public"`
	BankBuiltAt string                                    `json:"bank_built_at"`
	EveryHours  int                                       `json:"every_hours"`
	Models      map[string]map[string]userFingerprintLane `json:"models"`
}

func GetUserModelFingerprints(c *gin.Context) {
	out := userFingerprints{Models: make(map[string]map[string]userFingerprintLane)}
	public := common.AppConfig.SourceChecks.FingerprintPublic
	if !public && c.GetInt("role") < common.RoleRootUser {
		common.ApiSuccess(c, out)
		return
	}
	bank, _ := configuredFingerprintBank()
	if bank == nil {
		common.ApiSuccess(c, out)
		return
	}
	catalog, err := catalogWithBank(bank)
	if err != nil {
		httperr.Write(c, err)
		return
	}
	out.Enabled, out.Public = true, public
	out.BankBuiltAt, out.EveryHours = catalog.FingerprintBankBuiltAt, catalog.FingerprintEveryHours
	for _, m := range catalog.Models {
		if m.Fingerprint == nil {
			continue
		}
		lanes := make(map[string]userFingerprintLane, len(m.Fingerprint.Lanes))
		for _, lane := range m.Fingerprint.Lanes {
			lanes[lane.Key] = userFingerprintLane{State: lane.State, Closest: lane.Closest, CheckedAt: lane.CheckedAtRFC3339, History: lane.History}
		}
		out.Models[m.ID] = lanes
	}
	common.ApiSuccess(c, out)
}
