package controller

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/middleware"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	textgenruntime "github.com/lazu-ai/lazu/internal/protocol/textgen/runtime"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"
)

// The sell quote is for the original (model,lane), never the physical
// resource. On overflow re-install the actual channel before any billing.
func admitDispatch(c *gin.Context, info *relaycommon.RelayInfo, d *service.Dispatch) *types.LazuError {
	if d.Model != info.OriginModelName || d.Lane != info.UsingGroup {
		return dispatchFailure(c, errors.New("dispatch context mismatch"))
	}
	parsed, _ := common.GetContextKeyType[*textgen.ParsedRequest](c, constant.ContextKeyTextgenParsed)
	if parsed == nil {
		return dispatchFailure(c, errors.New("missing protocol plan"))
	}
	allowed := func(ch *model.Channel) bool {
		if !middleware.CapacityFallbackProviderAllowed(c, d.Model, ch) {
			return false
		}
		plan, err := textgenruntime.PlanForChannel(parsed, ch, d.Model)
		return err == nil && !plan.Degraded()
	}
	middleware.MoveRelayChannelMetrics(c, 0)
	winner, err := d.Acquire(c, false, allowed)
	if err != nil {
		return dispatchFailure(c, err)
	}
	if winner.Id != info.ChannelId {
		if failure := middleware.SetupContextForSelectedChannel(c, winner, d.Model); failure != nil {
			return failure
		}
		info.InitChannelMeta(c)
	}
	middleware.MoveRelayChannelMetrics(c, winner.Id)
	return nil
}

func dispatchFailure(c *gin.Context, err error) *types.LazuError {
	if errors.Is(err, context.Canceled) || c.Request.Context().Err() != nil {
		return service.UpstreamReadError(c, err)
	}
	var pressure *service.ChannelCapacityError
	if errors.As(err, &pressure) && pressure.IsTemporary() {
		seconds := pressure.RetryAfterSeconds()
		c.Header("Retry-After", strconv.Itoa(seconds))
		return types.NewErrorWithStatusCode(err, types.ErrorCodeUpstreamCapacity, http.StatusTooManyRequests, types.ErrOptionWithSkipRetry())
	}
	return types.NewErrorWithStatusCode(errors.New("no healthy route available"), types.ErrorCodeNoAvailableChannel, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
}

func dispatchRetry(c *gin.Context, d *service.Dispatch, failed *model.Channel, err *types.LazuError, attempt int, elapsed time.Duration) (relayRetryPlan, *model.Channel) {
	if attempt != 0 || elapsed >= relayFirstByteBudget || c.Writer.Written() || c.Request.Context().Err() != nil ||
		common.GetContextKeyBool(c, constant.ContextKeyProtocolStreamSettle) ||
		common.GetContextKeyBool(c, constant.ContextKeyProtocolStreamTerminal) ||
		!common.GetContextKeyBool(c, constant.ContextKeyProviderAttempted) || types.IsSkipRetryError(err) ||
		!d.ReplayEligible() || !capacityReplayAllowed(c, err) || !d.ClaimRetryBudget(c.Request.Context()) {
		return relayRetryPlan{}, nil
	}
	ch, claimErr := d.Acquire(c, true, func(ch *model.Channel) bool {
		return independentUpstream(failed, ch) && middleware.CapacityFallbackProviderAllowed(c, d.Model, ch)
	})
	if claimErr != nil {
		return relayRetryPlan{}, nil
	}
	return relayRetryPlan{Retry: true, Pick: pickDifferentChannelOnly, Independent: true}, ch
}
