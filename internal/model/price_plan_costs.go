package model

import (
	"slices"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
)

type PricePlanCost struct {
	ModelName string `json:"model_name"`
	Lane      string `json:"lane"`
	ChannelID int    `json:"channel_id"`
	PriceAmounts
}

type costRoute struct {
	ModelName    string
	Lane         string
	ChannelID    int
	Priority     int64
	Weight       uint
	Role         string
	Settings     string
	ChannelGroup string
}

// Match getRoutingCandidatesFromDB eligibility and effective priority.
// A preview needs a deterministic winner in place of the weighted draw.
func (r costRoute) preferredTo(other costRoute) bool {
	if r.Priority != other.Priority {
		return r.Priority > other.Priority
	}
	if r.Weight != other.Weight {
		return r.Weight > other.Weight
	}
	return r.ChannelID < other.ChannelID
}

func PricePlanCosts() ([]PricePlanCost, error) {
	var routes []costRoute
	group := abilityGroupCol()
	if err := routableAbilityRowsWithChannels().
		Select("abilities.model AS model_name, abilities." + group + " AS lane, abilities.channel_id, COALESCE(abilities.priority, channels.priority, 0) AS priority, abilities.weight, abilities.role, channels.settings, channels." + group + " AS channel_group").
		Order("model_name, lane").Scan(&routes).Error; err != nil {
		return nil, err
	}
	main := make([]costRoute, 0)
	for _, r := range routes {
		channel := Channel{Group: r.ChannelGroup}
		if !slices.Contains(channel.GetGroups(), r.Lane) {
			continue
		}
		r.Priority = EffectiveRoutingPriority(r.Priority, r.Role)
		last := len(main) - 1
		if last < 0 || main[last].ModelName != r.ModelName || main[last].Lane != r.Lane {
			main = append(main, r)
		} else if r.preferredTo(main[last]) {
			main[last] = r
		}
	}
	result := make([]PricePlanCost, 0, len(main))
	if len(main) == 0 {
		return result, nil
	}
	multipliers := make(map[int]float64)
	names := make(map[string]bool)
	for _, r := range main {
		names[r.ModelName] = true
		names[NormalizePricingModelName(r.ModelName)] = true
		if _, ok := multipliers[r.ChannelID]; !ok {
			// GetOtherSettings can save a malformed channel. Keep this read side-effect free.
			var settings dto.ChannelOtherSettings
			if r.Settings != "" && common.UnmarshalJsonStr(r.Settings, &settings) != nil {
				settings = dto.ChannelOtherSettings{}
			}
			multipliers[r.ChannelID] = settings.CostMultiplier
		}
	}
	ids := make([]int, 0, len(multipliers))
	for id := range multipliers {
		ids = append(ids, id)
	}
	models := make([]string, 0, len(names))
	for name := range names {
		models = append(models, name)
	}
	db := CoreDB()
	ranked := db.Model(&ProviderCostPrice{}).
		Select("channel_id, model_name, input_per_mtok, output_per_mtok, request_usd, second_usd, ROW_NUMBER() OVER (PARTITION BY model_name, channel_id ORDER BY pricing_version DESC, id DESC) AS rn").
		Where("channel_id IN ? AND model_name IN ?", ids, models)
	var costs []ProviderCostPrice
	if err := db.Table("(?) AS ranked", ranked).Where("rn = 1").Scan(&costs).Error; err != nil {
		return nil, err
	}
	type key struct {
		name string
		id   int
	}
	specific := make(map[key]PriceAmounts, len(costs))
	for _, c := range costs {
		specific[key{c.ModelName, c.ChannelID}] = PriceAmounts{c.InputPerMtok, c.OutputPerMtok, c.RequestUSD, c.SecondUSD}
	}
	var catalog []Model
	if err := db.Select("model_name", "official_input_price", "official_output_price", "info_sources").Where("model_name IN ?", models).Find(&catalog).Error; err != nil {
		return nil, err
	}
	official := make(map[string]ModelOfficialPrice, len(catalog))
	for _, m := range catalog {
		official[m.ModelName] = officialPriceFromModel(m)
	}
	for _, r := range main {
		normalized := NormalizePricingModelName(r.ModelName)
		amounts, ok := specific[key{r.ModelName, r.ChannelID}]
		if !ok {
			amounts, ok = specific[key{normalized, r.ChannelID}]
		}
		if factor := multipliers[r.ChannelID]; !ok && factor > 0 {
			price := official[r.ModelName]
			if !price.HasOfficialListPrice() {
				price = official[normalized]
			}
			amounts.InputPerMtok = officialAmount(price, SellPriceFieldInput, price.InputPerMtok()*factor)
			amounts.OutputPerMtok = officialAmount(price, SellPriceFieldOutput, price.OutputPerMtok()*factor)
		}
		result = append(result, PricePlanCost{ModelName: r.ModelName, Lane: r.Lane, ChannelID: r.ChannelID, PriceAmounts: amounts})
	}
	return result, nil
}
