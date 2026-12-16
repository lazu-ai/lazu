package relay

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	"github.com/lazu-ai/lazu/internal/logger"
	"github.com/lazu-ai/lazu/internal/relay/channel"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"
)

const (
	rejectedFeatureEncryptedReasoning     = "reasoning.encrypted_content"
	rejectedFeatureMinimalReasoningEffort = "reasoning_effort.minimal"
	maxCompatRetries                      = 1
)

// doRequestWithCompatRetry sends outboundBody to the upstream adaptor and, when
// the upstream rejects a cross-provider or dialect-specific compatibility field
// with HTTP 400, rewrites only that field on a cloned body and retries in place
// on the same channel (at most once across the entire operation):
//
//   - reasoning.encrypted_content: opaque reasoning items signed by another
//     upstream organization/account cannot be decrypted after a route change;
//     dropping those opaque reasoning items lets the conversation continue
//     without losing messages or tool calls.
//   - reasoning_effort.minimal: upstreams that start their effort scale at
//     "low" reject "minimal"; downgrading "minimal" to "low" preserves the
//     lowest supported reasoning level without breaking callers.
func doRequestWithCompatRetry(
	c *gin.Context,
	info *relaycommon.RelayInfo,
	adaptor channel.BaseAdaptor,
	outboundBody []byte,
	isResponses bool,
) (*http.Response, *types.LazuError) {
	body := outboundBody

	for attempt := 0; attempt <= maxCompatRetries; attempt++ {
		resp, err := adaptor.DoRequest(c, info, bytes.NewBuffer(body))
		if err != nil {
			return nil, types.NewOpenAIError(err, types.ErrorCodeAPIConnectionError, http.StatusInternalServerError)
		}
		if resp == nil {
			return nil, nil
		}

		httpResp := resp
		if httpResp.StatusCode == http.StatusOK {
			return httpResp, nil
		}

		lazuErr := service.RelayErrorHandler(c, httpResp, false)
		if attempt == maxCompatRetries || lazuErr == nil || lazuErr.StatusCode != http.StatusBadRequest {
			return nil, lazuErr
		}
		if c != nil && c.Request != nil && c.Request.Context().Err() != nil {
			return nil, lazuErr
		}

		feature := lazuErr.DetailString("rejected_feature")
		if feature == "" || types.IsSkipRetryError(lazuErr) || !info.CanSendAgain() || (c != nil && c.Writer.Written()) || httpResp.Header.Get("Retry-After") != "" {
			return nil, lazuErr
		}

		rewritten, reason, ok := rewriteBodyForCompatRetry(body, feature, isResponses)
		if !ok {
			return nil, lazuErr
		}

		if info != nil {
			info.FinishDispatch(lazuErr)
			if d := info.LastDispatch(); d != nil {
				d.RetryReason = feature
			}
			info.ResetFirstResponse()
		}
		body = rewritten
		if feature == rejectedFeatureMinimalReasoningEffort && info != nil {
			info.ReasoningEffort = "low"
		}
		if c != nil {
			channelID := 0
			if info != nil && info.ChannelMeta != nil {
				channelID = info.ChannelId
			}
			logger.LogWarn(c, fmt.Sprintf("compat retry on channel #%d: %s", channelID, reason))
		}
	}
	return nil, nil
}

func rewriteBodyForCompatRetry(body []byte, feature string, isResponses bool) ([]byte, string, bool) {
	if len(body) == 0 {
		return body, "", false
	}
	switch feature {
	case rejectedFeatureEncryptedReasoning:
		if !isResponses {
			return body, "", false
		}
		patched, ok := stripEncryptedReasoningItems(body)
		if !ok {
			return body, "", false
		}
		return patched, "stripped unverifiable encrypted_content reasoning items", true
	case rejectedFeatureMinimalReasoningEffort:
		patched, ok := downgradeMinimalReasoningEffort(body)
		if !ok {
			return body, "", false
		}
		return patched, `downgraded reasoning effort from "minimal" to "low"`, true
	default:
		return body, "", false
	}
}

// stripEncryptedReasoningItems removes `type == "reasoning"` entries carrying
// `encrypted_content` from a Responses `input` array while keeping every other
// item's raw JSON bytes intact. Entire reasoning items are removed (rather than
// only deleting `encrypted_content`) because `store: false` rejects reasoning
// items that have no inline encrypted payload.
func stripEncryptedReasoningItems(body []byte) ([]byte, bool) {
	inputRes := gjson.GetBytes(body, "input")
	if !inputRes.Exists() || !inputRes.IsArray() {
		return body, false
	}
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(inputRes.Raw), &items); err != nil {
		return body, false
	}
	filtered := make([]json.RawMessage, 0, len(items))
	removed := 0
	for _, raw := range items {
		if gjson.GetBytes(raw, "type").Str == "reasoning" && gjson.GetBytes(raw, "encrypted_content").Str != "" {
			removed++
			continue
		}
		filtered = append(filtered, raw)
	}
	if removed == 0 {
		return body, false
	}
	encoded, err := json.Marshal(filtered)
	if err != nil {
		return body, false
	}
	patched, err := sjson.SetRawBytes(bytes.Clone(body), "input", encoded)
	if err != nil {
		return body, false
	}
	return patched, true
}

// downgradeMinimalReasoningEffort rewrites `reasoning_effort` and/or
// `reasoning.effort` from "minimal" to "low" on a cloned JSON body.
func downgradeMinimalReasoningEffort(body []byte) ([]byte, bool) {
	patched := bytes.Clone(body)
	changed := false
	for _, path := range []string{"reasoning_effort", "reasoning.effort"} {
		res := gjson.GetBytes(patched, path)
		if !res.Exists() || res.Type != gjson.String {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(res.Str), "minimal") {
			continue
		}
		updated, err := sjson.SetBytes(patched, path, "low")
		if err != nil {
			return body, false
		}
		patched = updated
		changed = true
	}
	if !changed {
		return body, false
	}
	return patched, true
}
