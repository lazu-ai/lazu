package helper

import (
	"testing"

	"github.com/lazu-ai/lazu/internal/dto"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
)

func BenchmarkObserveProgress(b *testing.B) {
	for name, frame := range map[string]string{
		"Responses":   `{"type":"response.output_text.delta","item_id":"msg_1","content_index":0,"output_index":0,"delta":"hi","sequence_number":7}`,
		"Chat":        `{"id":"chatcmpl","object":"chat.completion.chunk","model":"fixture","choices":[{"index":0,"delta":{"content":"hi"}}]}`,
		"ChatDetails": `{"choices":[{"delta":{"reasoning":"plan","reasoning_details":[{"type":"reasoning.text","text":"plan"}]}}]}`,
		"Reasoning":   `{"type":"response.reasoning_summary_text.delta","delta":"a thought"}`,
	} {
		b.Run(name, func(b *testing.B) {
			info := &relaycommon.RelayInfo{}
			for b.Loop() {
				if !ObserveStreamProgress(info, frame) {
					b.Fatal("output not recognized")
				}
			}
		})
	}
}

func TestStreamEventCarriesOutputIgnoresMetadataFrames(t *testing.T) {
	for payload, want := range map[string]bool{
		`{"choices":[{"delta":{"role":"assistant","content":""}}]}`:                        false,
		`{"choices":[{"delta":{"content":"1 2"}}]}`:                                        true,
		`{"choices":[{"delta":{"reasoning_content":"thinking"}}]}`:                         true,
		`{"choices":[{"delta":{"tool_calls":[{"function":{"arguments":"{\"a\""}}]}}]}`:     true,
		`{"choices":[],"usage":{"prompt_tokens":20,"completion_tokens":64}}`:               false,
		`{"type":"response.created","response":{"id":"r","status":"in_progress"}}`:         false,
		`{"type":"response.output_text.delta","delta":"Hello"}`:                            true,
		`{"type":"message_start","message":{"content":[],"role":"assistant"}}`:             false,
		`{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hi"}}`:         true,
		`{"type":"content_block_start","content_block":{"type":"text","text":""}}`:         false,
		`{"candidates":[{"content":{"parts":[{"text":"Hi"}],"role":"model"}}]}`:            true,
		`{"candidates":[{"content":{"parts":[{"text":""}]}}],"usageMetadata":{"total":1}}`: false,
		`{"type": "response.output_text.delta", "delta": "hello"}`:                         true,
		`{"choices": [{"delta": {"role": "assistant", "content": ""}}]}`:                   false,
		`{"choices":[{"delta":{"content" :	"x"}}]}`:                                        true,
	} {
		if got := StreamEventCarriesOutput(payload); got != want {
			t.Errorf("%s = %t, want %t", payload, got, want)
		}
	}
}

func TestStreamEventCarriesAnswerSkipsReasoning(t *testing.T) {
	for payload, want := range map[string]bool{
		`{"choices":[{"delta":{"content":"1 2"}}]}`:                                                 true,
		`{"choices":[{"delta":{"reasoning_content":"thinking","content":""}}]}`:                     false,
		`{"choices":[{"delta":{"reasoning":"thinking"}}]}`:                                          false,
		`{"choices":[{"delta":{"tool_calls":[{"function":{"arguments":"{\"a\""}}]}}]}`:              true,
		`{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"hmm"}}`:         false,
		`{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":""}}`:            false,
		`{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hi"}}`:                  true,
		`{"type":"content_block_delta","delta":{"type":"input_json_delta","partial_json":"{\"q"}}`:  true,
		`{"type":"response.reasoning_summary_text.delta","delta":"Considering"}`:                    false,
		`{"type": "response.reasoning_summary_text.done", "text": "Considering"}`:                   false,
		`{"type":"response.output_item.done","item":{"type":"reasoning","summary":[{"text":"x"}]}}`: false,
		`{"type":"response.output_text.delta","delta":"Hello"}`:                                     true,
		`{"type":"response.function_call_arguments.delta","delta":"{\"a"}`:                          true,
		`{"candidates":[{"content":{"parts":[{"text":"plan","thought":true}],"role":"model"}}]}`:    false,
		`{"candidates":[{"content":{"parts":[{"text":"Hi"}],"role":"model"}}]}`:                     true,
		`{"type":"message_start","message":{"content":[],"role":"assistant"}}`:                      false,
	} {
		if got := StreamEventCarriesAnswer(payload); got != want {
			t.Errorf("%s = %t, want %t", payload, got, want)
		}
	}
}

func TestStreamReasoningKind(t *testing.T) {
	const (
		open      = `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`
		signature = `{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sealed"}}`
		encrypted = `{"choices":[{"delta":{"reasoning_details":[{"type":"reasoning.encrypted","data":"sealed"}]}}]}`
		full      = `{"choices":[{"delta":{"reasoning":"plan","reasoning_details":[{"type":"reasoning.text","text":"plan"}]}}]}`
		summary   = `{"choices":[{"delta":{"reasoning":"plan","reasoning_details":[{"type":"reasoning.summary","summary":"plan"}]}}]}`
		plain     = `{"choices":[{"delta":{"content":"answer"}}]}`
		item      = `{"type":"response.output_item.added","item":{"type":"reasoning","summary":[]}}`
	)
	for _, tc := range []struct {
		name           string
		frames         []string
		want           dto.ReasoningKind
		output, answer bool
	}{
		{"empty thinking", []string{open, signature}, dto.ReasoningHidden, false, false},
		{"redacted", []string{`{"type":"content_block_start","content_block":{"type":"redacted_thinking","data":"sealed"}}`}, dto.ReasoningHidden, false, false},
		{"thinking text", []string{open, `{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"plan"}}`, signature}, dto.ReasoningFull, true, false},
		{"chat text", []string{full}, dto.ReasoningFull, true, false},
		{"chat summary", []string{summary, encrypted}, dto.ReasoningSummary, true, false},
		{"mixed details", []string{full, encrypted, summary, full}, dto.ReasoningSummary, true, false},
		{"encrypted", []string{encrypted}, dto.ReasoningHidden, false, false},
		{"untyped", []string{`{"choices":[{"delta":{"reasoning":"plan"}}]}`}, dto.ReasoningUnknown, true, false},
		{"unknown detail", []string{`{"choices":[{"delta":{"reasoning_details":[{"type":"other","text":"plan"}]}}]}`}, dto.ReasoningUnknown, true, false},
		{"native", []string{`{"choices":[{"delta":{"reasoning_content":"plan"}}]}`}, dto.ReasoningFull, true, false},
		{"responses text", []string{item, `{"type":"response.reasoning_text.delta","delta":"plan"}`}, dto.ReasoningFull, true, false},
		{"responses summary", []string{item, `{"type":"response.reasoning_summary_text.delta","delta":"plan"}`}, dto.ReasoningSummary, true, false},
		{"responses item", []string{item, `{"type":"response.output_item.done","item":{"type":"reasoning","summary":[{"text":"plan"}]}}`}, dto.ReasoningHidden, false, false},
		{"thought", []string{`{"candidates":[{"content":{"parts":[{"text":"plan","thought":true}]}}]}`}, dto.ReasoningSummary, true, false},
		{"thought and answer", []string{`{"candidates":[{"content":{"parts":[{"text":"plan","thought":true},{"text":"answer","thoughtSignature":"sealed"}]}}]}`}, dto.ReasoningSummary, true, true},
		{"signature only", []string{`{"candidates":[{"content":{"parts":[{"thoughtSignature":"sealed"}]}}]}`}, dto.ReasoningHidden, false, false},
		{"null fields", []string{`{"choices":[{"delta":{"reasoning":null,"reasoning_details":null,"content":"answer"}}]}`}, dto.ReasoningNone, true, true},
		{"answer", []string{plain}, dto.ReasoningNone, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{Execution: &relaycommon.Execution{Sends: []relaycommon.Dispatch{{}}}}
			for _, data := range tc.frames {
				ObserveStreamProgress(info, data)
			}
			if info.FirstOutputTime.IsZero() == tc.output || info.FirstAnswerTime.IsZero() == tc.answer {
				t.Fatalf("unexpected clocks output=%v answer=%v", info.FirstOutputTime, info.FirstAnswerTime)
			}
			ObserveStreamProgress(info, plain)
			info.FinishDispatch(nil)
			if got := info.LastDispatch().ReasoningKind; got != tc.want {
				t.Fatalf("kind=%q want %q", got, tc.want)
			}
			info.ResetFirstResponse()
			if info.ReasoningKind != "" {
				t.Fatal("kind leaked across attempts")
			}
			info.BufferedUpstream = true
			if ObserveStreamProgress(info, full) || info.ReasoningKind != "" {
				t.Fatal("classified re-framed JSON")
			}
		})
	}
}
