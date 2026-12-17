package service

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/relay/errmap"
	"github.com/lazu-ai/lazu/internal/types"
	"github.com/lazu-ai/lazu/internal/usage"
	"github.com/tidwall/gjson"

	"github.com/gin-gonic/gin"
)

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
	if !rejectionFields(obj, false) {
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
func rejectionFields(obj gjson.Result, nested bool) bool {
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
			valid = !nested && (value.Type == gjson.String || rejectionFields(value, true))
		case "type":
			valid = value.Type == gjson.Null || value.Type == gjson.String && (nested || value.Str == "error")
		case "code":
			valid = value.Type == gjson.String || value.Type == gjson.Null || value.Type == gjson.Number
		case "message", "param", "field", "request_id":
			valid = value.Type == gjson.String || value.Type == gjson.Null
		default:
			valid = false
		}
		return valid
	})
	return valid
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
