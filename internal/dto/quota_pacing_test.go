package dto

import (
	"encoding/json"
	"testing"
)

func TestQuotaPacingConfigValidation(t *testing.T) {
	valid := QuotaPacingConfig{Enabled: true, StatusURL: "https://quota.example.com/status"}
	defaults := valid.WithDefaults()
	if defaults.Source != QuotaSourceStatusURL || defaults.PollIntervalSeconds != 30 ||
		defaults.PacedThresholdPct != 60 || defaults.TrickleThresholdPct != 90 || defaults.PausedThresholdPct != 99 ||
		defaults.RecoveryBufferPct != 5 || defaults.BudgetWindowDays != 7 ||
		defaults.PacedSharePct != 15 || defaults.TrickleSharePct != 3 || defaults.TrickleMinIntervalSec != 20 ||
		defaults.HeaderUsedPercent != "X-Quota-Used-Percent" || defaults.HeaderResetAt != "X-Quota-Reset-At" {
		t.Fatalf("unexpected defaults: %+v", defaults)
	}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*QuotaPacingConfig){
		"scheme":            func(c *QuotaPacingConfig) { c.StatusURL = "ftp://quota.example.com/status" },
		"relative":          func(c *QuotaPacingConfig) { c.StatusURL = "/status" },
		"userinfo":          func(c *QuotaPacingConfig) { c.StatusURL = "https://user@quota.example.com/status" },
		"source":            func(c *QuotaPacingConfig) { c.Source = "unknown" },
		"threshold order":   func(c *QuotaPacingConfig) { c.PacedThresholdPct = 90 },
		"threshold ceiling": func(c *QuotaPacingConfig) { c.PausedThresholdPct = 101 },
		"recovery":          func(c *QuotaPacingConfig) { c.RecoveryBufferPct = 26 },
		"short poll":        func(c *QuotaPacingConfig) { c.PollIntervalSeconds = 9 },
		"long poll":         func(c *QuotaPacingConfig) { c.PollIntervalSeconds = 301 },
		"window":            func(c *QuotaPacingConfig) { c.BudgetWindowDays = 91 },
		"budget":            func(c *QuotaPacingConfig) { c.Source = QuotaSourceBudgetWindow },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := valid
			edit(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatal("accepted invalid configuration")
			}
		})
	}
	for _, cfg := range []QuotaPacingConfig{
		{Enabled: true, Source: QuotaSourceResponseHeader},
		{Enabled: true, Source: QuotaSourceBudgetWindow, BudgetLimitUSD: 30},
		{Enabled: true, StatusURL: "http://quota.example.com/status"},
		{Enabled: false},
	} {
		if err := cfg.Validate(); err != nil {
			t.Fatalf("valid config %+v: %v", cfg, err)
		}
	}
	var config QuotaPacingConfig
	if err := json.Unmarshal([]byte(`{"enabled":true,"source":"response_header","recovery_buffer_pct":0}`), &config); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	var decoded QuotaPacingConfig
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.WithDefaults().RecoveryBufferPct != 0 || !decoded.Enabled {
		t.Fatalf("explicit zero recovery buffer lost: %s", raw)
	}
}

func TestChannelRateLimitValidation(t *testing.T) {
	for _, config := range []ChannelSettings{
		{MaxRPM: -1}, {MaxTPM: -1}, {MaxRPS: -1}, {MaxInFlight: -1},
		{SharedMaxRPM: -1}, {SharedMaxTPM: -1}, {SharedMaxRPS: -1}, {SharedMaxInFlight: -1},
		{SharedMaxRPM: 1}, {SharedMaxTPM: 1, SharedLimitGroup: " "},
	} {
		if err := config.ValidateDecisionSettings(); err == nil {
			t.Fatalf("invalid limits accepted: %+v", config)
		}
	}
	if err := (ChannelSettings{MaxRPM: 2, SharedMaxTPM: 100, SharedLimitGroup: "example"}).ValidateDecisionSettings(); err != nil {
		t.Fatal(err)
	}
}
