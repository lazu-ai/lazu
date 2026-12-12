package model

import "testing"

// A Key stores its lane preferences in the canonical spelling.
func TestKeyLaneMapsStorePublicNamesAsSlugs(t *testing.T) {
	vendors := TokenVendorGroupMap{"vendor_a": "agent", "vendor_b": "stable", "vendor_c": " AGENT "}.Normalize()
	if vendors["vendor_a"] != ChannelLaneAgent || vendors["vendor_b"] != ChannelLaneStable || vendors["vendor_c"] != ChannelLaneAgent {
		t.Fatalf("vendor lanes = %v", vendors)
	}
	models := TokenModelLaneMap{"m1": "Agent", "m2": "stable"}.Normalize()
	if models["m1"] != ChannelLaneAgent || models["m2"] != ChannelLaneStable {
		t.Fatalf("model lanes = %v", models)
	}
	if got := PublicLaneName(ChannelLaneAgent); got != "agent" {
		t.Fatalf("PublicLaneName(agent) = %q", got)
	}
}

func TestPricePlanAcceptsPublicLaneNames(t *testing.T) {
	for in, want := range map[string]string{"agent": PricePlanLanesAgent, "stable": PricePlanLanesStable, "all": PricePlanLanesAll} {
		plan := PricePlan{Name: "p", Lanes: in}
		if _, err := normalizePricePlan(&plan, nil); err != nil {
			t.Fatalf("lanes %q: %v", in, err)
		}
		if plan.Lanes != want {
			t.Fatalf("lanes %q stored as %q, want %q", in, plan.Lanes, want)
		}
	}
}

// Lane names retired by schema 42 are not lanes any more: a write that
// still sends one is refused rather than read as one of the two lanes.
func TestRetiredLaneNamesAreRefused(t *testing.T) {
	for _, name := range []string{"direct", "cheap", "eco"} {
		if IsKnownChannelLane(NormalizeChannelLane(name)) {
			t.Fatalf("%q is still a known lane", name)
		}
		var vendors TokenVendorGroupMap
		if err := vendors.UnmarshalJSON([]byte(`{"vendor_a":"` + name + `"}`)); err == nil {
			t.Fatalf("vendor lane %q was accepted", name)
		}
		var models TokenModelLaneMap
		if err := models.UnmarshalJSON([]byte(`{"m":"` + name + `"}`)); err == nil {
			t.Fatalf("model lane %q was accepted", name)
		}
	}
}
