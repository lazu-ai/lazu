package service

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/relay/errmap"
	"github.com/lazu-ai/lazu/internal/types"
	"github.com/lazu-ai/lazu/internal/usage"
	"github.com/tidwall/gjson"

	"github.com/gin-gonic/gin"
)

// Only the specific pre-execution group refusal is conclusive. A generic
// system_error, including one inside a successful stream, is ambiguous.
var groupCapacityMessage = regexp.MustCompile(`^当前分组上游负载已饱和，请稍后再试( [(]request id: [a-zA-Z0-9_-]{1,128}[)])?$`)

// ObserveUpstreamRejection is shared by HTTP failures and in-band errors.
// Only the original provider envelope can establish a rejection. An error
// extracted by a codec may have lost output, usage or tool evidence.
func ObserveUpstreamRejection(d *relaycommon.Dispatch, status int, raw, feature string) {
	if d == nil || d.HasUsage || d.Generated || len(raw) > maxUpstreamErrorBytes || !utf8.ValidString(raw) || !gjson.Valid(raw) {
		return
	}
	obj := gjson.Parse(raw)
	if status == http.StatusOK && obj.Get("type").Str == "response.failed" {
		// Responses wraps the provider error in a terminal event. Validate
		// the wrapper before unwrapping so neither layer can hide output.
		fields, err := textgen.RetainTopLevelFields([]byte(raw))
		if err != nil {
			return
		}
		if seq, ok := fields["sequence_number"]; ok {
			if _, err := strconv.ParseUint(string(seq), 10, 64); err != nil {
				return
			}
			delete(fields, "sequence_number")
		}
		if len(fields) != 2 || fields["type"] == nil || fields["response"] == nil {
			return
		}
		obj = gjson.ParseBytes(fields["response"])
	}
	// Some gateways forward an error event as the HTTP rejection body.
	// Never extend this exception to a 200 stream that may have started.
	overload := (status == http.StatusBadGateway || status == http.StatusServiceUnavailable) &&
		obj.Get("error.code").Str == "server_is_overloaded" && obj.Get("error.type").Str == "service_unavailable_error"
	// The same saturation refusal puts api_limit in either type or
	// error.code. Accept only those exact envelopes, without extra fields,
	// duplicate keys, usage or output.
	if status == http.StatusTooManyRequests && obj.Get("error.type").Str == "system_error" && groupCapacityMessage.MatchString(obj.Get("error.message").Str) {
		outer, outerErr := textgen.RetainTopLevelFields([]byte(raw))
		inner, innerErr := textgen.RetainTopLevelFields(outer["error"])
		topLevel := len(outer) == 2 && len(inner) == 2 && obj.Get("type").Str == "api_limit"
		nested := len(outer) == 1 && len(inner) == 3 && obj.Get("error.code").Str == "api_limit"
		if outerErr == nil && innerErr == nil && (topLevel || nested) {
			d.Rejected = true
			return
		}
	}
	if !rejectionFields(obj, false, overload) {
		// Retain observed usage even though a conflicting error cannot
		// establish whether the provider billed the attempt.
		for _, path := range []string{"usage", "usageMetadata", "message.usage", "response.usage", "error.usage"} {
			if obj.Get(path).IsObject() {
				d.HasUsage = true
				break
			}
		}
		return
	}
	tag := obj.Get("error.code").String()
	switch status {
	case http.StatusBadRequest:
		d.Rejected = feature != ""
	case http.StatusUnauthorized, http.StatusForbidden:
		d.Rejected = tag == "invalid_api_key" || tag == "authentication_error" || tag == "permission_denied"
	case http.StatusOK, http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable:
		if tag == "" {
			tag = obj.Get("error.type").String()
		}
		if tag == "" && status == http.StatusOK && obj.Get("type").String() == "error" {
			tag = obj.Get("code").String()
		}
		switch tag {
		case "rate_limit_exceeded", "rate_limit_error", "insufficient_quota", "upstream_overloaded", "server_is_overloaded", "overloaded_error":
			d.Rejected = true
		}
	}
}

// Restrict automatic replay to known error fields. Extra fields, duplicate
// keys or an unexpected structure leave execution and cost unconfirmed.
func rejectionFields(obj gjson.Result, nested, overload bool) bool {
	if !obj.IsObject() {
		return false
	}
	seen := make(map[string]bool)
	valid := true
	obj.ForEach(func(key, value gjson.Result) bool {
		name := key.String()
		if seen[name] {
			valid = false
			return false
		}
		seen[name] = true
		switch name {
		case "error":
			valid = !nested && (value.Type == gjson.String || rejectionFields(value, true, overload))
		case "type":
			valid = value.Type == gjson.Null || value.Type == gjson.String && (nested || value.Str == "error")
		case "code":
			valid = value.Type == gjson.String || value.Type == gjson.Null || value.Type == gjson.Number
		case "sequence_number":
			_, err := strconv.ParseUint(value.Raw, 10, 64)
			valid = overload && !nested && err == nil
		case "headers":
			valid = overload && nested && retryHeaders(value)
		case "message", "param", "field", "request_id":
			valid = value.Type == gjson.String || value.Type == gjson.Null
		default:
			valid = false
		}
		return valid
	})
	return valid
}

func retryHeaders(headers gjson.Result) bool {
	if !headers.IsObject() {
		return false
	}
	seen := map[string]bool{}
	valid := true
	headers.ForEach(func(k, v gjson.Result) bool {
		name := strings.ToLower(k.Str)
		_, err := strconv.ParseUint(v.Str, 10, 64)
		valid = !seen[name] && (name == "retry-after" || name == "retry-after-ms") && err == nil
		seen[name] = true
		return valid
	})
	return valid && len(seen) > 0
}

// OpenRouterPin returns the provider, not its endpoint variant. Restrict
// this exception to a single, non-falling-back server-side override.
func OpenRouterPin(params map[string]any) string {
	name, _, _ := strings.Cut(openRouterEndpoint(params), "/")
	return strings.ToLower(name)
}

func openRouterEndpoint(params map[string]any) string {
	provider, ok := params["provider"].(map[string]any)
	if !ok || len(params) != 1 || len(provider) != 3 || provider["allow_fallbacks"] != false {
		return ""
	}
	only, _ := provider["only"].([]any)
	order, _ := provider["order"].([]any)
	if len(only) != 1 || len(order) != 1 {
		return ""
	}
	tag, ok := only[0].(string)
	if !ok || order[0] != tag {
		return ""
	}
	return tag
}

// Match a provider display name against a configured slug without
// accepting substrings or unrelated endpoint variants.
func MatchesOpenRouterPin(name, pin string) bool {
	return pin != "" && strings.EqualFold(strings.ReplaceAll(name, " ", "-"), pin)
}

func openRouterFields(o gjson.Result, hints bool, allowed ...string) bool {
	if !o.IsObject() {
		return false
	}
	seen := map[string]bool{}
	valid := true
	o.ForEach(func(k, v gjson.Result) bool {
		// Display hints are not execution evidence. Never accept opaque
		// objects, duplicated fields or arbitrary envelope extensions.
		hint := hints && strings.HasSuffix(k.Str, "_hint") && v.Type == gjson.String && len(v.Str) <= 1024
		valid = !seen[k.Str] && (hint || slices.Contains(allowed, k.Str))
		seen[k.Str] = true
		return valid
	})
	return valid
}

// A failed allowlist filter happens before generation. Bind the refusal to
// the exact endpoint imposed by the server, never a client preference.
func openRouterUnavailable(raw, endpoint string) bool {
	if endpoint == "" || !utf8.ValidString(raw) || !gjson.Valid(raw) {
		return false
	}
	obj := gjson.Parse(raw)
	e := obj.Get("error")
	m := e.Get("metadata")
	if !openRouterFields(obj, false, "error") || !openRouterFields(e, false, "message", "code", "metadata") ||
		!openRouterFields(m, false, "requested_providers", "available_providers", "failed_routing_step", "routing_funnel") ||
		e.Get("code").Raw != "404" || !strings.HasPrefix(e.Get("message").Str, "No allowed providers are available for the selected model.") ||
		m.Get("failed_routing_step").Str != "Filter by Allowed Providers" {
		return false
	}
	requested := m.Get("requested_providers")
	if !requested.IsArray() || len(requested.Array()) != 1 || requested.Get("0").Str != endpoint {
		return false
	}
	available := m.Get("available_providers")
	if !available.IsArray() {
		return false
	}
	for _, v := range available.Array() {
		if v.Str == "" || v.Str == endpoint {
			return false
		}
	}
	funnel := m.Get("routing_funnel")
	if !funnel.IsArray() {
		return false
	}
	for _, step := range funnel.Array() {
		if !openRouterFields(step, false, "step", "endpoint_count", "reason") || step.Get("step").Str == "" || step.Get("endpoint_count").Type != gjson.Number {
			return false
		}
		if reason := step.Get("reason"); reason.Exists() && reason.Type != gjson.String {
			return false
		}
	}
	return true
}

// See https://openrouter.ai/docs/api_reference/errors-and-debugging#provider-errors
// Only HTTP rejections from the authenticated origin qualify. A numeric
// code in a stream or a provider label alone cannot establish non-execution.
func openRouterLimit(raw string, pin, upstreamModel string) bool {
	if pin == "" || upstreamModel == "" || !utf8.ValidString(raw) || !gjson.Valid(raw) {
		return false
	}
	obj := gjson.Parse(raw)
	e := obj.Get("error")
	m := e.Get("metadata")
	if !openRouterFields(obj, false, "error", "user_id") || !openRouterFields(e, false, "code", "message", "metadata") ||
		!openRouterFields(m, true, "limit_source", "provider_name", "error_type", "provider_code", "provider_error_code", "raw", "is_byok") ||
		e.Get("code").Raw != "429" || e.Get("message").Type != gjson.String ||
		!MatchesOpenRouterPin(m.Get("provider_name").Str, pin) {
		return false
	}
	if u := obj.Get("user_id"); u.Exists() && u.Type != gjson.String {
		return false
	}
	if source := m.Get("limit_source"); source.Exists() && source.Str != "upstream_provider_shared_pool" {
		return false
	}
	if b := m.Get("is_byok"); b.Exists() && b.Type != gjson.False {
		return false
	}
	// Both spellings are in use. A conflicting secondary code invalidates
	// the refusal even if the other spelling explicitly reports throttling.
	for _, key := range []string{"provider_code", "provider_error_code"} {
		if code := m.Get(key); code.Exists() && code.Raw != "429" && code.Str != "rate_limited" && code.Str != "rate_limit_exceeded" {
			return false
		}
	}
	kind := m.Get("error_type")
	if kind.Exists() && kind.Str != "rate_limit_exceeded" {
		return false
	}
	// Legacy responses use a fixed upstream throttling notice instead of
	// error_type. Never accept arbitrary nested provider bodies or partial matches.
	if detail := m.Get("raw"); detail.Exists() {
		prefix := upstreamModel + " is temporarily rate-limited upstream. Please retry shortly"
		return detail.Str == prefix+"." ||
			detail.Str == prefix+", or add your own provider key to use your own limits: https://openrouter.ai/workspaces/default/byok" ||
			detail.Str == prefix+", or add your own API key to accumulate your rate limits: https://openrouter.ai/settings/integrations"
	}
	return kind.Str == "rate_limit_exceeded"
}

func confirmedOpenRouterLimit(c *gin.Context, d *relaycommon.Dispatch, raw string) bool {
	chat := d.Protocol == string(textgen.ProtocolOpenAIChat)
	eligible := chat && d.Sequence == 1 || d.ContinueFailover && d.Sequence >= 1 && d.Sequence < relaycommon.MaxTextDispatches && (chat || d.Protocol == string(textgen.ProtocolOpenAIResponses))
	if d.HTTPStatus != http.StatusTooManyRequests || !eligible || !d.ReplaySafe || d.Dialect != "openrouter" || d.Received != "application/json" ||
		common.GetContextKeyString(c, constant.ContextKeyUsingGroup) != model.ChannelLaneStable {
		return false
	}
	if !unbilledRouterAttempt(c, d) {
		return false
	}
	params, _ := common.GetContextKeyType[map[string]any](c, constant.ContextKeyChannelParamOverride)
	return openRouterLimit(raw, OpenRouterPin(params), d.Model)
}

func unbilledRouterAttempt(c *gin.Context, d *relaycommon.Dispatch) bool {
	if d.HasUsage || d.Generated || d.Complete || d.Canceled || d.Delivery != "" || d.DebitUSD != nil || d.CostUSD != nil || d.GenerationID != "" || d.ReceiptConfirmed || d.CostState != "unknown" {
		return false
	}
	capture, _ := common.GetContextKeyType[*usage.OpenRouterCapture](c, constant.ContextKeyOpenRouterReceipt)
	if capture == nil || capture.ChannelID != d.ChannelID {
		return false
	}
	receipt := capture.Snapshot()
	return receipt.GenerationID == "" && receipt.ChargedUSD == nil
}

// RelayErrorHandler classifies an upstream HTTP failure into a Lazu
// error. Accepts *gin.Context so it can look up the active channel type
// and dispatch to the provider-specific errmap (Anthropic / Gemini /
// Ali / etc.); falls back to MapDefault when the channel type is unset
// (e.g. unit tests pass nil) so the wrapper stays safe at all call sites.
func RelayErrorHandler(c *gin.Context, resp *http.Response, _ bool) (lazuErr *types.LazuError) {
	channelType := 0
	if c != nil {
		channelType = common.GetContextKeyInt(c, constant.ContextKeyChannelType)
		CaptureUpstreamRetryAfter(c, resp)
	}

	defer CloseResponseBodyGracefully(resp)
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamErrorBytes+1))
	if err != nil {
		return UpstreamReadError(c, err)
	}
	truncated := len(responseBody) > maxUpstreamErrorBytes
	if truncated {
		// Do not classify a partial JSON prefix or a secret echoed later in it.
		responseBody = nil
	}

	if c != nil {
		if capture, _ := common.GetContextKeyType[*usage.OpenRouterCapture](c, constant.ContextKeyOpenRouterReceipt); capture != nil {
			capture.ObserveFailure(string(responseBody), resp.Header.Get("X-Request-Id"))
		}
	}
	code, args := errmap.MapByChannelType(channelType, resp.StatusCode, responseBody)
	detail := map[string]any{"status_code": resp.StatusCode, "upstream_status": resp.StatusCode,
		"origin": "upstream", "attempt_provider_attempted": true, "error_body_truncated": truncated}
	if channelType != 0 {
		detail["channel_type"] = channelType
	}
	reason := safeUpstreamErrorReason(responseBody)
	// A status or a message alone does not establish non-execution.
	if d := relaycommon.RequestInfo(c).LastDispatch(); d != nil && !truncated {
		d.ErrorCode = code
		ObserveUpstreamRejection(d, resp.StatusCode, string(responseBody), reason.Feature)
		if resp.StatusCode == http.StatusNotFound && d.HTTPStatus == resp.StatusCode && d.Dialect == "openrouter" && d.Received == "application/json" && unbilledRouterAttempt(c, d) {
			params, _ := common.GetContextKeyType[map[string]any](c, constant.ContextKeyChannelParamOverride)
			if openRouterUnavailable(string(responseBody), openRouterEndpoint(params)) {
				code = types.ErrorCodeUpstreamOverloaded
				d.ErrorCode = code
				// Count every verified outage for health, but grant replay only
				// to self-contained text turns on the stable lane.
				text := d.Protocol == string(textgen.ProtocolOpenAIChat) || d.Protocol == string(textgen.ProtocolOpenAIResponses)
				d.Rejected = text && d.ReplaySafe && common.GetContextKeyString(c, constant.ContextKeyUsingGroup) == model.ChannelLaneStable
			}
		}
		if resp.StatusCode == http.StatusTooManyRequests && d.Rejected && code == types.ErrorCodeUpstreamRateLimited && gjson.GetBytes(responseBody, "error.type").Str == "system_error" {
			code = types.ErrorCodeUpstreamCapacity
			d.ErrorCode = code
		}
		if resp.StatusCode == http.StatusTooManyRequests && code == types.ErrorCodeUpstreamRateLimited && !d.Rejected {
			d.Rejected = confirmedOpenRouterLimit(c, d, string(responseBody))
		}
	}
	if code == types.ErrorCodeContextLengthExceeded && !strings.HasPrefix(reason.Message, "prompt is too long") {
		// classified by words the reason does not render ("sequence too
		// long", "maximum context"): still said as Claude Code compacts on
		reason = upstreamErrorReason{Message: ContextLengthMessage(""), Field: "messages"}
	}
	if reason.Field != "" {
		detail["field"] = reason.Field
	}
	if reason.Feature != "" {
		detail["rejected_feature"] = reason.Feature
	}
	message := types.CatalogMessage(code, nil)
	if reason.Message != "" {
		message = reason.Message
	}
	detail["reason"] = message
	params := append(args, types.ErrOptionWithDetails(detail))
	lazuErr = types.NewErrorWithStatusCode(
		fmt.Errorf("%s (upstream status %d)", message, resp.StatusCode),
		code,
		types.StatusForCode(code, resp.StatusCode),
		params...,
	)
	if resp.StatusCode != 0 {
		lazuErr.StatusCode = resp.StatusCode
	}
	// A failed generation is never a client redirect. Preserve the wire
	// status in operator evidence while returning a gateway error.
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		lazuErr.StatusCode = http.StatusBadGateway
	}
	if code == types.ErrorCodeUpstreamOverloaded {
		lazuErr.StatusCode = types.StatusForCode(code, http.StatusBadGateway)
	}
	if code == types.ErrorCodeUpstreamRateLimited {
		lazuErr.StatusCode = http.StatusTooManyRequests
	}
	if code == types.ErrorCodeUpstreamTimeout {
		lazuErr.StatusCode = http.StatusGatewayTimeout
	}

	var errResponse dto.GeneralErrorResponse
	err = common.Unmarshal(responseBody, &errResponse)
	if err == nil && errResponse.Error.Message != "" && isUpstreamOpenAICompatibleError(errResponse.Error.Type) {
		// Preserve recognized protocol type, but not provider-controlled code,
		// details, param, request_id or arbitrary echoed message text.
		lazuErr = types.WithOpenAIError(
			types.OpenAIError{Type: errResponse.Error.Type, Message: message, Code: code},
			lazuErr.StatusCode,
			types.ErrOptionWithDetails(detail),
			types.ErrOptionWithErrorCode(code),
		)
		return
	}
	if reason.Message != "" {
		_, errType, _, _ := types.RenderError(code, args...)
		lazuErr = types.WithOpenAIError(types.OpenAIError{Type: errType, Message: message, Code: code},
			lazuErr.StatusCode, types.ErrOptionWithDetails(detail), types.ErrOptionWithErrorCode(code))
	}
	return
}

func isUpstreamOpenAICompatibleError(errType string) bool {
	switch errType {
	case types.ErrorTypeInvalidRequest,
		types.ErrorTypeAuthentication,
		types.ErrorTypePermission,
		types.ErrorTypeNotFound,
		types.ErrorTypeRateLimit,
		types.ErrorTypeAPI,
		types.ErrorTypeOverloaded,
		types.ErrorTypeAPIConnection,
		types.ErrorTypeTimeout,
		types.ErrorTypeContentPolicy,
		types.ErrorTypeInsufficientQuota:
		return true
	default:
		return false
	}
}

func ResetStatusCode(lazuErr *types.LazuError, statusCodeMappingStr string) {
	if statusCodeMappingStr == "" || statusCodeMappingStr == "{}" {
		return
	}
	statusCodeMapping := make(map[string]string)
	err := common.Unmarshal([]byte(statusCodeMappingStr), &statusCodeMapping)
	if err != nil {
		return
	}
	if lazuErr.StatusCode == http.StatusOK {
		return
	}
	codeStr := strconv.Itoa(lazuErr.StatusCode)
	if _, ok := statusCodeMapping[codeStr]; ok {
		intCode, _ := strconv.Atoi(statusCodeMapping[codeStr])
		if intCode >= 400 && intCode <= 599 {
			lazuErr.ClientStatus = intCode
		}
	}
}
