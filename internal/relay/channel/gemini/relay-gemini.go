package gemini

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	geminicodec "github.com/lazu-ai/lazu/internal/protocol/textgen/codec/gemini"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"

	"github.com/gin-gonic/gin"
)

// https://cloud.google.com/vertex-ai/generative-ai/docs/model-reference/inference?hl=zh-cn#blob
var geminiSupportedMimeTypes = map[string]bool{
	"application/pdf": true,
	"audio/mpeg":      true,
	"audio/mp3":       true,
	"audio/wav":       true,
	"image/png":       true,
	"image/jpeg":      true,
	"image/webp":      true,
	"text/plain":      true,
	"video/mov":       true,
	"video/mpeg":      true,
	"video/mp4":       true,
	"video/mpg":       true,
	"video/avi":       true,
	"video/wmv":       true,
	"video/mpegps":    true,
	"video/flv":       true,
}

// Helper function to get a list of supported MIME types for error messages
func getSupportedMimeTypesList() []string {
	keys := make([]string, 0, len(geminiSupportedMimeTypes))
	for k := range geminiSupportedMimeTypes {
		keys = append(keys, k)
	}
	return keys
}

// recordGeminiFinishReason keeps how a Gemini reply ended for the outcome row,
// in the chat vocabulary every other channel reports.
func recordGeminiFinishReason(info *relaycommon.RelayInfo, response *dto.GeminiChatResponse) {
	if info == nil || response == nil {
		return
	}
	for _, candidate := range response.Candidates {
		if candidate.FinishReason == nil || *candidate.FinishReason == "" {
			continue
		}
		switch *candidate.FinishReason {
		case "STOP":
			info.FinishReason = constant.FinishReasonStop
		case "MAX_TOKENS":
			info.FinishReason = constant.FinishReasonLength
		case "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "IMAGE_SAFETY":
			info.FinishReason = constant.FinishReasonContentFilter
		default:
			info.FinishReason = strings.ToLower(*candidate.FinishReason)
		}
		return
	}
}

func GeminiEmbeddingHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.LazuError) {
	defer service.CloseResponseBodyGracefully(resp)

	responseBody, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, types.NewOpenAIError(readErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	var geminiResponse dto.GeminiBatchEmbeddingResponse
	if jsonErr := common.Unmarshal(responseBody, &geminiResponse); jsonErr != nil {
		return nil, types.NewOpenAIError(jsonErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	// convert to openai format response
	openAIResponse := dto.OpenAIEmbeddingResponse{
		Object: "list",
		Data:   make([]dto.OpenAIEmbeddingResponseItem, 0, len(geminiResponse.Embeddings)),
		Model:  info.UpstreamModelName,
	}

	for i, embedding := range geminiResponse.Embeddings {
		openAIResponse.Data = append(openAIResponse.Data, dto.OpenAIEmbeddingResponseItem{
			Object:    "embedding",
			Embedding: embedding.Values,
			Index:     i,
		})
	}

	// calculate usage
	// https://ai.google.dev/gemini-api/docs/pricing?hl=zh-cn#text-embedding-004
	// Google has not yet clarified how embedding models will be billed
	// refer to openai billing method to use input tokens billing
	// https://platform.openai.com/docs/guides/embeddings#what-are-embeddings
	promptTokens := service.PromptTokensForUsage(c, info)
	usage := &dto.Usage{
		PromptTokens:     promptTokens,
		CompletionTokens: 0,
		TotalTokens:      promptTokens,
	}
	service.ApplyLocalPromptUsage(c, info, usage)
	openAIResponse.Usage = *usage

	jsonResponse, jsonErr := common.Marshal(openAIResponse)
	if jsonErr != nil {
		return nil, types.NewOpenAIError(jsonErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	service.IOCopyBytesGracefully(c, resp, jsonResponse)
	return usage, nil
}

func GeminiImageContentHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.LazuError) {
	responseBody, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, types.NewOpenAIError(readErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	_ = resp.Body.Close()

	var geminiResponse dto.GeminiChatResponse
	if jsonErr := common.Unmarshal(responseBody, &geminiResponse); jsonErr != nil {
		return nil, types.NewOpenAIError(jsonErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	fallback := 0
	if geminiResponse.UsageMetadata.PromptTokenCount+geminiResponse.UsageMetadata.ToolUsePromptTokenCount <= 0 {
		fallback = service.PromptTokensForUsage(c, info)
	}
	data, usage := geminicodec.ContentImages(&geminiResponse, fallback)
	if len(data) == 0 {
		if reason, blocked := geminicodec.ImageBlockReason(&geminiResponse); blocked {
			// A refusal, not a broken reply: the same prompt is refused again,
			// so the caller hears it as the content-policy error.
			return nil, types.NewError(errors.New("no images generated: blocked by the model's safety filter ("+reason+")"), types.ErrorCodePromptBlocked)
		}
		return nil, types.NewOpenAIError(errors.New("no images generated"+geminiFinishReasonSuffix(&geminiResponse)), types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	return writeImageResponse(c, info, resp.StatusCode, data, usage)
}

// geminiFinishReasonSuffix names how the first candidate ended, so a reply
// without an image says why in the log.
func geminiFinishReasonSuffix(response *dto.GeminiChatResponse) string {
	for _, candidate := range response.Candidates {
		if candidate.FinishReason != nil && *candidate.FinishReason != "" {
			return " (finish reason " + *candidate.FinishReason + ")"
		}
	}
	return ""
}

func GeminiImageHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.LazuError) {
	responseBody, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, types.NewOpenAIError(readErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	_ = resp.Body.Close()

	var geminiResponse dto.GeminiImageResponse
	if jsonErr := common.Unmarshal(responseBody, &geminiResponse); jsonErr != nil {
		return nil, types.NewOpenAIError(jsonErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	if len(geminiResponse.Predictions) == 0 {
		return nil, types.NewOpenAIError(errors.New("no images generated"), types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	data, usage := geminicodec.PredictedImages(&geminiResponse)
	return writeImageResponse(c, info, resp.StatusCode, data, usage)
}

func writeImageResponse(c *gin.Context, info *relaycommon.RelayInfo, status int, data []dto.ImageData, usage *dto.Usage) (*dto.Usage, *types.LazuError) {
	if len(data) == 0 {
		return nil, types.NewErrorWithStatusCode(errors.New("no usable images"), types.ErrorCodeBadResponseBody, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	quote := service.BuildTextBillingQuote(c, info, usage, "")
	service.AnnotateUsageCost(c, usage, quote.Quote)
	body, err := json.Marshal(dto.ImageResponse{Created: common.GetTimestamp(), Data: data, Usage: usage})
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}
	c.Writer.Header().Set("Content-Type", "application/json")
	c.Writer.WriteHeader(status)
	_, _ = c.Writer.Write(body)
	return usage, nil
}
