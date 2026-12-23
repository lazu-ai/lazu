package common

import (
	"strings"

	"github.com/lazu-ai/lazu/internal/constant"
)

// RequestEndpointType identifies a client operation, independent of the
// protocol a channel might use upstream. Unknown actions stay unclassified.
func RequestEndpointType(path string) (constant.EndpointType, bool) {
	switch path {
	case "/v1/chat/completions", "/v1/completions":
		return constant.EndpointTypeOpenAI, true
	case "/v1/responses":
		return constant.EndpointTypeOpenAIResponse, true
	case "/v1/messages":
		return constant.EndpointTypeAnthropic, true
	case "/v1/videos":
		return constant.EndpointTypeVideoGeneration, true
	case "/v1/decisions":
		return constant.EndpointTypeDecisions, true
	case "/v1/images/generations", "/v1/images/edits":
		return constant.EndpointTypeImageGeneration, true
	case "/v1/embeddings":
		return constant.EndpointTypeEmbeddings, true
	case "/v1/rerank":
		return constant.EndpointTypeJinaRerank, true
	}
	if rest, ok := strings.CutPrefix(path, "/v1/engines/"); ok {
		if name, action, found := strings.Cut(rest, "/"); found && name != "" && action == "embeddings" {
			return constant.EndpointTypeEmbeddings, true
		}
	}
	for _, prefix := range []string{"/v1/models/", "/v1beta/models/"} {
		if rest, ok := strings.CutPrefix(path, prefix); ok {
			name, action, found := strings.Cut(rest, ":")
			if !found || name == "" {
				break
			}
			switch action {
			case "generateContent", "streamGenerateContent":
				return constant.EndpointTypeGemini, true
			case "embedContent", "batchEmbedContents":
				return constant.EndpointTypeEmbeddings, true
			}
		}
	}
	return "", false
}

// GetEndpointTypesByChannelType 获取渠道支持的端点类型列表。
//
// 端点来源有三层：
//  1. 渠道类型决定基础端点（如 Anthropic 渠道 → anthropic + openai）
//  2. 渠道的 APIType 若支持 Responses API → 追加 openai-response
//  3. 模型名称若属于 Claude/Gemini 家族 → 追加对应原生端点
//
// 第 3 点确保：即使 Claude 模型配置在 OpenAI 兼容渠道上，模型广场也会显示
// /v1/messages 端点，因为系统的 adaptor 层已实现跨格式转换。
func GetEndpointTypesByChannelType(channelType int, modelName string) []constant.EndpointType {
	if IsDecisionModel(modelName) {
		return []constant.EndpointType{constant.EndpointTypeDecisions}
	}
	// An embedding model answers /v1/embeddings on every channel family (the
	// Gemini adaptor converts to batchEmbedContents) and cannot chat, so the
	// chat endpoints its channel type implies are not advertised: they would
	// be the catalog's default example and the probe's request shape.
	if IsEmbeddingModel(modelName) {
		return []constant.EndpointType{constant.EndpointTypeEmbeddings}
	}
	var endpointTypes []constant.EndpointType
	switch channelType {
	case constant.ChannelTypeAnthropic:
		endpointTypes = []constant.EndpointType{constant.EndpointTypeAnthropic, constant.EndpointTypeOpenAI}
	case constant.ChannelTypeGemini:
		endpointTypes = []constant.EndpointType{constant.EndpointTypeGemini, constant.EndpointTypeOpenAI}
	default:
		if IsOpenAIResponseOnlyModel(modelName) {
			endpointTypes = []constant.EndpointType{constant.EndpointTypeOpenAIResponse}
		} else {
			endpointTypes = []constant.EndpointType{constant.EndpointTypeOpenAI}
		}
	}

	// 对于支持 Responses API 的渠道，追加 openai-response 端点。
	// 渠道类型无法映射到 APIType 时，保持基础端点不变。
	apiType, ok := ChannelType2APIType(channelType)
	if ok && constant.APITypeSupportsResponses(apiType) {
		endpointTypes = appendEndpointIfMissing(endpointTypes, constant.EndpointTypeOpenAIResponse)
	}

	// 根据模型名称追加原生端点（adaptor 层已实现跨格式转换）
	if IsClaudeModel(modelName) {
		endpointTypes = appendEndpointIfMissing(endpointTypes, constant.EndpointTypeAnthropic)
	}
	if IsGeminiModel(modelName) {
		endpointTypes = appendEndpointIfMissing(endpointTypes, constant.EndpointTypeGemini)
	}

	if IsImageGenerationModel(modelName) {
		endpointTypes = append([]constant.EndpointType{constant.EndpointTypeImageGeneration}, endpointTypes...)
	}
	return endpointTypes
}

func appendEndpointIfMissing(endpoints []constant.EndpointType, ep constant.EndpointType) []constant.EndpointType {
	for _, e := range endpoints {
		if e == ep {
			return endpoints
		}
	}
	return append(endpoints, ep)
}

// EndpointInfo 描述单个端点的默认请求信息
// path: 上游路径
// method: HTTP 请求方式，例如 POST/GET
// 目前均为 POST，后续可扩展
//
// json 标签用于直接序列化到 API 输出
// 例如：{"path":"/v1/chat/completions","method":"POST"}

type EndpointInfo struct {
	Path   string `json:"path"`
	Method string `json:"method"`
}

// defaultEndpointInfoMap 保存内置端点的默认 Path 与 Method
var defaultEndpointInfoMap = map[constant.EndpointType]EndpointInfo{
	constant.EndpointTypeDecisions:       {Path: "/v1/decisions", Method: "POST"},
	constant.EndpointTypeOpenAI:          {Path: "/v1/chat/completions", Method: "POST"},
	constant.EndpointTypeOpenAIResponse:  {Path: "/v1/responses", Method: "POST"},
	constant.EndpointTypeAnthropic:       {Path: "/v1/messages", Method: "POST"},
	constant.EndpointTypeGemini:          {Path: "/v1beta/models/{model}:generateContent", Method: "POST"},
	constant.EndpointTypeJinaRerank:      {Path: "/v1/rerank", Method: "POST"},
	constant.EndpointTypeImageGeneration: {Path: "/v1/images/generations", Method: "POST"},
	constant.EndpointTypeVideoGeneration: {Path: "/v1/videos", Method: "POST"},
	constant.EndpointTypeEmbeddings:      {Path: "/v1/embeddings", Method: "POST"},
}

// GetDefaultEndpointInfo 返回指定端点类型的默认信息以及是否存在
func GetDefaultEndpointInfo(et constant.EndpointType) (EndpointInfo, bool) {
	info, ok := defaultEndpointInfoMap[et]
	return info, ok
}
