package openai_chat

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
)

var knownTopLevel = map[string]struct{}{
	"model": {}, "messages": {}, "stream": {}, "stream_options": {}, "max_tokens": {}, "max_completion_tokens": {},
	"reasoning_effort": {}, "reasoning": {}, "temperature": {}, "top_p": {}, "top_k": {}, "stop": {}, "n": {},
	"response_format": {}, "seed": {}, "parallel_tool_calls": {}, "tools": {}, "tool_choice": {}, "user": {},
	"logprobs": {}, "top_logprobs": {}, "safety_identifier": {}, "store": {}, "prompt_cache_key": {},
	"metadata": {}, "web_search_options": {}, "service_tier": {},
	// Anthropic's Messages API fields OpenRouter-compatible clients send
	// through Chat (textgen.VendorOptions)
	"cache_control": {}, "speed": {},
	// OpenRouter-compatible gateway routing metadata is consumed before
	// protocol planning and must not make an otherwise lossless bridge fail.
	"models":  {},
	"OSS_URL": {}, "oss_url": {}, "OSS_URLS": {}, "oss_urls": {}, "ossUrl": {}, "ossUrls": {},
}

var ossURLHintFields = []string{"OSS_URL", "oss_url", "OSS_URLS", "oss_urls", "ossUrl", "ossUrls"}

func Decode(body []byte) (*textgen.Request, *dto.GeneralOpenAIRequest, error) {
	var wire dto.GeneralOpenAIRequest
	if err := json.Unmarshal(body, &wire); err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(wire.Model) == "" {
		return nil, nil, fmt.Errorf("model is required")
	}
	if len(wire.Messages) == 0 && wire.Prefix == nil && wire.Suffix == nil {
		return nil, nil, fmt.Errorf("messages is required")
	}
	raw, err := textgen.RetainTopLevelFields(body)
	if err != nil {
		return nil, nil, err
	}
	request := &textgen.Request{Model: textgen.ModelRef{Canonical: wire.Model}, Raw: textgen.RawRetention{Protocol: textgen.ProtocolOpenAIChat, TopLevel: raw, UnknownFields: unknownFields(raw)}}
	request.Lifecycle.Stream = wire.Stream
	if wire.StreamOptions != nil {
		request.Lifecycle.StreamIncludeUsage = textgen.Some(wire.StreamOptions.IncludeUsage)
	}
	markUnmodeledStreamOptions(raw, request)
	decodeOptions(raw, &wire, request)
	if err := decodeMessages(wire.Messages, request); err != nil {
		return nil, nil, err
	}
	if err := decodeTools(raw, &wire, request); err != nil {
		return nil, nil, err
	}
	if err := decodeOutput(wire.ResponseFormat, &request.Output); err != nil {
		return nil, nil, err
	}
	request.Reasoning.Effort = wire.ReasoningEffort
	decodeReasoningObject(raw, request)
	request.Vendor = textgen.VendorOptions{CacheControl: nonNullRaw(wire.CacheControl), Speed: nonNullRaw(wire.Speed)}
	request.Metadata.Metadata = append(json.RawMessage(nil), wire.Metadata...)
	request.Metadata.User = wire.User
	request.Metadata.SafetyIdentifier = wire.SafetyIdentifier
	request.Metadata.ServiceTier = wire.ServiceTier
	if wire.PromptCacheKey != "" {
		request.Metadata.PromptCacheKey, _ = json.Marshal(wire.PromptCacheKey)
	}
	return request, &wire, nil
}

// SyncEnrichedWire copies the message tree changed by controller-side gateway
// enrichments (currently OSS_URL media injection) into a cloned semantic
// request without decoding the JSON body a second time.
func SyncEnrichedWire(request *textgen.Request, wire *dto.GeneralOpenAIRequest) error {
	if request == nil || wire == nil {
		return fmt.Errorf("request is nil")
	}
	request.Conversation = nil
	request.Instructions = nil
	return decodeMessages(wire.Messages, request)
}

func HasOSSURLHint(request *textgen.Request) bool {
	if request == nil {
		return false
	}
	for _, key := range ossURLHintFields {
		if _, ok := request.Raw.TopLevel[key]; ok {
			return true
		}
	}
	return false
}

func decodeOptions(raw map[string]json.RawMessage, wire *dto.GeneralOpenAIRequest, request *textgen.Request) {
	if value, ok := raw["temperature"]; ok {
		var v float64
		if unmarshalNonNull(value, &v) {
			request.Sampling.Temperature = textgen.Some(v)
		}
	}
	if value, ok := raw["top_p"]; ok {
		var v float64
		if unmarshalNonNull(value, &v) {
			request.Sampling.TopP = textgen.Some(v)
		}
	}
	if value, ok := raw["top_k"]; ok {
		var v int
		if unmarshalNonNull(value, &v) {
			request.Sampling.TopK = textgen.Some(v)
		}
	}
	if value, ok := raw["seed"]; ok {
		var v int64
		if unmarshalNonNull(value, &v) {
			request.Sampling.Seed = textgen.Some(v)
		}
	}
	if value, ok := raw["stop"]; ok && !isJSONNull(value) {
		request.Sampling.Stop = textgen.Some(append(json.RawMessage(nil), value...))
	}
	if value, ok := raw["n"]; ok {
		var v int
		if unmarshalNonNull(value, &v) {
			request.Sampling.N = textgen.Some(v)
		}
	}
	if value, ok := raw["logprobs"]; ok {
		var v bool
		if unmarshalNonNull(value, &v) {
			request.Sampling.LogProbs = textgen.Some(v)
		}
	}
	if value, ok := raw["top_logprobs"]; ok {
		var v int
		if unmarshalNonNull(value, &v) {
			request.Sampling.TopLogProbs = textgen.Some(v)
		}
	}
	if value, ok := raw["max_completion_tokens"]; ok && !isJSONNull(value) {
		var v uint
		if unmarshalNonNull(value, &v) {
			request.Sampling.MaxOutput = textgen.Some(v)
		}
	} else if value, ok := raw["max_tokens"]; ok {
		var v uint
		if unmarshalNonNull(value, &v) {
			request.Sampling.MaxOutput = textgen.Some(v)
		}
	}
	if value, ok := raw["store"]; ok {
		var v bool
		if unmarshalNonNull(value, &v) {
			request.Lifecycle.Store = textgen.Some(v)
		}
	}
	_ = wire
}

func unmarshalNonNull[T any](value json.RawMessage, target *T) bool {
	return !isJSONNull(value) && json.Unmarshal(value, target) == nil
}

func isJSONNull(value json.RawMessage) bool {
	return strings.EqualFold(strings.TrimSpace(string(value)), "null")
}

func markUnmodeledStreamOptions(raw map[string]json.RawMessage, request *textgen.Request) {
	value, ok := raw["stream_options"]
	if !ok || isJSONNull(value) {
		return
	}
	var options map[string]json.RawMessage
	if json.Unmarshal(value, &options) != nil {
		return
	}
	for key, nested := range options {
		if key != "include_usage" && !isJSONNull(nested) {
			markUnknown(request, "stream_options."+key, nested)
		}
	}
}

func decodeMessages(messages []dto.Message, request *textgen.Request) error {
	seenConversation := false
	for index, message := range messages {
		role := strings.ToLower(strings.TrimSpace(message.Role))
		if role == "" {
			role = "user"
		}
		switch role {
		case "system", "developer", "user", "assistant", "tool":
		default:
			markUnknown(request, fmt.Sprintf("messages[%d].role", index), message.Role)
		}
		name := ""
		if message.Name != nil {
			name = strings.TrimSpace(*message.Name)
		}
		if name != "" {
			// Responses input messages have no participant-name equivalent.
			// Keep the original native wire, but make a cross-protocol plan fail
			// instead of silently changing attribution.
			markUnknown(request, fmt.Sprintf("messages[%d].name", index), name)
		}
		if role == "assistant" {
			if len(message.Audio) > 0 && !isJSONNull(message.Audio) {
				// Chat assistant audio history has no lossless Responses input
				// equivalent. Retain the native wire field, but fail a bridge closed.
				markUnknown(request, fmt.Sprintf("messages[%d].audio", index), message.Audio)
			}
			if message.Prefix != nil && *message.Prefix {
				// Responses input has no assistant-prefix continuation control.
				// Preserve native Chat handling while preventing a bridge from
				// silently changing prefix completion into an ordinary turn.
				markUnknown(request, fmt.Sprintf("messages[%d].prefix", index), true)
			}
			if message.Refusal != nil {
				// Responses input has no lossless equivalent for Chat's assistant
				// refusal history. Keep native Chat requests valid, but fail a
				// cross-protocol plan closed instead of dropping conversation state.
				markUnknown(request, fmt.Sprintf("messages[%d].refusal", index), *message.Refusal)
			}
			if strings.TrimSpace(message.ReasoningContent) != "" {
				markUnknown(request, fmt.Sprintf("messages[%d].reasoning_content", index), message.ReasoningContent)
			}
			if strings.TrimSpace(message.Reasoning) != "" {
				markUnknown(request, fmt.Sprintf("messages[%d].reasoning", index), message.Reasoning)
			}
			if len(message.Annotations) > 0 && !isJSONNull(message.Annotations) {
				var annotations []any
				if err := json.Unmarshal(message.Annotations, &annotations); err != nil || len(annotations) > 0 {
					markUnknown(request, fmt.Sprintf("messages[%d].annotations", index), message.Annotations)
				}
			}
		}
		if role == "system" || role == "developer" {
			if seenConversation {
				markUnknown(request, fmt.Sprintf("messages[%d].role", index), role)
			}
			if message.Content != nil && !message.IsStringContent() {
				markUnknownMessageContent(message, index, request)
				if parts, textOnly := textParts(message); textOnly {
					// one instruction per text part, each with its own
					// cache_control; Messages keeps the boundaries, and a
					// Responses bridge refuses more than one instruction
					for _, part := range parts {
						request.Instructions = append(request.Instructions, textgen.Instruction{Role: role, Text: part.Text, CacheControl: nonNullRaw(part.CacheControl)})
					}
					continue
				}
				// Non-text parts in an instruction have no semantic place.
				// Preserve the native Chat wire, but fail a bridge closed
				// before messageText flattens them.
				markUnknown(request, fmt.Sprintf("messages[%d].content", index), message.Content)
			}
			request.Instructions = append(request.Instructions, textgen.Instruction{Role: role, Text: messageText(message)})
			continue
		}
		seenConversation = true
		if role == "function" {
			if name == "" {
				return fmt.Errorf("messages[%d].name is required for role function", index)
			}
			if message.Content != nil && !message.IsStringContent() {
				markUnknown(request, fmt.Sprintf("messages[%d].content", index), message.Content)
			}
			request.Conversation = append(request.Conversation, textgen.InputItem{Kind: textgen.InputFunctionResult, Role: role, Name: name, Output: messageText(message)})
			continue
		}
		if role == "tool" {
			if strings.TrimSpace(message.ToolCallId) == "" {
				return fmt.Errorf("messages[%d].tool_call_id is required", index)
			}
			if message.Content != nil && !message.IsStringContent() {
				// The semantic function-result representation is a string. Any
				// array-valued Chat tool result would otherwise be flattened and
				// become indistinguishable from the original structured content.
				markUnknown(request, fmt.Sprintf("messages[%d].content", index), message.Content)
			}
			request.Conversation = append(request.Conversation, textgen.InputItem{Kind: textgen.InputFunctionResult, Role: role, CallID: message.ToolCallId, Output: messageText(message)})
			continue
		}
		markUnknownMessageContent(message, index, request)
		parts, err := messageParts(message, index, request)
		if err != nil {
			return err
		}
		if len(parts) > 0 {
			request.Conversation = append(request.Conversation, textgen.InputItem{Kind: textgen.InputMessage, Role: role, Name: name, Content: parts})
		}
		if role == "assistant" {
			for callIndex, call := range message.ParseToolCalls() {
				if hasToolCallExtraContent(call.ExtraContent) {
					// Provider-specific continuation metadata (for example a
					// Gemini thought signature) has no verified Responses input
					// equivalent. Keep native Chat history intact and fail a
					// cross-protocol plan closed instead of discarding it.
					markUnknown(request, fmt.Sprintf("messages[%d].tool_calls[%d].extra_content", index, callIndex), call.ExtraContent)
				}
				if !strings.EqualFold(call.Type, "function") {
					markUnknown(request, fmt.Sprintf("messages[%d].tool_calls[%d].type", index, callIndex), call.Type)
					continue
				}
				if call.ID == "" {
					return fmt.Errorf("messages[%d].tool_calls[%d].id is required", index, callIndex)
				}
				request.Conversation = append(request.Conversation, textgen.InputItem{Kind: textgen.InputFunctionCall, Role: role, CallID: call.ID, FunctionName: call.Function.Name, Arguments: call.Function.Arguments, Opaque: geminiSignatureOf(call.ExtraContent)})
			}
		}
	}
	return nil
}

// geminiSealedBy is the dialect the Gemini codec seals a signed tool call
// with (gemini.SealedBy). A Chat client carries that signature in the call's
// extra_content.google.thought_signature, as Gemini's own Chat endpoint does,
// and Gemini refuses a later turn whose function call lost it.
const geminiSealedBy = "gemini"

// geminiSignatureOf keeps a tool call's Gemini thought signature for a Gemini
// upstream. The extra_content is still marked unknown above, so a plan to any
// other upstream is decided as before.
func geminiSignatureOf(value *dto.ToolCallExtraContent) []textgen.OpaqueValue {
	if value == nil || value.Google == nil || value.Google.ThoughtSignature == "" {
		return nil
	}
	encoded, err := json.Marshal(value.Google.ThoughtSignature)
	if err != nil {
		return nil
	}
	return []textgen.OpaqueValue{{Dialect: geminiSealedBy, Value: encoded}}
}

// geminiExtraContent is the extra_content a tool call the Gemini codec sealed
// is returned with, so the client can send the signature back.
func geminiExtraContent(sealedBy, signature string) *dto.ToolCallExtraContent {
	if sealedBy != geminiSealedBy || signature == "" {
		return nil
	}
	return &dto.ToolCallExtraContent{Google: &dto.GoogleToolCallExtraContent{ThoughtSignature: signature}}
}

func hasToolCallExtraContent(value *dto.ToolCallExtraContent) bool {
	if value == nil {
		return false
	}
	raw, err := json.Marshal(value)
	return err != nil || string(raw) != "{}"
}

func markUnknownMessageContent(message dto.Message, index int, request *textgen.Request) {
	if message.Content == nil || message.IsStringContent() {
		return
	}
	items, ok := message.Content.([]any)
	if !ok {
		markUnknown(request, fmt.Sprintf("messages[%d].content", index), message.Content)
		return
	}
	for partIndex, item := range items {
		part, ok := item.(map[string]any)
		if !ok {
			markUnknown(request, fmt.Sprintf("messages[%d].content[%d]", index, partIndex), item)
			continue
		}
		kind, _ := part["type"].(string)
		switch kind {
		case dto.ContentTypeText:
			markUnknownContentPartFields(request, index, partIndex, part, "type", "text", "cache_control")
		case dto.ContentTypeImageURL:
			markUnknownContentPartFields(request, index, partIndex, part, "type", "image_url", "cache_control")
			markUnknownNestedContentFields(request, index, partIndex, part, "image_url", "url", "detail")
		case dto.ContentTypeInputAudio:
			markUnknownContentPartFields(request, index, partIndex, part, "type", "input_audio", "cache_control")
			markUnknownNestedContentFields(request, index, partIndex, part, "input_audio", "data", "format")
		case dto.ContentTypeFile:
			markUnknownContentPartFields(request, index, partIndex, part, "type", "file", "cache_control")
			markUnknownNestedContentFields(request, index, partIndex, part, "file", "file_id", "file_data", "filename", "file_name")
		default:
			markUnknown(request, fmt.Sprintf("messages[%d].content[%d].type", index, partIndex), part)
		}
	}
}

func markUnknownContentPartFields(request *textgen.Request, messageIndex, partIndex int, part map[string]any, allowedKeys ...string) {
	for key, value := range part {
		if !containsString(allowedKeys, key) && value != nil {
			markUnknown(request, fmt.Sprintf("messages[%d].content[%d].%s", messageIndex, partIndex, key), value)
		}
	}
}

func markUnknownNestedContentFields(request *textgen.Request, messageIndex, partIndex int, part map[string]any, field string, allowedKeys ...string) {
	nested, ok := part[field].(map[string]any)
	if !ok {
		return
	}
	for key, value := range nested {
		if !containsString(allowedKeys, key) && value != nil {
			markUnknown(request, fmt.Sprintf("messages[%d].content[%d].%s.%s", messageIndex, partIndex, field, key), value)
		}
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// textParts is the message's parts when every one is a text part.
func textParts(message dto.Message) ([]dto.MediaContent, bool) {
	parts := message.ParseContent()
	if len(parts) == 0 {
		return nil, false
	}
	for _, part := range parts {
		if part.Type != dto.ContentTypeText {
			return nil, false
		}
	}
	return parts, true
}

// nonNullRaw is the raw value, or nil when it is absent or JSON null.
func nonNullRaw(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || isJSONNull(raw) {
		return nil
	}
	return append(json.RawMessage(nil), raw...)
}

func messageParts(message dto.Message, index int, request *textgen.Request) ([]textgen.ContentPart, error) {
	if message.Content == nil {
		return nil, nil
	}
	if message.IsStringContent() {
		return []textgen.ContentPart{{Kind: textgen.ContentText, Text: message.StringContent()}}, nil
	}
	parts := make([]textgen.ContentPart, 0)
	for partIndex, part := range message.ParseContent() {
		switch part.Type {
		case dto.ContentTypeText:
			parts = append(parts, textgen.ContentPart{Kind: textgen.ContentText, Text: part.Text, CacheControl: nonNullRaw(part.CacheControl)})
		case dto.ContentTypeImageURL:
			image := part.GetImageMedia()
			if image != nil {
				parts = append(parts, textgen.ContentPart{Kind: textgen.ContentImage, URL: image.Url, Detail: explicitImageDetail(message.Content, partIndex), CacheControl: nonNullRaw(part.CacheControl)})
			}
		case dto.ContentTypeInputAudio:
			audio := part.GetInputAudio()
			if audio != nil {
				parts = append(parts, textgen.ContentPart{Kind: textgen.ContentAudio, Data: audio.Data, Format: audio.Format, CacheControl: nonNullRaw(part.CacheControl)})
			}
		case dto.ContentTypeFile:
			file := part.GetFile()
			if file != nil {
				parts = append(parts, textgen.ContentPart{Kind: textgen.ContentFile, FileID: file.FileId, Data: file.FileData, Filename: file.FileName, CacheControl: nonNullRaw(part.CacheControl)})
			}
		default:
			markUnknown(request, fmt.Sprintf("messages[%d].content[%d].type", index, partIndex), part)
		}
	}
	return parts, nil
}

func explicitImageDetail(content any, partIndex int) string {
	items, ok := content.([]any)
	if !ok || partIndex < 0 || partIndex >= len(items) {
		return ""
	}
	item, ok := items[partIndex].(map[string]any)
	if !ok {
		return ""
	}
	image, ok := item["image_url"].(map[string]any)
	if !ok {
		return ""
	}
	detail, _ := image["detail"].(string)
	return detail
}

func decodeTools(raw map[string]json.RawMessage, wire *dto.GeneralOpenAIRequest, request *textgen.Request) error {
	var rawTools []json.RawMessage
	if value, ok := raw["tools"]; ok && !isJSONNull(value) {
		_ = json.Unmarshal(value, &rawTools)
	}
	for index, tool := range wire.Tools {
		if index < len(rawTools) && (tool.Type == dto.BuildInToolWebSearch || tool.Type == dto.BuildInToolWebSearchPreview) {
			request.Tools = append(request.Tools, textgen.ToolDefinition{Type: tool.Type, Hosted: rawTools[index]})
			continue
		}
		var fields map[string]json.RawMessage
		if index < len(rawTools) {
			_ = json.Unmarshal(rawTools[index], &fields)
			markUnknownToolFields(fields, index, request)
		}
		if !strings.EqualFold(tool.Type, "function") {
			markUnknown(request, fmt.Sprintf("tools[%d].type", index), tool)
			continue
		}
		parameters, err := json.Marshal(tool.Function.Parameters)
		if err != nil {
			return err
		}
		definition := textgen.ToolDefinition{Type: "function", Name: tool.Function.Name, Description: tool.Function.Description, Parameters: parameters}
		definition.CacheControl = nonNullRaw(fields["cache_control"])
		if len(tool.Function.Strict) > 0 {
			var strict bool
			if err := json.Unmarshal(tool.Function.Strict, &strict); err != nil {
				return fmt.Errorf("tools[%d].function.strict must be boolean", index)
			}
			definition.Strict = textgen.Some(strict)
		}
		request.Tools = append(request.Tools, definition)
	}
	if wire.ParallelToolCalls != nil {
		request.ToolPolicy.ParallelToolCalls = textgen.Some(*wire.ParallelToolCalls)
	}
	switch choice := wire.ToolChoice.(type) {
	case string:
		request.ToolPolicy.Mode = choice
	case map[string]any:
		request.ToolPolicy.Mode = stringValue(choice["type"])
		if fn, ok := choice["function"].(map[string]any); ok {
			request.ToolPolicy.FunctionName = stringValue(fn["name"])
		}
	}
	if wire.WebSearchOptions != nil {
		raw, _ := json.Marshal(wire.WebSearchOptions)
		request.Tools = append(request.Tools, textgen.ToolDefinition{Type: dto.BuildInToolWebSearchPreview, Hosted: raw})
	}
	return nil
}

func markUnknownToolFields(tool map[string]json.RawMessage, index int, request *textgen.Request) {
	markUnknownRawObjectFields(request, fmt.Sprintf("tools[%d]", index), tool, "type", "function", "cache_control")
	var function map[string]json.RawMessage
	if value, ok := tool["function"]; ok && !isJSONNull(value) && json.Unmarshal(value, &function) == nil {
		markUnknownRawObjectFields(request, fmt.Sprintf("tools[%d].function", index), function, "name", "description", "parameters", "strict")
	}
}

func markUnknownRawObjectFields(request *textgen.Request, path string, object map[string]json.RawMessage, allowedKeys ...string) {
	for key, value := range object {
		if !containsString(allowedKeys, key) && !isJSONNull(value) {
			markUnknown(request, path+"."+key, value)
		}
	}
}

func markUnknown(request *textgen.Request, path string, value any) {
	if request == nil || strings.TrimSpace(path) == "" {
		return
	}
	if request.Raw.UnknownFields == nil {
		request.Raw.UnknownFields = make(map[string]json.RawMessage)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		raw = json.RawMessage(`null`)
	}
	request.Raw.UnknownFields[path] = raw
}

func decodeOutput(format *dto.ResponseFormat, output *textgen.OutputConstraint) error {
	if format == nil {
		return nil
	}
	output.Type = format.Type
	if len(format.JsonSchema) == 0 {
		return nil
	}
	var schema dto.FormatJsonSchema
	if err := json.Unmarshal(format.JsonSchema, &schema); err != nil {
		return err
	}
	output.Type = "json_schema"
	output.Name = schema.Name
	output.Description = schema.Description
	output.Schema, _ = json.Marshal(schema.Schema)
	if len(schema.Strict) > 0 {
		var strict bool
		if json.Unmarshal(schema.Strict, &strict) == nil {
			output.Strict = textgen.Some(strict)
		}
	}
	return nil
}

func Encode(request *textgen.Request) (*dto.GeneralOpenAIRequest, error) {
	if request == nil {
		return nil, fmt.Errorf("request is nil")
	}
	// Chat takes an effort and no budget: a budget is sent as the effort it
	// reaches (textgen.EffortForBudget)
	wire := &dto.GeneralOpenAIRequest{Model: request.Model.Upstream, Stream: request.Lifecycle.Stream, ReasoningEffort: textgen.ReasoningEffortFor(request.Reasoning), User: request.Metadata.User, SafetyIdentifier: request.Metadata.SafetyIdentifier, ServiceTier: request.Metadata.ServiceTier}
	if wire.Model == "" {
		wire.Model = request.Model.Canonical
	}
	if request.Lifecycle.StreamIncludeUsage.Set {
		wire.StreamOptions = &dto.StreamOptions{IncludeUsage: request.Lifecycle.StreamIncludeUsage.Value}
	}
	if request.Sampling.Temperature.Set {
		wire.Temperature = &request.Sampling.Temperature.Value
	}
	if request.Sampling.TopP.Set {
		wire.TopP = &request.Sampling.TopP.Value
	}
	if request.Sampling.TopK.Set {
		wire.TopK = request.Sampling.TopK.Value
	}
	if request.Sampling.Seed.Set {
		wire.Seed = float64(request.Sampling.Seed.Value)
	}
	if request.Sampling.Stop.Set {
		var stop any
		if err := json.Unmarshal(request.Sampling.Stop.Value, &stop); err != nil {
			return nil, err
		}
		wire.Stop = stop
	}
	if request.Sampling.N.Set {
		wire.N = request.Sampling.N.Value
	}
	if request.Sampling.LogProbs.Set {
		wire.LogProbs = request.Sampling.LogProbs.Value
	}
	if request.Sampling.TopLogProbs.Set {
		wire.TopLogProbs = request.Sampling.TopLogProbs.Value
	}
	if request.Sampling.MaxOutput.Set {
		// max_tokens, the field every Chat-compatible API takes; the OpenAI
		// adaptor moves it to max_completion_tokens for models that need it
		wire.MaxTokens = request.Sampling.MaxOutput.Value
	}
	if request.ToolPolicy.ParallelToolCalls.Set {
		wire.ParallelToolCalls = &request.ToolPolicy.ParallelToolCalls.Value
	}
	wire.Metadata = append(json.RawMessage(nil), request.Metadata.Metadata...)
	if len(request.Metadata.PromptCacheKey) > 0 {
		var key string
		if json.Unmarshal(request.Metadata.PromptCacheKey, &key) == nil {
			wire.PromptCacheKey = key
		}
	}
	if err := encodeMessages(request, wire); err != nil {
		return nil, err
	}
	if err := encodeTools(request, wire); err != nil {
		return nil, err
	}
	if err := encodeOutput(request.Output, wire); err != nil {
		return nil, err
	}
	return wire, nil
}

// appendAssistantContent puts more's content after the message's own.
func appendAssistantContent(message *dto.Message, more dto.Message) {
	switch {
	case message.Content == nil || (message.IsStringContent() && message.StringContent() == ""):
		message.Content = more.Content
	case message.IsStringContent() && more.IsStringContent():
		message.SetStringContent(message.StringContent() + "\n\n" + more.StringContent())
	default:
		message.SetMediaContent(append(message.ParseContent(), more.ParseContent()...))
	}
}

func encodeMessages(request *textgen.Request, wire *dto.GeneralOpenAIRequest) error {
	for _, instruction := range request.Instructions {
		message := dto.Message{Role: instruction.Role}
		message.SetStringContent(instruction.Text)
		wire.Messages = append(wire.Messages, message)
	}
	pendingReasoning := -1
	// images a tool returned: Chat's tool message is text only, so they go
	// in a user message after the run of tool messages they came from
	var resultImages []dto.MediaContent
	flushResultImages := func() {
		if len(resultImages) == 0 {
			return
		}
		message := dto.Message{Role: "user"}
		message.SetMediaContent(append([]dto.MediaContent{{Type: dto.ContentTypeText, Text: "Images returned by the tool calls above:"}}, resultImages...))
		wire.Messages = append(wire.Messages, message)
		resultImages = nil
	}
	for _, item := range request.Conversation {
		if item.Kind != textgen.InputFunctionResult {
			flushResultImages()
		}
		switch item.Kind {
		case textgen.InputReasoning:
			if !item.PlainReasoning.Set {
				if len(item.Opaque) > 0 && (item.Opaque[0].Dialect == "anthropic" || item.Opaque[0].Dialect == "gemini") {
					// Sealed by another vendor, meaningless to this one. The
					// planner keeps a Gemini signature from the running turn
					// off this bridge; completed turns can safely leave it out.
					continue
				}
				return fmt.Errorf("opaque reasoning cannot be encoded as chat")
			}
			last := len(wire.Messages) - 1
			if last >= 0 && wire.Messages[last].Role == "assistant" && len(wire.Messages[last].ParseToolCalls()) > 0 && wire.Messages[last].ReasoningContent == "" {
				wire.Messages[last].ReasoningContent = item.PlainReasoning.Value
				pendingReasoning = -1
				if wire.Messages[last].Content == nil {
					pendingReasoning = last
				}
			} else {
				message := dto.Message{Role: "assistant", ReasoningContent: item.PlainReasoning.Value}
				message.SetNullContent()
				wire.Messages = append(wire.Messages, message)
				pendingReasoning = len(wire.Messages) - 1
			}
		case textgen.InputMessage:
			message := dto.Message{Role: item.Role}
			content, err := encodeContent(item.Content)
			if err != nil {
				return err
			}
			message.Content = content
			last := len(wire.Messages) - 1
			switch {
			case item.Role == "assistant" && pendingReasoning >= 0:
				wire.Messages[pendingReasoning].Content = content
			case item.Role == "assistant" && last >= 0 && wire.Messages[last].Role == "assistant" && len(wire.Messages[last].ParseToolCalls()) > 0:
				// text after a tool call in the same assistant turn
				// (Messages allows tool_use then text): Chat answers the
				// calls right after their message, so the text joins it
				appendAssistantContent(&wire.Messages[last], message)
			default:
				wire.Messages = append(wire.Messages, message)
			}
			pendingReasoning = -1
		case textgen.InputFunctionCall:
			if len(wire.Messages) == 0 || wire.Messages[len(wire.Messages)-1].Role != "assistant" {
				m := dto.Message{Role: "assistant"}
				m.SetNullContent()
				wire.Messages = append(wire.Messages, m)
			}
			calls := wire.Messages[len(wire.Messages)-1].ParseToolCalls()
			calls = append(calls, dto.ToolCallRequest{ID: item.CallID, Type: "function", Function: dto.FunctionRequest{Name: item.FunctionName, Arguments: item.Arguments}})
			wire.Messages[len(wire.Messages)-1].SetToolCalls(calls)
		case textgen.InputFunctionResult:
			pendingReasoning = -1
			message := dto.Message{Role: "tool", ToolCallId: item.CallID}
			if item.Role == "function" {
				message.Role, message.ToolCallId = "function", ""
				message.Name = &item.Name
			}
			message.SetStringContent(textgen.ResultText(item))
			wire.Messages = append(wire.Messages, message)
			for _, part := range item.Content {
				if part.Kind == textgen.ContentImage {
					media := dto.MediaContent{Type: dto.ContentTypeImageURL, ImageUrl: &dto.MessageImageUrl{Url: part.URL, Detail: part.Detail}}
					resultImages = append(resultImages, media)
				}
			}
		default:
			return fmt.Errorf("input kind %q cannot be encoded as chat", item.Kind)
		}
	}
	flushResultImages()
	if len(wire.Messages) == 0 {
		return fmt.Errorf("messages is required")
	}
	return nil
}

func encodeContent(parts []textgen.ContentPart) (any, error) {
	if len(parts) == 1 && parts[0].Kind == textgen.ContentText {
		return parts[0].Text, nil
	}
	result := make([]map[string]any, 0, len(parts))
	for _, part := range parts {
		switch part.Kind {
		case textgen.ContentText:
			result = append(result, map[string]any{"type": "text", "text": part.Text})
		case textgen.ContentImage:
			item := map[string]any{"url": part.URL}
			if part.Detail != "" {
				item["detail"] = part.Detail
			}
			result = append(result, map[string]any{"type": "image_url", "image_url": item})
		case textgen.ContentAudio:
			audio := map[string]any{"data": part.Data}
			if part.Format != "" {
				audio["format"] = part.Format
			}
			result = append(result, map[string]any{"type": "input_audio", "input_audio": audio})
		case textgen.ContentFile:
			file := map[string]any{}
			if part.FileID != "" {
				file["file_id"] = part.FileID
			} else {
				file["file_data"] = part.Data
				if part.Filename != "" {
					file["filename"] = part.Filename
				}
			}
			result = append(result, map[string]any{"type": "file", "file": file})
		default:
			return nil, fmt.Errorf("content kind %q cannot be encoded as chat", part.Kind)
		}
	}
	return result, nil
}

func encodeTools(request *textgen.Request, wire *dto.GeneralOpenAIRequest) error {
	for _, tool := range request.Tools {
		if tool.Type != "function" {
			return fmt.Errorf("hosted tool %q cannot be encoded as chat", tool.Type)
		}
		var parameters any
		if len(tool.Parameters) > 0 {
			if err := json.Unmarshal(tool.Parameters, &parameters); err != nil {
				return err
			}
		}
		function := dto.FunctionRequest{Name: tool.Name, Description: tool.Description, Parameters: parameters}
		if tool.Strict.Set {
			function.Strict, _ = json.Marshal(tool.Strict.Value)
		}
		wire.Tools = append(wire.Tools, dto.ToolCallRequest{Type: "function", Function: function})
	}
	switch request.ToolPolicy.Mode {
	case "", "auto", "none", "required":
		if request.ToolPolicy.Mode != "" {
			wire.ToolChoice = request.ToolPolicy.Mode
		}
	case "function":
		wire.ToolChoice = map[string]any{"type": "function", "function": map[string]any{"name": request.ToolPolicy.FunctionName}}
	default:
		return fmt.Errorf("tool choice %q cannot be encoded as chat", request.ToolPolicy.Mode)
	}
	return nil
}

func encodeOutput(output textgen.OutputConstraint, wire *dto.GeneralOpenAIRequest) error {
	if output.Type == "" {
		return nil
	}
	format := &dto.ResponseFormat{Type: output.Type}
	if output.Type == "json_schema" {
		var schema any
		if len(output.Schema) > 0 {
			if err := json.Unmarshal(output.Schema, &schema); err != nil {
				return err
			}
		}
		strict := json.RawMessage(nil)
		if output.Strict.Set {
			strict, _ = json.Marshal(output.Strict.Value)
		}
		raw, err := json.Marshal(dto.FormatJsonSchema{Name: output.Name, Description: output.Description, Schema: schema, Strict: strict})
		if err != nil {
			return err
		}
		format.JsonSchema = raw
	}
	wire.ResponseFormat = format
	return nil
}

// decodeReasoningObject takes the OpenRouter-style reasoning object a Chat
// request may carry beside reasoning_effort: its effort wins over
// reasoning_effort and its max_tokens is the thinking budget. Any other key
// is unknown.
func decodeReasoningObject(raw map[string]json.RawMessage, request *textgen.Request) {
	value, ok := raw["reasoning"]
	if !ok || isJSONNull(value) {
		return
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(value, &object); err != nil {
		markUnknown(request, "reasoning", value)
		return
	}
	for key, field := range object {
		if isJSONNull(field) {
			continue
		}
		switch key {
		case "effort":
			var effort string
			if json.Unmarshal(field, &effort) == nil && strings.TrimSpace(effort) != "" {
				request.Reasoning.Effort = effort
				continue
			}
		case "max_tokens":
			var budget int
			if json.Unmarshal(field, &budget) == nil && budget > 0 {
				request.Reasoning.Budget = textgen.Some(budget)
				continue
			}
		}
		markUnknown(request, "reasoning."+key, field)
	}
}

func unknownFields(raw map[string]json.RawMessage) map[string]json.RawMessage {
	result := map[string]json.RawMessage{}
	for key, value := range raw {
		if _, ok := knownTopLevel[key]; !ok {
			result[key] = append(json.RawMessage(nil), value...)
		}
	}
	return result
}
func messageText(message dto.Message) string {
	if message.IsStringContent() {
		return message.StringContent()
	}
	var builder strings.Builder
	for _, part := range message.ParseContent() {
		if part.Type == dto.ContentTypeText {
			if builder.Len() > 0 {
				builder.WriteString("\n")
			}
			builder.WriteString(part.Text)
		}
	}
	return builder.String()
}
func stringValue(value any) string { text, _ := value.(string); return text }

// ApplyDegraded writes what a degradation changed onto the client's own
// Chat request: the output constraint and the instructions (the system and
// developer messages, in order). Every other field stays as the client sent
// it: Encode is a semantic encoder, not a lossless one, and a degraded
// native request must differ from the client's only by the degradation.
func ApplyDegraded(wire *dto.GeneralOpenAIRequest, degraded *textgen.Request) (*dto.GeneralOpenAIRequest, error) {
	out := *wire
	out.ResponseFormat = nil
	if err := encodeOutput(degraded.Output, &out); err != nil {
		return nil, err
	}
	out.Messages = append([]dto.Message(nil), wire.Messages...)
	var at []int
	for index, message := range out.Messages {
		if message.Role == "system" || message.Role == "developer" {
			at = append(at, index)
		}
	}
	switch {
	case len(at) == 0 && len(degraded.Instructions) == 1:
		message := dto.Message{Role: degraded.Instructions[0].Role}
		message.SetStringContent(degraded.Instructions[0].Text)
		out.Messages = append([]dto.Message{message}, out.Messages...)
	case len(at) == len(degraded.Instructions):
		// a degradation only extends an instruction; one with parts keeps
		// them and gets the extension as a message after it
		for k := len(at) - 1; k >= 0; k-- {
			index, text := at[k], degraded.Instructions[k].Text
			original := messageText(out.Messages[index])
			if text == original {
				continue
			}
			if out.Messages[index].Content == nil || out.Messages[index].IsStringContent() {
				out.Messages[index].SetStringContent(text)
				continue
			}
			extension := strings.TrimSpace(strings.TrimPrefix(text, strings.TrimRight(original, "\n")))
			message := dto.Message{Role: out.Messages[index].Role}
			message.SetStringContent(extension)
			out.Messages = append(out.Messages[:index+1], append([]dto.Message{message}, out.Messages[index+1:]...)...)
		}
	default:
		return nil, fmt.Errorf("the degraded instructions do not match the request's system messages")
	}
	return &out, nil
}
