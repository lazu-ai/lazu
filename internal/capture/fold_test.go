package capture

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lazu-ai/lazu/internal/protocol/textgen/fixtures"
	"github.com/tidwall/gjson"
)

func TestFoldNativeRecordings(t *testing.T) {
	for _, test := range []struct{ file, path string }{
		{"deepseek/chat_text", "choices.0.message.content"},
		{"deepseek/chat_tool_call", "choices.0.message.tool_calls.0.function.arguments"},
		{"deepseek/responses_text", "usage.output_tokens"},
		{"deepseek/responses_tool_call", "output.0"},
		{"deepseek/responses_json_schema", "output.0"},
		{"openai/responses_cache_12h", "usage.output_tokens"},
		{"anthropic/thinking_block", "content.0.signature"},
		{"anthropic/tool_call", "usage.output_tokens"},
		{"gemini/parallel_tool_calls", "candidates.0.content.parts.1.functionCall.name"},
		{"gemini/thinking", "usageMetadata.totalTokenCount"},
	} {
		t.Run(test.file, func(t *testing.T) {
			p := []byte(fixtures.Raw(t, test.file+".sse"))
			var f streamFold
			for len(p) > 0 {
				n := min(19, len(p))
				f.push(p[:n])
				p = p[n:]
			}
			raw, reason := f.result()
			if reason != "" || !json.Valid(raw) || !gjson.GetBytes(raw, test.path).Exists() {
				t.Fatalf("reason=%q, missing %s", reason, test.path)
			}
		})
	}
}

func TestFaultRetainsPrefixWithoutSyntheticCompletion(t *testing.T) {
	for _, test := range []struct{ input, path, value string }{
		{`{"choices":[{"index":0,"delta":{"content":"yes"}}]}`, "choices.0.message.content", "yes"},
		{`{"choices":[{"index":1,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{"}}]}}]}`, "choices.0.message.tool_calls.0.function.arguments", "{"},
		{`{"type":"response.output_text.delta","output_index":0,"delta":"A"}`, "output.0.content.0.text", "A"},
		{`{"type":"response.function_call_arguments.delta","output_index":0,"delta":"{"}`, "output.0.arguments", "{"},
		{`{"type":"message_start","message":{"content":[]}}
data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"think"}}`, "content.0.thinking", "think"},
		{`{"candidates":[{"index":0,"content":{"parts":[{"text":"B"}]}}]}`, "candidates.0.content.parts.0.text", "B"},
	} {
		var f streamFold
		f.push([]byte(": " + strings.Repeat("a", 32000) + "\r\n\r\ndata: " + test.input + "\n\ndata: bad-json\n\n"))
		p, reason := f.result()
		if reason == "" || len(f.tail) != maxFaultBytes || !bytes.Contains(f.tail, []byte("bad-json")) || gjson.GetBytes(p, test.path).String() != test.value || gjson.GetBytes(p, "choices.0.finish_reason").Exists() {
			t.Fatalf("bad diagnostic %s %s %d %s", test.path, reason, len(f.tail), p)
		}
	}
}

func TestRepeatedTokensAndUsageAreSeparate(t *testing.T) {
	var f streamFold
	f.push([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ha\"}}]}\r\n\r\ndata: {\"choices\":[{\"delta\":{\"content\":\"ha\"},\"finish_reason\":\"length\"}]}\n\ndata: {\"choices\":[],\"usage\":{\"completion_tokens\":0}}\n\ndata: [DONE]\n\n"))
	p, reason := f.result()
	if reason != "" || gjson.GetBytes(p, "choices.0.message.content").String() != "haha" || gjson.GetBytes(p, "usage.completion_tokens").Raw != "0" || gjson.GetBytes(p, "choices.0.finish_reason").String() != "length" {
		t.Fatalf("repeated token lost: %s %s", reason, p)
	}
}

func TestFaultRingOrder(t *testing.T) {
	var f streamFold
	var want []byte
	for i, n := range []int{100, 12910, 3802, 6999, 31311, 10, 16384, 901, 2095} {
		chunk := bytes.Repeat([]byte{byte(i)}, n)
		want = append(want, chunk...)
		f.remember(chunk)
		if !bytes.Equal(f.fault(), want[max(0, len(want)-maxFaultBytes):]) {
			t.Fatalf("out of order at %d", i)
		}
	}
}
