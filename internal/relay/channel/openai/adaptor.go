package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/capture"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	modelpkg "github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	"github.com/lazu-ai/lazu/internal/relay/channel"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/relay/common_handler"
	relayconstant "github.com/lazu-ai/lazu/internal/relay/constant"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"
	"github.com/lazu-ai/lazu/packages/domain/providercap"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type Adaptor struct {
	ChannelType    int
	ResponseFormat string
}

func (a *Adaptor) ConvertVideoRequest(_ *gin.Context, _ *relaycommon.RelayInfo, request dto.VideoRequest) (any, error) {
	return dto.OpenAIVideoRequest{
		Model:          request.Model,
		Prompt:         request.Prompt,
		Seconds:        request.Seconds,
		Size:           request.Size,
		AspectRatio:    request.AspectRatio,
		Quality:        request.Quality,
		ResponseFormat: request.ResponseFormat,
		User:           request.User,
	}, nil
}

func (a *Adaptor) Init(info *relaycommon.RelayInfo) {
	a.ChannelType = info.ChannelType

	// initialize ThinkingContentInfo when thinking_to_content is enabled
	if info.ChannelSetting.ThinkingToContent {
		info.ThinkingContentInfo = relaycommon.ThinkingContentInfo{
			IsFirstThinkingContent:  true,
			SendLastThinkingContent: false,
			HasSentThinkingContent:  false,
		}
	}
}

func (a *Adaptor) GetRequestURL(info *relaycommon.RelayInfo) (string, error) {
	if info.RelayMode == relayconstant.RelayModeRealtime {
		if strings.HasPrefix(info.ChannelBaseUrl, "https://") {
			baseUrl := strings.TrimPrefix(info.ChannelBaseUrl, "https://")
			baseUrl = "wss://" + baseUrl
			info.ChannelBaseUrl = baseUrl
		} else if strings.HasPrefix(info.ChannelBaseUrl, "http://") {
			baseUrl := strings.TrimPrefix(info.ChannelBaseUrl, "http://")
			baseUrl = "ws://" + baseUrl
			info.ChannelBaseUrl = baseUrl
		}
	}
	switch info.ChannelType {
	case constant.ChannelTypeCustom:
		url := info.ChannelBaseUrl
		url = strings.Replace(url, "{model}", info.UpstreamModelName, -1)
		return url, nil
	default:
		// a planned attempt goes to the endpoint its plan chose, a bridged
		// Claude or Gemini client included (both are always planned)
		requestPath := info.RequestURLPath
		if info.NestedImage != nil {
			requestPath = "/v1/images/generations"
		}
		if info.ProtocolPlan != nil {
			switch info.ProtocolPlan.UpstreamProtocol.Family {
			case textgen.ProtocolOpenAIResponses:
				if info.ProtocolPlan.UpstreamProtocol.Dialect == providercap.DialectAzureOpenAI {
					return azureResponsesRequestURL(info.ChannelBaseUrl, info.ChannelOtherSettings.AzureResponsesVersion)
				}
				requestPath = "/v1/responses"
			case textgen.ProtocolOpenAIChat:
				if info.ProtocolPlan.UpstreamProtocol.Dialect == providercap.DialectAzureOpenAI {
					return azureChatRequestURL(info.ChannelBaseUrl, info.ChannelOtherSettings.AzureResponsesVersion, info.UpstreamModelName)
				}
				requestPath = "/v1/chat/completions"
			}
		}
		return relaycommon.GetFullRequestURL(info.ChannelBaseUrl, requestPath, info.ChannelType), nil
	}
}

func azureResponsesRequestURL(baseURL, configuredVersion string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid Azure OpenAI base URL %q", baseURL)
	}
	version := strings.TrimSpace(configuredVersion)
	if version == "" {
		version = "preview"
	}
	route := "/openai/responses"
	if strings.EqualFold(version, "preview") || strings.EqualFold(version, "latest") {
		route = "/openai/v1/responses"
	}
	parsed.Path = azurePathPrefix(parsed.Path) + route
	parsed.RawPath = ""
	query := parsed.Query()
	query.Set("api-version", version)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func azureChatRequestURL(baseURL, configuredVersion, deployment string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid Azure OpenAI base URL %q", baseURL)
	}
	version := strings.TrimSpace(configuredVersion)
	route := "/openai/v1/chat/completions"
	query := parsed.Query()
	if version != "" && !strings.EqualFold(version, "preview") && !strings.EqualFold(version, "latest") {
		deployment = strings.TrimSpace(deployment)
		if deployment == "" {
			return "", fmt.Errorf("Azure OpenAI deployment name is required for API version %q", version)
		}
		route = "/openai/deployments/" + deployment + "/chat/completions"
		query.Set("api-version", version)
	} else {
		query.Del("api-version")
	}
	parsed.Path = azurePathPrefix(parsed.Path) + route
	parsed.RawPath = ""
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func azurePathPrefix(value string) string {
	path := strings.TrimRight(value, "/")
	lowerPath := strings.ToLower(path)
	if index := strings.Index(lowerPath, "/openai"); index >= 0 {
		boundary := index + len("/openai")
		if boundary == len(path) || path[boundary] == '/' {
			path = path[:index]
		}
	}
	return strings.TrimRight(path, "/")
}

func (a *Adaptor) SetupRequestHeader(c *gin.Context, header *http.Header, info *relaycommon.RelayInfo) error {
	if info.ChannelMeta != nil && info.ChannelOtherSettings.CodexClientOnly && !common.IsCodexResponsesRequest(c.Request) {
		return errors.New("channel requires an original Codex Responses request")
	}
	channel.SetupApiRequestHeader(info, c, header)
	if info.ChannelType == constant.ChannelTypeOpenAI && "" != info.Organization {
		header.Set("OpenAI-Organization", info.Organization)
	}
	if info.RelayMode == relayconstant.RelayModeRealtime {
		swp := c.Request.Header.Get("Sec-WebSocket-Protocol")
		if swp != "" {
			items := []string{
				"realtime",
				"openai-insecure-api-key." + info.ApiKey,
				"openai-beta.realtime-v1",
			}
			header.Set("Sec-WebSocket-Protocol", strings.Join(items, ","))
			//req.Header.Set("Sec-WebSocket-Key", c.Request.Header.Get("Sec-WebSocket-Key"))
			//req.Header.Set("Sec-Websocket-Extensions", c.Request.Header.Get("Sec-Websocket-Extensions"))
			//req.Header.Set("Sec-Websocket-Version", c.Request.Header.Get("Sec-Websocket-Version"))
		} else {
			header.Set("openai-beta", "realtime=v1")
			header.Set("Authorization", "Bearer "+info.ApiKey)
		}
	} else if info.ProtocolPlan != nil && info.ProtocolPlan.UpstreamProtocol.Dialect == providercap.DialectAzureOpenAI {
		// Azure accepts either an api-key credential or an explicitly configured
		// Entra bearer token. Header overrides are applied before this adaptor, so
		// preserve either explicit form and synthesize api-key only when absent.
		if header.Get("Authorization") == "" && header.Get("api-key") == "" {
			header.Set("api-key", info.ApiKey)
		}
	} else {
		header.Set("Authorization", "Bearer "+info.ApiKey)
	}
	return nil
}

func (a *Adaptor) ConvertOpenAIRequest(c *gin.Context, info *relaycommon.RelayInfo, request *dto.GeneralOpenAIRequest) (any, error) {
	if request == nil {
		return nil, errors.New("request is nil")
	}
	if info.ChannelType != constant.ChannelTypeOpenAI {
		request.StreamOptions = nil
	}
	// every sampling field left out of the request, said once to the client
	// at the end (relaycommon.WarnSamplingRefused)
	var dropped []string
	if strings.HasPrefix(info.UpstreamModelName, "o") || strings.HasPrefix(info.UpstreamModelName, "gpt-5") {
		if request.MaxCompletionTokens == 0 && request.MaxTokens != 0 {
			request.MaxCompletionTokens = request.MaxTokens
			request.MaxTokens = 0
		}

		// the o series and gpt-5 (but its chat model) take no temperature
		if strings.HasPrefix(info.UpstreamModelName, "o") || info.UpstreamModelName != "gpt-5-chat-latest" {
			if request.Temperature != nil {
				dropped = append(dropped, "temperature")
			}
			request.Temperature = nil
		}

		info.ReasoningEffort = request.ReasoningEffort

		// o系列模型developer适配（o1-mini除外）
		if !strings.HasPrefix(info.UpstreamModelName, "o1-mini") && !strings.HasPrefix(info.UpstreamModelName, "o1-preview") {
			//修改第一个Message的内容，将system改为developer
			if len(request.Messages) > 0 && request.Messages[0].Role == "system" {
				request.Messages[0].Role = "developer"
			}
		}
	}

	if chatToolsNeedReasoningOff(info, request) {
		request.ReasoningEffort = "none"
	}

	if request.Temperature != nil || request.TopP != nil {
		effort := request.ReasoningEffort
		if effort == "" && len(request.Reasoning) > 0 {
			effort = gjson.GetBytes(request.Reasoning, "effort").Str
		}
		dropped = append(dropped, dropSampling(samplingRefusedWhileReasoning(info, effort), &request.Temperature, &request.TopP)...)
	}
	relaycommon.WarnSamplingRefused(c, info, dropped)

	return request, nil
}

// dropSampling clears the refused fields of a typed request and names the
// ones the request carried, for the client's warning.
func dropSampling(refused []string, temperature, topP **float64) []string {
	var dropped []string
	for _, field := range refused {
		switch field {
		case "temperature":
			if *temperature != nil {
				dropped = append(dropped, field)
			}
			*temperature = nil
		case "top_p":
			if *topP != nil {
				dropped = append(dropped, field)
			}
			*topP = nil
		}
	}
	return dropped
}

// chatToolsNeedReasoningOff mirrors the semantic attempt's rule on the native
// Chat wire: a model that takes tools on Chat only with reasoning off gets
// reasoning_effort "none" when the client sent tools and no effort of its own.
// Only an official OpenAI surface is touched; what a chat-compatible reseller
// does with the field is its own business.
func chatToolsNeedReasoningOff(info *relaycommon.RelayInfo, request *dto.GeneralOpenAIRequest) bool {
	if info == nil || info.ProtocolPlan == nil || !info.ProtocolPlan.Native ||
		info.ProtocolPlan.UpstreamProtocol.Dialect != "openai" {
		return false
	}
	if request.ReasoningEffort != "" || len(request.Reasoning) > 0 || len(request.Tools) == 0 {
		return false
	}
	if choice, ok := request.ToolChoice.(string); ok && choice == "none" {
		return false
	}
	return modelpkg.ChatToolsNeedReasoningOff(info.UpstreamModelName)
}

func (a *Adaptor) ConvertRerankRequest(c *gin.Context, relayMode int, request dto.RerankRequest) (any, error) {
	return request, nil
}

func (a *Adaptor) ConvertEmbeddingRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.EmbeddingRequest) (any, error) {
	return request, nil
}

func (a *Adaptor) ConvertAudioRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.AudioRequest) (io.Reader, error) {
	a.ResponseFormat = request.ResponseFormat
	if info.RelayMode == relayconstant.RelayModeAudioSpeech {
		jsonData, err := json.Marshal(request)
		if err != nil {
			return nil, fmt.Errorf("error marshalling object: %w", err)
		}
		return bytes.NewReader(jsonData), nil
	} else {
		var requestBody bytes.Buffer
		writer := multipart.NewWriter(&requestBody)

		writer.WriteField("model", request.Model)

		// 获取所有表单字段
		formData := c.Request.PostForm

		// 遍历表单字段并打印输出
		for key, values := range formData {
			if key == "model" {
				continue
			}
			for _, value := range values {
				writer.WriteField(key, value)
			}
		}

		// 添加文件字段
		file, header, err := c.Request.FormFile("file")
		if err != nil {
			return nil, errors.New("file is required")
		}
		defer file.Close()

		part, err := writer.CreateFormFile("file", header.Filename)
		if err != nil {
			return nil, errors.New("create form file failed")
		}
		if _, err := io.Copy(part, file); err != nil {
			return nil, errors.New("copy file failed")
		}

		// 关闭 multipart 编写器以设置分界线
		writer.Close()
		c.Request.Header.Set("Content-Type", writer.FormDataContentType())
		return &requestBody, nil
	}
}

func (a *Adaptor) ConvertImageRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.ImageRequest) (any, error) {
	if info != nil && info.ChannelMeta != nil {
		if rule := info.ChannelOtherSettings.NestedImage(info.OriginModelName); rule.ImageProfile != "" {
			if len(info.ParamOverride) != 0 {
				return nil, errors.New("image task overrides are not supported")
			}
			out, err := rule.ConvertNestedImage(request, c.Request.MultipartForm, info.RelayMode == relayconstant.RelayModeImagesEdits)
			if err != nil {
				return nil, err
			}
			info.NestedImage = &out
			c.Request.Header.Set("Content-Type", "application/json")
			return out, nil
		}
	}
	if dto.IsSeedream(request.Model) {
		if info.RelayMode == relayconstant.RelayModeImagesEdits {
			return nil, errors.New("Seedream editing uses JSON image on /v1/images/generations")
		}
		request.N = 0
		return request, nil
	}
	switch info.RelayMode {
	case relayconstant.RelayModeImagesEdits:

		var requestBody bytes.Buffer
		writer := multipart.NewWriter(&requestBody)

		writer.WriteField("model", request.Model)
		// 使用已解析的 multipart 表单，避免重复解析
		mf := c.Request.MultipartForm
		if mf == nil {
			if _, err := c.MultipartForm(); err != nil {
				return nil, errors.New("failed to parse multipart form")
			}
			mf = c.Request.MultipartForm
		}

		// 写入所有非文件字段
		if mf != nil {
			for key, values := range mf.Value {
				if key == "model" {
					continue
				}
				for _, value := range values {
					writer.WriteField(key, value)
				}
			}
		}

		if mf != nil && mf.File != nil {
			// Check if "image" field exists in any form, including array notation
			var imageFiles []*multipart.FileHeader
			var exists bool

			// First check for standard "image" field
			if imageFiles, exists = mf.File["image"]; !exists || len(imageFiles) == 0 {
				// If not found, check for "image[]" field
				if imageFiles, exists = mf.File["image[]"]; !exists || len(imageFiles) == 0 {
					// If still not found, iterate through all fields to find any that start with "image["
					foundArrayImages := false
					for fieldName, files := range mf.File {
						if strings.HasPrefix(fieldName, "image[") && len(files) > 0 {
							foundArrayImages = true
							imageFiles = append(imageFiles, files...)
						}
					}

					// If no image fields found at all
					if !foundArrayImages && (len(imageFiles) == 0) {
						return nil, errors.New("image is required")
					}
				}
			}

			// Process all image files
			for i, fileHeader := range imageFiles {
				file, err := fileHeader.Open()
				if err != nil {
					return nil, fmt.Errorf("failed to open image file %d: %w", i, err)
				}

				// If multiple images, use image[] as the field name
				fieldName := "image"
				if len(imageFiles) > 1 {
					fieldName = "image[]"
				}

				// Determine MIME type based on file extension
				mimeType := detectImageMimeType(fileHeader.Filename)

				// Create a form file with the appropriate content type
				h := make(textproto.MIMEHeader)
				h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fieldName, fileHeader.Filename))
				h.Set("Content-Type", mimeType)

				part, err := writer.CreatePart(h)
				if err != nil {
					return nil, fmt.Errorf("create form part failed for image %d: %w", i, err)
				}

				if _, err := io.Copy(part, file); err != nil {
					return nil, fmt.Errorf("copy file failed for image %d: %w", i, err)
				}

				// 复制完立即关闭，避免在循环内使用 defer 占用资源
				_ = file.Close()
			}

			// Handle mask file if present
			if maskFiles, exists := mf.File["mask"]; exists && len(maskFiles) > 0 {
				maskFile, err := maskFiles[0].Open()
				if err != nil {
					return nil, errors.New("failed to open mask file")
				}
				// 复制完立即关闭，避免在循环内使用 defer 占用资源

				// Determine MIME type for mask file
				mimeType := detectImageMimeType(maskFiles[0].Filename)

				// Create a form file with the appropriate content type
				h := make(textproto.MIMEHeader)
				h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="mask"; filename="%s"`, maskFiles[0].Filename))
				h.Set("Content-Type", mimeType)

				maskPart, err := writer.CreatePart(h)
				if err != nil {
					return nil, errors.New("create form file failed for mask")
				}

				if _, err := io.Copy(maskPart, maskFile); err != nil {
					return nil, errors.New("copy mask file failed")
				}
				_ = maskFile.Close()
			}
		} else {
			return nil, errors.New("no multipart form data found")
		}

		// 关闭 multipart 编写器以设置分界线
		writer.Close()
		c.Request.Header.Set("Content-Type", writer.FormDataContentType())
		return &requestBody, nil

	default:
		return request, nil
	}
}

// detectImageMimeType determines the MIME type based on the file extension
func detectImageMimeType(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		// Try to detect from extension if possible
		if strings.HasPrefix(ext, ".jp") {
			return "image/jpeg"
		}
		// Default to png as a fallback
		return "image/png"
	}
}

func (a *Adaptor) ConvertOpenAIResponsesRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.OpenAIResponsesRequest) (any, error) {
	if request.Reasoning != nil {
		info.ReasoningEffort = request.Reasoning.Effort
	}
	if request.Temperature != nil || request.TopP != nil {
		effort := ""
		if request.Reasoning != nil {
			effort = request.Reasoning.Effort
		}
		relaycommon.WarnSamplingRefused(c, info, dropSampling(samplingRefusedWhileReasoning(info, effort), &request.Temperature, &request.TopP))
	}
	return request, nil
}

func (a *Adaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	if info.RelayMode == relayconstant.RelayModeResponses {
		video, _ := common.GetContextKeyType[*modelpkg.File](c, constant.ContextKeyVideoFile)
		if video != nil || (info.ProtocolPlan != nil && info.ProtocolPlan.Features.Has(textgen.FeatureInputVideo)) {
			return a.doVideoRequest(c, info, requestBody, video)
		}
	}
	if info.RelayMode == relayconstant.RelayModeAudioTranscription ||
		info.RelayMode == relayconstant.RelayModeAudioTranslation ||
		info.RelayMode == relayconstant.RelayModeImagesEdits {
		return channel.DoFormRequest(a, c, info, requestBody)
	} else {
		return channel.DoApiRequest(a, c, info, requestBody)
	}
}

const (
	defaultVideoRequestTimeoutSeconds = 120
	videoReadRetryBudget              = 45 * time.Second
)

// The upload and the native Responses call share one deadline. Only the
// inference is a provider attempt. Never capture the staged file or its ID.
func (a *Adaptor) doVideoRequest(c *gin.Context, info *relaycommon.RelayInfo, body io.Reader, file *modelpkg.File) (*http.Response, error) {
	seconds := common.GetEnvOrDefault("LAZU_VIDEO_REQUEST_TIMEOUT_SECONDS", defaultVideoRequestTimeoutSeconds)
	if seconds <= 0 {
		seconds = defaultVideoRequestTimeoutSeconds
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Duration(seconds)*time.Second)
	var cleanup func()
	handedOff := false
	defer func() {
		if !handedOff {
			cancel()
			if cleanup != nil {
				cleanup()
			}
		}
	}()
	fail := func(status int, reason string) error {
		switch ctx.Err() {
		case context.DeadlineExceeded:
			status, reason = http.StatusGatewayTimeout, "Video processing timed out."
		case context.Canceled:
			status, reason = 499, "Video processing canceled."
		}
		return types.NewErrorWithStatusCode(errors.New(reason), types.ErrorCodeVideoStagingFailed, status,
			types.ErrOptionWithDetails(types.D{"reason": reason}), types.ErrOptionWithSkipRetry())
	}
	caps := info.ChannelOtherSettings.GetCapabilities()
	if file == nil || caps == nil || caps.VideoMaxBytes <= 0 ||
		info.ProtocolPlan == nil || !info.ProtocolPlan.Native || !info.ProtocolPlan.Features.Has(textgen.FeatureInputVideo) {
		return nil, fail(400, "Video input is unavailable on this route.")
	}
	if file.Bytes > caps.VideoMaxBytes {
		return nil, fail(413, fmt.Sprintf("Video exceeds the %d byte limit.", caps.VideoMaxBytes))
	}
	// Locate the validated reference in the final JSON, after channel overrides.
	// Other occurrences of the same string (such as user text) must survive.
	var raw []byte
	if buf, ok := body.(*bytes.Buffer); ok {
		raw = buf.Bytes()
	} else {
		var err error
		raw, err = io.ReadAll(body)
		if err != nil {
			return nil, fail(400, "Invalid video request.")
		}
	}
	if gjson.GetBytes(raw, "stream").Bool() {
		return nil, fail(400, "Video input requires a non-streaming request.")
	}
	path := ""
	for i, item := range gjson.GetBytes(raw, "input").Array() {
		for j, part := range item.Get("content").Array() {
			if part.Get("type").Str == "input_video_reference" {
				if path != "" || part.Get("file_id").Str != file.ID || part.Get("execution").Str != "server" {
					return nil, fail(400, "Invalid video reference.")
				}
				path = fmt.Sprintf("input.%d.content.%d.file_id", i, j)
			}
		}
	}
	if path == "" {
		return nil, fail(400, "Missing video reference.")
	}
	unavailable := types.CatalogMessage(types.ErrorCodeVideoStagingFailed, nil)
	base := strings.TrimRight(info.ChannelBaseUrl, "/") + "/v1/files"
	client, err := service.NewProxyHttpClient(info.ChannelSetting.Proxy)
	if err != nil {
		return nil, fail(503, unavailable)
	}
	once := *client
	once.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	headers, err := channel.ProcessHeaderOverride(info)
	if err != nil {
		return nil, fail(503, unavailable)
	}
	h := make(http.Header)
	for k, v := range headers {
		h.Set(k, v)
	}
	if err := a.SetupRequestHeader(c, &h, info); err != nil {
		return nil, fail(503, unavailable)
	}
	h.Del("Content-Type")
	h.Set("Accept", "application/json")
	storage, err := service.EnsureUserFileStorageClient()
	if err != nil {
		return nil, fail(503, unavailable)
	}
	reader, writer := io.Pipe()
	defer reader.Close()
	upload, err := http.NewRequestWithContext(ctx, http.MethodPost, base, reader)
	if err != nil {
		return nil, fail(503, unavailable)
	}
	src, err := storage.Get(ctx, file.StorageKey)
	if err != nil {
		return nil, fail(503, unavailable)
	}
	form := multipart.NewWriter(writer)
	upload.Header = h.Clone()
	upload.Header.Set("Content-Type", form.FormDataContentType())
	go func() {
		defer src.Close()
		err := form.WriteField("purpose", "user_data")
		if err == nil {
			var part io.Writer
			part, err = form.CreatePart(textproto.MIMEHeader{
				"Content-Disposition": {`form-data; name="file"; filename="video.mp4"`},
				"Content-Type":        {"video/mp4"},
			})
			if err == nil {
				_, err = io.CopyN(part, src, file.Bytes)
			}
		}
		if err == nil {
			err = form.Close()
		}
		_ = writer.CloseWithError(err)
	}()
	receipt, err := once.Do(upload)
	if err != nil {
		return nil, fail(503, unavailable)
	}
	defer receipt.Body.Close()
	switch receipt.StatusCode {
	case 400:
		return nil, fail(400, "Video upload was rejected. Check the MP4 file.")
	case 413:
		return nil, fail(413, "Video exceeds the upload size limit.")
	case 429, 503:
		c.Header("Retry-After", "5")
		return nil, fail(503, unavailable)
	}
	var staged struct {
		ID string `json:"id"`
	}
	if receipt.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(receipt.Body, 64<<10)).Decode(&staged) != nil ||
		staged.ID == "" || staged.ID == "." || staged.ID == ".." || url.PathEscape(staged.ID) != staged.ID {
		return nil, fail(503, unavailable)
	}
	cleanup = func() {
		deleteCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		req, err := http.NewRequestWithContext(deleteCtx, http.MethodDelete, base+"/"+staged.ID, nil)
		if err == nil {
			req.Header = h
			res, err := once.Do(req)
			if err == nil {
				defer res.Body.Close()
				if res.StatusCode/100 == 2 {
					return
				}
			}
		}
		common.IncrementOperationalCounter("video.cleanup.failed")
	}
	raw, err = sjson.SetBytes(raw, path, staged.ID)
	if err != nil {
		return nil, fail(400, "Invalid video reference.")
	}
	// Native output may echo the temporary ID or include video frames.
	capture.From(ctx).MediaResults()
	original := c.Request
	c.Request = original.WithContext(capture.WithSession(ctx, nil))
	defer func() { c.Request = original }()
	resp, err := channel.DoApiRequest(a, c, info, bytes.NewReader(raw))
	deadline, _ := ctx.Deadline()
	if err == nil && resp.StatusCode == http.StatusUnprocessableEntity && ctx.Err() == nil && time.Until(deadline) >= videoReadRetryBudget {
		// A fresh inference can choose a different read. Release the first
		// capacity lease before reusing the same file on the same channel.
		_ = resp.Body.Close()
		info.FinishDispatch(types.NewErrorWithStatusCode(errors.New("video read rejected"), types.ErrorCodeUpstreamError, resp.StatusCode))
		if first := info.LastDispatch(); first != nil {
			first.RetryReason = relaycommon.VideoReadRetry
		}
		common.SetContextKey(c, constant.ContextKeyProviderAttempted, false)
		resp, err = channel.DoApiRequest(a, c, info, bytes.NewReader(raw))
	}
	if err != nil {
		if !common.GetContextKeyBool(c, constant.ContextKeyProviderAttempted) {
			return nil, fail(503, unavailable)
		}
		return nil, err
	}
	resp.Body = channel.ReleaseOnClose(resp.Body, func() {
		cancel()
		cleanup()
	})
	handedOff = true
	return resp, nil
}

func (a *Adaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (usage *dto.Usage, err *types.LazuError) {
	if ServesBridgedClient(info) {
		if info.IsStream {
			return BridgedClientStreamHandler(c, resp, info)
		}
		return BridgedClientHandler(c, resp, info)
	}
	if info.ProtocolPlan != nil {
		switch info.ProtocolPlan.UpstreamProtocol.Family {
		case textgen.ProtocolOpenAIResponses:
			if info.IsStream {
				return OaiResponsesStreamHandler(c, info, resp)
			}
			return OaiResponsesHandler(c, info, resp)
		case textgen.ProtocolOpenAIChat:
			if info.IsStream {
				return OaiStreamHandler(c, info, resp)
			}
			return OpenaiHandler(c, info, resp)
		}
	}
	switch info.RelayMode {
	case relayconstant.RelayModeAudioSpeech:
		usage, err = OpenaiTTSHandler(c, resp, info)
	case relayconstant.RelayModeAudioTranslation:
		fallthrough
	case relayconstant.RelayModeAudioTranscription:
		err, usage = OpenaiSTTHandler(c, resp, info, a.ResponseFormat)
	case relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeImagesEdits:
		usage, err = OpenaiHandlerWithUsage(c, info, resp)
	case relayconstant.RelayModeRerank:
		usage, err = common_handler.RerankHandler(c, info, resp)
	case relayconstant.RelayModeEmbeddings:
		usage, err = common_handler.EmbeddingHandler(c, info, resp)
	case relayconstant.RelayModeResponses:
		if info.IsStream {
			usage, err = OaiResponsesStreamHandler(c, info, resp)
		} else {
			usage, err = OaiResponsesHandler(c, info, resp)
		}
	default:
		if info.IsStream {
			usage, err = OaiStreamHandler(c, info, resp)
		} else {
			usage, err = OpenaiHandler(c, info, resp)
		}
	}
	return
}

func (a *Adaptor) GetChannelName() string {
	return ChannelName
}

func (a *Adaptor) Realtime(c *gin.Context, info *relaycommon.RelayInfo) (*types.LazuError, *dto.RealtimeUsage) {
	return OpenaiRealtimeHandler(c, info)
}
