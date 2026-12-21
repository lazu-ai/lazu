package controller

import (
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/publicsite"
)

const fingerprintHistoryDays = 30

// Reduce the latest evidence for each serving channel. A missing result
// cannot hide a mismatch, and cannot help establish agreement.
func fingerprintLane(routes []model.FingerprintRoute, ref string) (state, closest string, at time.Time) {
	var oldest, newest, mismatch time.Time
	complete := true
	for _, r := range routes {
		if r.CheckedAt == nil {
			complete = false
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
			complete = false
		}
		if r.State == model.FingerprintInconsistent && t.After(mismatch) {
			mismatch, closest = t, r.ClosestID
		}
	}
	switch {
	case newest.IsZero():
		return "none", "", time.Time{}
	case !mismatch.IsZero():
		return model.FingerprintInconsistent, closest, mismatch
	case complete:
		return model.FingerprintConsistent, ref, oldest
	default:
		return model.FingerprintInconclusive, "", newest
	}
}

// Input is ordered by checked_at then id. For repeated checks within one
// UTC day the final non-skipped verdict supersedes the earlier ones.
func fingerprintHistory(routes []model.FingerprintRoute, days map[string]map[int]model.RouteFingerprintCheck) []string {
	history := make([]string, fingerprintHistoryDays)
	daily := make([]model.FingerprintRoute, len(routes))
	for i := range history {
		for j, r := range routes {
			daily[j] = model.FingerprintRoute{}
			if c, ok := days[r.Key()][i]; ok {
				daily[j].State = c.State
				daily[j].CheckedAt = &c.CheckedAt
			}
		}
		history[i], _, _ = fingerprintLane(daily, "")
	}
	return history
}

// Called only while populating the minute-long public catalog snapshot.
// Channel identities and received model names never enter the catalog.
func addPublicFingerprints(catalog publicsite.Catalog, now time.Time) error {
	if !common.AppConfig.SourceChecks.FingerprintPublic {
		return nil
	}
	b, _ := configuredFingerprintBank()
	if b == nil || !model.FingerprintTableReady() {
		return nil
	}
	routes, err := model.LoadFingerprintRoutes(nil)
	if err != nil {
		return err
	}
	type key struct{ model, lane string }
	groups := make(map[key][]model.FingerprintRoute)
	for _, r := range routes {
		k := key{r.ModelName, r.Lane}
		groups[k] = append(groups[k], r)
	}
	start := channelProbeUTCDate(now).AddDate(0, 0, 1-fingerprintHistoryDays)
	checks, err := model.FingerprintDays(start)
	if err != nil {
		return err
	}
	days := make(map[string]map[int]model.RouteFingerprintCheck)
	for _, c := range checks {
		id := model.ChannelHealthCellKey(c.ModelName, c.Lane, c.ChannelId)
		if days[id] == nil {
			days[id] = make(map[int]model.RouteFingerprintCheck)
		}
		days[id][int(c.CheckedAt.Sub(start)/(24*time.Hour))] = c
	}
	built, err := time.Parse(time.RFC3339, b.built)
	if err != nil {
		return err
	}
	bankDate := built.UTC().Format(time.DateOnly)
	for i, m := range catalog.Models {
		ref, covered := b.fingerprintReferenceID(m.ID)
		if !covered || publicsite.ModelKind(m) != "text" {
			continue
		}
		view := &publicsite.FingerprintView{BankBuiltAt: bankDate}
		for _, lane := range publicsite.Lanes(m) {
			if !publicsite.LaneOn(lane) {
				continue
			}
			group := groups[key{m.ID, lane.Key}]
			state, closest, at := fingerprintLane(group, ref)
			if state == "none" {
				continue
			}
			view.Lanes = append(view.Lanes, publicsite.FingerprintLaneView{
				Key: lane.Key, State: state, Closest: closest,
				CheckedAt: publicsite.UpdatedLabel(at), CheckedDate: at.Format(time.DateOnly),
				CheckedAtRFC3339: at.Format(time.RFC3339), History: fingerprintHistory(group, days),
			})
		}
		if len(view.Lanes) > 0 {
			catalog.Models[i].Fingerprint = view
		}
	}
	return nil
}
