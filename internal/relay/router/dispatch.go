package router

import (
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/openai_chat"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/setting"
)

func dispatchCohort(c *gin.Context) string {
	// The synthetic token-day identifier represents a whole key, not a
	// conversation. Use the gateway's own request ID for stateless traffic.
	if source := common.GetContextKeyString(c, constant.ContextKeySessionSource); source != "" && source != "token" {
		if id := common.GetContextKeyString(c, constant.ContextKeySessionID); id != "" {
			return id
		}
	}
	return c.GetString(common.RequestIdKey)
}

func DispatchEndpoint(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return false
	}
	if _, pinned := c.Get("specific_channel_id"); pinned {
		return false
	}
	if call := common.InternalRelayCallStateFromContext(c.Request.Context()); call != nil && call.Preflight {
		return false
	}
	return c.Request.URL.Path == "/v1/chat/completions" || c.Request.URL.Path == "/v1/responses"
}

// BoundDispatch is evaluated only after the requested model and sell lane
// have been resolved. Never broaden a pinned channel or an internal preflight.
func BoundDispatch(c *gin.Context, lane, modelName string) *setting.DispatchRule {
	cfg := setting.CurrentDispatch()
	if cfg == nil || !DispatchEndpoint(c) {
		return nil
	}
	rule := cfg.Resolve(lane, modelName, common.GetContextKeyInt(c, constant.ContextKeyProjectID), dispatchCohort(c))
	if rule == nil {
		return nil
	}
	parsed, _ := common.GetContextKeyType[*textgen.ParsedRequest](c, constant.ContextKeyTextgenParsed)
	if !dispatchRequestAllowed(parsed, rule.Policy) {
		return nil
	}
	return rule
}

// Preserve the ordinary state/affinity path for upstream-owned context.
// Enabling a model alone never opts in tools, vision or long prompts.
func dispatchRequestAllowed(parsed *textgen.ParsedRequest, p *setting.DispatchPolicy) bool {
	if parsed == nil || parsed.Semantic == nil || parsed.Semantic.Lifecycle.Store.Value || openai_chat.HasOSSURLHint(parsed.Semantic) {
		return false
	}
	maxTokens := p.MaxInputTokens
	if maxTokens == 0 {
		maxTokens = 32768
	}
	if parsed.InputTokens > maxTokens || (!p.AllowVision && parsed.Features.Has(textgen.FeatureInputImage)) {
		return false
	}
	if !p.AllowTools && (len(parsed.Semantic.Tools) > 0 || parsed.Features.Has(textgen.FeatureFunctionTools) || parsed.Features.Has(textgen.FeatureParallelTools) || parsed.Features.Has(textgen.FeatureToolResult)) {
		return false
	}
	for _, feature := range []textgen.FeatureID{
		textgen.FeatureInputFile, textgen.FeatureInputAudio, textgen.FeaturePreviousResponse, textgen.FeatureConversation, textgen.FeaturePromptTemplate, textgen.FeatureIncludeEncryptedReasoning, textgen.FeatureOpaqueReasoningItem, textgen.FeatureInputReference, textgen.FeatureHostedWebSearch, textgen.FeatureHostedToolNativeOnly, textgen.FeatureOpaqueInputItem, textgen.FeatureUnknownField, textgen.FeatureIncludeUnsupported,
	} {
		if parsed.Features.Has(feature) {
			return false
		}
	}
	return true
}

func dispatchChoices(c *gin.Context, rule *setting.DispatchRule, parsed *textgen.ParsedRequest, lane, name string, native, bridged []model.RoutingCandidate, intents []string) *service.Dispatch {
	d := &service.Dispatch{Rule: rule, Model: name, Lane: lane}
	if parsed == nil {
		return d
	}
	affinity, _ := common.GetContextKeyType[AffinityRecord](c, constant.ContextKeySessionAffinityRecord)
	replayable := len(parsed.Semantic.Tools) == 0 && !parsed.Features.Has(textgen.FeatureFunctionTools) && !parsed.Features.Has(textgen.FeatureToolResult) && !parsed.Features.Has(textgen.FeatureParallelTools) && !parsed.Features.Has(textgen.FeatureInputImage)
	ranks := make([][]model.RoutingCandidate, len(rule.Policy.Preferred)+1)
	for _, tier := range [][]model.RoutingCandidate{native, bridged} {
		for _, route := range tier {
			ch := route.Channel
			if ch.PublicID == "" || route.Group != lane || route.Model != name ||
				model.RouteIsRetreating(name, lane, ch.Id, time.Now()) {
				continue
			}
			if route.Weight == 0 || !ch.DispatchCompatible(name) {
				continue
			}
			settings, _, _ := ch.ReadRoutingSettings()
			group := strings.TrimSpace(settings.SharedLimitGroup)
			rank := slices.Index(rule.Policy.Preferred, group)
			if rank >= 0 {
				if !slices.Contains(rule.Config.Pool(group).Channels, ch.PublicID) {
					continue
				}
				if lane == model.ChannelLaneAgent && ch.GetSourceType() != model.ChannelSourceAccountPool {
					continue
				}
			} else {
				if !slices.Contains(rule.Policy.Backups, ch.PublicID) || !ch.IndependentDispatchBackup(rule) {
					continue
				}
				rank = len(ranks) - 1
			}
			ranks[rank] = append(ranks[rank], route)
		}
		for rank, rows := range ranks {
			var pool *setting.DispatchPool
			if rank < len(rule.Policy.Preferred) {
				pool = rule.Config.Pool(rule.Policy.Preferred[rank])
			}
			for len(rows) > 0 {
				i := slices.IndexFunc(rows, func(candidate model.RoutingCandidate) bool {
					return affinity.Group == lane && candidate.Channel.Id == affinity.ChannelID
				})
				if i < 0 {
					i = weightedCapacityCandidate(rows, intents)
				}
				if i < 0 {
					break
				}
				route := rows[i]
				d.Choices = append(d.Choices, service.DispatchChoice{
					Channel: route.Channel, Pool: pool, CanReplay: replayable && exactDispatchModel(route, name) &&
						slices.ContainsFunc(native, func(n model.RoutingCandidate) bool { return n.Channel.Id == route.Channel.Id }),
				})
				rows = slices.Delete(rows, i, i+1)
			}
			ranks[rank] = nil
		}
	}
	// A lossless bridge on the preferred resource comes before any overflow.
	slices.SortStableFunc(d.Choices, func(a, b service.DispatchChoice) int {
		rank := func(c service.DispatchChoice) int {
			if c.Pool == nil {
				return len(rule.Policy.Preferred)
			}
			return slices.Index(rule.Policy.Preferred, c.Pool.Name)
		}
		return rank(a) - rank(b)
	})
	return d
}
