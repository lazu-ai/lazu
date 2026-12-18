package channel

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/fixtures"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/types"
	"github.com/tidwall/gjson"
)

func assemblyFixture(t testing.TB, family textgen.ProtocolFamily) (*gin.Context, *httptest.ResponseRecorder, *relaycommon.RelayInfo) {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	p := textgen.Protocol{Family: family, Dialect: "fixture"}
	info := &relaycommon.RelayInfo{
		ChannelMeta:     &relaycommon.ChannelMeta{ChannelId: 9, UpstreamModelName: "model-fixture"},
		ProtocolPlan:    &textgen.RelayPlan{Native: true, ClientProtocol: p, UpstreamProtocol: p, ChannelID: 9},
		ProtocolRequest: &textgen.Request{}, Execution: &relaycommon.Execution{}, Aggregating: true,
	}
	if _, err := info.BeginDispatch(); err != nil {
		t.Fatal(err)
	}
	return c, rec, info
}

func aggregateFixture(t *testing.T, family textgen.ProtocolFamily, stream string) ([]byte, error) {
	t.Helper()
	c, rec, info := assemblyFixture(t, family)
	resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/plain"}, "Content-Length": {"12345"}, "Etag": {"old"}}, Body: io.NopCloser(strings.NewReader(stream))}
	err := matchTextResponse(c, info, resp, nil)
	if rec.Flushed || rec.Body.Len() != 0 || c.Writer.Written() || len(rec.Header()) > 0 {
		t.Fatal("receiver committed client response")
	}
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if !json.Valid(out) || resp.Header.Get("Content-Type") != "application/json" || resp.Header.Get("ETag") != "" || int64(len(out)) != resp.ContentLength {
		t.Fatalf("invalid representation %s %v", out, resp.Header)
	}
	return out, err
}
func TestAggregateRecordings(t *testing.T) {
	for _, tc := range []struct {
		family textgen.ProtocolFamily
		dir    string
		cases  []string
		usage  string
	}{
		{textgen.ProtocolOpenAIChat, "deepseek", []string{"chat_text", "chat_tool_call"}, "usage.total_tokens"},
		{textgen.ProtocolOpenAIResponses, "deepseek", []string{"responses_text", "responses_tool_call", "responses_json_schema"}, "usage.output_tokens"},
		{textgen.ProtocolOpenAIResponses, "openai", []string{"responses_cache_12h"}, "usage.output_tokens"},
		{textgen.ProtocolAnthropic, "anthropic", []string{"text", "thinking_block", "thinking_adaptive", "json_schema", "tool_call"}, "usage.output_tokens"},
		{textgen.ProtocolGemini, "gemini", []string{"text", "thinking", "parallel_tool_calls", "tool_call", "json_schema"}, "usageMetadata.totalTokenCount"},
	} {
		for _, name := range tc.cases {
			t.Run(tc.dir+"/"+name, func(t *testing.T) {
				input := fixtures.Raw(t, tc.dir+"/"+name+".sse")
				out, err := aggregateFixture(t, tc.family, input)
				if err != nil {
					t.Fatal(err)
				}
				obj := gjson.ParseBytes(out)
				if !obj.Get(tc.usage).Exists() {
					t.Fatalf("missing usage %s", tc.usage)
				}
				if name == "chat_tool_call" && !json.Valid([]byte(obj.Get("choices.0.message.tool_calls.0.function.arguments").String())) {
					t.Fatal("lost tool arguments")
				}
				if name == "thinking_block" && obj.Get("content.0.signature").String() == "" {
					t.Fatal("lost thinking signature")
				}
				if name == "parallel_tool_calls" && obj.Get("candidates.0.content.parts.1.functionCall.name").String() == "" {
					t.Fatal("lost parallel call")
				}
				if tc.family == textgen.ProtocolOpenAIResponses {
					frames := fixtures.Events(t, tc.dir+"/"+name+".sse")
					last := gjson.Get(frames[len(frames)-1].Data, "response")
					if obj.Get("id").String() != last.Get("id").String() || obj.Get("output.#").Int() != last.Get("output.#").Int() {
						t.Fatal("lost response identity or output")
					}
				}
			})
		}
	}
}

func TestAggregateRejectsPartialAndMalformed(t *testing.T) {
	for _, input := range []string{
		"data: [DONE]\n\n",
		"data: {\"choices\":[{\"delta\":{\"content\":\"half\"}}]}\n\ndata: [DONE]\n\n",
		"data: {\"choices\":[{\"delta\":{\"content\":\"half\"},\"finish_reason\":\"stop\"}]}\n\n",
		"data: {\"choices\":[{\"index\":2000000000,\"delta\":{\"content\":\"a\"}}]}\n\n",
		"data: {\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\ndata: {\"error\":{\"message\":\"broken\"}}\n\n",
		"data: {\"usage\":{\"total_tokens\":99}}\n\ndata: [DONE]\n\n",
		"data: {\"choices\":[{\"finish_reason\":\"stop\",\"delta\":{\"role\":\"assistant\"}}]}\n\ndata: [DONE]\n\n",
		"data: {\"choices\":[{\"finish_reason\":\"length\"},{\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n",
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":-1}]}}]}\n\n",
		"{\"error\":{\"message\":\"failed\"}}", "<html>bad gateway</html>",
	} {
		if _, err := aggregateFixture(t, textgen.ProtocolOpenAIChat, input); err == nil {
			t.Fatalf("accepted incomplete event: %q", input)
		}
	}
}

func TestAggregatePreservesParallelCallsAndMetadata(t *testing.T) {
	input := strings.ReplaceAll(`: ping

data: {"id":"unit","choices":[
data: {"index":0,"delta":{"role":"assistant","content":null,"tool_calls":[{"index":1,"id":"b","type":"function","function":{"name":"two","arguments":"{"}},{"index":0,"id":"a","type":"function","function":{"name":"one","arguments":"{}"}}]}}]}

data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"function":{"arguments":"}"}}]},"finish_reason":"tool_calls","logprobs":null}]}

data: {"choices":[],"usage":{"completion_tokens":0},"extension":9007199254740993}

data: [DONE]

`, "\n", "\r\n")
	out, err := aggregateFixture(t, textgen.ProtocolOpenAIChat, input)
	if err != nil {
		t.Fatal(err)
	}
	obj := gjson.ParseBytes(out)
	if obj.Get("choices.0.message.tool_calls.#.index").Raw != "[]" {
		t.Fatal("stream tool indexes leaked into the completed message")
	}
	for path, want := range map[string]string{"choices.0.message.tool_calls.0.id": "a", "choices.0.message.tool_calls.1.function.arguments": "{}", "extension": "9007199254740993", "choices.0.logprobs": "null", "usage.completion_tokens": "0", "choices.0.message.content": "null"} {
		got := obj.Get(path)
		if got.String() != want && got.Raw != want {
			t.Errorf("%s = %v, want %s", path, got, want)
		}
	}
}
func TestAggregateClosesStalledReader(t *testing.T) {
	c, rec, info := assemblyFixture(t, textgen.ProtocolOpenAIChat)
	r, w := io.Pipe()
	defer w.Close()
	go func() {
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"half\"}}]}\n\n: ping\n\n")
	}()
	watch := &readWatch{body: r}
	watch.arm(time.Second)
	_, err := readAggregate(c, info, r, watch, 40*time.Millisecond)
	if !watch.stop() || err == nil || rec.Flushed || c.Writer.Written() {
		t.Fatalf("err=%v", err)
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	cancel()
	c.Request = c.Request.WithContext(ctx)
	if err := matchTextResponse(c, info, &http.Response{Body: io.NopCloser(strings.NewReader("{}")), StatusCode: 200}, nil); err == nil {
		t.Fatal("canceled stream succeeded")
	}
}
func TestAggregationSlotFallbackAndReuse(t *testing.T) {
	const payload = `{"stream":false}`
	plan := func(want bool) func() {
		t.Helper()
		_, _, info := assemblyFixture(t, textgen.ProtocolOpenAIChat)
		info.ChannelOtherSettings.StreamAggregation = []dto.StreamAggregationRule{{Model: "model-fixture", Percent: 100, Client: "openai_chat", Upstream: "openai_chat", Dialect: "fixture"}}
		r, rule, release, err := planAggregation(info, strings.NewReader(payload))
		t.Cleanup(release)
		if err != nil || (rule != nil) != want || info.Aggregating != want || info.IsStream {
			t.Fatalf("want aggregation=%t, rule=%v err=%v", want, rule, err)
		}
		b, err := io.ReadAll(r)
		if err != nil || gjson.GetBytes(b, "stream").Bool() != want || (!want && string(b) != payload) {
			t.Fatalf("bad outbound body: %q %v", b, err)
		}
		return release
	}
	first := plan(true)
	for i := 1; i < cap(aggregateSlots); i++ {
		plan(true)
	}
	plan(false)()
	first()
	plan(true)
	plan(false)()
}

func TestAggregationReusesOnlyUnreadRequestWithoutMutatingReplay(t *testing.T) {
	const wire = `skip{"stream":false,"messages":[],"stream_options":{"other":42}}`
	for _, data := range []string{wire, wire + "!"} {
		raw := []byte(data)
		for _, src := range []io.Reader{bytes.NewBuffer(raw), bytes.NewReader(raw)} {
			_, _, info := assemblyFixture(t, textgen.ProtocolOpenAIChat)
			info.ChannelOtherSettings.StreamAggregation = []dto.StreamAggregationRule{{Model: "model-fixture", Percent: 100, Client: "openai_chat", Upstream: "openai_chat", Dialect: "fixture", IncludeUsage: true}}
			if _, err := io.CopyN(io.Discard, src, 4); err != nil {
				t.Fatal(err)
			}
			out, matched, release, err := planAggregation(info, src)
			release()
			if string(raw) != data {
				t.Fatalf("%T modified the source used for replay", src)
			}
			if data != wire {
				if err == nil || out != nil {
					t.Fatalf("%T accepted trailing data", src)
				}
				continue
			}
			if err != nil || matched == nil {
				t.Fatalf("%T failed planning: %v", src, err)
			}
			b, err := io.ReadAll(out)
			if err != nil || !json.Valid(b) || !gjson.GetBytes(b, "stream").Bool() || !gjson.GetBytes(b, "stream_options.include_usage").Bool() || gjson.GetBytes(b, "stream_options.other").Int() != 42 {
				t.Fatalf("%T bad stream request: %s %v", src, b, err)
			}
		}
	}
}

func BenchmarkAggregationRequest(b *testing.B) {
	_, _, info := assemblyFixture(b, textgen.ProtocolOpenAIChat)
	info.ChannelOtherSettings.StreamAggregation = []dto.StreamAggregationRule{{Model: "model-fixture", Percent: 100, Client: "openai_chat", Upstream: "openai_chat", Dialect: "fixture", IncludeUsage: true}}
	payload := []byte(`{"messages":[{"role":"user","content":"` + strings.Repeat("a", 1<<20) + `"}],"stream":false}`)
	for name, reader := range map[string]func() io.Reader{
		"buffer": func() io.Reader { return bytes.NewBuffer(payload) },
		"reader": func() io.Reader { return bytes.NewReader(payload) },
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, matched, release, err := planAggregation(info, reader())
				release()
				if err != nil || matched == nil {
					b.Fatalf("unexpected plan: %v", err)
				}
			}
		})
	}
}

func TestAggregationRuleIsScoped(t *testing.T) {
	_, _, info := assemblyFixture(t, textgen.ProtocolOpenAIChat)
	rule := dto.StreamAggregationRule{Model: "model-fixture", Percent: 100, Client: "openai_chat", Upstream: "openai_chat", Dialect: "fixture", IncludeUsage: true}
	info.ChannelOtherSettings.StreamAggregation = []dto.StreamAggregationRule{rule}
	payload := []byte(`{"stream":false,"other":1}`)
	r, matched, release, err := planAggregation(info, bytes.NewBuffer(payload))
	defer release()
	out, _ := io.ReadAll(r)
	if err != nil || matched == nil || !gjson.GetBytes(out, "stream").Bool() || !gjson.GetBytes(out, "stream_options.include_usage").Bool() || info.IsStream || gjson.GetBytes(payload, "stream").Bool() {
		t.Fatalf("bad plan %s %v", out, err)
	}
	info.ProtocolPlan.Features.Add(textgen.FeatureFunctionTools)
	if aggregationRule(info, bytes.NewReader(payload)) != nil {
		t.Fatal("inherited unapproved tool support")
	}
	info.ProtocolPlan.Features = 0
	info.ProtocolPlan.UpstreamProtocol.Dialect = "different"
	if aggregationRule(info, bytes.NewReader(payload)) != nil {
		t.Fatal("inherited different dialect")
	}
}
func FuzzAggregateChat(f *testing.F) {
	f.Add("data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"你好\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	f.Add("data: {\"choices\":[{\"index\":-1}]}\n\n")
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 1<<16 {
			return
		}
		_, _ = aggregateFixture(t, textgen.ProtocolOpenAIChat, input)
	})
}

func TestBufferedNativeRepliesRoundTripThroughFrames(t *testing.T) {
	for _, tc := range []struct {
		family          textgen.ProtocolFamily
		jsonText, field string
	}{
		{textgen.ProtocolOpenAIChat, `{"id":"chat","choices":[{"index":0,"message":{"role":"assistant","content":"hi","tool_calls":[{"id":"c","type":"function","function":{"name":"f","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`, "choices.0.message.tool_calls.0.id"},
		{textgen.ProtocolOpenAIResponses, `{"id":"resp","status":"completed","output":[{"type":"message","id":"item","content":[{"type":"output_text","text":"yes","annotations":[]}]},{"type":"function_call","id":"item2","call_id":"call2","name":"f","arguments":"{}"}]}`, "output.1.call_id"},
		{textgen.ProtocolAnthropic, `{"id":"msg","type":"message","content":[{"type":"thinking","thinking":"why","signature":"signature"},{"type":"tool_use","name":"f","id":"use","input":{"error":true}}],"stop_reason":"tool_use","usage":{"input_tokens":2,"output_tokens":6}}`, "content.1.input.error"},
		{textgen.ProtocolGemini, `{"candidates":[{"index":0,"finishReason":"STOP","content":{"role":"model","parts":[{"text":"hi","thoughtSignature":"signed"}]}}]}`, "candidates.0.content.parts.0.thoughtSignature"},
	} {
		t.Run(string(tc.family), func(t *testing.T) {
			wire, err := frameCompletedJSON(tc.family, []byte(tc.jsonText))
			if err != nil {
				t.Fatal(err)
			}
			result, err := aggregateFixture(t, tc.family, string(wire))
			if err != nil || gjson.GetBytes(result, tc.field).Raw != gjson.Get(tc.jsonText, tc.field).Raw {
				t.Fatalf("framed value %v %.360s", err, result)
			}
		})
	}
}

func TestNativeFormatMismatchCannotLeakSSE(t *testing.T) {
	for _, raw := range []string{"data: [DONE]\n\n", "\ufeff  {\"id\":\"one\"}", " {\"id\":\"two\"}"} {
		c, rec, info := assemblyFixture(t, textgen.ProtocolOpenAIChat)
		info.Aggregating = false
		resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json; charset=utf-8"}, "Content-Length": {"42"}}, Body: io.NopCloser(strings.NewReader(raw))}
		err := matchTextResponse(c, info, resp, nil)
		if rec.Body.Len() != 0 || c.Writer.Written() {
			t.Fatal("committed response during detection")
		}
		if strings.HasPrefix(raw, "data:") {
			if err == nil || info.CanSendAgain() {
				t.Fatal("unverified stream leaked or retried")
			}
			continue
		}
		data, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || readErr != nil || string(data) != strings.TrimPrefix(raw, "\ufeff") {
			t.Fatalf("native bytes %s %v %v", data, err, readErr)
		}
		if strings.HasPrefix(raw, "\ufeff") && resp.Header.Get("Content-Length") != "" {
			t.Fatal("wrong length after decoding BOM")
		}
	}
}

func TestResponsesTerminalParity(t *testing.T) {
	for _, tc := range []struct {
		status, output string
		ok             bool
	}{
		{"completed", `[{}]`, false},
		{"completed", `[{"type":"message","content":[]}]`, false},
		{"completed", `[{"type":"message","content":[{"type":"output_text"}]}]`, false},
		{"completed", `[{"type":"function_call","arguments":"{}","name":"read"}]`, false},
		{"completed", `[{"type":"function_call","call_id":"call","name":"read","arguments":{}}]`, false},
		{"completed", `[{"type":"message","content":[{"type":"refusal","refusal":"blocked"}]}]`, true},
		{"completed", `[{"type":"function_call","call_id":"call","name":"read","arguments":"{}"}]`, true},
		{"completed", `[{"type":"reasoning","encrypted_content":"opaque"}]`, true},
		{"incomplete", `[]`, true},
		{"incomplete", `[{"type":"message","content":[]}]`, true},
	} {
		raw := `{"status":"` + tc.status + `","output":` + tc.output + `}`
		for _, body := range []string{raw, "data: " + `{"type":"response.` + tc.status + `","response":` + raw + `}` + "\n\n"} {
			if _, err := aggregateFixture(t, textgen.ProtocolOpenAIResponses, body); (err == nil) != tc.ok {
				t.Errorf("%s: %v", body, err)
			}
		}
	}
}

func TestBufferedRepliesRequireTerminalResults(t *testing.T) {
	for _, tc := range []struct {
		family textgen.ProtocolFamily
		raw    string
	}{
		{textgen.ProtocolOpenAIChat, `{"choices":[{"message":{"content":"half"},"finish_reason":null}]}`},
		{textgen.ProtocolOpenAIChat, `{"choices":[{"message":{"content":"yes"},"finish_reason":"stop"},{"message":{"content":"half"}}]}`},
		{textgen.ProtocolOpenAIChat, `{"choices":[{"index":1,"message":{},"finish_reason":"stop"}]}`},
		{textgen.ProtocolOpenAIResponses, `{"status":"cancelled","output":[]}`},
		{textgen.ProtocolOpenAIResponses, `{"status":"queued","output":[]}`},
		{textgen.ProtocolOpenAIResponses, `{"status":"completed","output":[]}`},
		{textgen.ProtocolOpenAIResponses, `{"status":"incomplete"}`},
		{textgen.ProtocolGemini, `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"ok"}]}},{"content":{"parts":[{"text":"half"}]}}]}`},
		{textgen.ProtocolGemini, `{"candidates":[{"finishReason":"FINISH_REASON_UNSPECIFIED"}]}`},
	} {
		if _, err := aggregateFixture(t, tc.family, tc.raw); err == nil {
			t.Fatalf("accepted nonterminal %s: %s", tc.family, tc.raw)
		}
	}
}

func TestCanaryScopeAndShadowUsage(t *testing.T) {
	_, _, info := assemblyFixture(t, textgen.ProtocolOpenAIChat)
	rule := dto.StreamAggregationRule{Model: "model-fixture", ClientModel: "alias", Client: "openai_chat", Upstream: "openai_chat", Dialect: "fixture", CanaryProjectID: 17}
	info.ChannelOtherSettings.StreamAggregation = []dto.StreamAggregationRule{rule}
	match := func() bool { return aggregationRule(info, strings.NewReader("{}")) != nil }
	info.ProjectID = 17
	if match() {
		t.Fatal("wrong alias admitted")
	}
	info.OriginModelName = "alias"
	if !match() {
		t.Fatal("canary rejected")
	}
	info.ProjectID = 18
	if match() {
		t.Fatal("public project admitted")
	}
	info.IsStream = true
	rule.Shadow = true
	rule.RequestUsage = true
	rule.Percent = 100
	info.ChannelOtherSettings.StreamAggregation[0] = rule
	r, m, release, err := planAggregation(info, strings.NewReader(`{"stream":true,"stream_options":{"other":true}}`))
	defer release()
	b, _ := io.ReadAll(r)
	if err != nil || m == nil || info.Aggregating || !gjson.GetBytes(b, "stream_options.include_usage").Bool() || !gjson.GetBytes(b, "stream_options.other").Bool() {
		t.Fatalf("usage opt-in %s %v", b, err)
	}
}

func TestMappedAggregationRequiresBothNames(t *testing.T) {
	_, _, info := assemblyFixture(t, textgen.ProtocolOpenAIChat)
	info.OriginModelName = "alias"
	info.ProtocolPlan.UpstreamModel = "alias"
	info.IsModelMapped = true
	rule := dto.StreamAggregationRule{Model: "model-fixture", ClientModel: "alias", Client: "openai_chat", Upstream: "openai_chat", Dialect: "fixture", Percent: 100}
	match := func() bool {
		info.ChannelOtherSettings.StreamAggregation = []dto.StreamAggregationRule{rule}
		return aggregationRule(info, strings.NewReader("{}")) != nil
	}
	if !match() {
		t.Fatal("explicit mapped pair did not match")
	}
	info.IsModelMapped = false
	if match() {
		t.Fatal("unverified mapping accepted")
	}
	info.IsModelMapped = true
	info.ProtocolPlan.UpstreamModel = "stale"
	if match() {
		t.Fatal("stale plan accepted")
	}
	info.ProtocolPlan.UpstreamModel = "alias"
	rule.ClientModel = ""
	if match() {
		t.Fatal("mapped alias was not pinned")
	}
	rule.ClientModel = "alias"
	rule.Model = "other"
	if match() {
		t.Fatal("changed provider model accepted")
	}
}

func TestRequestSamplingWithinOneCohort(t *testing.T) {
	_, _, info := assemblyFixture(t, textgen.ProtocolOpenAIChat)
	rule := dto.StreamAggregationRule{Model: "model-fixture", Percent: 5, Client: "openai_chat", Upstream: "openai_chat", Dialect: "fixture", RolloutScope: "request", MaxRequestBytes: 100}
	info.ChannelOtherSettings.StreamAggregation = []dto.StreamAggregationRule{rule}
	match := func() bool { return aggregationRule(info, strings.NewReader("{}")) != nil }
	if match() || info.AggregationDecision != "missing_id" {
		t.Fatal("untrusted sample")
	}
	hits := 0
	for i := 0; i < 10000; i++ {
		info.RequestID = "req_" + strconv.Itoa(i)
		got := match()
		if got != match() || got != (common.RolloutBucket(info.RequestID) < rule.Percent) {
			t.Fatal("unstable selection")
		}
		if got {
			hits++
		}
	}
	if hits < 420 || hits > 580 {
		t.Fatalf("sample=%d", hits)
	}
	for _, scope := range []string{"", "cohort", "request", "user"} {
		info.ChannelOtherSettings.StreamAggregation[0].RolloutScope = scope
		if (info.ChannelOtherSettings.ValidateStreamSettings() == nil) != (scope != "user") {
			t.Fatalf("validation %s", scope)
		}
		if scope == "" || scope == "cohort" {
			same := match()
			for i := 0; i < 200; i++ {
				info.RequestID = strconv.Itoa(i)
				if same != match() {
					t.Fatal("legacy cohort changed")
				}
			}
		}
	}
	info.ChannelOtherSettings.StreamAggregation[0] = rule
	info.ChannelOtherSettings.StreamAggregation[0].MaxRequestBytes = 1
	if match() || info.AggregationDecision != "size" {
		t.Fatal("size check bypassed")
	}
	info.Execution = &relaycommon.Execution{}
	d, err := info.BeginDispatch()
	if err != nil || d.Aggregation != "size" {
		t.Fatalf("decision missing: %v %+v", err, d)
	}
}

func TestShadowPressureCannotChangeUsageOrBlockRecovery(t *testing.T) {
	rule := dto.StreamAggregationRule{Model: "model-fixture", Percent: 100, Client: "openai_chat", Upstream: "openai_chat", Dialect: "fixture", Shadow: true, RequestUsage: true}
	const full = `{"choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"model":"m","id":"a"}`
	for i := 0; i <= cap(shadowSlots); i++ {
		c, _, info := assemblyFixture(t, textgen.ProtocolOpenAIChat)
		info.IsStream = true
		info.ChannelOtherSettings.StreamAggregation = []dto.StreamAggregationRule{rule}
		body, r, release, e := planAggregation(info, bytes.NewBufferString(`{"stream":true,"stream_options":{"other":42}}`))
		t.Cleanup(release)
		if e != nil {
			t.Fatal(e)
		}
		busy := i == cap(shadowSlots)
		data, _ := io.ReadAll(body)
		if busy != (r == nil) || busy != (info.ShadowEvent == nil) || busy != (info.AggregationDecision == "shadow_busy") || !gjson.GetBytes(data, "stream_options.include_usage").Bool() || gjson.GetBytes(data, "stream_options.other").Int() != 42 {
			t.Fatalf("%d: %s %s", i, data, info.AggregationDecision)
		}
		resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(full))}
		if err := matchTextResponse(c, info, resp, r); err != nil || !info.BufferedUpstream || len(fallbackSlots) != 1 {
			t.Fatalf("JSON recovery: %v", err)
		}
		resp.Body.Close()
		resp.Body.Close()
		if len(fallbackSlots) != 0 || len(aggregateSlots) != 0 {
			t.Fatal("lease leak")
		}
	}
	_, _, syncInfo := assemblyFixture(t, textgen.ProtocolOpenAIChat)
	rule.Shadow, rule.RequestUsage = false, false
	syncInfo.ChannelOtherSettings.StreamAggregation = []dto.StreamAggregationRule{rule}
	_, r, release, e := planAggregation(syncInfo, strings.NewReader("{}"))
	defer release()
	if e != nil || r == nil || !syncInfo.Aggregating {
		t.Fatalf("unexpected native plan: %v", e)
	}
}
func TestBufferedJSONCapacityIsLocal(t *testing.T) {
	for i := 0; i < cap(fallbackSlots); i++ {
		fallbackSlots <- struct{}{}
		defer func() { <-fallbackSlots }()
	}
	c, _, info := assemblyFixture(t, textgen.ProtocolOpenAIChat)
	info.IsStream = true
	resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}
	err, ok := matchTextResponse(c, info, resp, nil).(*types.LazuError)
	if !ok || err.GetErrorCode() != types.ErrorCodeGatewayOverloaded || !types.IsSkipRetryError(err) {
		t.Fatalf("bad capacity error %v", err)
	}
	if eligible, _ := types.ChannelHealthVerdict(err.StatusCode, err.GetErrorCode(), true); eligible {
		t.Fatal("local capacity counted against upstream")
	}
}

func TestAggregateLongChatAndInterruptedStream(t *testing.T) {
	var events strings.Builder
	for i := 0; i < 2000; i++ {
		events.WriteString("data: " + `{"choices":[{"index":0,"delta":{"content":"测"}}]}` + "\n\n")
	}
	partial := events.String()
	events.WriteString("data: " + `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n")
	events.WriteString("data: " + `{"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":2000,"total_tokens":2012}}` + "\n\ndata: [DONE]\n\n")
	out, err := aggregateFixture(t, textgen.ProtocolOpenAIChat, events.String())
	if err != nil || gjson.GetBytes(out, "choices.0.message.content").String() != strings.Repeat("测", 2000) || gjson.GetBytes(out, "usage.total_tokens").Int() != 2012 {
		t.Fatalf("long completion: %v, %d bytes", err, len(out))
	}
	for _, cut := range []string{partial, partial[:strings.LastIndex(partial, "测")+1], partial + "data: " + `{"error":{"message":"disconnected"}}` + "\n\n"} {
		if _, err := aggregateFixture(t, textgen.ProtocolOpenAIChat, cut); err == nil {
			t.Fatal("interrupted completion accepted")
		}
	}
}

func TestFirstOutputLimit(t *testing.T) {
	_, _, info := assemblyFixture(t, textgen.ProtocolOpenAIChat)
	check := func(want time.Duration, rule *dto.StreamAggregationRule) {
		t.Helper()
		if got := firstOutputLimit(info, rule); got != want {
			t.Fatalf("first output wait %s, want %s", got, want)
		}
	}
	check(600*time.Second, nil)
	check(600*time.Second, &dto.StreamAggregationRule{IdleSeconds: 90})
	info.ChannelOtherSettings.FirstEventTimeoutSeconds = 300
	check(300*time.Second, nil)
	check(45*time.Second, &dto.StreamAggregationRule{FirstOutputSeconds: 45})
	info.IsStream = true
	info.StreamFirstEventWait = 2 * time.Second
	check(2*time.Second, nil)
}
func TestResponseFormatPadding(t *testing.T) {
	for _, n := range []int{0, 511, 512, 1320, 4096, 16384, maxFormatPrefix - 1, maxFormatPrefix} {
		for _, body := range []string{`{"status":"completed"}`, "data: hello\n\n"} {
			raw := strings.Repeat(" ", n) + body
			res := &http.Response{Header: http.Header{}, Body: io.NopCloser(strings.NewReader(raw))}
			f, err := responseFormat(res)
			if n == maxFormatPrefix {
				if err == nil {
					t.Fatal("missing bound")
				}
				continue
			}
			if err != nil {
				t.Fatal(n, err)
			}
			b, err := io.ReadAll(res.Body)
			if err != nil || string(b) != raw || (body[0] == '{') != (f == "json") {
				t.Fatal(n, f, len(b), err)
			}
		}
	}
	for _, raw := range []string{"", "   ", "\xef\xbb", "   !", "\xef\xbb\xbf\t\nX"} {
		if _, err := responseFormat(&http.Response{Body: io.NopCloser(strings.NewReader(raw))}); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}

func TestNativePaddedJSONWaitsWithoutCommitting(t *testing.T) {
	c, _, info := assemblyFixture(t, textgen.ProtocolOpenAIResponses)
	info.Aggregating = false
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	res := &http.Response{StatusCode: 200, Header: http.Header{"Content-Length": {"12"}, "Digest": {"old"}}, Body: pr}
	done := make(chan error, 1)
	go func() { done <- matchTextResponse(c, info, res, nil) }()
	go func() {
		for _, fragment := range []string{"\xef", "\xbb", "\xbf", strings.Repeat(" \r\n\t", 330), "{"} {
			if _, err := io.WriteString(pw, fragment); err != nil {
				return
			}
		}
	}()
	select {
	case err := <-done:
		if err != nil || c.Writer.Written() || res.ContentLength != -1 || res.Header.Get("Digest") != "" {
			t.Fatalf("response committed or malformed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("probe waited for more than the first JSON byte")
	}
	go func() { io.WriteString(pw, `"status":"completed"}`); pw.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil || !json.Valid(raw) || len(raw) != 1320+len(`{"status":"completed"}`) {
		t.Fatal(err, len(raw))
	}
	if err := res.Body.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestResponseFormatPaddingDoesNotResetWatch(t *testing.T) {
	c, _, info := assemblyFixture(t, textgen.ProtocolOpenAIResponses)
	info.StreamFirstEventWait = 100 * time.Millisecond
	r, w := io.Pipe()
	defer w.Close()
	res := &http.Response{StatusCode: 200, Body: r}
	go func() { _, _ = io.WriteString(w, strings.Repeat(" ", 1320)) }()
	timer := time.AfterFunc(4*time.Second, func() { _ = w.Close() })
	defer timer.Stop()
	err := matchTextResponse(c, info, res, nil)
	if err == nil || c.Writer.Written() || info.LastDispatch().Generated || !timer.Stop() {
		t.Fatalf("padding should time out without committing: %v", err)
	}
}

func TestStatelessAggregationProfiles(t *testing.T) {
	for _, family := range []textgen.ProtocolFamily{textgen.ProtocolOpenAIChat, textgen.ProtocolOpenAIResponses, textgen.ProtocolAnthropic, textgen.ProtocolGemini} {
		t.Run(string(family), func(t *testing.T) {
			_, _, info := assemblyFixture(t, family)
			info.OriginModelName = "alias"
			info.IsModelMapped = true
			p := info.ProtocolPlan
			p.UpstreamModel = "alias"
			rule := dto.StreamAggregationRule{ModelPairs: map[string]string{"alias": "model-fixture", "other": "different"}, Client: string(family), Upstream: string(family), Dialect: "fixture", Percent: 100, Stateless: true, IncludeUsage: family == textgen.ProtocolOpenAIChat, MaxRequestBytes: 4 << 20}
			info.ChannelOtherSettings.StreamAggregation = []dto.StreamAggregationRule{rule}
			if err := info.ChannelOtherSettings.ValidateStreamSettings(); err != nil {
				t.Fatal(err)
			}
			for _, id := range []textgen.FeatureID{textgen.FeatureDeveloperRole, textgen.FeatureTemperature, textgen.FeatureTopP, textgen.FeatureFunctionTools, textgen.FeatureToolResult, textgen.FeatureParallelTools, textgen.FeatureStrictSchema, textgen.FeatureJSONSchema, textgen.FeatureInputImage, textgen.FeatureReasoningEffort} {
				p.Features.Add(id)
			}
			match := func() bool { return aggregationRule(info, strings.NewReader("{}")) != nil }
			if !match() {
				t.Fatal(info.AggregationDecision)
			}
			before := p.Features
			for _, id := range []textgen.FeatureID{textgen.FeatureConversation, textgen.FeatureUnknownField, textgen.FeatureInputReference, textgen.FeaturePreviousResponse, textgen.FeatureStore, textgen.FeatureHostedWebSearch, textgen.FeatureHostedToolNativeOnly, textgen.FeatureLogProbs, textgen.FeatureN, 63} {
				p.Features.Add(id)
				if match() {
					t.Fatalf("unexpected feature %v", id)
				}
				p.Features = before
			}
			info.OriginModelName = "other"
			if match() {
				t.Fatal("unapproved pair")
			}
			info.OriginModelName = "alias"
			info.UpstreamModelName = "changed"
			if match() {
				t.Fatal("remap")
			}
			info.UpstreamModelName = "model-fixture"
			p.UpstreamProtocol.Dialect = "changed"
			if match() {
				t.Fatal("dialect")
			}
			p.UpstreamProtocol.Dialect = "fixture"
			info.IsStream = true
			if match() {
				t.Fatal("live stream")
			}
			info.IsStream = false
			info.ChannelOtherSettings.StreamAggregation = append([]dto.StreamAggregationRule{{Model: "model-fixture", ClientModel: "alias", Client: string(family), Upstream: string(family), Dialect: "fixture", Stateless: true}}, rule)
			if match() || info.AggregationDecision != "disabled" {
				t.Fatal("explicit override")
			}
			info.ChannelOtherSettings.StreamAggregation = []dto.StreamAggregationRule{rule}
			if aggregationRule(info, bytes.NewReader(make([]byte, 4<<20+1))) != nil || info.AggregationDecision != "size" {
				t.Fatal("size")
			}
		})
	}
}

func TestStatelessLargeBodyReplay(t *testing.T) {
	for _, family := range []textgen.ProtocolFamily{textgen.ProtocolOpenAIChat, textgen.ProtocolOpenAIResponses} {
		_, _, info := assemblyFixture(t, family)
		info.OriginModelName = "model-fixture"
		info.ProtocolPlan.Features.Add(textgen.FeatureFunctionTools)
		info.ChannelOtherSettings.StreamAggregation = []dto.StreamAggregationRule{{ModelPairs: map[string]string{"model-fixture": "model-fixture"}, Client: string(family), Upstream: string(family), Dialect: "fixture", Percent: 100, Stateless: true, IncludeUsage: true, MaxRequestBytes: 4 << 20}}
		const start = `{"stream":false,"tools":[{"type":"function"}],"input":"`
		const end = `"}`
		raw := start + strings.Repeat("a", (4<<20)-len(start)-len(end)) + end
		b := bytes.NewBufferString(raw)
		r, rule, release, err := planAggregation(info, b)
		defer release()
		if err != nil || rule == nil || !info.Aggregating || info.IsStream || b.String() != raw {
			t.Fatal(err, info.AggregationDecision)
		}
		out, err := io.ReadAll(r)
		if err != nil || !gjson.GetBytes(out, "stream").Bool() || gjson.GetBytes(out, "stream_options.include_usage").Bool() != (family == textgen.ProtocolOpenAIChat) || gjson.GetBytes(out, "tools.0.type").Str != "function" || len(gjson.GetBytes(out, "input").Str) != (4<<20)-len(start)-len(end) {
			t.Fatal("bad rewrite")
		}
	}
}

func TestAggregationPairConfig(t *testing.T) {
	for _, r := range []dto.StreamAggregationRule{{}, {ModelPairs: map[string]string{}}, {ModelPairs: map[string]string{"": "x"}}, {ModelPairs: map[string]string{"a": ""}}, {ClientModel: "a", ModelPairs: map[string]string{"a": "b"}}, {Model: "b", ModelPairs: map[string]string{"a": "b"}}} {
		r.Client = "openai_chat"
		r.Upstream = r.Client
		r.Dialect = "fixture"
		if (dto.ChannelOtherSettings{StreamAggregation: []dto.StreamAggregationRule{r}}).ValidateStreamSettings() == nil {
			t.Fatal("ambiguous model scope")
		}
	}
}

func TestIndexlessParallelTools(t *testing.T) {
	const prefix = `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"id":"a","type":"function","function":{"name":"first","arguments":"{"}}]}}]}

data: {"choices":[{"index":0,"delta":{"tool_calls":[{"id":"b","type":"function","function":{"name":"second","arguments":"{}"}}]}}]}

`
	const suffix = `

data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: [DONE]

`
	for _, tc := range []struct {
		call string
		ok   bool
	}{
		{`{"id":"a","function":{"arguments":"}"}}`, true},
		{`{"index":0,"function":{"arguments":"}"}}`, true},
		{`{"function":{"arguments":"}"}}`, false},
		{`{"id":"a","index":1,"function":{"arguments":"}"}}`, false},
		{`{"id":"b","index":0,"function":{"arguments":"}"}}`, false},
	} {
		out, err := aggregateFixture(t, textgen.ProtocolOpenAIChat, prefix+`data: {"choices":[{"index":0,"delta":{"tool_calls":[`+tc.call+`]}}]}`+suffix)
		if (err == nil) != tc.ok {
			t.Fatalf("call %s: %v", tc.call, err)
		}
		if !tc.ok {
			continue
		}
		calls := gjson.GetBytes(out, "choices.0.message.tool_calls").Array()
		if len(calls) != 2 {
			t.Fatal(string(out))
		}
		for i, c := range calls {
			if c.Get("id").Str != []string{"a", "b"}[i] || c.Get("index").Exists() || c.Get("function.arguments").Str != "{}" || c.Get("function.name").Str != []string{"first", "second"}[i] {
				t.Fatal(string(out))
			}
		}
	}
}

func TestAggregateBudgetConcurrentAdmission(t *testing.T) {
	for _, size := range []int{1024, 4 << 20, 16 << 20} {
		ready := make(chan func(), 64)
		start := make(chan struct{})
		for i := 0; i < 64; i++ {
			go func() {
				<-start
				release, ok := reserveAggregate(size)
				if !ok {
					ready <- nil
					return
				}
				ready <- release
			}()
		}
		close(start)
		var releases []func()
		for i := 0; i < 64; i++ {
			if release := <-ready; release != nil {
				releases = append(releases, release)
			}
		}
		want := min(24, aggregateBudget/(maxAggregateBytes+2*size))
		if len(releases) != want {
			t.Errorf("size %d admitted %d want %d", size, len(releases), want)
		}
		for _, release := range releases {
			release()
			release()
		}
		if reservedAggregate.Load() != 0 || len(aggregateSlots) != 0 {
			t.Fatal("reservation leak")
		}
	}
}
