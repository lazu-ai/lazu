package controller

import (
	"testing"

	"github.com/lazu-ai/lazu/internal/model"
)

func TestCatalogOfficialPricingReadsEitherUnit(t *testing.T) {
	tierInput := 8.0
	official := catalogOfficialPricing(model.Pricing{
		// Synced rows store USD per token, hand-typed rows per million.
		OfficialInputPrice:       4e-06,
		OfficialOutputPrice:      20,
		OfficialCacheReadPerMtok: 0.2,
		OfficialContextTier:      &model.ContextTierPrice{Threshold: 200000, InputPerMtok: &tierInput},
	})
	if official == nil {
		t.Fatal("expected an official price")
	}
	assertFloatPtr(t, "input", official.Input, 4)
	assertFloatPtr(t, "output", official.Output, 20)
	assertFloatPtr(t, "cache read", official.CacheRead, 0.2)
	if official.CacheWrite != nil {
		t.Fatalf("a missing cache write must be left out, got %v", *official.CacheWrite)
	}
	if official.Currency != "USD" || official.ContextTier == nil || official.ContextTier.Threshold != 200000 {
		t.Fatalf("unexpected official price %+v", official)
	}
	assertFloatPtr(t, "tier input", official.ContextTier.Input, tierInput)
}

func TestCatalogOfficialPricingNilWithoutInputOrOutput(t *testing.T) {
	if official := catalogOfficialPricing(model.Pricing{OfficialCacheReadPerMtok: 0.1}); official != nil {
		t.Fatalf("cache prices alone are not a list price, got %+v", official)
	}
}

func TestBuildCatalogLanesNamesClientOnlyLane(t *testing.T) {
	input := 1.0
	lanes := buildCatalogLanes(model.Pricing{
		ModelName: "client-locked-model",
		Lanes: []model.PricingLane{
			{ChannelGroup: model.ChannelLaneDirect, InputPerMtok: &input},
			{ChannelGroup: model.ChannelLaneAgent, InputPerMtok: &input},
		},
	}, catalogBuildOptions{
		laneClientOnly: map[string]map[string]string{
			"client-locked-model": {model.ChannelLaneAgent: model.ClientOnlyClaudeCode},
		},
	})
	if len(lanes) != 2 {
		t.Fatalf("expected two lanes, got %+v", lanes)
	}
	if lanes[0].ClientOnly != "" || lanes[1].ClientOnly != model.ClientOnlyClaudeCode {
		t.Fatalf("expected only the agent lane to be client-locked, got %q and %q", lanes[0].ClientOnly, lanes[1].ClientOnly)
	}
}

func TestCatalogVendorIDFallsBackToInternalVendor(t *testing.T) {
	vendors := map[int]model.PricingVendor{7: {PublicID: "vnd_seven", InternalID: 7}}
	if got := catalogVendorID(model.Pricing{VendorID: "vnd_set"}, vendors); got != "vnd_set" {
		t.Fatalf("expected the row's own vendor id, got %q", got)
	}
	if got := catalogVendorID(model.Pricing{InternalVendorID: 7}, vendors); got != "vnd_seven" {
		t.Fatalf("expected the internal vendor's public id, got %q", got)
	}
}
