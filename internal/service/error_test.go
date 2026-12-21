package service

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/types"
	"github.com/lazu-ai/lazu/internal/usage"
	"net/http/httptest"
)

func TestRelayErrorHandlerPreservesMappedCodeForOpenAIError(t *testing.T) {
	resp := &http.Response{
		StatusCode: http.StatusTooManyRequests,
		Body: io.NopCloser(strings.NewReader(`{
			"error": {
				"message": "rate limit exceeded",
				"type": "rate_limit_error",
				"code": null
			}
		}`)),
	}

	// nil *gin.Context exercises the fallback path (channel type=0 → MapDefault).
	err := RelayErrorHandler(nil, resp, false)
	if err == nil {
		t.Fatal("expected relay error")
	}
	if got := err.GetErrorCode(); got != types.ErrorCodeUpstreamRateLimited {
		t.Fatalf("error code=%q want %q", got, types.ErrorCodeUpstreamRateLimited)
	}
	openAIError := err.ToOpenAIError()
	if got := fmt.Sprint(openAIError.Code); got != string(types.ErrorCodeUpstreamRateLimited) {
		t.Fatalf("openai error code=%v want %q", got, types.ErrorCodeUpstreamRateLimited)
	}
	if got := openAIError.Type; got != types.ErrorTypeRateLimit {
		t.Fatalf("openai error type=%q want %q", got, types.ErrorTypeRateLimit)
	}
}

func TestRejectionRequiresAnUnambiguousEnvelope(t *testing.T) {
	const limit = `{"error":{"type":"rate_limit_error","message":"busy","code":null,"param":null}}`
	for _, tc := range []struct {
		name            string
		status          int
		raw, feature    string
		rejected, usage bool
	}{
		{"capacity", 429, limit, "", true, false},
		{"in-band", 200, `{"type":"error","error":{"code":"server_is_overloaded"}}`, "", true, false},
		{"responses", 200, `{"type":"response.failed","response":{"error":{"type":"server_error","code":"server_is_overloaded"}}}`, "", true, false},
		{"responses sequence", 200, `{"type":"response.failed","sequence_number":1,"response":{"error":{"code":"overloaded_error"}}}`, "", true, false},
		{"responses usage", 200, `{"type":"response.failed","response":{"error":{"code":"overloaded_error"},"usage":{"output_tokens":8000}}}`, "", false, true},
		{"responses output", 200, `{"type":"response.failed","response":{"error":{"code":"overloaded_error"},"output":[{"content":"partial"}]}}`, "", false, false},
		{"extra event field", 200, `{"type":"response.failed","response":{"error":{"code":"overloaded_error"}},"output_text":"partial"}`, "", false, false},
		{"duplicate event field", 200, `{"type":"response.failed","response":{"error":{"code":"overloaded_error"}},"response":{"usage":{}}}`, "", false, false},
		{"invalid sequence", 200, `{"type":"response.failed","sequence_number":{"output":"partial"},"response":{"error":{"code":"overloaded_error"}}}`, "", false, false},
		{"wrapper on HTTP error", 503, `{"type":"response.failed","response":{"error":{"code":"overloaded_error"}}}`, "", false, false},
		{"bad credential", 401, `{"error":{"code":"invalid_api_key"}}`, "", true, false},
		{"feature", 400, `{"error":{"code":"thinking_signature_invalid"}}`, "reasoning.encrypted_content", true, false},
		{"feature with output", 400, `{"error":{"code":"thinking_signature_invalid"},"output":[]}`, "reasoning.encrypted_content", false, false},
		{"nested usage", 200, `{"error":{"code":"overloaded_error","usage":{"output_tokens":0}}}`, "", false, true},
		{"duplicate key", 503, `{"error":{"code":"overloaded_error","code":"internal_error"}}`, "", false, false},
		{"unknown shape", 429, `{"error":{"code":"rate_limit_exceeded","details":{"tool_calls":[]}}}`, "", false, false},
		{"conflicting type", 429, `{"type":"response.completed","error":{"code":"rate_limit_exceeded"}}`, "", false, false},
		{"trailing bytes", 429, limit + "{}", "", false, false},
		{"oversized", 429, limit + strings.Repeat(" ", maxUpstreamErrorBytes), "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var d relaycommon.Dispatch
			ObserveUpstreamRejection(&d, tc.status, tc.raw, tc.feature)
			if d.Rejected != tc.rejected || d.HasUsage != tc.usage {
				t.Fatalf("rejected=%v usage=%v", d.Rejected, d.HasUsage)
			}
		})
	}
	for _, d := range []relaycommon.Dispatch{{Generated: true}, {HasUsage: true}} {
		ObserveUpstreamRejection(&d, http.StatusTooManyRequests, limit, "")
		if d.Rejected {
			t.Fatal("prior execution evidence ignored")
		}
	}
}

func TestOpenRouterLimitEvidence(t *testing.T) {
	const body = `{"error":{"message":"Provider returned error","code":429,"metadata":{"provider_name":"Alpha","error_type":"rate_limit_exceeded"}}}`
	const legacy = `{"error":{"message":"Provider returned error","code":429,"metadata":{"provider_name":"Alpha","raw":"lab/text is temporarily rate-limited upstream. Please retry shortly.","is_byok":false}},"user_id":"sample"}`
	for _, raw := range []string{body, legacy} {
		if !openRouterLimit(raw, "alpha", "lab/text") {
			t.Fatal("valid refusal missed")
		}
		if openRouterLimit(raw, "beta", "lab/text") {
			t.Fatal("wrong provider")
		}
	}
	for _, invalid := range []string{
		strings.Replace(body, "429", "402", 1),
		strings.Replace(body, `"code":429`, `"code":429,"code":429`, 1),
		strings.Replace(body, `"metadata":`, `"usage":{},"metadata":`, 1),
		strings.Replace(body, `"provider_name":`, `"raw":"partial","provider_name":`, 1),
		strings.Replace(body, `"error_type":`, `"is_byok":true,"error_type":`, 1),
		strings.Replace(body, `"error":`, `"id":"gen-123","error":`, 1),
		strings.Replace(body, `"error":`, `"choices":[],"error":`, 1),
		strings.Replace(body, `"error":`, `"cost":0,"error":`, 1),
		strings.Replace(body, `"error_type":`, `"provider_name":"Beta","error_type":`, 1),
		strings.Replace(body, `,"error_type":"rate_limit_exceeded"`, "", 1),
		strings.Replace(legacy, "lab/text", "lab/other", 1), body + "{}",
	} {
		if openRouterLimit(invalid, "alpha", "lab/text") {
			t.Fatalf("accepted %s", invalid)
		}
	}
}

func TestOpenRouterLimitRequiresBoundAttempt(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	capture := usage.NewOpenRouterCapture(1, 0)
	common.SetContextKey(c, constant.ContextKeyOpenRouterReceipt, capture)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "stable")
	params := map[string]any{"provider": map[string]any{"only": []any{"alpha"}, "order": []any{"alpha"}, "allow_fallbacks": false}}
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, params)
	raw := `{"error":{"code":429,"message":"Rate limited","metadata":{"error_type":"rate_limit_exceeded","provider_name":"Alpha"}}}`
	d := relaycommon.Dispatch{ChannelID: 1, Model: "lab/text", ReplaySafe: true, Sequence: 1, HTTPStatus: 429, Protocol: "openai_chat", Dialect: "openrouter", Received: "application/json", CostState: "unknown"}
	if !confirmedOpenRouterLimit(c, &d, raw) {
		t.Fatal("valid refusal")
	}
	for _, change := range []func(*relaycommon.Dispatch){
		func(x *relaycommon.Dispatch) { x.HTTPStatus = 200 },
		func(x *relaycommon.Dispatch) { x.ChannelID = 2 },
		func(x *relaycommon.Dispatch) { x.HasUsage = true },
		func(x *relaycommon.Dispatch) { x.Generated = true },
		func(x *relaycommon.Dispatch) { x.DebitUSD = new(float64) },
		func(x *relaycommon.Dispatch) { x.GenerationID = "gen-a" },
		func(x *relaycommon.Dispatch) { x.ReceiptConfirmed = true },
		func(x *relaycommon.Dispatch) { x.Sequence = 2 },
		func(x *relaycommon.Dispatch) { x.Dialect = "openai" },
		func(x *relaycommon.Dispatch) { x.ReplaySafe = false },
	} {
		other := d
		change(&other)
		if confirmedOpenRouterLimit(c, &other, raw) {
			t.Fatalf("accepted %+v", other)
		}
	}
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "agent")
	if confirmedOpenRouterLimit(c, &d, raw) {
		t.Fatal("agent")
	}
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "stable")
	params["provider"].(map[string]any)["allow_fallbacks"] = true
	if confirmedOpenRouterLimit(c, &d, raw) {
		t.Fatal("unpinned")
	}
	params["provider"].(map[string]any)["allow_fallbacks"] = false
	capture.ObserveFailure(`{"id":"gen-123"}`, "")
	if confirmedOpenRouterLimit(c, &d, raw) {
		t.Fatal("generation evidence")
	}
}

func TestPinnedCapacityRefusalOnIntermediateResponse(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "stable")
	common.SetContextKey(c, constant.ContextKeyOpenRouterReceipt, usage.NewOpenRouterCapture(2, 0))
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, map[string]any{"provider": map[string]any{"order": []any{"example-cloud/global"}, "only": []any{"example-cloud/global"}, "allow_fallbacks": false}})
	raw := `{"error":{"code":429,"message":"busy","metadata":{"error_type":"rate_limit_exceeded","provider_name":"Example Cloud"}}}`
	d := relaycommon.Dispatch{Sequence: 2, ChannelID: 2, ReplaySafe: true, HTTPStatus: 429, Model: "lab/text", Dialect: "openrouter", Protocol: "openai_responses", Received: "application/json", CostState: "unknown", ContinueFailover: true}
	if !confirmedOpenRouterLimit(c, &d, raw) {
		t.Fatal("expected pinned refusal")
	}
	for _, change := range []func(*relaycommon.Dispatch){
		func(d *relaycommon.Dispatch) { d.ContinueFailover = false },
		func(d *relaycommon.Dispatch) { d.Sequence = 4 },
		func(d *relaycommon.Dispatch) { d.Generated = true },
		func(d *relaycommon.Dispatch) { d.HasUsage = true },
		func(d *relaycommon.Dispatch) { d.Canceled = true },
		func(d *relaycommon.Dispatch) { d.CostUSD = new(float64) },
	} {
		other := d
		change(&other)
		if confirmedOpenRouterLimit(c, &other, raw) {
			t.Fatal("unsafe refusal")
		}
	}
}
func TestOverloadEventEvidence(t *testing.T) {
	const raw = `{"type":"error","sequence_number":3,"error":{"code":"server_is_overloaded","type":"service_unavailable_error","message":"busy","param":null,"headers":{"retry-after":"60","retry-after-ms":"60000"}}}`
	for _, status := range []int{502, 503, 200, 429} {
		var d relaycommon.Dispatch
		ObserveUpstreamRejection(&d, status, raw, "")
		if d.Rejected != (status == 502 || status == 503) {
			t.Fatalf("status %d: %+v", status, d)
		}
	}
	for _, pair := range [][2]string{
		{"3,", "-1,"}, {"3,", "3,\"sequence_number\":3,"}, {"3,", "3,\"usage\":{},"}, {"retry-after-ms", "Retry-After"}, {"retry-after-ms", "cost"}, {"60000", "unknown"}, {"service_unavailable_error", "other"}, {"server_is_overloaded", "other"},
	} {
		var d relaycommon.Dispatch
		ObserveUpstreamRejection(&d, 503, strings.Replace(raw, pair[0], pair[1], 1), "")
		if d.Rejected {
			t.Errorf("unsafe: %v", pair)
		}
	}
}

func TestProviderSharedLimitHints(t *testing.T) {
	const raw = `{"error":{"code":429,"message":"busy","metadata":{"provider_name":"Alpha","is_byok":false,"limit_source":"upstream_provider_shared_pool","remedy_hint":"wait","display_hint":"later","raw":"lab/text is temporarily rate-limited upstream. Please retry shortly, or add your own provider key to use your own limits: https://openrouter.ai/workspaces/default/byok"}}}`
	if !openRouterLimit(raw, "alpha", "lab/text") {
		t.Fatal("missed provider limit")
	}
	withCode := strings.Replace(raw, `"provider_name"`, `"provider_error_code":"rate_limit_exceeded","provider_name"`, 1)
	if !openRouterLimit(withCode, "alpha", "lab/text") {
		t.Fatal("missed upstream pool refusal with provider error code")
	}
	for _, extra := range []string{
		`"provider_error_code":"rate_limit_exceeded"`,
		`"provider_code":"insufficient_quota"`,
		`"provider_code":{"code":429}`,
		`"provider_code":null`,
	} {
		if openRouterLimit(strings.Replace(withCode, `"provider_name"`, extra+`,"provider_name"`, 1), "alpha", "lab/text") {
			t.Fatalf("accepted duplicate or conflicting evidence %s", extra)
		}
	}
	for _, pair := range [][2]string{
		{"upstream_provider_shared_pool", "platform"}, {"display_hint", "remedy_hint"}, {"display_hint", "usage"}, {`"later"`, `{"id":"gen-1"}`}, {"lab/text", "other"}, {"false", "true"}, {"Alpha", "Beta"}, {"byok", "invalid"},
	} {
		if openRouterLimit(strings.Replace(raw, pair[0], pair[1], 1), "alpha", "lab/text") {
			t.Errorf("unsafe %v", pair)
		}
	}
}

func TestOpenRouterUnavailable(t *testing.T) {
	const raw = `{"error":{"message":"No allowed providers are available for the selected model. Providers serving lab/text: beta","code":404,"metadata":{"requested_providers":["alpha/fp8"],"available_providers":["beta"],"failed_routing_step":"Filter by Allowed Providers","routing_funnel":[{"step":"Initial Endpoints","endpoint_count":1,"reason":"filtered"}]}}}`
	if !openRouterUnavailable(raw, "alpha/fp8") || openRouterUnavailable(raw, "alpha") || openRouterUnavailable(raw, "beta/fp8") {
		t.Fatal("endpoint binding")
	}
	for _, pair := range [][2]string{
		{`"error":`, `"usage":{},"error":`},
		{`"code":404`, `"code":404,"code":404`},
		{`"metadata":`, `"id":"gen-1","metadata":`},
		{`"requested_providers":`, `"provider_name":"beta","requested_providers":`},
		{`["alpha/fp8"]`, `["alpha/fp8","beta"]`},
		{`["beta"]`, `["alpha/fp8"]`},
		{"Filter by Allowed Providers", "Filter by Image Support"},
		{"No allowed providers", "Unknown model"},
		{`"step":`, `"usage":{},"step":`},
	} {
		if openRouterUnavailable(strings.Replace(raw, pair[0], pair[1], 1), "alpha/fp8") {
			t.Errorf("accepted %s", pair[1])
		}
	}
}
