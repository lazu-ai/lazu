package common

import "strings"

var (
	// OpenAIResponseOnlyModels is a list of models that are only available for OpenAI responses.
	OpenAIResponseOnlyModels = []string{
		"o3-pro",
		"o3-deep-research",
		"o4-mini-deep-research",
	}
	ImageGenerationModels = []string{
		"prefix:imagen-",
		"prefix:gpt-image-",
		"prefix:ideogram_generate_",
		"gemini-nano-banana-2",
		"gemini-nano-banana-3",
		"flux-",
		"flux.1-",
	}
	VideoGenerationModels = []string{
		"prefix:veo",
		"prefix:wan",
		"seedance",
		"sora",
		"kling",
		"-video",
		"video-generation",
		"video_generation",
	}
)

func IsOpenAIResponseOnlyModel(modelName string) bool {
	for _, m := range OpenAIResponseOnlyModels {
		if strings.Contains(modelName, m) {
			return true
		}
	}
	return false
}

// IsGPT6Model reports whether modelName belongs to the gpt-6 family, which
// refuses function tools on /v1/chat/completions while reasoning.
func IsGPT6Model(modelName string) bool {
	name := strings.ToLower(strings.TrimSpace(modelName))
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	return strings.HasPrefix(name, "gpt-6")
}

// ChatToolsNeedReasoningOff reports whether a model refuses function tools on
// Chat Completions while it reasons and accepts reasoning_effort "none" as the
// way out. gpt-6 answers such a request with a 400 naming two exits —
// /v1/responses, or effort "none" — on every upstream, official included.
// Reasoning-only members of the family (astra, cyber, and the gpt-6.1/6.2-sol
// line, which start at "low") reject "none", so for them Responses is the only
// exit and Chat Completions is left untouched.
func ChatToolsNeedReasoningOff(modelName string) bool {
	name := strings.ToLower(strings.TrimSpace(modelName))
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	if !strings.HasPrefix(name, "gpt-6") {
		return false
	}
	if strings.Contains(name, "astra") || strings.Contains(name, "cyber") ||
		strings.Contains(name, "-pro") || strings.Contains(name, "codex") {
		return false
	}
	if strings.HasPrefix(name, "gpt-6.") && strings.Contains(name, "-sol") {
		return false
	}
	return true
}

// IsEmbeddingModel reports whether a model's name says it produces vectors:
// the text-embedding-*, *-embed*, m3e and BGE lines. A reranker from the same
// family (bge-reranker-*) is not one. The catalog decides where a model is
// served; this is the fallback for a row the operator has not described, and
// the one place the gateway spells the heuristic out.
func IsEmbeddingModel(modelName string) bool {
	name := strings.ToLower(strings.TrimSpace(modelName))
	if name == "" || strings.Contains(name, "rerank") {
		return false
	}
	return strings.Contains(name, "embed") ||
		strings.HasPrefix(name, "m3e") ||
		strings.Contains(name, "bge-")
}

// IsClaudeModel 判断模型名称是否为 Claude 系列模型。
func IsClaudeModel(modelName string) bool {
	return strings.Contains(strings.ToLower(modelName), "claude")
}

// IsGeminiModel 判断模型名称是否为 Gemini 系列模型。
func IsGeminiModel(modelName string) bool {
	return strings.Contains(strings.ToLower(modelName), "gemini")
}

func IsImageGenerationModel(modelName string) bool {
	modelName = strings.ToLower(modelName)
	if strings.HasPrefix(modelName, "gemini-") &&
		(strings.HasSuffix(modelName, "-image") || strings.HasSuffix(modelName, "-image-ext") ||
			strings.Contains(modelName, "-image-generation")) {
		return true
	}
	for _, m := range ImageGenerationModels {
		if strings.Contains(modelName, m) {
			return true
		}
		if strings.HasPrefix(m, "prefix:") && strings.HasPrefix(modelName, strings.TrimPrefix(m, "prefix:")) {
			return true
		}
	}
	return false
}

func IsVideoGenerationModel(modelName string) bool {
	modelName = strings.ToLower(modelName)
	for _, m := range VideoGenerationModels {
		if strings.Contains(modelName, m) {
			return true
		}
		if strings.HasPrefix(m, "prefix:") && strings.HasPrefix(modelName, strings.TrimPrefix(m, "prefix:")) {
			return true
		}
	}
	return false
}
