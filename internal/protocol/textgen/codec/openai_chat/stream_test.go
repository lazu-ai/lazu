package openai_chat

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/assembly"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/fixtures"
)

// decodeRecording runs a recorded Chat stream through the decoder.
func decodeRecording(t *testing.T, name string) []textgen.Event {
	t.Helper()
	decoder := &StreamDecoder{}
	var events []textgen.Event
	for _, data := range fixtures.Data(t, name) {
		if strings.TrimSpace(data) == "[DONE]" {
			continue
		}
		var chunk dto.ChatCompletionsStreamResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		events = append(events, decoder.Decode(&chunk)...)
	}
	return events
}

func gather(events []textgen.Event) (text, reasoning, args string, kinds map[textgen.EventKind]int, stop textgen.StopReason) {
	kinds = map[textgen.EventKind]int{}
	for _, event := range events {
		kinds[event.Kind]++
		switch event.Kind {
		case textgen.EventText:
			text += event.Text
		case textgen.EventReasoning:
			reasoning += event.Text
		case textgen.EventToolArguments:
			args += event.Text
		case textgen.EventStop:
			stop = event.Stop
		}
	}
	return
}

// DeepSeek's recorded Chat stream: reasoning_content deltas, then content,
// one stop, usage on the last chunk.
func TestDecodeRecordedDeepSeekChatText(t *testing.T) {
	events := decodeRecording(t, "deepseek/chat_text.sse")
	text, reasoning, _, kinds, stop := gather(events)
	if kinds[textgen.EventStart] != 1 || events[0].Kind != textgen.EventStart || events[0].Model != "deepseek-flash" {
		t.Fatalf("expected one start event naming the model first, got %+v", events[0])
	}
	if reasoning == "" || text == "" || stop != textgen.StopEnd {
		t.Fatalf("reasoning present=%v text=%q stop=%q", len(reasoning) > 0, text, stop)
	}
	if kinds[textgen.EventUsage] != 1 || kinds[textgen.EventToolStart] != 0 {
		t.Fatalf("unexpected event mix: %v", kinds)
	}
}

// DeepSeek's recorded tool call: the first fragment carries id and name, the
// rest arguments; the stop reason is tool.
func TestDecodeRecordedDeepSeekChatToolCall(t *testing.T) {
	events := decodeRecording(t, "deepseek/chat_tool_call.sse")
	_, _, args, kinds, stop := gather(events)
	if kinds[textgen.EventToolStart] != 1 || stop != textgen.StopTool {
		t.Fatalf("expected one tool call ending in tool stop, got %v stop=%q", kinds, stop)
	}
	var start textgen.Event
	for _, event := range events {
		if event.Kind == textgen.EventToolStart {
			start = event
		}
	}
	if start.ToolName != "get_weather" || start.ToolCallID == "" {
		t.Fatalf("tool start lost its name or id: %+v", start)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(args), &parsed); err != nil || parsed["city"] == nil {
		t.Fatalf("arguments did not reassemble to the call: %q (%v)", args, err)
	}
}

func TestDecoderOpensEachToolIndexOnceAndCarriesLateNames(t *testing.T) {
	decoder := &StreamDecoder{}
	index := 2
	first := decoder.Decode(&dto.ChatCompletionsStreamResponse{Choices: []dto.ChatCompletionsStreamResponseChoice{{Delta: dto.ChatCompletionsStreamResponseChoiceDelta{ToolCalls: []dto.ToolCallResponse{{Index: &index, Function: dto.FunctionResponse{Arguments: "{"}}}}}}})
	second := decoder.Decode(&dto.ChatCompletionsStreamResponse{Choices: []dto.ChatCompletionsStreamResponseChoice{{Delta: dto.ChatCompletionsStreamResponseChoiceDelta{ToolCalls: []dto.ToolCallResponse{{Index: &index, ID: "call_2", Function: dto.FunctionResponse{Name: "lookup", Arguments: "}"}}}}}}})
	if first[1].Kind != textgen.EventToolStart || first[1].ToolIndex != 2 || first[2].Kind != textgen.EventToolArguments || first[2].Text != "{" {
		t.Fatalf("first fragment: %+v", first)
	}
	if len(second) != 1 || second[0].Kind != textgen.EventToolArguments || second[0].ToolCallID != "call_2" || second[0].ToolName != "lookup" || second[0].Text != "}" {
		t.Fatalf("late id and name must ride the arguments event: %+v", second)
	}
}

func TestStopReasonRoundTrip(t *testing.T) {
	for finish, stop := range map[string]textgen.StopReason{"stop": textgen.StopEnd, "length": textgen.StopLength, "tool_calls": textgen.StopTool, "content_filter": textgen.StopFilter} {
		if StopReasonOf(finish) != stop || FinishReasonOf(stop) != finish {
			t.Fatalf("%s <-> %s", finish, stop)
		}
	}
}

func TestAssemblerUsageTrailerDoesNotReopenFinishedChoice(t *testing.T) {
	const start = `{"id":"a","choices":[{"index":0,"delta":{"content":"hello"},"finish_reason":"stop","native_finish_reason":"STOP"}]}`
	const tail = `{"id":"a","service_tier":"default","choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":"stop","native_finish_reason":"STOP"}],"usage":{"prompt_tokens":7,"completion_tokens":3,"total_tokens":10}}`
	for _, trailer := range []string{
		tail,
		strings.Replace(tail, `"content":""`, `"reasoning_details":null`, 1),
		strings.Replace(tail, `"content":""`, `"reasoning_details":[]`, 1),
		strings.Replace(tail, `"content":""`, `"reasoning_details":[ ]`, 1),
	} {
		var a Assembler
		for _, data := range []string{start, trailer, "[DONE]"} {
			if _, err := a.Push([]byte(data)); err != nil {
				t.Fatalf("%s: %v", data, err)
			}
		}
		out, err := a.Result()
		if err != nil || !strings.Contains(string(out), `"content":"hello"`) || !strings.Contains(string(out), `"total_tokens":10`) || !strings.Contains(string(out), `"service_tier":"default"`) || strings.Count(string(out), `"finish_reason":"stop"`) != 1 {
			t.Fatalf("unexpected assembled reply: %s %v", out, err)
		}
	}
	for _, bad := range []string{
		strings.Replace(tail, `"content":""`, `"reasoning_details":[{"type":"reasoning.encrypted"}]`, 1),
		strings.Replace(tail, `"content":""`, `"reasoning_details":[null]`, 1),
		strings.Replace(tail, `"content":""`, `"reasoning_details":{}`, 1),
		strings.Replace(tail, `"content":""`, `"reasoning_details":"[]"`, 1),
		strings.Replace(tail, `"content":""`, `"reasoning_details":[],"unknown":null`, 1),
		strings.Replace(tail, `"prompt_tokens":7`, `"prompt_tokens":-1`, 1),
		strings.Replace(tail, `"prompt_tokens":7,"completion_tokens":3`, `"prompt_tokens":0,"completion_tokens":0`, 1),
		strings.Replace(tail, `"stop"`, `"length"`, 1),
		strings.Replace(tail, `"content":""`, `"content":"more"`, 1),
		strings.Replace(tail, `"content":""`, `"reasoning":"late"`, 1),
		strings.Replace(tail, `"content":""`, `"function_call":{"arguments":"{}"}`, 1),
		strings.Replace(tail, `"usage":`, `"ignored":`, 1),
		strings.Replace(tail, `"a"`, `"b"`, 1),
		strings.Replace(tail, `"role":"assistant"`, `"role":"tool"`, 1),
	} {
		var b Assembler
		if _, err := b.Push([]byte(start)); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Push([]byte(bad)); !errors.Is(err, assembly.ErrInvalid) {
			t.Fatalf("accepted trailing data: %s", bad)
		}
	}
}

func TestAssemblerRejectionReasons(t *testing.T) {
	events := fixtures.Data(t, "deepseek/chat_text.sse")
	open, finish := events[0], events[len(events)-2]
	stop := strings.Replace(open, `"finish_reason":null`, `"finish_reason":"stop"`, 1)
	hidden := strings.Replace(stop, `"content":null`, `"reasoning_details":[{"type":"reasoning.encrypted","data":"sealed"}]`, 1)
	for _, tc := range []struct {
		reason string
		want   error
		data   []string
	}{
		{"empty_stop", assembly.ErrIncomplete, []string{hidden, finish, "[DONE]"}},
		{"empty_stop", assembly.ErrIncomplete, []string{strings.Replace(hidden, "reasoning.encrypted", "reasoning.summary", 1), "[DONE]"}},
		{"choice_after_finish", assembly.ErrInvalid, []string{stop, open}},
		{"invalid_usage_trailer", assembly.ErrInvalid, []string{stop, strings.Replace(finish, `"content":""`, `"reasoning_details":[{}]`, 1)}},
		{"invalid_fragment_type", assembly.ErrInvalid, []string{strings.Replace(open, `"content":null`, `"reasoning":{}`, 1)}},
		{"missing_done", assembly.ErrIncomplete, []string{open, finish}},
		{"missing_finish", assembly.ErrIncomplete, []string{open, "[DONE]"}},
		{"choice_count", assembly.ErrIncomplete, []string{"[DONE]"}},
		{"missing_choice_index", assembly.ErrIncomplete, []string{strings.Replace(finish, `"index":0`, `"index":1`, 1), "[DONE]"}},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			var a Assembler
			var err error
			for _, data := range tc.data {
				if _, err = a.Push([]byte(data)); err != nil {
					break
				}
			}
			if err == nil {
				_, err = a.Result()
			}
			if !errors.Is(err, tc.want) || AssemblyRejectionReason(err) != tc.reason || err.Error() != tc.want.Error() {
				t.Fatalf("reason=%q err=%v", AssemblyRejectionReason(err), err)
			}
		})
	}
	if AssemblyRejectionReason(errors.New("arbitrary upstream message")) != "" {
		t.Fatal("an unrelated error became a metric label")
	}
}
