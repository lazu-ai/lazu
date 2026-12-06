package controller

import (
	"reflect"
	"strings"
	"testing"

	"github.com/lazu-ai/lazu/internal/model"
)

// /api/pricing is a frozen compatibility feed: outside integrations and price
// bots read it, and new fields go to the model catalog instead. These lists
// are the fields the live feed carried on 2026-12-06; a rename or removal
// breaks those readers and must not happen without a retirement notice.
var frozenPricingRowFields = []string{
	"audio_input_per_mtok", "brand_icon", "cache_read_per_mtok", "cache_write_12h_per_mtok",
	"cache_write_1h_per_mtok", "cache_write_30m_per_mtok", "cache_write_5m_per_mtok", "capabilities",
	"context_length", "context_tier", "created_at", "description", "description_en", "description_zh",
	"family", "has_price", "icon", "image_input_per_mtok", "image_output_per_mtok", "image_pricing",
	"input_limit", "input_per_mtok", "knowledge_cutoff", "lanes", "maker", "maker_rank",
	"max_output_tokens", "modality_input", "modality_output", "model_name",
	"official_cache_read_per_mtok", "official_cache_write_per_mtok", "official_context_tier",
	"official_input_price", "official_output_price", "open_source", "output_per_mtok", "owner_by",
	"peak_calendar", "peak_hours_utc", "peak_multiplier", "pricing_source", "pricing_status",
	"pricing_version", "quota_type", "reasoning_options", "release_date", "released_at", "request_usd",
	"second_usd", "supported_endpoint_types", "supported_endpoints", "tags", "unsupported_params",
	"vendor_id", "video_capabilities", "video_pricing",
}

var frozenPricingLaneFields = []string{
	"audio_input_per_mtok", "available", "cache_read_per_mtok", "cache_write_12h_per_mtok",
	"cache_write_1h_per_mtok", "cache_write_30m_per_mtok", "cache_write_5m_per_mtok", "channel_group",
	"client_only", "context_tier", "image_input_per_mtok", "image_output_per_mtok", "image_pricing",
	"input_per_mtok", "model_name", "output_per_mtok", "peak_calendar", "peak_hours_utc",
	"peak_multiplier", "pricing_version", "request_usd", "second_usd", "video_pricing",
}

func jsonFieldNames(value any) map[string]bool {
	names := map[string]bool{}
	var walk func(reflect.Type)
	walk = func(typ reflect.Type) {
		for index := 0; index < typ.NumField(); index++ {
			field := typ.Field(index)
			if field.Anonymous && field.Type.Kind() == reflect.Struct {
				walk(field.Type)
				continue
			}
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name != "" && name != "-" {
				names[name] = true
			}
		}
	}
	walk(reflect.TypeOf(value))
	return names
}

func TestPricingFeedKeepsItsFields(t *testing.T) {
	for label, check := range map[string]struct {
		have map[string]bool
		want []string
	}{
		"row":  {jsonFieldNames(model.Pricing{}), frozenPricingRowFields},
		"lane": {jsonFieldNames(model.PricingLane{}), frozenPricingLaneFields},
	} {
		for _, name := range check.want {
			if !check.have[name] {
				t.Errorf("/api/pricing %s lost field %q", label, name)
			}
		}
	}
}
