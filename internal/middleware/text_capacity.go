package middleware

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/requestpath"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"
)

// The native Gemini routes also carry embeddings, countTokens and media.
// Only generateContent and streamGenerateContent have a parsed text request.
func textRequest(c *gin.Context) bool {
	// Preflight and the reserved question generator belong to the parent
	// Decisions request and have a dedicated generation limit.
	if call := common.InternalRelayCallStateFromContext(c.Request.Context()); call != nil && (call.Preflight || call.Reservation != nil) {
		return false
	}
	switch c.Request.URL.Path {
	case "/v1/chat/completions", "/v1/completions", "/v1/messages", "/v1/responses":
		return true
	}
	if !strings.Contains(c.Request.URL.Path, "/models/") {
		return false
	}
	_, ok := common.GetContextKey(c, constant.ContextKeyTextgenParsed)
	return ok
}

func admitText(c *gin.Context, policy dto.TextCapacity) *requestpath.TextLease {
	limits := policy.Effective(time.Now().Unix())
	admissionPhase := common.StartRelayPhase(c, "gateway_text_admission_ms")
	payer := rateLimitUserIDFromContext(c)
	ticket, _ := common.GetContextKeyType[*requestpath.TextTicket](c, constant.ContextKeyTextTicket)
	lease, window := ticket.Claim(payer, limits)
	var err error
	if lease == nil {
		lease, window, err = requestpath.AcquireText(c.Request.Context(), payer, limits)
	}
	admissionPhase.Finish()
	if common.HotPathMetricsEnabled {
		if timing := common.RelayTimingFromContext(c); timing != nil {
			timing.AddPhase("gateway_text_wait_ms", window.Waited)
		}
	}
	if err != nil && c.Request.Context().Err() != nil {
		c.Abort()
		return nil
	}
	if err != nil && !errors.Is(err, requestpath.ErrTextConcurrency) && !errors.Is(err, requestpath.ErrTextRPM) {
		common.SysError("text capacity check unavailable: " + err.Error())
		abortWithCode(c, types.ErrorCodeGatewayOverloaded)
		return nil
	}
	c.Header("X-RateLimit-Limit-Requests", strconv.Itoa(limits.RPM))
	c.Header("X-RateLimit-Remaining-Requests", strconv.Itoa(window.Remaining))
	c.Header("X-RateLimit-Limit-Concurrency", strconv.Itoa(limits.Concurrency))
	c.Header("X-RateLimit-Remaining-Concurrency", strconv.Itoa(window.Free))
	if err != nil {
		c.Header("Retry-After", strconv.Itoa(window.RetryAfter))
		code, limit := types.ErrorCodeTextRPMExceeded, limits.RPM
		if errors.Is(err, requestpath.ErrTextConcurrency) {
			code, limit = types.ErrorCodeConcurrencyLimitExceeded, limits.Concurrency
		}
		abortWithCode(c, code, types.D{"limit": limit, "retry_after": window.RetryAfter})
		return nil
	}
	c.Request = c.Request.WithContext(service.WithCapacityWaitBudget(c.Request.Context(), requestpath.TextWaitBudget-window.Waited))
	return lease
}
