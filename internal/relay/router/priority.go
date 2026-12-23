package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	textgenruntime "github.com/lazu-ai/lazu/internal/protocol/textgen/runtime"
	"github.com/lazu-ai/lazu/internal/relay/channel/decision"
	"github.com/lazu-ai/lazu/internal/service"
)

type PriorityRouter struct{}

const routingIntentMultiImage = "multi_image"

func (r *PriorityRouter) Name() string    { return "baseline" }
func (r *PriorityRouter) Version() string { return "v1" }

func (r *PriorityRouter) Select(ctx context.Context, req *RequestContext) (*Decision, error) {
	if req == nil {
		return nil, errors.New("routing request context is nil")
	}
	groups := req.CandidateGroups
	if len(groups) == 0 && req.DefaultGroup != "" {
		groups = []string{req.DefaultGroup}
	}
	var lastErr error
	lastGroup := req.DefaultGroup
	for _, group := range groups {
		if group == "" {
			continue
		}
		lastGroup = group
		preferredIntents := preferredChannelIntents(req.Features)
		channel, selectedGroup, err := selectProtocolCompatibleChannel(req.GinContext, group, req.ResolvedModel, nil, preferredIntents)
		if err != nil {
			lastErr = err
			continue
		}
		if channel == nil {
			continue
		}
		if selectedGroup == "" {
			selectedGroup = group
		}
		reason := "priority_weight"
		meta := map[string]any{
			"strategy_name":    r.Name(),
			"strategy_version": r.Version(),
			"router":           "priority",
			"group":            selectedGroup,
		}
		if preferredFor := matchingPreferredIntent(channel, preferredIntents); preferredFor != "" {
			reason = "capability_preference"
			meta["preferred_for"] = preferredFor
			if req.Features != nil {
				meta["vision_image_count"] = req.Features.VisionImageCount
			}
		}
		return &Decision{
			ChannelID:  channel.Id,
			Model:      req.ResolvedModel,
			Provider:   channel.GetTag(),
			Group:      selectedGroup,
			Reason:     reason,
			Score:      float64(channel.GetPriority()),
			Candidates: []Candidate{{ChannelID: channel.Id, Score: float64(channel.GetWeight())}},
			Meta:       meta,
			Channel:    channel,
		}, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	if lastGroup == "" {
		lastGroup = req.DefaultGroup
	}
	return nil, &NoChannelError{Group: lastGroup, Model: req.ResolvedModel}
}

// SelectProtocolCompatibleChannel filters all candidates with the same
// per-attempt planner used by the relay controller before applying the legacy
// priority+weight preference. This keeps incompatible dialects out of the
// random draw in the first place. Retries cannot be relied on to correct a bad
// draw: a request gets at most one channel switch.
func SelectProtocolCompatibleChannel(c *gin.Context, group, modelName string, excluded map[int]struct{}) (*model.Channel, string, error) {
	return selectProtocolCompatibleChannel(c, group, modelName, excluded, preferredChannelIntentsFromContext(c))
}

func preferredChannelIntentsFromContext(c *gin.Context) []string {
	if c == nil {
		return nil
	}
	parsed, ok := common.GetContextKeyType[*textgen.ParsedRequest](c, constant.ContextKeyTextgenParsed)
	if !ok || parsed == nil || parsed.Semantic == nil {
		return nil
	}
	// Only the image count matters here; building full features would hash
	// the whole prompt again on every channel selection.
	return preferredChannelIntents(&Features{VisionImageCount: semanticImageCount(parsed.Semantic)})
}

func selectProtocolCompatibleChannel(c *gin.Context, group, modelName string, excluded map[int]struct{}, preferredIntents []string) (*model.Channel, string, error) {
	return selectCompatibleRoute(c, group, modelName, excluded, preferredIntents, false)
}

// SelectAgentBackup keeps a replay on the exact model and lane that set the
// customer price. Only routes explicitly marked as backups may take over.
func SelectAgentBackup(c *gin.Context, group, modelName string, excluded map[int]struct{}) (*model.Channel, string, error) {
	price, ok := model.GetActiveModelSellPrice(modelName, group)
	if group != model.ChannelLaneAgent || !ok || price.ModelName != modelName || price.ChannelGroup != group {
		return nil, group, &NoChannelError{Group: group, Model: modelName}
	}
	return selectCompatibleRoute(c, group, modelName, excluded, preferredChannelIntentsFromContext(c), true)
}

// CapacityWaitEligible limits the last-resort wait to normal text traffic.
func CapacityWaitEligible(c *gin.Context, group, name string, id int) bool {
	if c == nil || c.Request == nil || (group != model.ChannelLaneStable && group != model.ChannelLaneAgent) ||
		c.Request.URL.Path == "/v1/decisions" || common.IsImageGenerationModel(name) {
		return false
	}
	_, pinned := c.Get("specific_channel_id")
	parsed, _ := common.GetContextKeyType[*textgen.ParsedRequest](c, constant.ContextKeyTextgenParsed)
	return !pinned && parsed != nil && parsed.Semantic != nil && !model.RouteIsRetreating(name, group, id, time.Now())
}

func selectCompatibleRoute(c *gin.Context, group, modelName string, excluded map[int]struct{}, preferredIntents []string, agentBackup bool) (*model.Channel, string, error) {
	var parsed *textgen.ParsedRequest
	if c != nil {
		parsed, _ = common.GetContextKeyType[*textgen.ParsedRequest](c, constant.ContextKeyTextgenParsed)
	}
	isDecision := c != nil && c.Request != nil && c.Request.URL.Path == "/v1/decisions"

	candidates, selectedGroup, err := model.CacheGetRoutingCandidates(c, group, modelName)
	if err != nil {
		return nil, selectedGroup, err
	}
	nativeCompatible := make([]model.RoutingCandidate, 0, len(candidates))
	bridgedCompatible := make([]model.RoutingCandidate, 0, len(candidates))
	// a plan that applied a registered degradation is lossy: it is taken only
	// when no candidate carries the request losslessly, native or bridged
	degradedCompatible := make([]model.RoutingCandidate, 0, len(candidates))
	var lastPlanError error
	for _, candidate := range candidates {
		channel := candidate.Channel
		if channel == nil {
			continue
		}
		if _, skip := excluded[channel.Id]; skip {
			continue
		}
		if agentBackup && (parsed == nil || isDecision || !exactAgentBackup(candidate, modelName)) {
			continue
		}
		if isDecision {
			settings := channel.GetSetting()
			dialect := settings.DecisionDialect
			compatibleModel := common.DecisionModelSupportsDialect(modelName, dialect)
			adapter := decision.GetAdaptor(dialect)
			value, _ := c.Get("decision_request")
			request, _ := value.(*dto.DecisionRequest)
			compatibleInput := request == nil || (adapter != nil && adapter.SupportsRequest(request))
			if settings.ValidateDecisionSettings() == nil && compatibleModel && adapter != nil && compatibleInput {
				nativeCompatible = append(nativeCompatible, candidate)
			}
			continue
		}
		if parsed == nil {
			nativeCompatible = append(nativeCompatible, candidate)
			continue
		}
		plan, planErr := textgenruntime.PlanForChannel(parsed, channel, modelName)
		if planErr != nil {
			lastPlanError = planErr
			continue
		}
		switch {
		case agentBackup && (!plan.Native || plan.Degraded()):
			continue
		case plan.Degraded():
			degradedCompatible = append(degradedCompatible, candidate)
		case plan.Native:
			nativeCompatible = append(nativeCompatible, candidate)
		default:
			bridgedCompatible = append(bridgedCompatible, candidate)
		}
	}
	ctx := context.Background()
	if c != nil && c.Request != nil {
		ctx = c.Request.Context()
	}
	estimate := service.ChannelInputTokenEstimate(c)
	ctx = service.WithPoolModel(ctx, modelName, selectedGroup)
	var skipped []service.QuotaFallbackSource
	var cooling *service.ChannelCapacityError
	var deferred, saturated *model.Channel
	alternatives := len(nativeCompatible) + len(bridgedCompatible) + len(degradedCompatible)
	for _, tier := range [][]model.RoutingCandidate{nativeCompatible, bridgedCompatible, degradedCompatible} {
		var throttled *model.Channel
		for len(tier) > 0 {
			index := weightedCapacityCandidate(tier, preferredIntents)
			if index >= 0 && !agentBackup {
				// Prefer explicitly configured pools only within the chosen
				// compatibility and intent tier. Keep normal fallback ordering.
				var preferred []model.RoutingCandidate
				for _, v := range tier {
					if v.Weight > 0 && matchingPreferredIntent(v.Channel, preferredIntents) == matchingPreferredIntent(tier[index].Channel, preferredIntents) &&
						service.PoolPreferred(ctx, v.Channel.GetSetting(), modelName) && !model.RouteIsRetreating(v.Model, selectedGroup, v.Channel.Id, time.Now()) {
						preferred = append(preferred, v)
					}
				}
				if len(preferred) > 0 {
					winner := preferred[weightedCapacityCandidate(preferred, preferredIntents)].Channel.Id
					index = slices.IndexFunc(tier, func(v model.RoutingCandidate) bool { return v.Channel.Id == winner })
				}
			}
			if index < 0 {
				break
			}
			candidate := tier[index]
			tier = slices.Delete(tier, index, index+1)
			ch := candidate.Channel
			other := ch.GetOtherSettings()
			if _, restricted := other.OutageOnly[modelName]; restricted && throttled != nil && excluded == nil {
				continue
			}
			setting := ch.GetSetting()
			share, err := service.CheckChannelCapacity(ctx, ch.Id, setting, other.QuotaPacing, estimate)
			var exhausted *service.ChannelCapacityError
			if errors.As(err, &exhausted) {
				if exhausted.Trigger == service.CapacityModelCooldown && (cooling == nil || exhausted.RetryAfter < cooling.RetryAfter) {
					cooling = exhausted
				}
				// Keep one last resort only for initial text selection. A
				// dispatch retry must never reselect an excluded channel.
				if saturated == nil && exhausted.Trigger == service.CapacityConcurrency && excluded == nil && !agentBackup &&
					CapacityWaitEligible(c, selectedGroup, modelName, ch.Id) {
					saturated = ch
				}
				skipped = append(skipped, service.QuotaFallbackSource{ChannelID: ch.Id, SharedLimitGroup: setting.SharedLimitGroup, Trigger: exhausted.Trigger})
				continue
			}
			if err != nil {
				return nil, selectedGroup, err
			}
			if alternatives > 1 && share < 100 && (candidate.Role != model.AbilityRoleBackup || service.PoolPreferred(ctx, setting, modelName)) &&
				common.GetRandomInt(100) >= share && !model.RouteIsRetreating(candidate.Model, selectedGroup, ch.Id, time.Now()) {
				if deferred == nil {
					deferred = ch
				}
				skipped = append(skipped, service.QuotaFallbackSource{ChannelID: ch.Id, SharedLimitGroup: setting.SharedLimitGroup, Trigger: service.CapacityQuotaPacing})
				continue
			}
			// The breaker can return an entirely retreating pool. Such a
			// route is not a healthy alternative to a deferred primary.
			if deferred != nil && model.RouteIsRetreating(candidate.Model, selectedGroup, ch.Id, time.Now()) {
				continue
			}
			// Only defer within the same compatibility tier. Keep the best
			// eligible channel if every alternative is cooling or unavailable.
			if !isDecision && (len(tier) > 0 || throttled != nil) && service.RouteLimitCooling(modelName, selectedGroup, ch.Id, time.Now()) {
				if throttled == nil {
					throttled = ch
				}
				continue
			}
			service.RecordQuotaFallbacks(skipped, modelName, selectedGroup, ch)
			return ch, selectedGroup, nil
		}
		if throttled != nil {
			service.RecordQuotaFallbacks(skipped, modelName, selectedGroup, throttled)
			return throttled, selectedGroup, nil
		}
	}
	if deferred != nil {
		service.RecordQuotaFallbacks(skipped, modelName, selectedGroup, deferred)
		return deferred, selectedGroup, nil
	}
	if saturated != nil {
		return saturated, selectedGroup, nil
	}
	if cooling != nil {
		return nil, selectedGroup, cooling
	}
	if len(skipped) == 0 && lastPlanError != nil {
		return nil, selectedGroup, fmt.Errorf("no protocol-compatible channel: %w", lastPlanError)
	}
	return nil, selectedGroup, nil
}

func weightedCapacityCandidate(candidates []model.RoutingCandidate, intents []string) int {
	bestIntent, bestPriority := false, candidates[0].Priority
	total := 0
	for _, candidate := range candidates {
		preferred := matchingPreferredIntent(candidate.Channel, intents) != ""
		if preferred && !bestIntent || preferred == bestIntent && candidate.Priority > bestPriority {
			bestIntent, bestPriority, total = preferred, candidate.Priority, 0
		}
		if preferred == bestIntent && candidate.Priority == bestPriority {
			total += int(candidate.Weight)
		}
	}
	if total <= 0 {
		return -1
	}
	pick := common.GetRandomInt(total)
	for i, candidate := range candidates {
		if (matchingPreferredIntent(candidate.Channel, intents) != "") == bestIntent && candidate.Priority == bestPriority {
			pick -= int(candidate.Weight)
			if pick < 0 {
				return i
			}
		}
	}
	return -1
}

func preferredChannelIntents(features *Features) []string {
	if features == nil || features.VisionImageCount < 2 {
		return nil
	}
	return []string{routingIntentMultiImage}
}

func matchingPreferredIntent(channel *model.Channel, intents []string) string {
	if channel == nil || len(intents) == 0 {
		return ""
	}
	capabilities := channel.GetCapabilities()
	for _, intent := range intents {
		if capabilities.PrefersIntent(intent) {
			return intent
		}
	}
	return ""
}

type NoChannelError struct {
	Group string
	Model string
}

func (e *NoChannelError) Error() string {
	return "no routing channel available"
}

func exactAgentBackup(route model.RoutingCandidate, modelName string) bool {
	if route.Role != model.AbilityRoleBackup || route.Group != model.ChannelLaneAgent || route.Model != modelName || route.Channel == nil {
		return false
	}
	// Native wire overrides can rewrite the model or replace the history
	// after the protocol planner has approved it.
	if len(route.Channel.GetParamOverride()) != 0 || route.Channel.GetOtherSettings().ResponsesSingleUserText {
		return false
	}
	if raw := route.Channel.GetModelMapping(); raw != "" {
		var mapping map[string]string
		if json.Unmarshal([]byte(raw), &mapping) != nil {
			return false
		}
		if target := mapping[modelName]; target != "" && target != modelName {
			return false
		}
	}
	return true
}
