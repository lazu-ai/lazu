package controller

import (
	"fmt"
	"strings"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/httperr"
	"github.com/lazu-ai/lazu/internal/logger"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/relay"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/relay/helper"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func writeRelayError(c *gin.Context, relayFormat types.RelayFormat, ws *websocket.Conn, lazuErr *types.LazuError) {
	requestID := c.GetString(common.RequestIdKey)
	if requestID != "" {
		c.Header("X-Request-Id", requestID)
	}
	wire := lazuErr.Wire()
	if wire.ID != "" {
		c.Header("X-Lazu-Error", wire.ID)
	}
	info := relaycommon.RequestInfo(c)
	httperr.ApplyAction(c, wire.Code, wire.Status, info != nil && info.IsGeneration() && info.LastDispatch() != nil && !info.CanSendAgain())
	if wire.Audience != types.AudienceCustomer {
		// Operator and internal causes are answered with a neutral sentence;
		// keep the catalog cause with the request ID for diagnostics.
		logger.LogError(c.Request.Context(), fmt.Sprintf("%s %s request_id=%s cause=%s",
			wire.ID, lazuErr.GetErrorCode(), requestID, relayDiagnostic(lazuErr)))
	}
	// The retries are spent and this is what the customer's client will print,
	// so it is the last chance to say what they can do about it.
	annotateLaneFailure(c, lazuErr)
	common.SetContextKey(c, constant.ContextKeyRequestErrorMessage, relayDiagnostic(lazuErr))
	common.SetContextKey(c, constant.ContextKeyRequestErrorCode, string(lazuErr.GetErrorCode()))
	common.SetContextKey(c, constant.ContextKeyRequestErrorType, string(lazuErr.GetErrorType()))
	if common.GetContextKeyBool(c, constant.ContextKeyProtocolStreamTerminal) {
		return
	}

	switch relayFormat {
	case types.RelayFormatDecisions:
		httperr.WriteOpenAI(c, lazuErr)
		return
	case types.RelayFormatOpenAIRealtime:
		openAIError := lazuErr.ToOpenAIError()
		openAIError.RequestID = requestID
		openAIError.Message = httperr.SafeMessage(c, openAIError.Message)
		helper.WssError(c, ws, openAIError)
	case types.RelayFormatClaude:
		relay.WriteClaudeError(c, wire.MessagesStatus, lazuErr)
	default:
		if common.GetContextKeyBool(c, constant.ContextKeyIsStream) ||
			strings.HasPrefix(c.Writer.Header().Get("Content-Type"), "text/event-stream") {
			relay.SafeStreamLazuErrorForFormat(c, relayFormat, lazuErr)
			return
		}
		openAIError := lazuErr.ToOpenAIError()
		openAIError.RequestID = requestID
		openAIError.Message = httperr.SafeMessage(c, openAIError.Message)
		c.JSON(httperr.JSONStatus(c, wire.Status), gin.H{
			"error": openAIError,
		})
	}
}

func stampRelayResult(c *gin.Context, other map[string]any, err *types.LazuError) {
	w := err.Wire()
	status := w.Status
	if c.Request != nil && strings.HasPrefix(c.Request.URL.Path, "/v1/messages") {
		status = w.MessagesStatus
	}
	other["gateway_status"] = status
	client := httperr.ClientStatus(status)
	if c.Writer != nil && c.Writer.Written() {
		client = c.Writer.Status()
	}
	other["client_status"] = client
	info := relaycommon.RequestInfo(c)
	blocked := info != nil && info.IsGeneration() && info.LastDispatch() != nil && !info.CanSendAgain()
	other["client_action"] = httperr.ClientAction(w.Code, status, blocked)
	if client == 200 {
		other["delivery_status"] = "interrupted"
	} else {
		other["delivery_status"] = "failed"
	}
}

// recordRelayRejection persists a relay failure that no channel produced.
// Channel errors go through processChannelError, which already writes both the
// DB row and the file entry and then marks "error_logged_to_file"; this path
// covers everything rejected before/instead of an upstream call — budget
// limits (member/key/project), insufficient quota, invalid requests.
//
// A request attributed to a team project must reach the logs table: the
// console's project attention aggregate, the "被拒 N 次" chips and the
// result=rejected&reason=<code> filter all read it. Non-project traffic keeps
// the previous file-only behaviour byte for byte.
func recordRelayRejection(c *gin.Context, lazuErr *types.LazuError) {
	if lazuErr == nil || c.GetBool("error_logged_to_file") || !types.IsRecordErrorLog(lazuErr) {
		return
	}

	userId := c.GetInt("id")
	tokenName := c.GetString("token_name")
	// "original_model" only exists once a channel was picked; budget rejections
	// fire before that, so fall back to the model the request asked for.
	modelName := common.RequestedModelName(c)
	tokenId := c.GetInt("token_id")
	userGroup := c.GetString("group")
	username := c.GetString("username")

	other := make(map[string]interface{})
	if c.Request != nil && c.Request.URL != nil {
		other["request_path"] = c.Request.URL.Path
		other["request_method"] = c.Request.Method
	}
	other["request_id"] = c.GetString(common.RequestIdKey)
	other["duration_ms"] = service.RequestDurationMS(c)
	other["usage_unavailable"] = true
	other["any_provider_attempted"] = common.GetContextKeyBool(c, constant.ContextKeyAnyProviderAttempted)
	other["error_type"] = string(lazuErr.GetErrorType())
	other["error_code"] = string(lazuErr.GetErrorCode())
	other["status_code"] = lazuErr.StatusCode
	stampRelayResult(c, other, lazuErr)

	// RecordErrorLog reads RejectionReason from ContextKeyRequestErrorCode
	// (set by writeRelayError just above) and falls back to other["error_code"];
	// either way the column holds the contract code, not a message.
	if common.GetContextKeyInt(c, constant.ContextKeyProjectID) > 0 && model.TelemetryDB() != nil {
		model.RecordErrorLog(c, userId, 0, modelName, tokenName, relayDiagnostic(lazuErr), tokenId, int(service.RequestDurationMS(c)/1000),
			common.GetContextKeyBool(c, constant.ContextKeyIsStream), userGroup, other)
	}

	// 记录非渠道错误到错误日志文件（渠道错误已在 processChannelError 中记录）
	if !constant.ErrorLogEnabled {
		return
	}
	service.RecordErrorLogToFile(service.ErrorLogEntry{
		ErrorCode:         lazuErr.GetErrorCode(),
		ProviderAttempted: common.GetContextKeyBool(c, constant.ContextKeyAnyProviderAttempted),
		UserId:            userId,
		Username:          username,
		ChannelId:         0,
		ModelName:         modelName,
		TokenName:         tokenName,
		TokenId:           tokenId,
		Content:           relayDiagnostic(lazuErr),
		UseTime:           int(service.RequestDurationMS(c) / 1000),
		IsStream:          common.GetContextKeyBool(c, constant.ContextKeyIsStream),
		Group:             userGroup,
		// Use the real client IP from our trusted proxy chain;
		// c.ClientIP() returns the proxy peer address, which is
		// useless for triage.
		Ip:    common.GetRealClientIP(c),
		Other: other,
	})
}

// Providers and decoders may echo credentials, prompts and signed URLs
// in free-form errors. Only the encrypted exchange stores those bytes.
func relayDiagnostic(err *types.LazuError) string {
	return types.CatalogMessage(err.GetErrorCode(), nil)
}
