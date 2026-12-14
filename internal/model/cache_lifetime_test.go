package model

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/internal/dto"
	usagepkg "github.com/lazu-ai/lazu/internal/usage"
	"github.com/lazu-ai/lazu/pkg/billing"
)

func TestCacheLifetimePricesSurviveSettlementAndContextTier(t *testing.T) {
	var u dto.Usage
	if err := json.Unmarshal([]byte(`{"input_tokens":300000,"output_tokens":10,"input_tokens_details":{"cache_write_tokens":290000,"cache_write_tokens_details":{"ttl_30m_tokens":100000,"ttl_12h_tokens":190000}}}`), &u); err != nil {
		t.Fatal(err)
	}
	fact := usagepkg.FactFromDTO(&u)
	usage := usageFactToBillingUsage(fact)
	price := ModelSellPrice{InputPerMtok: cachePrice(2), OutputPerMtok: cachePrice(10), CacheWrite30mPerMtok: cachePrice(2.5), CacheWrite12hPerMtok: cachePrice(5), ContextTierThreshold: 272000, ContextTierInputPerMtok: cachePrice(4), ContextTierOutputPerMtok: cachePrice(15), ContextTierCacheWrite30mPerMtok: cachePrice(5), ContextTierCacheWrite12hPerMtok: cachePrice(10)}
	tier, applied := price.ForInputTokens(usage.InputTokenTotal())
	if !applied {
		t.Fatal("cache writes must count toward context threshold")
	}
	q := billing.Quote(usage, tier.ToBillingPriceSheet(), nil)
	if q.TotalMicrousd != 2440150 || len(q.MissingPriceDimensions) != 0 {
		t.Fatalf("settlement quote: %+v", q)
	}
	cost := ProviderCostPrice{CacheWrite30mPerMtok: cachePrice(2), CacheWrite12hPerMtok: cachePrice(4), ContextTierThreshold: 272000, ContextTierCacheWrite30mPerMtok: cachePrice(4), ContextTierCacheWrite12hPerMtok: cachePrice(8)}
	costTier, ok := cost.ForInputTokens(300000)
	if !ok || *costTier.ToBillingPriceSheet().CacheWrite12hPerMtokMicrousd != 8000000 {
		t.Fatal("provider tier lost")
	}
	if err := validateModelSellPrice(ModelSellPrice{CacheWrite12hPerMtok: cachePrice(-1)}); err == nil {
		t.Fatal("accepted negative cache price")
	}
}
func cachePrice(v float64) *float64 { return &v }

func TestCacheLifetimePricePersistence(t *testing.T) {
	db := withPricingTestDB(t, t.Name())
	sell := ModelSellPrice{ModelName: "cache-lifetime-test", ChannelGroup: ChannelLaneStable, InputPerMtok: cachePrice(2), CacheWrite30mPerMtok: cachePrice(2.5), CacheWrite12hPerMtok: cachePrice(5), ContextTierThreshold: 272000, ContextTierCacheWrite30mPerMtok: cachePrice(5), ContextTierCacheWrite12hPerMtok: cachePrice(10)}
	if err := UpsertActiveModelSellPrice(sell); err != nil {
		t.Fatal(err)
	}
	var got ModelSellPrice
	if err := db.Where("model_name = ? AND active = ?", sell.ModelName, true).First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.CacheWrite30mPerMtok == nil || *got.CacheWrite30mPerMtok != 2.5 || got.CacheWrite12hPerMtok == nil || *got.CacheWrite12hPerMtok != 5 || got.ContextTierCacheWrite12hPerMtok == nil || *got.ContextTierCacheWrite12hPerMtok != 10 {
		t.Fatalf("lost sell prices: %+v", got)
	}
	cost := ProviderCostPrice{ModelName: sell.ModelName, CacheWrite30mPerMtok: cachePrice(2), CacheWrite12hPerMtok: cachePrice(4), ContextTierCacheWrite30mPerMtok: cachePrice(4), ContextTierCacheWrite12hPerMtok: cachePrice(8)}
	if err := ReplaceProviderCostPricesForChannel(123, []ProviderCostPrice{cost}); err != nil {
		t.Fatal(err)
	}
	rows, err := ListProviderCostPricesForChannel(123)
	if err != nil || len(rows) != 1 {
		t.Fatalf("cost reload: %v %+v", err, rows)
	}
	if rows[0].CacheWrite12hPerMtok == nil || *rows[0].CacheWrite12hPerMtok != 4 || rows[0].ContextTierCacheWrite30mPerMtok == nil || *rows[0].ContextTierCacheWrite30mPerMtok != 4 {
		t.Fatalf("lost cost prices: %+v", rows[0])
	}
}

func TestOptionalAndIncompleteProcurement(t *testing.T) {
	db := withPricingTestDB(t, t.Name())
	params := RecordConsumeLogParams{ChannelId: 42, ModelName: "unit-optional"}
	fact := usagepkg.Fact{Dimensions: []usagepkg.DimensionUsage{{Name: "input", Quantity: 100}, {Name: "cache_write", Quantity: 100}}}
	if _, ok := resolveUpstreamCostUSDAt(params, fact, time.Now()); ok {
		t.Fatal("invented absent cost")
	}
	row := ProviderCostPrice{ChannelID: 42, ModelName: params.ModelName, InputPerMtok: cachePrice(1), PricingVersion: 1}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if _, ok := resolveUpstreamCostUSDAt(params, fact, time.Now()); ok {
		t.Fatal("partial cost reported as complete")
	}
	row.CacheWrite30mPerMtok = cachePrice(0)
	if err := db.Save(&row).Error; err != nil {
		t.Fatal(err)
	}
	if usd, ok := resolveUpstreamCostUSDAt(params, fact, time.Now()); !ok || usd != 0.0001 {
		t.Fatalf("zero write price %v %v", usd, ok)
	}
	params.Other = map[string]interface{}{"provider_cost_usd": 0.25}
	if usd, ok := resolveUpstreamCostUSDAt(params, fact, time.Now()); !ok || usd != 0.25 {
		t.Fatal("lost receipt")
	}
}

func TestSellCoverageLeavesOptionalCostsAlone(t *testing.T) {
	p := Pricing{OfficialCacheWritePerMtok: 2.5, Capabilities: ModelCapabilities{SupportsVision: true, SupportsAudioInput: true}}
	p.ModelName = "vision-model"
	p.Capabilities.SupportsAudioOutput = true
	l := PricingLane{ChannelGroup: "stable", CacheWrite30mPerMtok: cachePrice(2.5)}
	p.Lanes = []PricingLane{l}
	if got := catalogPriceGaps([]Pricing{p}); len(got) != 0 {
		t.Fatalf("capability inferred separate price: %v", got)
	}
	p.OfficialCacheReadPerMtok = 1
	if got := catalogPriceGaps([]Pricing{p}); len(got) != 1 || got[0] != "vision-model/stable cache_read" {
		t.Fatalf("lost catalog diagnostic: %v", got)
	}
	if got := missingSellDimensions(p, l); len(got) != 1 || got[0] != "cache_read" {
		t.Fatalf("%v", got)
	}
	l.RequestUSD = cachePrice(1)
	if got := missingSellDimensions(p, l); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}
