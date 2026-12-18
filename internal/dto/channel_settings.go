package dto

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type ChannelSettings struct {
	DecisionDialect   string `json:"decision_dialect,omitempty"`
	CFAccountID       string `json:"cf_account_id,omitempty"`
	DecisionTimeoutMS int    `json:"decision_timeout_ms,omitempty"`
	MaxRPS            int    `json:"max_rps,omitempty"`
	MaxRPM            int    `json:"max_rpm,omitempty"`
	MaxTPM            int    `json:"max_tpm,omitempty"`
	SharedMaxRPM      int    `json:"shared_max_rpm,omitempty"`
	SharedMaxTPM      int    `json:"shared_max_tpm,omitempty"`
	MaxInFlight       int    `json:"max_in_flight,omitempty"`
	SharedLimitGroup  string `json:"shared_limit_group,omitempty"`
	SharedMaxRPS      int    `json:"shared_max_rps,omitempty"`
	SharedMaxInFlight int    `json:"shared_max_in_flight,omitempty"`
	ForceFormat       bool   `json:"force_format,omitempty"`
	ThinkingToContent bool   `json:"thinking_to_content,omitempty"`
	Proxy             string `json:"proxy"`
}

func (s ChannelSettings) ValidateDecisionSettings() error {
	if s.MaxRPS < 0 || s.MaxInFlight < 0 || s.SharedMaxRPS < 0 || s.SharedMaxInFlight < 0 ||
		s.MaxRPM < 0 || s.MaxTPM < 0 || s.SharedMaxRPM < 0 || s.SharedMaxTPM < 0 {
		return fmt.Errorf("channel capacity limits must be nonnegative")
	}
	if len(s.SharedLimitGroup) > 100 {
		return fmt.Errorf("shared limit group is too long")
	}
	if strings.TrimSpace(s.SharedLimitGroup) == "" && (s.SharedMaxRPS > 0 || s.SharedMaxInFlight > 0 || s.SharedMaxRPM > 0 || s.SharedMaxTPM > 0) {
		return fmt.Errorf("shared limits require a group")
	}
	if s.DecisionTimeoutMS < 0 || s.DecisionTimeoutMS > 10000 {
		return fmt.Errorf("decision timeout must be between 0 and 10000ms")
	}
	switch s.DecisionDialect {
	case "", "typesafe", "openrouter", "openai":
	case "cloudflare_gateway", "cloudflare_workers_ai":
		if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,100}$`).MatchString(s.CFAccountID) {
			return fmt.Errorf("Cloudflare account ID is required")
		}
	default:
		return fmt.Errorf("unsupported decision dialect")
	}
	return nil
}

// EndpointQuote stores already-discounted USD per million tokens.
// Missing rates must never be interpreted as a free dimension.
type EndpointQuote struct {
	Provider string   `json:"provider"`
	Tag      string   `json:"tag"`
	Input    *float64 `json:"input,omitempty"`
	Output   *float64 `json:"output,omitempty"`
	Cache    *float64 `json:"cache,omitempty"`
	Discount *float64 `json:"discount,omitempty"`
}

type EndpointQuoteBook struct {
	Version    string          `json:"version"`
	Policy     string          `json:"policy"`
	ValidUntil int64           `json:"valid_until,omitempty"`
	ObservedAt int64           `json:"observed_at"`
	Endpoints  []EndpointQuote `json:"endpoints"`
}

type OutageCeiling struct {
	Input  float64 `json:"input"`
	Output float64 `json:"output"`
	Cache  float64 `json:"cache"`
}

type ChannelOtherSettings struct {
	// ContinueFailover allows this source to pass an explicitly rejected
	// text request to a fresh upstream within the original retry budget.
	ContinueFailover bool `json:"continue_failover,omitempty"`

	MediaTasks []MediaTaskRule `json:"media_tasks,omitempty"`
	// Empty until the operator has replayed and approved each combination.
	StreamAggregation []StreamAggregationRule      `json:"stream_aggregation,omitempty"`
	OpenRouterQuotes  map[string]EndpointQuoteBook `json:"openrouter_quotes,omitempty"`
	OutageOnly        map[string]OutageCeiling     `json:"outage_only,omitempty"`

	QuotaPacing *QuotaPacingConfig `json:"quota_pacing,omitempty"`
	// CostMultiplier prices this source's upstream cost as the official list
	// price times the multiplier (0.3 = bought at 30% of list) whenever the
	// source has no cost row of its own for a model. 0 means unset (1.0).
	CostMultiplier float64 `json:"cost_multiplier,omitempty"`

	// FirstEventTimeoutSeconds overrides the default post-header wait for
	// first output. Zero inherits the default and leaves header timing unchanged.
	FirstEventTimeoutSeconds int `json:"first_event_timeout_seconds,omitempty"`

	// Restrict this source to Codex Responses requests and forward their original session headers.
	CodexClientOnly bool `json:"codex_client_only,omitempty"`

	// Restrict this source to Claude Code requests and forward their original
	// client headers. Some Claude Code subscription pools admit nothing else.
	ClaudeCodeClientOnly bool `json:"claude_code_client_only,omitempty"`
	// ClaudeCodeUserAgent overrides, for this source only, the User-Agent of
	// the configured Claude Code probe identity (probe_identities.claude_code
	// in config.yaml). Customer traffic always carries the caller's own
	// User-Agent instead.
	ClaudeCodeUserAgent string `json:"claude_code_user_agent,omitempty"`

	// ForwardSessionHeader sends an opaque, tenant-scoped X-Session-Id header
	// derived from the caller's real session identifier so session-sticky
	// upstream gateways can preserve prompt-cache locality across credentials
	// without exposing raw caller IDs or colliding across tenants. Opt-in per
	// channel; omitted when a request has no explicit session.
	ForwardSessionHeader bool `json:"forward_session_header,omitempty"`

	// ObserveNewRoutes parks every route this source newly serves in inventory
	// and watches it for model.RouteObservationDays() (source_checks in
	// config.yaml) before it may carry traffic. It is on for sources created from the console.
	ObserveNewRoutes bool `json:"observe_new_routes,omitempty"`

	// Opt-in, exact upstream model IDs only. The relay removes the legacy beta
	// only when neither the original nor outbound request uses system turns.
	ClaudeOmitUnusedSystemBetaModels []string `json:"claude_omit_unused_system_beta_models,omitempty"`
	// Opt-in, exact upstream model IDs only. The relay removes the
	// prompt-caching-scope beta only when no cache_control asks for more than
	// a default ephemeral breakpoint.
	ClaudeOmitUnusedCacheScopeBetaModels []string `json:"claude_omit_unused_cache_scope_beta_models,omitempty"`
	// Opt-in, exact upstream model IDs only. The relay removes context_management
	// and its beta only when every edit keeps all content (clear_thinking, keep "all").
	ClaudeOmitKeepAllContextManagementModels []string `json:"claude_omit_keep_all_context_management_models,omitempty"`
	// Opt-in, exact upstream model IDs only. The relay folds mid-conversation
	// system turns into the user turn they follow (text only) and drops the
	// mid-conversation betas. Conflicts with ClaudeOmitUnusedSystemBetaModels.
	ClaudeFoldSystemTurnsModels []string `json:"claude_fold_system_turns_models,omitempty"`
	// Opt-in, exact upstream model IDs only. The relay drops the
	// thinking-token-count beta, which only changes the response usage breakdown.
	ClaudeOmitThinkingTokenCountBetaModels []string `json:"claude_omit_thinking_token_count_beta_models,omitempty"`
	// Opt-in restriction for Responses-only upstreams that accept one user text string.
	ResponsesSingleUserText bool   `json:"responses_single_user_text,omitempty"`
	ProtocolDialect         string `json:"protocol_dialect,omitempty"`
	AzureResponsesVersion   string `json:"azure_responses_version,omitempty"`
	OpenRouterEnterprise    *bool  `json:"openrouter_enterprise,omitempty"`
	AllowServiceTier        bool   `json:"allow_service_tier,omitempty"`        // 是否允许 service_tier 透传（默认过滤以避免额外计费）
	AllowSpeed              bool   `json:"allow_speed,omitempty"`               // 是否允许 speed 透传（仅 Claude，默认过滤以避免意外切换模式）
	AllowInferenceGeo       bool   `json:"allow_inference_geo,omitempty"`       // 是否允许 inference_geo 透传（仅 Claude，默认过滤以避免地域驻留配置意外透传）
	DisableStore            bool   `json:"disable_store,omitempty"`             // 是否禁用 store 透传（默认允许透传，禁用后可能导致 Codex 无法使用）
	ExplicitStreamRequired  bool   `json:"explicit_stream_required,omitempty"`  // 上游要求 stream 即使为 false 也必须显式发送
	AllowSafetyIdentifier   bool   `json:"allow_safety_identifier,omitempty"`   // 是否允许 safety_identifier 透传（默认过滤以保护用户隐私）
	AllowIncludeObfuscation bool   `json:"allow_include_obfuscation,omitempty"` // 是否允许 stream_options.include_obfuscation 透传（默认过滤以保留混淆保护）
	// OpenRouterFundingFeeBPS overrides the standard credit funding fee. Zero means prepaid at par.
	OpenRouterFundingFeeBPS *int `json:"openrouter_funding_fee_bps,omitempty"`
	// Video upstream shape. VideoFamily picks the driver ("" = decide from
	// the channel type and model name; see internal/relay/channel/video).
	// VideoEnvelope configures the unified-envelope family (aggregators that
	// serve every video model through one task API). The two URL templates are the pre-family Custom-channel
	// form and still work: they map onto an envelope with OpenAI-shaped bodies.
	VideoFamily string `json:"video_family,omitempty"`
	// Opt in only for gateways that deduplicate submissions by Idempotency-Key.
	VideoGatewayCancelPath  string               `json:"video_gateway_cancel_path,omitempty"`
	VideoGatewayIdempotency bool                 `json:"video_gateway_idempotency,omitempty"`
	VideoGatewayLookupPath  string               `json:"video_gateway_lookup_path,omitempty"`
	VideoEnvelope           *VideoEnvelopeConfig `json:"video_envelope,omitempty"`
	VideoStatusURLTemplate  string               `json:"video_status_url_template,omitempty"`
	VideoContentURLTemplate string               `json:"video_content_url_template,omitempty"`
	Capabilities            *ChannelCapabilities `json:"capabilities,omitempty"` // 路由能力声明，nil = 视为全能；详见 ChannelCapabilities
}

// MediaTaskRule selects a tested generation endpoint. A configured
// provider task accepts Prefer: respond-async and a stable Idempotency-Key.
// The status and optional receipt lookup are always same-origin GETs.
type MediaTaskRule struct {
	// Optional exact paths to cumulative USD amounts in the provider's
	// terminal response. A refund is never inferred from task failure.
	DebitUSDPath  string `json:"debit_usd_path,omitempty"`
	RefundUSDPath string `json:"refund_usd_path,omitempty"`
	CancelPath    string `json:"cancel_path,omitempty"`
	Model         string `json:"model"`
	Endpoint      string `json:"endpoint"`
	StatusPath    string `json:"status_path,omitempty"`
	LookupPath    string `json:"lookup_path,omitempty"`
	MaxSeconds    int    `json:"max_seconds,omitempty"`
}

var receiptField = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*(\.[a-zA-Z_][a-zA-Z_0-9]*){0,5}$`)

func ValidReceiptPaths(debit, refund string) bool {
	return len(debit) <= 128 && receiptField.MatchString(debit) && (refund == "" || refund != debit && len(refund) <= 128 && receiptField.MatchString(refund))
}

func ValidMediaTaskPath(path string) bool {
	return strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//") && strings.Count(path, "{id}") == 1 && !strings.ContainsAny(path, "?#\\\r\n") && !strings.Contains(path, "..")
}

// StreamAggregationRule is scoped to one channel. A bridge has its own
// client/upstream pair. Percent is explicit: zero provides an instant off
// switch for new attempts. A shadow rule observes existing streams only.
type StreamAggregationRule struct {
	// CanaryProjectID enrolls one authenticated project even at zero public rollout.
	CanaryProjectID int `json:"canary_project_id,omitempty"`
	// RolloutScope defaults to a stable principal cohort. Request sampling
	// uses the trusted gateway request ID, even on a second dispatch.
	RolloutScope string `json:"rollout_scope,omitempty"`
	ClientModel  string `json:"client_model,omitempty"`
	// RequestUsage explicitly opts compatible Chat streams into provider usage.
	RequestUsage bool   `json:"request_usage,omitempty"`
	Model        string `json:"model,omitempty"`
	// ModelPairs pins each allowed client name to its resolved upstream name.
	ModelPairs         map[string]string `json:"model_pairs,omitempty"`
	Stateless          bool              `json:"stateless,omitempty"`
	Client             string            `json:"client"`
	Upstream           string            `json:"upstream"`
	Dialect            string            `json:"dialect"`
	Features           []string          `json:"features,omitempty"`
	Percent            int               `json:"percent"`
	IncludeUsage       bool              `json:"include_usage,omitempty"`
	Shadow             bool              `json:"shadow,omitempty"`
	MaxRequestBytes    int               `json:"max_request_bytes,omitempty"`
	FirstOutputSeconds int               `json:"first_output_seconds,omitempty"`
	IdleSeconds        int               `json:"idle_seconds,omitempty"`
}

// MaxFirstEventTimeoutSeconds bounds FirstEventTimeoutSeconds. A stream that
// has said nothing for an hour is not starting.
const MaxFirstEventTimeoutSeconds = 3600

// ValidateStreamSettings checks the streamed-attempt timing settings.
func (s ChannelOtherSettings) ValidateStreamSettings() error {
	if s.VideoGatewayLookupPath != "" && (!s.VideoGatewayIdempotency || !ValidMediaTaskPath(s.VideoGatewayLookupPath)) {
		return fmt.Errorf("a video lookup path requires idempotency and a same-origin {id} path")
	}
	if s.VideoGatewayCancelPath != "" && !ValidMediaTaskPath(s.VideoGatewayCancelPath) {
		return fmt.Errorf("invalid video gateway cancellation path")
	}
	for _, r := range s.MediaTasks {
		if (r.DebitUSDPath != "" || r.RefundUSDPath != "") && !ValidReceiptPaths(r.DebitUSDPath, r.RefundUSDPath) {
			return fmt.Errorf("invalid media debit or refund path")
		}
		if r.CancelPath != "" && (r.StatusPath == "" || !ValidMediaTaskPath(r.CancelPath)) {
			return fmt.Errorf("invalid media cancellation path")
		}
		if r.Model == "" || (r.Endpoint != "image" && r.Endpoint != "edit" && r.Endpoint != "audio" && r.Endpoint != "music") || r.MaxSeconds < 0 || r.MaxSeconds > 86400 || r.StatusPath != "" && !ValidMediaTaskPath(r.StatusPath) || r.LookupPath != "" && (r.StatusPath == "" || !ValidMediaTaskPath(r.LookupPath)) {
			return fmt.Errorf("invalid media task model, endpoint or status path")
		}
	}
	for _, r := range s.StreamAggregation {
		if r.RolloutScope != "" && r.RolloutScope != "cohort" && r.RolloutScope != "request" {
			return fmt.Errorf("stream_aggregation rollout_scope must be cohort or request")
		}
		if r.ModelPairs != nil {
			if r.Model != "" || r.ClientModel != "" || len(r.ModelPairs) == 0 {
				return fmt.Errorf("stream_aggregation requires either one model or explicit model_pairs")
			}
			for client, upstream := range r.ModelPairs {
				if client == "" || upstream == "" {
					return fmt.Errorf("stream_aggregation model pairs require both names")
				}
			}
		} else if r.Model == "" {
			return fmt.Errorf("stream_aggregation requires a model")
		}
		if r.CanaryProjectID < 0 || r.RequestUsage && (!r.Shadow || r.Upstream != "openai_chat") || r.Client == "" || r.Upstream == "" || r.Dialect == "" || r.Percent < 0 || r.Percent > 100 || r.MaxRequestBytes < 0 || r.FirstOutputSeconds < 0 || r.FirstOutputSeconds > MaxFirstEventTimeoutSeconds || r.IdleSeconds < 0 || r.IdleSeconds > MaxFirstEventTimeoutSeconds {
			return fmt.Errorf("invalid stream_aggregation scope, percentage or limits")
		}
	}
	if s.FirstEventTimeoutSeconds < 0 || s.FirstEventTimeoutSeconds > MaxFirstEventTimeoutSeconds {
		return fmt.Errorf("first_event_timeout_seconds must be between 0 and %d", MaxFirstEventTimeoutSeconds)
	}
	return nil
}

var claudeCompatModelID = regexp.MustCompile(`^claude-[a-zA-Z0-9][a-zA-Z0-9._:-]*$`)

// ClaudeCompatibilityConfigError names the model list that failed validation.
type ClaudeCompatibilityConfigError struct {
	Field  string
	Reason string
}

func (e *ClaudeCompatibilityConfigError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("%s %s", e.Field, e.Reason)
	}
	return fmt.Sprintf("%s requires unique, exact Claude model IDs (no wildcards)", e.Field)
}

func (s ChannelOtherSettings) ValidateClaudeCompatibility() error {
	for _, list := range []struct {
		field  string
		models []string
	}{
		{"claude_omit_unused_system_beta_models", s.ClaudeOmitUnusedSystemBetaModels},
		{"claude_omit_unused_cache_scope_beta_models", s.ClaudeOmitUnusedCacheScopeBetaModels},
		{"claude_omit_keep_all_context_management_models", s.ClaudeOmitKeepAllContextManagementModels},
		{"claude_fold_system_turns_models", s.ClaudeFoldSystemTurnsModels},
		{"claude_omit_thinking_token_count_beta_models", s.ClaudeOmitThinkingTokenCountBetaModels},
	} {
		seen := make(map[string]bool)
		for _, model := range list.models {
			if len(model) > 200 || !claudeCompatModelID.MatchString(model) || seen[model] {
				return &ClaudeCompatibilityConfigError{Field: list.field}
			}
			seen[model] = true
		}
	}
	// The unused-system action refuses a body with system turns before fold
	// could rewrite it, so one model cannot carry both.
	for _, model := range s.ClaudeFoldSystemTurnsModels {
		for _, other := range s.ClaudeOmitUnusedSystemBetaModels {
			if model == other {
				return &ClaudeCompatibilityConfigError{Field: "claude_fold_system_turns_models",
					Reason: "cannot share a model with claude_omit_unused_system_beta_models"}
			}
		}
	}
	return nil
}

// ChannelCapabilities is the structured declaration of what a channel can
// actually serve, consumed by the router to filter and prefer candidates
// before scoring. All fields are optional — a Channel with no Capabilities
// set (the default for every channel that existed before this field was
// introduced) is treated as "no declared restrictions / fully capable",
// preserving baseline behaviour. Operators progressively fill these in
// per channel via the admin console or SQL.
//
// Field semantics:
//
//   - Numeric limits (ContextWindow, MaxOutputTokens, RPMLimit, TPMLimit,
//     MaxParallel) use 0 = "unknown / no limit". Routing filters interpret
//     0 as "do not filter on this dimension".
//   - SupportsX flags use *bool because the difference between "nobody
//     told us" (nil → assume yes, retry-safe) and "explicitly false"
//     (skip this channel) matters for routing decisions. We never
//     compare against bare false.
//   - PreferredFor is a free-form list of capability tags the operator
//     wants this channel to be the preferred destination for. The
//     router chooses a matching compatible channel before applying the
//     normal priority/weight policy. Suggested vocabulary: "code", "math",
//     "long_context", "vision", "multi_image", "tools", "cheap_short",
//     "audio", "creative". Unknown tags are silently ignored.
type ChannelCapabilities struct {
	ContextWindow           int      `json:"context_window,omitempty"`            // 0 = unknown / unlimited; e.g. 8192, 32768, 128000, 1000000
	MaxOutputTokens         int      `json:"max_output_tokens,omitempty"`         // 0 = unknown
	SupportsChatCompletions *bool    `json:"supports_chat_completions,omitempty"` // nil → use dialect baseline; *false → endpoint unavailable
	SupportsResponses       *bool    `json:"supports_responses,omitempty"`        // nil → use dialect baseline; *false → endpoint unavailable
	SupportsTools           *bool    `json:"supports_tools,omitempty"`            // nil → assume yes (compat); *false → skip for tool-using requests
	SupportsVision          *bool    `json:"supports_vision,omitempty"`           // nil → assume yes (compat)
	SupportsAudio           *bool    `json:"supports_audio,omitempty"`            // nil → assume yes (compat)
	SupportsJSONSchema      *bool    `json:"supports_json_schema,omitempty"`      // nil → use the model catalog; *false → the channel takes no response_format json_schema (a degradation rule may stand in; textgen/degrade.go)
	RPMLimit                int      `json:"rpm_limit,omitempty"`                 // 0 = unlimited
	TPMLimit                int      `json:"tpm_limit,omitempty"`                 // 0 = unlimited
	MaxParallel             int      `json:"max_parallel,omitempty"`              // 0 = unlimited in-flight
	PreferredFor            []string `json:"preferred_for,omitempty"`             // capability tags this channel is the preferred destination for
}

// HasJSONSchema reports whether the channel may be sent a JSON-schema
// response format. nil means "the catalog decides"; only an explicit false
// denies it.
func (c *ChannelCapabilities) HasJSONSchema() bool {
	return c == nil || c.SupportsJSONSchema == nil || *c.SupportsJSONSchema
}

func (c *ChannelCapabilities) HasChatCompletionsEndpoint() bool {
	return c == nil || c.SupportsChatCompletions == nil || *c.SupportsChatCompletions
}

func (c *ChannelCapabilities) HasResponsesEndpoint() bool {
	return c == nil || c.SupportsResponses == nil || *c.SupportsResponses
}

// HasTools reports whether the channel supports function/tool calling.
// nil receiver or nil flag both mean "yes, assume so" — the caller is
// asking "can I route a tool-using request here?" and the safe default
// (matches behaviour for every channel that existed before this struct
// was added) is to allow it.
func (c *ChannelCapabilities) HasTools() bool {
	if c == nil || c.SupportsTools == nil {
		return true
	}
	return *c.SupportsTools
}

// HasVision reports whether the channel can accept image inputs.
func (c *ChannelCapabilities) HasVision() bool {
	if c == nil || c.SupportsVision == nil {
		return true
	}
	return *c.SupportsVision
}

// HasAudio reports whether the channel can accept audio inputs.
func (c *ChannelCapabilities) HasAudio() bool {
	if c == nil || c.SupportsAudio == nil {
		return true
	}
	return *c.SupportsAudio
}

// FitsContext reports whether a request with the given prompt-token count
// is small enough for this channel's declared context window. Returns
// true when no window is declared (0) — preserves the legacy "no limits"
// behaviour for un-configured channels.
func (c *ChannelCapabilities) FitsContext(promptTokens int) bool {
	if c == nil || c.ContextWindow <= 0 {
		return true
	}
	return promptTokens <= c.ContextWindow
}

// PrefersIntent reports whether the channel was tagged as preferred for
// the given intent (typically produced by the router from request
// features). Returns false on nil / empty list — preferred_for is purely
// a positive boost, never a negative filter.
func (c *ChannelCapabilities) PrefersIntent(intent string) bool {
	if c == nil || len(c.PreferredFor) == 0 || intent == "" {
		return false
	}
	for _, tag := range c.PreferredFor {
		if tag == intent {
			return true
		}
	}
	return false
}

func (s *ChannelOtherSettings) IsOpenRouterEnterprise() bool {
	if s == nil || s.OpenRouterEnterprise == nil {
		return false
	}
	return *s.OpenRouterEnterprise
}

// GetCapabilities returns the embedded ChannelCapabilities, or nil if the
// channel has not declared any. Callers should always go through this
// rather than dereferencing the field directly so future changes (e.g.
// caching, default lookups) stay in one place.
func (s *ChannelOtherSettings) GetCapabilities() *ChannelCapabilities {
	if s == nil {
		return nil
	}
	return s.Capabilities
}

const (
	QuotaSourceStatusURL      = "status_url"
	QuotaSourceResponseHeader = "response_header"
	QuotaSourceBudgetWindow   = "budget_window"
)

// Pool tiers are ordered from highest priority to lowest. Limits are
// cumulative watermarks against current shared capacity, in percent.
type PoolTier struct {
	Models []string `json:"models"`
	Flight float64  `json:"flight"`
	RPM    float64  `json:"rpm"`
}

// A trial may change watermarks and loans, never model eligibility or hard limits.
type PoolTrial struct {
	Percent int        `json:"percent"`
	Borrow  bool       `json:"borrow"`
	Flight  [4]float64 `json:"flight"`
	RPM     [4]float64 `json:"rpm"`
}

type PoolPolicy struct {
	Revision      uint64          `json:"revision,omitempty"`
	Previous      json.RawMessage `json:"previous,omitempty"`
	Trial         *PoolTrial      `json:"trial,omitempty"`
	AgentOnlyPool bool            `json:"agent_only_pool,omitempty"`
	Enabled       bool            `json:"enabled"`
	Borrow        bool            `json:"borrow"`
	Tiers         [4]PoolTier     `json:"tiers"`
}

func (p *PoolPolicy) Rank(name string) int {
	if p != nil && p.Enabled && name != "" {
		for i, t := range p.Tiers {
			for _, m := range t.Models {
				if m == name {
					return i + 1
				}
			}
		}
	}
	return 0
}

type QuotaPacingConfig struct {
	Pool                  *PoolPolicy `json:"pool,omitempty"`
	Enabled               bool        `json:"enabled,omitempty"`
	Source                string      `json:"source,omitempty"`
	SyncUpstreamLimits    bool        `json:"sync_upstream_limits,omitempty"`
	StatusURL             string      `json:"status_url,omitempty"`
	StatusToken           string      `json:"status_token,omitempty"`
	StatusTokenConfigured bool        `json:"status_token_configured,omitempty"`
	ClearStatusToken      bool        `json:"clear_status_token,omitempty"`
	PollIntervalSeconds   int         `json:"poll_interval_seconds,omitempty"`
	HeaderUsedPercent     string      `json:"header_used_percent,omitempty"`
	HeaderResetAt         string      `json:"header_reset_at,omitempty"`
	BudgetWindowDays      int         `json:"budget_window_days,omitempty"`
	BudgetLimitUSD        float64     `json:"budget_limit_usd,omitempty"`
	PacedThresholdPct     int         `json:"paced_threshold_pct,omitempty"`
	TrickleThresholdPct   int         `json:"trickle_threshold_pct,omitempty"`
	PausedThresholdPct    int         `json:"paused_threshold_pct,omitempty"`
	RecoveryBufferPct     int         `json:"recovery_buffer_pct,omitempty"`
	PacedSharePct         int         `json:"paced_share_pct,omitempty"`
	PacedRatePct          int         `json:"paced_rate_pct,omitempty"`
	TrickleSharePct       int         `json:"trickle_share_pct,omitempty"`
	TrickleMaxInFlight    int         `json:"trickle_max_in_flight,omitempty"`
	TrickleMaxRPM         int         `json:"trickle_max_rpm,omitempty"`
	TrickleMinIntervalSec int         `json:"trickle_min_interval_sec,omitempty"`
	TrickleTPMScalePct    int         `json:"trickle_tpm_scale_pct,omitempty"`
	SkipWhenThrottled     bool        `json:"skip_when_throttled,omitempty"`

	recoveryBufferSet  bool
	trickleIntervalSet bool
}

func (c *QuotaPacingConfig) UnmarshalJSON(raw []byte) error {
	type config QuotaPacingConfig
	value := struct {
		*config
		RecoveryBuffer  *int `json:"recovery_buffer_pct"`
		TrickleInterval *int `json:"trickle_min_interval_sec"`
	}{config: (*config)(c)}
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	c.recoveryBufferSet = value.RecoveryBuffer != nil
	c.trickleIntervalSet = value.TrickleInterval != nil
	if c.trickleIntervalSet {
		c.TrickleMinIntervalSec = *value.TrickleInterval
	}
	if c.recoveryBufferSet {
		c.RecoveryBufferPct = *value.RecoveryBuffer
	}
	return nil
}

func (c QuotaPacingConfig) MarshalJSON() ([]byte, error) {
	type config QuotaPacingConfig
	value := struct {
		config
		RecoveryBuffer  *int `json:"recovery_buffer_pct,omitempty"`
		TrickleInterval *int `json:"trickle_min_interval_sec,omitempty"`
	}{config: config(c)}
	if c.recoveryBufferSet || c.RecoveryBufferPct != 0 {
		value.RecoveryBuffer = &c.RecoveryBufferPct
	}
	if c.trickleIntervalSet || c.TrickleMinIntervalSec != 0 {
		value.TrickleInterval = &c.TrickleMinIntervalSec
	}
	return json.Marshal(value)
}

func (c QuotaPacingConfig) WithDefaults() QuotaPacingConfig {
	for _, pair := range []struct {
		value    *int
		fallback int
	}{
		{&c.PollIntervalSeconds, 30},
		{&c.BudgetWindowDays, 7},
		{&c.PacedThresholdPct, 60}, {&c.TrickleThresholdPct, 90}, {&c.PausedThresholdPct, 99},
		{&c.PacedSharePct, 15}, {&c.PacedRatePct, 50}, {&c.TrickleSharePct, 3},
		{&c.TrickleMaxInFlight, 1}, {&c.TrickleMaxRPM, 3},
		{&c.TrickleTPMScalePct, 20},
	} {
		if *pair.value == 0 {
			*pair.value = pair.fallback
		}
	}
	if c.RecoveryBufferPct == 0 && !c.recoveryBufferSet {
		c.RecoveryBufferPct = 5
	}
	if c.TrickleMinIntervalSec == 0 && !c.trickleIntervalSet {
		c.TrickleMinIntervalSec = 20
	}
	if c.Source == "" {
		c.Source = QuotaSourceStatusURL
	}
	if c.HeaderUsedPercent == "" {
		c.HeaderUsedPercent = "X-Quota-Used-Percent"
	}
	if c.HeaderResetAt == "" {
		c.HeaderResetAt = "X-Quota-Reset-At"
	}
	return c
}

func (c QuotaPacingConfig) Validate() error {
	if !c.Enabled {
		return nil
	}
	c = c.WithDefaults()
	if p := c.Pool; p != nil && p.Enabled {
		if c.Source != QuotaSourceStatusURL || !c.SyncUpstreamLimits {
			return fmt.Errorf("pool requires synchronized limits")
		}
		if trial := p.Trial; trial != nil {
			switch trial.Percent {
			case 0, 1, 5, 25, 100:
			default:
				return fmt.Errorf("invalid pool rollout stage")
			}
			for i, f := range trial.Flight {
				r := trial.RPM[i]
				if f < 1 || r < 1 || i == 0 && (f != 100 || r != 100) || i > 0 && (f > trial.Flight[i-1] || r > trial.RPM[i-1]) {
					return fmt.Errorf("invalid trial watermarks")
				}
			}
		}
		seen := map[string]bool{}
		f, r := 100.0, 100.0
		for i, t := range p.Tiers {
			if t.Flight < 1 || t.RPM < 1 || t.Flight > f || t.RPM > r || i == 0 && (t.Flight != 100 || t.RPM != 100) {
				return fmt.Errorf("invalid pool watermarks")
			}
			f, r = t.Flight, t.RPM
			for _, m := range t.Models {
				if strings.TrimSpace(m) != m || m == "" || len(m) > 128 || seen[m] || len(seen) >= 128 {
					return fmt.Errorf("invalid or duplicate pool model")
				}
				seen[m] = true
			}
		}
		if len(seen) == 0 {
			return fmt.Errorf("pool needs at least one model")
		}
	}
	if c.PacedThresholdPct <= 0 || c.PacedThresholdPct >= c.TrickleThresholdPct ||
		c.TrickleThresholdPct >= c.PausedThresholdPct || c.PausedThresholdPct > 100 {
		return fmt.Errorf("quota pacing thresholds must increase from above 0 to at most 100")
	}
	if c.RecoveryBufferPct < 0 || c.RecoveryBufferPct > 25 {
		return fmt.Errorf("recovery_buffer_pct must be between 0 and 25")
	}
	if c.PollIntervalSeconds < 10 || c.PollIntervalSeconds > 300 {
		return fmt.Errorf("poll_interval_seconds must be between 10 and 300")
	}
	if c.BudgetWindowDays < 1 || c.BudgetWindowDays > 90 {
		return fmt.Errorf("budget_window_days must be between 1 and 90")
	}
	for _, pct := range []int{c.PacedSharePct, c.PacedRatePct, c.TrickleSharePct, c.TrickleTPMScalePct} {
		if pct < 1 || pct > 100 {
			return fmt.Errorf("quota pacing shares and rates must be between 1 and 100")
		}
	}
	if c.TrickleMaxInFlight < 0 || c.TrickleMaxRPM < 0 || c.TrickleMinIntervalSec < 0 ||
		int64(c.TrickleMinIntervalSec) > math.MaxInt64/int64(time.Second) {
		return fmt.Errorf("invalid quota pacing trickle limit")
	}
	switch c.Source {
	case QuotaSourceStatusURL:
		u, err := url.Parse(c.StatusURL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("quota pacing requires an HTTP or HTTPS status_url")
		}
	case QuotaSourceResponseHeader:
	case QuotaSourceBudgetWindow:
		if c.BudgetLimitUSD <= 0 || math.IsInf(c.BudgetLimitUSD, 0) || math.IsNaN(c.BudgetLimitUSD) {
			return fmt.Errorf("budget_limit_usd must be positive and finite")
		}
	default:
		return fmt.Errorf("unsupported quota pacing source")
	}
	return nil
}
