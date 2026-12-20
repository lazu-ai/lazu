package helper

import (
	"strings"

	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/tidwall/gjson"
)

// Only inspect nested parts on frames with reasoning markers. The common
// answer path keeps its allocation-free field check.
var streamAnswerFields = []string{
	`"delta"`, `"content"`, `"text"`, `"arguments"`, `"partial_json"`, `"refusal"`,
}

// streamOutput observes the original upstream event, including for bridges
// and private streams. Signatures and empty openers classify the reply
// without starting either clock or extending the last output time.
func streamOutput(data string) (output, answer bool, kind dto.ReasoningKind) {
	kind = dto.ReasoningNone
	if strings.Contains(data, "reasoning") {
		if strings.Contains(data, `"choices"`) {
			return chatStreamOutput(data)
		}
		switch event := gjson.Get(data, "type").Str; event {
		case "response.reasoning_text.delta":
			if gjson.Get(data, "delta").Str != "" {
				return true, false, dto.ReasoningFull
			}
			return false, false, dto.ReasoningHidden
		case "response.reasoning_summary_text.delta":
			if gjson.Get(data, "delta").Str != "" {
				return true, false, dto.ReasoningSummary
			}
			return false, false, dto.ReasoningHidden
		case "response.output_item.added", "response.output_item.done":
			if gjson.Get(data, "item.type").Str == "reasoning" {
				return false, false, dto.ReasoningHidden
			}
		case "response.completed", "response.incomplete", "response.failed":
			// A terminal copy is not streamed reasoning, even if it contains text.
			if gjson.Get(data, `response.output.#(type=="reasoning")`).Exists() {
				return false, false, dto.ReasoningHidden
			}
		default:
			if strings.HasPrefix(event, "response.reasoning") {
				if strings.HasSuffix(event, ".delta") && gjson.Get(data, "delta").Str != "" {
					return true, false, dto.ReasoningUnknown
				}
				return false, false, dto.ReasoningHidden
			}
		}
	}
	if strings.Contains(data, "thinking") || strings.Contains(data, `"signature_delta"`) {
		switch gjson.Get(data, "content_block.type").Str {
		case "redacted_thinking":
			return false, false, dto.ReasoningHidden
		case "thinking":
			if gjson.Get(data, "content_block.thinking").Str != "" {
				return true, false, dto.ReasoningFull
			}
			return false, false, dto.ReasoningHidden
		}
		switch gjson.Get(data, "delta.type").Str {
		case "thinking_delta":
			if gjson.Get(data, "delta.thinking").Str != "" {
				return true, false, dto.ReasoningFull
			}
			return false, false, dto.ReasoningHidden
		case "signature_delta":
			return false, false, dto.ReasoningHidden
		}
	}
	if strings.Contains(data, `"thought`) && strings.Contains(data, `"candidates"`) {
		gjson.Get(data, "candidates").ForEach(func(_, candidate gjson.Result) bool {
			candidate.Get("content.parts").ForEach(func(_, part gjson.Result) bool {
				if part.Get("thoughtSignature").Str != "" {
					kind = kind.Merge(dto.ReasoningHidden)
				}
				if part.Get("text").Str != "" {
					output = true
					if part.Get("thought").Bool() {
						// includeThoughts returns summaries.
						kind = dto.ReasoningSummary
					} else {
						answer = true
					}
				}
				return true
			})
			return true
		})
		return
	}
	answer = anyNonEmptyStringField(data, streamAnswerFields)
	return answer, answer, kind
}

// A bare reasoning string does not distinguish a summary from a transcript.
// Inspect every detail, including encrypted trailers and mixed answer frames.
func chatStreamOutput(data string) (output, answer bool, kind dto.ReasoningKind) {
	kind = dto.ReasoningNone
	gjson.Get(data, "choices").ForEach(func(_, choice gjson.Result) bool {
		delta := choice.Get("delta")
		if delta.Get("reasoning_content").Str != "" {
			output = true
			kind = kind.Merge(dto.ReasoningFull)
		}
		if r := delta.Get("reasoning"); r.Str != "" || r.IsObject() || r.IsArray() {
			output = output || r.Str != ""
			kind = kind.Merge(dto.ReasoningUnknown)
		}
		delta.Get("reasoning_details").ForEach(func(_, detail gjson.Result) bool {
			if detail.Type == gjson.Null {
				return true
			}
			switch detail.Get("type").Str {
			case "reasoning.summary":
				kind = dto.ReasoningSummary
			case "reasoning.text":
				kind = kind.Merge(dto.ReasoningFull)
			case "reasoning.encrypted":
				kind = kind.Merge(dto.ReasoningHidden)
				return true
			default:
				kind = kind.Merge(dto.ReasoningUnknown)
			}
			output = output || detail.Get("text").Str != "" || detail.Get("summary").Str != ""
			return true
		})
		answer = answer || delta.Get("content").Str != "" || delta.Get("refusal").Str != "" ||
			choice.Get("text").Str != "" || anyNonEmptyStringField(delta.Raw, []string{`"arguments"`})
		return true
	})
	return output || answer, answer, kind
}

func StreamEventCarriesOutput(data string) bool {
	output, _, _ := streamOutput(data)
	return output
}

func StreamEventCarriesAnswer(data string) bool {
	_, answer, _ := streamOutput(data)
	return answer
}

func anyNonEmptyStringField(data string, fields []string) bool {
	for _, field := range fields {
		rest := data
		for {
			index := strings.Index(rest, field)
			if index < 0 {
				break
			}
			rest = rest[index+len(field):]
			if value, ok := jsonStringValueAfterKey(rest); ok && value {
				return true
			}
		}
	}
	return false
}

// jsonStringValueAfterKey reads what follows a quoted key: optional
// whitespace, a colon, optional whitespace, then a string. It reports whether
// that was a key at all (ok) and whether its string value is non-empty.
func jsonStringValueAfterKey(rest string) (nonEmpty bool, ok bool) {
	rest = strings.TrimLeft(rest, " \t\r\n")
	if !strings.HasPrefix(rest, ":") {
		return false, false
	}
	rest = strings.TrimLeft(rest[1:], " \t\r\n")
	if !strings.HasPrefix(rest, `"`) {
		return false, false
	}
	rest = rest[1:]
	return rest != "" && rest[0] != '"', true
}
