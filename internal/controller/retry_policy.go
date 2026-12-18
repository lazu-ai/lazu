package controller

import (
	"context"
	"math/rand"
	"net/http"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/types"

	"github.com/gin-gonic/gin"
)

const (
	// Bounds candidate selection, including local failures before dispatch.
	// A generation must also pass RelayInfo.CanSendAgain at every send.
	// This loop limit alone never authorizes another send.
	relayMaxRetries = 3

	// relayMaxChannelSwitches is how many of those retries may land on a
	// different channel. Agent retries require an explicit same-lane backup.
	relayMaxChannelSwitches = 1

	// relayFirstByteBudget bounds retries and the wait for upstream headers
	// across attempts. Receiving headers starts a separate first-output timer.
	relayFirstByteBudget = 90 * time.Second

	// relayMaxRetryAfter bounds how long an upstream may push us out via
	// Retry-After. A longer hint is the provider saying it has no capacity for
	// this request, so only an independent upstream may take over.
	relayMaxRetryAfter = 10 * time.Second

	// relayRetryBaseDelay is the wait before the first retry; each later retry
	// doubles it, giving 1s / 2s / 4s.
	relayRetryBaseDelay = time.Second

	// relayRetryMaxDelay caps a single computed backoff (before Retry-After is
	// considered), keeping the 3-retry schedule at ~7s of total waiting.
	relayRetryMaxDelay = 4 * time.Second

	// relayRetryJitterFraction spreads concurrent retries against the same
	// upstream by ±20%, so a provider blip does not produce a synchronized
	// second wave from every in-flight request.
	relayRetryJitterFraction = 0.2
)

// relayRetryBackoff returns the base wait after the attempt with the given
// 0-based index has failed, before jitter and before any Retry-After hint.
func relayRetryBackoff(attempt int) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	delay := relayRetryBaseDelay
	for i := 0; i < attempt && delay < relayRetryMaxDelay; i++ {
		delay *= 2
	}
	if delay > relayRetryMaxDelay {
		delay = relayRetryMaxDelay
	}
	return delay
}

// applyRelayRetryJitter spreads a backoff across ±relayRetryJitterFraction.
func applyRelayRetryJitter(delay time.Duration) time.Duration {
	if delay <= 0 {
		return 0
	}
	spread := 1 - relayRetryJitterFraction + rand.Float64()*(2*relayRetryJitterFraction)
	jittered := time.Duration(float64(delay) * spread)
	if jittered <= 0 {
		return delay
	}
	return jittered
}

// relayRetryDelay resolves the wait before the next attempt. A Retry-After hint
// from the upstream wins over the local schedule because the provider knows its
// own recovery window; ok is false when that hint asks for longer than a retry
// is worth, which rules out retrying that upstream.
func relayRetryDelay(attempt int, retryAfter time.Duration) (delay time.Duration, ok bool) {
	if retryAfter > 0 {
		if retryAfter > relayMaxRetryAfter {
			return 0, false
		}
		// A negative jitter would retry before the provider permits it.
		return retryAfter, true
	}
	return applyRelayRetryJitter(relayRetryBackoff(attempt)), true
}

// relayRetryWithinBudget reports whether waiting delay and making another
// attempt still fits inside the first-byte budget. elapsed is the time already
// spent on this request.
func relayRetryWithinBudget(elapsed, delay time.Duration) bool {
	return elapsed+delay < relayFirstByteBudget
}

// relayStreamStartDeadline is when a streamed request, started at started,
// stops waiting for any attempt's upstream to begin answering. Zero for a
// non-streamed request, whose headers arrive only with the whole answer.
func relayStreamStartDeadline(stream bool, started time.Time) time.Time {
	if !stream {
		return time.Time{}
	}
	return started.Add(relayFirstByteBudget)
}

// Each streamed attempt gets the same post-header budget, including failover.
func relayStreamFirstEventWait(stream bool, channelTimeoutSeconds int) time.Duration {
	if !stream {
		return 0
	}
	if channelTimeoutSeconds > 0 {
		return time.Duration(channelTimeoutSeconds) * time.Second
	}
	return relaycommon.DefaultFirstOutputWait
}

// waitRelayRetry paces the next attempt against an unhealthy upstream without
// delaying local validation errors. Cancellation interrupts the wait rather
// than scheduling more work.
func waitRelayRetry(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

// channelPickMode says which channel the next attempt should go to.
type channelPickMode int

const (
	// pickSameChannel re-sends to the channel that just failed. On a multi-key
	// channel the re-setup advances to the next key.
	pickSameChannel channelPickMode = iota
	// pickDifferentChannel prefers another compatible channel but falls back to
	// the current one when none is free, because a same-channel retry still
	// beats giving up while the budget allows another attempt.
	pickDifferentChannel
	// pickDifferentChannelOnly refuses to fall back. A channel that rejected the
	// key or withdrew the model will reject the retry the same way, and repeating
	// a rejected credential is how accounts get locked.
	pickDifferentChannelOnly
)

// relayRetryPlan is the decision for one failed attempt: whether to send again,
// against which channel, and after how long. Reason explains a refusal, for the
// operator log.
type relayRetryPlan struct {
	Retry       bool
	Pick        channelPickMode
	Delay       time.Duration
	Reason      string
	Independent bool // Never send before Retry-After to the same origin or shared pool.
}

// planRelayRetry resolves everything about the next attempt in one place, so the
// relay loop can record the failed attempt knowing whether the request is over.
// attempt is the 0-based index of the attempt that just failed and elapsed is
// the time spent on the request so far.
func planRelayRetry(c *gin.Context, err *types.LazuError, attempt int, elapsed time.Duration, channelSwitchesUsed int) relayRetryPlan {
	if c != nil && c.Request != nil && c.Request.URL.Path == "/v1/decisions" {
		if attempt >= 1 || elapsed >= 10*time.Second || c.Request.Context().Err() != nil || err == nil || types.IsSkipRetryError(err) {
			return relayRetryPlan{}
		}
		if decisionFailureMovesToAnotherChannel(err) {
			if common.GetContextKeyString(c, constant.ContextKeyUsingGroup) == model.ChannelLaneAgent {
				return relayRetryPlan{}
			}
			return relayRetryPlan{Retry: true, Pick: pickDifferentChannelOnly}
		}
		return relayRetryPlan{}
	}
	if info := relaycommon.RequestInfo(c); info != nil && info.IsGeneration() {
		if info.ProtocolRequest != nil && len(info.ProtocolRequest.Tools) > 0 && (common.GetContextKeyString(c, constant.ContextKeyUsingGroup) != model.ChannelLaneStable || channelSwitchesUsed >= relayMaxChannelSwitches) {
			return relayRetryPlan{Reason: "function retry needs an independent stable channel"}
		}
		if !info.CanSendAgain() || c.Request.Context().Err() != nil || types.IsSkipRetryError(err) || common.GetContextKeyBool(c, constant.ContextKeyProtocolStreamSettle) {
			return relayRetryPlan{}
		}
	}
	if c.Writer.Written() || !shouldRetry(c, err, relayMaxRetries-attempt) {
		return relayRetryPlan{}
	}

	// A second or third switch requires a verified refusal on an opted-in
	// intermediate source. Never turn it into a retry of the same channel.
	if info := relaycommon.RequestInfo(c); info != nil && info.IsGeneration() && info.LastDispatch() != nil && info.LastDispatch().Sequence >= 2 {
		if common.GetContextKeyString(c, constant.ContextKeyUsingGroup) != model.ChannelLaneStable || elapsed >= relayFirstByteBudget || channelSwitchesUsed >= relayMaxRetries {
			return relayRetryPlan{}
		}
		return relayRetryPlan{Retry: true, Pick: pickDifferentChannelOnly, Independent: true}
	}

	plan := relayRetryPlan{Retry: true, Pick: pickSameChannel}

	agentLane := common.GetContextKeyString(c, constant.ContextKeyUsingGroup) == model.ChannelLaneAgent
	switch {
	case agentLane && common.GetContextKeyBool(c, constant.ContextKeyProtocolStreamSettle):
		return relayRetryPlan{}
	case agentLane && channelSwitchesUsed < relayMaxChannelSwitches && agentBackupAllowed(c, err):
		plan.Pick = pickDifferentChannelOnly
	case agentLane:
		if types.IsChannelError(err) {
			// Nothing else may serve this lane, and the channel itself is the
			// problem, so another send cannot help.
			return relayRetryPlan{Reason: "no eligible agent retry"}
		}
	case channelSwitchesUsed < relayMaxChannelSwitches:
		plan.Pick = pickDifferentChannel
		if types.IsChannelError(err) {
			plan.Pick = pickDifferentChannelOnly
		}
	case types.IsChannelError(err):
		return relayRetryPlan{Reason: "no channel switches left for a channel-level failure"}
	}

	// A late, explicit capacity rejection is safe to fail over even when a
	// full non-streaming response took longer than the stream startup budget.
	// Never extend the replay window for an ambiguous transport failure.
	limit := relayFirstByteBudget
	hint := upstreamRetryAfter(c)
	capacity := err.StatusCode == http.StatusTooManyRequests || err.StatusCode == http.StatusServiceUnavailable ||
		err.GetErrorCode() == types.ErrorCodeUpstreamOverloaded || err.GetErrorCode() == types.ErrorCodeUpstreamCapacity ||
		err.GetErrorCode() == types.ErrorCodeUpstreamRateLimited
	if stream, known := common.GetContextKeyType[bool](c, constant.ContextKeyIsStream); known && !stream {
		total := time.Duration(common.NormalizeRelayTimeoutSeconds(common.RelayTimeout)) * time.Second
		if total < limit || (capacity && plan.Pick != pickSameChannel) {
			limit = total
		}
	}
	if elapsed >= limit {
		return relayRetryPlan{Reason: "retry budget exhausted"}
	}
	if plan.Pick != pickSameChannel && relayRetryBackoffApplies(err) && (hint > 0 || capacity) {
		plan.Independent = true
		plan.Pick = pickDifferentChannelOnly
		return plan
	}
	if relayRetryBackoffApplies(err) {
		delay, ok := relayRetryDelay(attempt, hint)
		if !ok {
			return relayRetryPlan{Reason: "upstream Retry-After exceeds the retry window"}
		}
		plan.Delay = delay
	}
	if elapsed+plan.Delay >= limit {
		return relayRetryPlan{Reason: "retry budget exhausted"}
	}
	return plan
}

// decisionFailureMovesToAnotherChannel lists the decision failures another
// channel may not share: capacity, an invalid answer, a server error, and the
// channel's own account being refused (billing or credentials). Resending to
// the same channel would fail the same way, so the retry always switches.
func decisionFailureMovesToAnotherChannel(err *types.LazuError) bool {
	switch err.GetErrorCode() {
	case types.ErrorCodeUpstreamCapacity, types.ErrorCodeUpstreamDecisionInvalid,
		types.ErrorCodeUpstreamBillingFailed, types.ErrorCodeUpstreamAuthFailed, types.ErrorCodeChannelInvalidKey:
		return true
	}
	return err.StatusCode >= 500
}

// relayRetryBackoffApplies reports whether an error warrants spacing out the
// next attempt. Transport-level failures and local errors retry immediately;
// an overloaded or rate-limited provider needs room to recover.
func relayRetryBackoffApplies(err *types.LazuError) bool {
	if err == nil {
		return false
	}
	return err.StatusCode == http.StatusTooManyRequests || err.StatusCode >= 500
}

// StatusCloudflareTimeout is Cloudflare's non-standard 524 "A Timeout Occurred" status code.
const StatusCloudflareTimeout = 524

type relayRetryClass string

const (
	retryClassNone              relayRetryClass = "none"
	retryClassChannelError      relayRetryClass = "channel_error"
	retryClassSkipRetry         relayRetryClass = "skip_retry"
	retryClassBadResponseBody   relayRetryClass = "bad_response_body"
	retryClassCatalog           relayRetryClass = "catalog_retry"
	retryClassRateLimited429    relayRetryClass = "rate_limited_429"
	retryClassTemporary307      relayRetryClass = "temporary_redirect_307"
	retryClassTimeout           relayRetryClass = "timeout"
	retryClassServer5xx         relayRetryClass = "server_5xx"
	retryClassBadRequest400     relayRetryClass = "bad_request_400"
	retryClassSuccess2xx        relayRetryClass = "success_2xx"
	retryClassClient4xxFallback relayRetryClass = "client_4xx_fallback"
	retryClassUnknownFallback   relayRetryClass = "unknown_fallback"
	// Fallback-category-driven classes: content-policy and context-window
	// errors should NOT retry against the same channel — retrying produces
	// the same content-filter block / overflow. Spec §J's "3-class fallback"
	// design says these need a different provider (content) or longer-context
	// model (window). The channel-swap part of that design lives in the
	// distributor candidate loop; here we just stop the retry storm.
	retryClassContentPolicy relayRetryClass = "content_policy_blocked"
	retryClassContextWindow relayRetryClass = "context_window_exceeded"
)

type relayRetryDecision struct {
	AllowRetry bool
	Class      relayRetryClass
}

func classifyRelayRetryDecision(err *types.LazuError) relayRetryDecision {
	if err == nil {
		return relayRetryDecision{AllowRetry: false, Class: retryClassNone}
	}
	if err.GetErrorCode() == types.ErrorCodeClientCanceled || err.GetErrorCode() == types.ErrorCodeDownstreamWriteFailed {
		return relayRetryDecision{AllowRetry: false, Class: retryClassSkipRetry}
	}
	if types.IsChannelError(err) || err.GetErrorCode() == types.ErrorCodeUpstreamBillingFailed {
		return relayRetryDecision{AllowRetry: true, Class: retryClassChannelError}
	}
	if types.IsSkipRetryError(err) {
		return relayRetryDecision{AllowRetry: false, Class: retryClassSkipRetry}
	}
	if err.GetErrorCode() == types.ErrorCodeBadResponseBody {
		return relayRetryDecision{AllowRetry: false, Class: retryClassBadResponseBody}
	}
	// Spec §J: content-policy / context-window are "wrong-fit" errors. Same
	// channel will block again. Mark them non-retryable so the request fails
	// fast instead of cycling all channels for the same content rejection.
	switch types.GetFallbackCategory(err.GetErrorCode()) {
	case types.FallbackContentPolicy:
		return relayRetryDecision{AllowRetry: false, Class: retryClassContentPolicy}
	case types.FallbackContextWindow:
		return relayRetryDecision{AllowRetry: false, Class: retryClassContextWindow}
	}

	switch {
	case err.StatusCode == http.StatusTooManyRequests:
		return relayRetryDecision{AllowRetry: true, Class: retryClassRateLimited429}
	case err.StatusCode == http.StatusTemporaryRedirect:
		return relayRetryDecision{AllowRetry: true, Class: retryClassTemporary307}
	case err.StatusCode == http.StatusRequestTimeout || err.StatusCode == http.StatusGatewayTimeout || err.StatusCode == StatusCloudflareTimeout:
		return relayRetryDecision{AllowRetry: false, Class: retryClassTimeout}
	case err.StatusCode/100 == 5:
		return relayRetryDecision{AllowRetry: true, Class: retryClassServer5xx}
	case err.StatusCode == http.StatusBadRequest:
		return relayRetryDecision{AllowRetry: false, Class: retryClassBadRequest400}
	case err.StatusCode/100 == 2:
		return relayRetryDecision{AllowRetry: false, Class: retryClassSuccess2xx}
	case err.StatusCode/100 == 4:
		// Keep historical behavior: most client errors may still succeed on next channel.
		return relayRetryDecision{AllowRetry: true, Class: retryClassClient4xxFallback}
	}
	if types.ShouldRetry(err.GetErrorCode()) {
		return relayRetryDecision{AllowRetry: true, Class: retryClassCatalog}
	}
	return relayRetryDecision{AllowRetry: true, Class: retryClassUnknownFallback}
}

func shouldReturnPreConsumedQuota(info *relaycommon.RelayInfo, err *types.LazuError) bool {
	if err == nil || info == nil {
		return false
	}
	if info.FinalPreConsumedQuota == 0 {
		return false
	}
	// No aggregate can be delivered before its terminal. A failed private
	// stream releases the customer hold even after observed provider tokens.
	if info.Aggregating || info.StreamFailedWithoutUsage {
		return true
	}
	// Stream handlers settle provider-reported or gateway-observed usage before
	// returning a cancellation and clear FinalPreConsumedQuota. A non-zero
	// reservation here therefore means no trustworthy billable output was
	// observed, so the remaining fallback is a full refund.
	if err.GetErrorCode() == types.ErrorCodeClientCanceled {
		return true
	}
	// If response has started, do not blindly refund to avoid accounting drift.
	if info.HasSendResponse() {
		return false
	}
	return true
}

// planSwitchOnly handles the local pre-flight failures — an unusable channel
// type, a relay format the channel cannot serve — where sending to the same
// channel again is pointless by construction. It reports whether another
// attempt may be made, and if so leaves pick set to a mandatory switch and the
// switch budget debited.
//
// These failures never reached a provider, so there is nothing to back off
// from; they still have to respect the lane rule and the switch budget, which
// is why they route through the same accounting as every other retry instead
// of setting pick themselves.
func planSwitchOnly(
	c *gin.Context,
	err *types.LazuError,
	attempt int,
	elapsed time.Duration,
	channelSwitchesUsed *int,
	pick *channelPickMode,
) bool {
	if !shouldRetry(c, err, relayMaxRetries-attempt) {
		return false
	}
	if common.GetContextKeyString(c, constant.ContextKeyUsingGroup) == model.ChannelLaneAgent {
		// Another agent-lane channel may carry a different price than the one the
		// customer chose, so there is nowhere to go.
		return false
	}
	if *channelSwitchesUsed >= relayMaxChannelSwitches {
		return false
	}
	if !relayRetryWithinBudget(elapsed, 0) {
		return false
	}
	*channelSwitchesUsed++
	*pick = pickDifferentChannelOnly
	return true
}

// Only replay self-contained turns after a capacity rejection. An opaque
// history item or a hosted tool can depend on state at the first upstream.
func agentBackupAllowed(c *gin.Context, err *types.LazuError) bool {
	switch err.GetErrorCode() {
	case types.ErrorCodeUpstreamOverloaded, types.ErrorCodeUpstreamCapacity, types.ErrorCodeUpstreamRateLimited:
	default:
		return false
	}
	if !relayRetryBackoffApplies(err) {
		return false
	}
	parsed, _ := common.GetContextKeyType[*textgen.ParsedRequest](c, constant.ContextKeyTextgenParsed)
	if parsed == nil || parsed.Semantic == nil || len(parsed.Semantic.Conversation) == 0 {
		return false
	}
	switch parsed.Client.Family {
	case textgen.ProtocolOpenAIChat:
		// Native Chat support alone does not establish that the backup
		// accepts tool definitions with the model's reasoning settings.
		// Completed inline tool history can still be replayed.
		if len(parsed.Semantic.Tools) > 0 {
			return false
		}
	case textgen.ProtocolOpenAIResponses:
		if !parsed.Semantic.Lifecycle.Store.Set {
			return false
		}
	default:
		return false
	}
	for _, feature := range []textgen.FeatureID{
		textgen.FeaturePreviousResponse, textgen.FeatureConversation, textgen.FeaturePromptTemplate,
		textgen.FeatureHostedToolNativeOnly, textgen.FeatureHostedWebSearch, textgen.FeatureUnknownField,
		textgen.FeatureInputFile, textgen.FeatureInputImage, textgen.FeatureInputAudio, textgen.FeatureIncludeUnsupported,
	} {
		if parsed.Features.Has(feature) {
			return false
		}
	}
	// An isolated tool result needs the upstream to remember its call.
	pending := make(map[string]bool)
	for _, item := range parsed.Semantic.Conversation {
		switch item.Kind {
		case textgen.InputMessage:
		case textgen.InputFunctionCall:
			if item.CallID == "" || pending[item.CallID] || len(item.Opaque) > 0 {
				return false
			}
			pending[item.CallID] = true
		case textgen.InputFunctionResult:
			if !pending[item.CallID] {
				return false
			}
			delete(pending, item.CallID)
		default:
			return false
		}
	}
	return !parsed.Semantic.Lifecycle.Store.Value && len(pending) == 0
}

// Stored with operator dispatch evidence only. Do not retain raw errors.
func retryDisposition(c *gin.Context, info *relaycommon.RelayInfo, plan relayRetryPlan) string {
	d := info.LastDispatch()
	_, pinned := c.Get("specific_channel_id")
	switch {
	case plan.Independent && plan.Retry:
		return "independent_retry"
	case plan.Retry && plan.Pick == pickSameChannel:
		return "same_channel_retry"
	case plan.Retry:
		return "alternate_retry"
	case plan.Reason != "":
		return plan.Reason
	case pinned:
		return "pinned_channel"
	case c.Request.Context().Err() != nil || d.Canceled:
		return "canceled"
	case c.Writer.Written() || d.Delivery != "" || d.Generated:
		return "output_started"
	case d.HasUsage || d.ReceiptConfirmed || d.DebitUSD != nil || d.CostUSD != nil || d.GenerationID != "":
		return "purchase_evidence"
	case !d.ReplaySafe:
		return "nonportable_request"
	case !d.Rejected:
		return "unconfirmed_rejection"
	case !info.CanSendAgain():
		return "replay_guard"
	default:
		return "retry_policy"
	}
}
