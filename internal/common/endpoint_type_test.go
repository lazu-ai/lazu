package common

import (
	"testing"

	"github.com/lazu-ai/lazu/internal/constant"
)

func TestRequestEndpointType(t *testing.T) {
	paths := map[string]constant.EndpointType{
		"/v1/chat/completions":            constant.EndpointTypeOpenAI,
		"/v1/completions":                 constant.EndpointTypeOpenAI,
		"/v1/responses":                   constant.EndpointTypeOpenAIResponse,
		"/v1/messages":                    constant.EndpointTypeAnthropic,
		"/v1/images/generations":          constant.EndpointTypeImageGeneration,
		"/v1/images/edits":                constant.EndpointTypeImageGeneration,
		"/v1/videos":                      constant.EndpointTypeVideoGeneration,
		"/v1/decisions":                   constant.EndpointTypeDecisions,
		"/v1/embeddings":                  constant.EndpointTypeEmbeddings,
		"/v1/engines/vector/embeddings":   constant.EndpointTypeEmbeddings,
		"/v1/rerank":                      constant.EndpointTypeJinaRerank,
		"/v1/engines//embeddings":         "",
		"/v1/engines/a/b/embeddings":      "",
		"/other/embeddings":               "",
		"/v1/realtime":                    "",
		"/v1/videos/id":                   "",
		"/v1/images/variations":           "",
		"/v1/responses/id":                "",
		"/v1beta/models/:generateContent": "",
		"/v1beta/models/m:countTokens":    "",
		"/v1/models/m:embedContentExtra":  "",
	}
	for _, prefix := range []string{"/v1/models/", "/v1beta/models/"} {
		paths[prefix+"m:generateContent"] = constant.EndpointTypeGemini
		paths[prefix+"m:streamGenerateContent"] = constant.EndpointTypeGemini
		paths[prefix+"org/model:embedContent"] = constant.EndpointTypeEmbeddings
		paths[prefix+"m:batchEmbedContents"] = constant.EndpointTypeEmbeddings
	}
	for path, want := range paths {
		if got, ok := RequestEndpointType(path); got != want || ok != (want != "") {
			t.Errorf("%s: got (%q, %v), want %q", path, got, ok, want)
		}
	}
}

func hasEndpoint(eps []constant.EndpointType, target constant.EndpointType) bool {
	for _, ep := range eps {
		if ep == target {
			return true
		}
	}
	return false
}

func countEndpoint(eps []constant.EndpointType, target constant.EndpointType) int {
	n := 0
	for _, ep := range eps {
		if ep == target {
			n++
		}
	}
	return n
}

// --- OpenAI channel ---

func TestOpenAI_ChatAndResponses(t *testing.T) {
	eps := GetEndpointTypesByChannelType(constant.ChannelTypeOpenAI, "gpt-4o")
	if !hasEndpoint(eps, constant.EndpointTypeOpenAI) {
		t.Errorf("OpenAI channel should include chat endpoint, got: %v", eps)
	}
	if !hasEndpoint(eps, constant.EndpointTypeOpenAIResponse) {
		t.Errorf("OpenAI channel should include responses endpoint, got: %v", eps)
	}
}

func TestOpenAI_ResponseOnlyModel_NoDuplicate(t *testing.T) {
	eps := GetEndpointTypesByChannelType(constant.ChannelTypeOpenAI, "o3-pro")
	if c := countEndpoint(eps, constant.EndpointTypeOpenAIResponse); c != 1 {
		t.Errorf("o3-pro should have exactly 1 openai-response, got %d in: %v", c, eps)
	}
}

// --- Claude model on OpenAI channel ---

func TestOpenAI_ClaudeModel_HasAnthropicEndpoint(t *testing.T) {
	eps := GetEndpointTypesByChannelType(constant.ChannelTypeOpenAI, "claude-sonnet-4-20250514")
	if !hasEndpoint(eps, constant.EndpointTypeAnthropic) {
		t.Errorf("Claude model on OpenAI channel should include anthropic endpoint, got: %v", eps)
	}
	if !hasEndpoint(eps, constant.EndpointTypeOpenAI) {
		t.Errorf("Claude model on OpenAI channel should still include openai endpoint, got: %v", eps)
	}
}

// --- Gemini model on OpenAI channel ---

func TestOpenAI_GeminiModel_HasGeminiEndpoint(t *testing.T) {
	eps := GetEndpointTypesByChannelType(constant.ChannelTypeOpenAI, "gemini-2.5-flash")
	if !hasEndpoint(eps, constant.EndpointTypeGemini) {
		t.Errorf("Gemini model on OpenAI channel should include gemini endpoint, got: %v", eps)
	}
	if !hasEndpoint(eps, constant.EndpointTypeOpenAI) {
		t.Errorf("Gemini model on OpenAI channel should still include openai endpoint, got: %v", eps)
	}
}

func TestGeminiImageModelAdvertisesImageGenerationFirst(t *testing.T) {
	eps := GetEndpointTypesByChannelType(constant.ChannelTypeGemini, "gemini-3.1-flash-image")
	if len(eps) == 0 || eps[0] != constant.EndpointTypeImageGeneration {
		t.Fatalf("Gemini image model should advertise image generation first, got: %v", eps)
	}
	if !hasEndpoint(eps, constant.EndpointTypeGemini) || !hasEndpoint(eps, constant.EndpointTypeOpenAI) {
		t.Fatalf("Gemini image model should retain native and OpenAI-compatible endpoints, got: %v", eps)
	}
}

func TestIdeogramGenerateModelAdvertisesImageGenerationFirst(t *testing.T) {
	eps := GetEndpointTypesByChannelType(constant.ChannelTypeOpenAI, "ideogram_generate_V_2_TURBO")
	if len(eps) == 0 || eps[0] != constant.EndpointTypeImageGeneration {
		t.Fatalf("Ideogram generate model should advertise image generation first, got: %v", eps)
	}
}

func TestOpenAI_VideoGenerationModel_DoesNotAdvertiseVideoEndpoint(t *testing.T) {
	eps := GetEndpointTypesByChannelType(constant.ChannelTypeOpenAI, "veo-3-fast")
	if hasEndpoint(eps, constant.EndpointTypeVideoGeneration) {
		t.Errorf("video endpoint should not be advertised until provider execution is implemented, got: %v", eps)
	}
}

// --- Anthropic channel (native) - no duplication ---

func TestAnthropic_NoDuplicateEndpoint(t *testing.T) {
	eps := GetEndpointTypesByChannelType(constant.ChannelTypeAnthropic, "claude-sonnet-4-20250514")
	if c := countEndpoint(eps, constant.EndpointTypeAnthropic); c != 1 {
		t.Errorf("Anthropic channel with Claude model should have exactly 1 anthropic endpoint, got %d in: %v", c, eps)
	}
}

// --- Gemini channel (native) - no duplication ---

func TestGemini_NoDuplicateEndpoint(t *testing.T) {
	eps := GetEndpointTypesByChannelType(constant.ChannelTypeGemini, "gemini-2.5-flash")
	if c := countEndpoint(eps, constant.EndpointTypeGemini); c != 1 {
		t.Errorf("Gemini channel with Gemini model should have exactly 1 gemini endpoint, got %d in: %v", c, eps)
	}
}

// --- Non-Claude/Gemini models should NOT get extra endpoints ---

func TestCustomModel_NoExtraEndpoints(t *testing.T) {
	eps := GetEndpointTypesByChannelType(constant.ChannelTypeCustom, "custom-chat")
	if hasEndpoint(eps, constant.EndpointTypeAnthropic) {
		t.Errorf("Custom model should NOT include anthropic endpoint, got: %v", eps)
	}
	if hasEndpoint(eps, constant.EndpointTypeGemini) {
		t.Errorf("Custom model should NOT include gemini endpoint, got: %v", eps)
	}
}

// --- Embedding models ---

// A vector model is served by /v1/embeddings on every channel family and
// cannot chat, so the chat endpoints the channel type implies are not
// advertised: they would be the catalog's default example.
func TestEmbeddingModel_AdvertisesOnlyEmbeddings(t *testing.T) {
	for _, channelType := range []int{constant.ChannelTypeOpenAI, constant.ChannelTypeGemini, constant.ChannelTypeAnthropic} {
		eps := GetEndpointTypesByChannelType(channelType, "BAAI/bge-m3")
		if len(eps) != 1 || eps[0] != constant.EndpointTypeEmbeddings {
			t.Errorf("channel type %d: embedding model should advertise only embeddings, got: %v", channelType, eps)
		}
	}
}

func TestRerankerIsNotAnEmbeddingModel(t *testing.T) {
	eps := GetEndpointTypesByChannelType(constant.ChannelTypeOpenAI, "bge-reranker-v2-m3")
	if hasEndpoint(eps, constant.EndpointTypeEmbeddings) {
		t.Errorf("a reranker must not be filed under embeddings, got: %v", eps)
	}
}
