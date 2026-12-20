package openai

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/logger"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	openai_responses "github.com/lazu-ai/lazu/internal/protocol/textgen/codec/openai_responses"
	"github.com/lazu-ai/lazu/internal/relay/channel"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/relay/helper"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"

	"github.com/gin-gonic/gin"
)

func OaiResponsesHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.LazuError) {
	defer service.CloseResponseBodyGracefully(resp)

	// read response body
	var responsesResponse dto.OpenAIResponsesResponse
	responseBody, err := helper.ReadProviderReply(c, resp.Body)
	if err != nil {
		service.CaptureIncompleteModelResponse(c, responseBody, resp.StatusCode)
		return nil, service.UpstreamReadError(c, err)
	}
	err = common.Unmarshal(responseBody, &responsesResponse)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	if oaiError := responsesResponse.GetOpenAIError(); oaiError != nil && oaiError.Type != "" {
		return nil, types.WithOpenAIError(*oaiError, resp.StatusCode)
	}

	if responsesResponse.HasImageGenerationCall() {
		c.Set("image_generation_call", true)
		c.Set("image_generation_call_quality", responsesResponse.GetQuality())
		c.Set("image_generation_call_size", responsesResponse.GetSize())
	}

	// compute usage
	usage := &dto.Usage{}
	if responsesResponse.Usage != nil {
		applyResponsesUsage(usage, responsesResponse.Usage)
	}
	recordResponsesFinishReason(info, &responsesResponse)
	countResponsesBuiltInToolCalls(info, responsesResponse.Output)
	modelName := responsesResponse.Model
	if info.ChannelMeta != nil && info.UpstreamModelName != "" {
		modelName = info.UpstreamModelName
	}
	chatResponse := openai_responses.ResponsesResponseToChat(&responsesResponse, modelName)
	if usage.CompletionTokens == 0 {
		usage.CompletionTokens = estimateOpenAICompletionTokens(chatResponse, modelName)
		usage.OutputTokenSource = dto.UsageSourceLocalEstimate
	}
	if usage.PromptTokens == 0 && (usage.CompletionTokens > 0 || responsesResponse.Status == "completed" || responsesResponse.Status == "incomplete") {
		service.ApplyLocalPromptUsage(c, info, usage)
	}
	usage.TotalTokens = max(usage.TotalTokens, usage.PromptTokens+usage.CompletionTokens)

	if bridgesResponsesToChat(info) {
		chatResponse.Usage = *usage
		responseBody, err = common.Marshal(chatResponse)
		if err != nil {
			return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
		}
		service.AttachModelLogPayload(c, &service.ModelLogPayload{
			ResponseBody: append([]byte(nil), responseBody...),
			Usage:        chatResponse.Usage,
			StatusCode:   resp.StatusCode,
		})
		service.IOCopyBytesGracefully(c, resp, responseBody)
		return &chatResponse.Usage, nil
	}

	service.AttachModelLogPayload(c, &service.ModelLogPayload{
		ResponseBody: append([]byte(nil), responseBody...),
		Usage:        usage,
		StatusCode:   resp.StatusCode,
	})
	service.IOCopyBytesGracefully(c, resp, responseBody)
	return usage, nil
}

func OaiResponsesStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.LazuError) {
	if resp == nil || resp.Body == nil {
		logger.LogError(c, "invalid response or response body")
		return nil, types.NewError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse)
	}

	if bridgesResponsesToChat(info) {
		// a Chat client on a Responses upstream: the hub
		return chatClientResponsesStream(c, info, resp)
	}

	defer service.CloseResponseBodyGracefully(resp)

	var usage = &dto.Usage{}
	var responseTextBuilder strings.Builder
	var functionCallCount int
	functionArgumentBytes := make(map[string]int)
	unkeyedFunctionArgumentBytes := 0
	streamLog := newBoundedStreamChunks(maxBridgedStreamLogBytes)
	var lastData string
	defer func() {
		// The normal path has already archived the exchange. On early returns
		// retain the last received event for the controller's terminal hook.
		service.CaptureIncompleteModelResponse(c, []byte(lastData), resp.StatusCode)
	}()
	terminalType := ""
	// Native passthrough only: whether any event has been forwarded yet, and the
	// failure carried by a stream that failed before forwarding any.
	nativeStreamStarted := false
	delivered := false
	nativeFirstEventFailed := false
	var nativeFirstEventError *types.OpenAIError
	logicalTerminal := false

	scan := helper.StreamScannerHandlerWithTerminal(c, resp, info, func(data string) bool {
		conversionTimer := common.StartHotPathStage(common.HotPathStageProtocolStreamEvent)

		// 检查当前数据是否包含终止状态和 usage 信息
		var streamResponse dto.ResponsesStreamResponse
		if err := common.UnmarshalJsonStr(data, &streamResponse); err == nil {
			stopAfterEvent := false
			// A Responses stream reports failure in-band: the transport is a
			// healthy 200 and the provider sends `error` or `response.failed`
			// instead of output. Forwarding that first event would make the
			// attempt look successful to the controller — no error row, no
			// health signal — and would start the response, which bars any
			// retry. Hold it instead and fail the attempt for real.
			//
			// nativeStreamStarted tracks forwarded CONTENT, deliberately not
			// c.Writer.Written(): a keep-alive ping commits the SSE response
			// without carrying any content, and a stall long enough to emit
			// one is exactly when this hold matters most.
			if !nativeStreamStarted && isResponsesFailureEvent(&streamResponse) {
				nativeFirstEventFailed = true
				lastData = data
				nativeFirstEventError = responsesStreamFailureError(&streamResponse)
				conversionTimer.Finish(nil)
				return false
			}
			if streamResponse.Type == "response.completed" || streamResponse.Type == "response.incomplete" {
				r := streamResponse.Response
				if r == nil || r.Status != "" && "response."+r.Status != streamResponse.Type || r.GetOpenAIError() != nil {
					lastData = data
					conversionTimer.Finish(fmt.Errorf("invalid Responses terminal"))
					return false
				}
			}
			// A failed response can report paid reasoning without delivering a result.
			// Inspect protocol events, never the best-effort latency timestamps.
			switch streamResponse.Type {
			case "response.output_text.delta", "response.refusal.delta", "response.function_call_arguments.delta", "response.audio.delta":
				delivered = delivered || streamResponse.Delta != ""
			case "response.output_text.done", "response.refusal.done", "response.image_generation_call.partial_image":
				delivered = delivered || helper.StreamEventCarriesAnswer(data) || streamResponse.Type == "response.image_generation_call.partial_image"
			}
			if it := streamResponse.Item; it != nil {
				delivered = delivered || resultItem(*it)
			}
			nativeStreamStarted = true
			sendResponsesStreamData(c, streamResponse, data)
			switch streamResponse.Type {
			case "error", "response.cancelled", "response.canceled":
				terminalType = streamResponse.Type
				// a content-bearing native failure stays passthrough; it is a
				// protocol end and need not wait for the HTTP transfer EOF
				logicalTerminal = true
				stopAfterEvent = true
			case "response.completed", "response.incomplete", "response.failed":
				if streamResponse.Type == "response.failed" && streamResponse.Response != nil {
					for _, it := range streamResponse.Response.Output {
						delivered = delivered || resultItem(it)
					}
				}
				terminalType = streamResponse.Type
				if streamResponse.Response != nil {
					recordResponsesFinishReason(info, streamResponse.Response)
					if streamResponse.Response.Usage != nil {
						applyResponsesUsage(usage, streamResponse.Response.Usage)
					}
					if streamResponse.Response.HasImageGenerationCall() {
						c.Set("image_generation_call", true)
						c.Set("image_generation_call_quality", streamResponse.Response.GetQuality())
						c.Set("image_generation_call_size", streamResponse.Response.GetSize())
					}
				}
				logicalTerminal = true
				stopAfterEvent = true
			case "response.output_text.delta":
				// 处理输出文本
				responseTextBuilder.WriteString(streamResponse.Delta)
			case "response.refusal.delta":
				responseTextBuilder.WriteString(streamResponse.Delta)
			case "response.function_call_arguments.delta":
				responseTextBuilder.WriteString(streamResponse.Delta)
				if key := responsesFunctionArgumentKey(&streamResponse, nil); key != "" {
					functionArgumentBytes[key] += len(streamResponse.Delta)
				} else {
					unkeyedFunctionArgumentBytes += len(streamResponse.Delta)
				}
			case dto.ResponsesOutputTypeItemDone:
				// 函数调用处理
				if streamResponse.Item != nil {
					switch streamResponse.Item.Type {
					case dto.BuildInCallWebSearchCall:
						if isBillableResponsesWebSearchCall(streamResponse.Item) {
							incrementResponsesBuiltInToolCall(info, dto.BuildInToolWebSearch, dto.BuildInToolWebSearchPreview)
						}
					case dto.BuildInCallFileSearchCall:
						incrementResponsesBuiltInToolCall(info, dto.BuildInToolFileSearch)
					case dto.ResponsesOutputTypeFunctionCall:
						functionCallCount++
						responseTextBuilder.WriteString(streamResponse.Item.Name)
						observedBytes := functionArgumentBytes[responsesFunctionArgumentKey(&streamResponse, streamResponse.Item)]
						if observedBytes == 0 && unkeyedFunctionArgumentBytes > 0 {
							observedBytes = unkeyedFunctionArgumentBytes
							unkeyedFunctionArgumentBytes = 0
						}
						if len(streamResponse.Item.Arguments) > observedBytes {
							responseTextBuilder.WriteString(streamResponse.Item.Arguments[observedBytes:])
						}
					}
				}
			}
			conversionTimer.Finish(nil)
			streamLog.Add(data)
			lastData = data
			return !stopAfterEvent
		} else {
			conversionTimer.Finish(err)
			logger.LogError(c, "failed to unmarshal stream response: "+err.Error())
		}
		lastData = data
		return false
	}, func() bool { return logicalTerminal })
	terminalErr := streamClientCanceledError(c)
	if terminalErr == nil && nativeFirstEventFailed {
		service.PromptTokensForUsage(c, info)
		info.StreamFailedWithoutUsage = true
		common.SetContextKey(c, constant.ContextKeyStreamFirstEventFailed, true)
		return usage, channel.FirstEventFailure(c, nativeFirstEventError, lastData)
	}
	if logicalTerminal && terminalType != "response.completed" && terminalType != "response.incomplete" {
		// The client already received the provider failure verbatim. Report
		// an interrupted delivery without appending a second terminal frame.
		common.SetContextKey(c, constant.ContextKeyProtocolStreamTerminal, true)
		if terminalErr == nil {
			terminalErr = types.NewErrorWithStatusCode(fmt.Errorf("upstream Responses stream failed"), types.ErrorCodeUpstreamStreamFailed, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
		}
	}
	if terminalErr == nil {
		terminalErr = scan.RelayError(nativeStreamStarted || c.Writer.Written())
	}
	if terminalErr == nil && !logicalTerminal {
		// A bare [DONE] cannot complete a Responses stream.
		terminalErr = types.NewErrorWithStatusCode(fmt.Errorf("missing Responses terminal"), types.ErrorCodeBadResponseBody, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	if terminalErr != nil {
		if !service.ValidUsage(usage) {
			service.PromptTokensForUsage(c, info)
		}
		observed := observedResponsesStreamUsage(info, usage, responseTextBuilder.String(), functionCallCount)
		// The shared stream classifier distinguishes reasoning_text from
		// reasoning_summary_text deltas. An item opener alone counts as neither.
		reasoning := info.ReasoningKind == dto.ReasoningFull || info.ReasoningKind == dto.ReasoningSummary
		if (terminalType == "response.failed" || terminalType == "error") && terminalErr.GetErrorCode() == types.ErrorCodeUpstreamStreamFailed && reasoning && !delivered {
			observed = false
			common.IncrementOperationalCounter("stream.reasoning_only_failure")
		}
		info.StreamFailedWithoutUsage = !observed
		markCanceledStreamForSettlement(c, observed)
		return usage, terminalErr
	}

	if usage.CompletionTokens == 0 {
		// 计算输出文本的 token 数量
		tempStr := responseTextBuilder.String()
		if len(tempStr) > 0 || functionCallCount > 0 {
			// 非正常结束，使用输出文本的 token 数量
			completionTokens := service.CountTextToken(tempStr, info.UpstreamModelName)
			completionTokens += functionCallCount * 7
			usage.CompletionTokens = completionTokens
			usage.OutputTokenSource = dto.UsageSourceLocalEstimate
		}
	}

	if usage.PromptTokens == 0 && (usage.CompletionTokens != 0 || terminalType == "response.completed" || terminalType == "response.incomplete") {
		service.ApplyLocalPromptUsage(c, info, usage)
	}

	if usage.TotalTokens < usage.PromptTokens+usage.CompletionTokens {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
	statusCode := http.StatusOK
	streamPayload := &service.ModelLogPayload{
		ResponseChunks: streamLog.Values(),
		Metadata:       streamLog.Metadata(),
		Usage:          usage,
		IsStream:       true,
		StatusCode:     statusCode,
	}
	if lastData != "" {
		streamPayload.ResponseBody = append([]byte(nil), []byte(lastData)...)
	}
	service.RecordModelExchange(c, streamPayload)
	return usage, nil
}

// isResponsesFailureEvent reports whether a stream event is the provider
// reporting failure rather than producing output.
func isResponsesFailureEvent(event *dto.ResponsesStreamResponse) bool {
	if event == nil {
		return false
	}
	switch event.Type {
	case "error", "response.failed", "response.cancelled", "response.canceled":
		return true
	}
	return false
}

// responsesStreamFailureError pulls the provider's error out of a failure event.
// An `error` event carries it at the top level; a `response.failed` event nests
// it under the response object. Either may be absent, and the failure still
// stands on the event type alone.
func responsesStreamFailureError(event *dto.ResponsesStreamResponse) *types.OpenAIError {
	if event == nil {
		return nil
	}
	if upstreamError := event.GetOpenAIError(); upstreamError != nil {
		return upstreamError
	}
	if event.Response != nil {
		return event.Response.GetOpenAIError()
	}
	return nil
}

func responsesFunctionArgumentKey(event *dto.ResponsesStreamResponse, item *dto.ResponsesOutput) string {
	if item != nil && item.ID != "" {
		return "id:" + item.ID
	}
	if event == nil {
		return ""
	}
	if event.ItemID != "" {
		return "id:" + event.ItemID
	}
	if event.OutputIndex != nil {
		return fmt.Sprintf("output:%d", *event.OutputIndex)
	}
	return ""
}

// recordResponsesFinishReason translates how a Responses reply ended into the
// chat vocabulary the outcome row stores. The Responses API has no
// finish_reason: a reply cut off at max_output_tokens arrives as status
// "incomplete" with a reason, and without this every Codex-shaped request left
// the lane's truncation rate unmeasured.
func recordResponsesFinishReason(info *relaycommon.RelayInfo, response *dto.OpenAIResponsesResponse) {
	if info == nil || response == nil {
		return
	}
	switch response.Status {
	case "completed":
		info.FinishReason = "stop"
	case "incomplete":
		reason := ""
		if response.IncompleteDetails != nil {
			reason = response.IncompleteDetails.Reason
		}
		switch reason {
		case "max_output_tokens":
			info.FinishReason = "length"
		case "content_filter":
			info.FinishReason = "content_filter"
		default:
			info.FinishReason = "incomplete"
		}
	}
}

func applyResponsesUsage(usage *dto.Usage, responsesUsage *dto.Usage) {
	if usage == nil || responsesUsage == nil {
		return
	}

	*usage = *responsesUsage
	usage.MarkProviderUsage()
	if responsesUsage.InputTokens != 0 || responsesUsage.PromptTokens == 0 {
		usage.PromptTokens = responsesUsage.InputTokens
	}
	if responsesUsage.OutputTokens != 0 || responsesUsage.CompletionTokens == 0 {
		usage.CompletionTokens = responsesUsage.OutputTokens
	}

	if responsesUsage.InputTokensDetails != nil {
		inputDetails := *responsesUsage.InputTokensDetails
		usage.InputTokensDetails = &inputDetails
		usage.PromptTokensDetails = inputDetails
	}
	if responsesUsage.OutputTokensDetails != nil {
		outputDetails := *responsesUsage.OutputTokensDetails
		usage.OutputTokensDetails = &outputDetails
		usage.CompletionTokenDetails = outputDetails
	}
	if usage.TotalTokens < usage.PromptTokens+usage.CompletionTokens {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
}

func bridgesResponsesToChat(info *relaycommon.RelayInfo) bool {
	return info != nil && info.ProtocolPlan != nil && !info.ProtocolPlan.Native &&
		info.ProtocolPlan.ClientProtocol.Family == textgen.ProtocolOpenAIChat &&
		info.ProtocolPlan.UpstreamProtocol.Family == textgen.ProtocolOpenAIResponses
}

func incrementResponsesBuiltInToolCall(info *relaycommon.RelayInfo, toolTypes ...string) {
	if info == nil || info.ResponsesUsageInfo == nil || info.ResponsesUsageInfo.BuiltInTools == nil {
		return
	}
	for _, toolType := range toolTypes {
		if tool, exists := info.ResponsesUsageInfo.BuiltInTools[toolType]; exists && tool != nil {
			tool.CallCount++
			return
		}
	}
}

func isBillableResponsesWebSearchCall(output *dto.ResponsesOutput) bool {
	return output != nil &&
		output.Type == dto.BuildInCallWebSearchCall &&
		strings.EqualFold(output.Status, "completed") &&
		output.Action != nil &&
		strings.EqualFold(output.Action.Type, "search")
}

func countResponsesBuiltInToolCalls(info *relaycommon.RelayInfo, outputs []dto.ResponsesOutput) {
	for _, output := range outputs {
		switch output.Type {
		case dto.BuildInCallWebSearchCall:
			if isBillableResponsesWebSearchCall(&output) {
				incrementResponsesBuiltInToolCall(info, dto.BuildInToolWebSearch, dto.BuildInToolWebSearchPreview)
			}
		case dto.BuildInCallFileSearchCall:
			incrementResponsesBuiltInToolCall(info, dto.BuildInToolFileSearch)
		}
	}
}

func resultItem(it dto.ResponsesOutput) bool {
	switch it.Type {
	case "reasoning":
		return false
	case "message":
		for _, part := range it.Content {
			if part.Text != "" || part.Refusal != "" || part.Type != "output_text" && part.Type != "refusal" {
				return true
			}
		}
		return false
	default:
		return true
	}
}
