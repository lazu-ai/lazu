package model

import "testing"

// A Key written with the public lane names must store the lane slugs: the
// router, price plans and the overlay read only "direct" and "cheap".
func TestKeyLaneMapsStorePublicNamesAsSlugs(t *testing.T) {
	vendors := TokenVendorGroupMap{"vendor_a": "agent", "vendor_b": "stable", "vendor_c": "eco"}.Normalize()
	if vendors["vendor_a"] != ChannelLaneAgent || vendors["vendor_b"] != ChannelLaneDirect || vendors["vendor_c"] != ChannelLaneAgent {
		t.Fatalf("vendor lanes = %v", vendors)
	}
	models := TokenModelLaneMap{"m1": "Agent", "m2": "stable"}.Normalize()
	if models["m1"] != ChannelLaneAgent || models["m2"] != ChannelLaneDirect {
		t.Fatalf("model lanes = %v", models)
	}
	if got := PublicLaneName(ChannelLaneAgent); got != "agent" {
		t.Fatalf("PublicLaneName(cheap) = %q", got)
	}
}

func TestPricePlanAcceptsPublicLaneNames(t *testing.T) {
	for in, want := range map[string]string{"agent": PricePlanLanesAgent, "stable": PricePlanLanesDirect, "all": PricePlanLanesAll} {
		plan := PricePlan{Name: "p", Lanes: in}
		if _, err := normalizePricePlan(&plan, nil); err != nil {
			t.Fatalf("lanes %q: %v", in, err)
		}
		if plan.Lanes != want {
			t.Fatalf("lanes %q stored as %q, want %q", in, plan.Lanes, want)
		}
	}
}
