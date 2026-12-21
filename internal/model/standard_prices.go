package model

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"github.com/lazu-ai/lazu/internal/setting"
	"github.com/lazu-ai/lazu/internal/types"
	"github.com/lazu-ai/lazu/pkg/pricecalendar"
	"gorm.io/gorm"
)

type PriceAmounts struct {
	InputPerMtok  *float64 `json:"input_per_mtok"`
	OutputPerMtok *float64 `json:"output_per_mtok"`
	RequestUSD    *float64 `json:"request_usd"`
	SecondUSD     *float64 `json:"second_usd"`
}

type StandardPrices struct {
	Revision string               `json:"revision"`
	Lane     string               `json:"lane"`
	RatioPct float64              `json:"ratio_pct"`
	Models   []StandardModelPrice `json:"models"`
}

type StandardModelPrice struct {
	ModelName      string   `json:"model_name"`
	VendorID       *string  `json:"vendor_id"`
	VendorName     *string  `json:"vendor_name"`
	Mode           string   `json:"mode"`
	RatioPct       *float64 `json:"ratio_pct"`
	OfficialInput  *float64 `json:"official_input_per_mtok"`
	OfficialOutput *float64 `json:"official_output_per_mtok"`
	PriceAmounts
	PeakMultiplier *float64 `json:"peak_multiplier"`
	PeakHoursUTC   *string  `json:"peak_hours_utc"`
	PeakCalendar   bool     `json:"peak_calendar"`
}

type StandardPriceRules struct {
	Revision   string   `json:"revision"`
	RatioPct   *float64 `json:"ratio_pct"`
	Exceptions []struct {
		ModelName string  `json:"model_name"`
		RatioPct  float64 `json:"ratio_pct"`
	} `json:"exceptions"`
	Peaks []struct {
		ModelName  string   `json:"model_name"`
		Multiplier *float64 `json:"multiplier"`
		HoursUTC   string   `json:"hours_utc"`
	} `json:"peaks"`
}

func officialAmount(price ModelOfficialPrice, field string, value float64) *float64 {
	if value > 0 || price.explicitZeroFields[field] {
		return &value
	}
	return nil
}

type standardPriceSet struct {
	rows      []ModelSellPrice
	officials map[string]ModelOfficialPrice
	vendors   map[string]Vendor
}

func loadStandardPrices(db *gorm.DB, lane string) (standardPriceSet, error) {
	var set standardPriceSet
	var rows []ModelSellPrice
	if err := db.Where("channel_group = ? AND active = ?", lane, true).Order("model_name, pricing_version DESC").Find(&rows).Error; err != nil {
		return set, err
	}
	for _, row := range rows {
		if len(set.rows) == 0 || set.rows[len(set.rows)-1].ModelName != row.ModelName {
			set.rows = append(set.rows, row)
		}
	}
	if len(set.rows) == 0 {
		return set, nil
	}
	officials, catalog, err := sellPriceCatalog(db, set.rows)
	if err != nil {
		return set, err
	}
	set.officials = officials
	var vendors []Vendor
	if err := db.Select("id", "public_id", "name").Find(&vendors).Error; err != nil {
		return set, err
	}
	byID := make(map[int]Vendor, len(vendors))
	for _, v := range vendors {
		byID[v.Id] = v
	}
	set.vendors = make(map[string]Vendor)
	for _, m := range catalog {
		name := NormalizePricingModelName(m.ModelName)
		if _, ok := set.vendors[name]; !ok || name == m.ModelName {
			set.vendors[name] = byID[m.VendorID]
		}
	}
	sort.SliceStable(set.rows, func(i, j int) bool {
		return set.vendors[set.rows[i].ModelName].Name < set.vendors[set.rows[j].ModelName].Name
	})
	return set, nil
}

func (set standardPriceSet) view(lane string, ratio float64) StandardPrices {
	out := StandardPrices{Lane: lane, RatioPct: ratio, Models: make([]StandardModelPrice, 0, len(set.rows))}
	for _, row := range set.rows {
		official := set.officials[row.ModelName]
		item := StandardModelPrice{ModelName: row.ModelName,
			OfficialInput:  officialAmount(official, SellPriceFieldInput, official.InputPerMtok()),
			OfficialOutput: officialAmount(official, SellPriceFieldOutput, official.OutputPerMtok()),
			PriceAmounts:   PriceAmounts{row.InputPerMtok, row.OutputPerMtok, row.RequestUSD, row.SecondUSD},
			PeakMultiplier: row.PeakMultiplier, PeakCalendar: pricecalendar.IsDeepSeek(row.ModelName)}
		if row.PeakHoursUTC != "" {
			item.PeakHoursUTC = &row.PeakHoursUTC
		}
		v := set.vendors[row.ModelName]
		if v.PublicID != "" {
			item.VendorID = &v.PublicID
		}
		if v.Name != "" {
			item.VendorName = &v.Name
		}
		switch {
		case !row.FollowOfficial:
			item.Mode = "fixed"
			if row.InputPerMtok != nil && item.OfficialInput != nil && *item.OfficialInput > 0 {
				pct := math.Round(*row.InputPerMtok / *item.OfficialInput * 10000) / 100
				item.RatioPct = &pct
			}
		case row.PriceRatio != nil:
			item.Mode = "own"
			item.RatioPct = row.PriceRatio
		default:
			item.Mode = "follow"
			item.RatioPct = &ratio
		}
		out.Models = append(out.Models, item)
	}
	// Bind a full replacement to the exact snapshot the editor opened.
	raw, err := json.Marshal(out)
	if err == nil {
		out.Revision = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	return out
}

func GetStandardPrices(lane string) (StandardPrices, error) {
	set, err := loadStandardPrices(CoreDB(), lane)
	if err != nil {
		return StandardPrices{}, err
	}
	return set.view(lane, setting.LanePriceRatio(lane)), nil
}

func invalidStandardRule(name, reason string) error {
	return types.Err(types.ErrorCodeInvalidRequest, types.D{"reason": fmt.Sprintf("%s: %s", name, reason)})
}

// Apply both lists before publishing so each model gets at most one version.
func (set standardPriceSet) apply(tx *gorm.DB, previous, ratio float64, rules StandardPriceRules) error {
	indices := make(map[string]int, len(set.rows))
	for i, row := range set.rows {
		indices[row.ModelName] = i
	}
	ratios := make(map[string]*float64)
	for _, e := range rules.Exceptions {
		i, ok := indices[e.ModelName]
		if !ok {
			return invalidStandardRule(e.ModelName, "no active price in this lane")
		}
		if !set.rows[i].FollowOfficial {
			return invalidStandardRule(e.ModelName, "fixed price cannot take a ratio")
		}
		if ratios[e.ModelName] != nil {
			return invalidStandardRule(e.ModelName, "duplicate exception")
		}
		if !validSellPriceRatio(e.RatioPct) {
			return invalidStandardRule(e.ModelName, "ratio_pct must be greater than 0 and at most 1000")
		}
		ratios[e.ModelName] = &e.RatioPct
	}
	peaks := make(map[string]int)
	for i, p := range rules.Peaks {
		if _, ok := indices[p.ModelName]; !ok {
			return invalidStandardRule(p.ModelName, "no active price in this lane")
		}
		if _, ok := peaks[p.ModelName]; ok {
			return invalidStandardRule(p.ModelName, "duplicate peak")
		}
		if p.Multiplier == nil || len(p.HoursUTC) > 64 {
			return invalidStandardRule(p.ModelName, "invalid peak settings")
		}
		peaks[p.ModelName] = i
	}
	var changes []SellPriceFollowChange
	for i, row := range set.rows {
		next := row
		if row.FollowOfficial {
			next.PriceRatio = ratios[row.ModelName]
			// Re-derive only a row whose ratio moves, so a save that leaves a
			// model alone never reprices it.
			was, now := previous, ratio
			if row.PriceRatio != nil {
				was = *row.PriceRatio
			}
			if next.PriceRatio != nil {
				now = *next.PriceRatio
			}
			if was != now {
				official, ok := set.officials[row.ModelName]
				switch {
				case ok && official.HasOfficialListPrice():
					next = deriveFollowingSellPrice(next, official, now)
				case !sellPriceValuesEqual(row.PriceRatio, next.PriceRatio):
					return invalidStandardRule(row.ModelName, "missing official price")
				}
			}
		}
		next.PeakMultiplier, next.PeakHoursUTC = nil, ""
		if index, ok := peaks[row.ModelName]; ok {
			p := rules.Peaks[index]
			next.PeakMultiplier, next.PeakHoursUTC = p.Multiplier, p.HoursUTC
		}
		if sellPriceValuesEqual(row.PriceRatio, next.PriceRatio) && sellPriceValuesEqual(row.PeakMultiplier, next.PeakMultiplier) && row.PeakHoursUTC == next.PeakHoursUTC && SellPriceDerivedFieldsEqual(row, next) {
			continue
		}
		if err := validateModelSellPrice(next); err != nil {
			return err
		}
		changes = append(changes, SellPriceFollowChange{ModelName: row.ModelName, Lane: row.ChannelGroup, Before: row, After: next})
		set.rows[i] = next
	}
	_, err := publishSellPriceChanges(tx, changes)
	return err
}

func SaveStandardPrices(lane string, rules StandardPriceRules, audit func(*gorm.DB, string, StandardPrices, StandardPrices) error) (StandardPrices, error) {
	var after StandardPrices
	err := EditChannelLanes(func(tx *gorm.DB, lanes *setting.ChannelLaneRegistry) error {
		current, _ := lanes.BySlug(lane)
		updated := current
		updated.PriceRatio = *rules.RatioPct
		saved, err := lanes.Upsert(updated)
		if err != nil {
			return err
		}
		set, err := loadStandardPrices(tx, lane)
		if err != nil {
			return err
		}
		before := set.view(lane, current.PriceRatio)
		if rules.Revision == "" || rules.Revision != before.Revision {
			return types.Err(types.ErrorCodeVersionConflict)
		}
		if err := set.apply(tx, current.PriceRatio, saved.PriceRatio, rules); err != nil {
			return err
		}
		after = set.view(lane, saved.PriceRatio)
		return audit(tx, saved.Name, before, after)
	})
	return after, err
}
