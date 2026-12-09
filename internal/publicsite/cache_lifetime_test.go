package publicsite

import (
	"strings"
	"testing"
)

func TestCacheWriteLifetimesAreLabeled(t *testing.T) {
	short, long := 2.5, 5.0
	lane := Lane{Key: "stable", Pricing: &Pricing{CacheWrite30m: &short, CacheWrite12h: &long}}
	view := buildLane(lane, Model{}, "en")
	if !strings.Contains(view.CacheWrite, "$2.50 (30m)") || !strings.Contains(view.CacheWrite, "$5.00 (12h)") || strings.Contains(view.CacheWrite, "(5m)") {
		t.Fatalf("wrong lifetime label: %q", view.CacheWrite)
	}
	var row PriceRow
	applyTierToRow(&row, &ContextTier{Threshold: 272000, CacheWrite30m: &long, CacheWrite12h: &long}, ListPrice{}, nil, nil, false, "en")
	if !strings.Contains(row.LongCacheWrite, "(30m)") || !strings.Contains(row.LongCacheWrite, "(12h)") {
		t.Fatalf("tier lost lifetimes: %+v", row)
	}
}
