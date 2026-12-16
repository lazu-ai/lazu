package service

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/types"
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
