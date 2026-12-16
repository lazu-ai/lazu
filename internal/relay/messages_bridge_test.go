package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	gormsqlite "github.com/glebarez/sqlite"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	textgenruntime "github.com/lazu-ai/lazu/internal/protocol/textgen/runtime"
	"github.com/lazu-ai/lazu/internal/relay/channel"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/tidwall/gjson"
	"gorm.io/gorm"
)

// withEmptyCatalog gives the model catalog an empty database for the test,
// so the thinking policy resolves as "unknown model" without a seeded
// catalog (the hub asks the catalog for every bridged request).
func withEmptyCatalog(t *testing.T) {
	t.Helper()
	previousDB := model.CoreDB()
	previousRedis, previousMemoryCache := common.RedisEnabled, common.MemoryCacheEnabled
	common.RedisEnabled, common.MemoryCacheEnabled = false, false
	db, err := gorm.Open(gormsqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	model.SetCoreDB(db)
	t.Cleanup(func() {
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
		common.RedisEnabled, common.MemoryCacheEnabled = previousRedis, previousMemoryCache
		model.SetCoreDB(previousDB)
	})
}

// captureAnthropicAdaptor stands in for the Claude adaptor and keeps the body
// the handler would send to the Messages API.
type captureAnthropicAdaptor struct {
	channel.BaseAdaptor
	body []byte
}

func (a *captureAnthropicAdaptor) Init(*relaycommon.RelayInfo) {}
func (a *captureAnthropicAdaptor) DoRequest(_ *gin.Context, _ *relaycommon.RelayInfo, body io.Reader) (*http.Response, error) {
	a.body, _ = io.ReadAll(body)
	return nil, errors.New("stop after outbound capture")
}

// messagesBridgeContext is an attempt an OpenAI-shaped client's request
// planned onto an Anthropic channel's Messages API, as the controller sets
// it up: the immutable IR beside the plan.
func messagesBridgeContext(t *testing.T, family textgen.ProtocolFamily, path string, raw []byte) (*gin.Context, *relaycommon.RelayInfo, *captureAnthropicAdaptor) {
	t.Helper()
	withEmptyCatalog(t)
	parsed, err := textgenruntime.Parse(family, raw)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", path, bytes.NewReader(raw))
	c.Set(common.KeyRequestBody, raw)
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeAnthropic)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "claude-haiku-5-5")
	// the channel's override is written for the Messages body it has always
	// received, and goes on the encoded body as written, as the legacy
	// conversion applied it (textgenruntime.OverrideIsUpstreamWire)
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, map[string]interface{}{
		"operations": []interface{}{
			map[string]interface{}{"path": "temperature", "mode": "set", "value": 0.2},
			map[string]interface{}{"path": "metadata.user_id", "mode": "set", "value": "operator"},
		},
	})
	adapter := &captureAnthropicAdaptor{}
	old := adaptorFactories[constant.APITypeAnthropic]
	adaptorFactories[constant.APITypeAnthropic] = func() channel.BaseAdaptor { return adapter }
	t.Cleanup(func() { adaptorFactories[constant.APITypeAnthropic] = old })
	// planned as the controller plans it: the channel's typed override
	// (temperature) is applied to the IR here, which is the only way an
	// override reaches a bridged body
	override := `{"operations":[{"path":"temperature","mode":"set","value":0.2}]}`
	attempt, err := textgenruntime.PrepareAttempt(parsed, &model.Channel{Type: constant.ChannelTypeAnthropic, ParamOverride: &override}, "claude-haiku-5-5")
	if err != nil {
		t.Fatal(err)
	}
	if attempt.Plan.Native || attempt.Plan.UpstreamProtocol.Family != textgen.ProtocolAnthropic {
		t.Fatalf("expected a Messages bridge, got %+v", attempt.Plan)
	}
	info := &relaycommon.RelayInfo{
		IsStream:        gjson.GetBytes(raw, "stream").Bool(),
		Request:         parsed.Wire,
		OriginModelName: "claude-haiku-5-5",
		ProtocolRequest: attempt.Request,
		ProtocolPlan:    attempt.Plan,
	}
	return c, info, adapter
}

func TestTextHelperBridgesAChatClientToMessages(t *testing.T) {
	raw := []byte(`{"model":"claude-haiku-5-5","messages":[{"role":"system","content":"be brief"},{"role":"user","content":"weather in Paris?"}],
		"tools":[{"type":"function","function":{"name":"get_weather","description":"d","parameters":{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}}}],
		"tool_choice":"auto","max_tokens":300,"reasoning_effort":"low","user":"u-1","metadata":{"lazu":{"route":"private"}},"stream":true}`)
	c, info, adapter := messagesBridgeContext(t, textgen.ProtocolOpenAIChat, "/v1/chat/completions", raw)
	_ = TextHelper(c, info)
	body := adapter.body
	if len(body) == 0 {
		t.Fatal("request did not reach the adapter")
	}
	if !json.Valid(body) {
		t.Fatalf("outbound body is not JSON: %s", body)
	}
	for path, want := range map[string]string{
		"model":                           "claude-haiku-5-5",
		"system.0.text":                   "be brief",
		"messages.0.role":                 "user",
		"messages.0.content.0.text":       "weather in Paris?",
		"tools.0.name":                    "get_weather",
		"tools.0.input_schema.required.0": "city",
		"tool_choice.type":                "auto",
		"metadata.user_id":                "operator",
		"max_tokens":                      "1280", // raised to the thinking minimum beside the budget
		"stream":                          "true",
		"temperature":                     "1", // the override applies, then thinking's constraint holds
		"thinking.type":                   "enabled",
	} {
		if got := gjson.GetBytes(body, path).String(); got != want {
			t.Errorf("%s = %q, want %q (body %s)", path, got, want, body)
		}
	}
	for _, absent := range []string{"reasoning_effort", "messages.0.content.0.type.lazu", "metadata.lazu", "user"} {
		if gjson.GetBytes(body, absent).Exists() {
			t.Errorf("%s must not reach the Messages API: %s", absent, body)
		}
	}
}

func TestResponsesHelperBridgesAResponsesClientToMessages(t *testing.T) {
	raw := []byte(`{"model":"claude-haiku-5-5","instructions":"be brief","input":[{"role":"user","content":[{"type":"input_text","text":"hi"}]}],"max_output_tokens":200,"reasoning":{"effort":"none"},"store":false}`)
	c, info, adapter := messagesBridgeContext(t, textgen.ProtocolOpenAIResponses, "/v1/responses", raw)
	_ = ResponsesHelper(c, info)
	body := adapter.body
	if len(body) == 0 {
		t.Fatal("request did not reach the adapter")
	}
	for path, want := range map[string]string{
		"model":                     "claude-haiku-5-5",
		"system.0.text":             "be brief",
		"messages.0.role":           "user",
		"messages.0.content.0.text": "hi",
		"max_tokens":                "200",
		"temperature":               "0.2",
	} {
		if got := gjson.GetBytes(body, path).String(); got != want {
			t.Errorf("%s = %q, want %q (body %s)", path, got, want, body)
		}
	}
	if gjson.GetBytes(body, "input").Exists() || gjson.GetBytes(body, "instructions").Exists() || gjson.GetBytes(body, "store").Exists() {
		t.Fatalf("Responses fields leaked into the Messages body: %s", body)
	}
}

// A Chat client's response_format json_object, which Messages has no mode
// for, reaches the Messages API as an instruction at the end of the system
// prompt and no output_format field: the registered stand-in
// (textgen.Degradations, json_object_to_instruction) rewrote the IR the
// bridge encodes. The release-note generator sends this shape.
func TestTextHelperBridgesJSONObjectToMessagesAsAnInstruction(t *testing.T) {
	raw := []byte(`{"model":"claude-haiku-5-5","messages":[{"role":"system","content":"You write release notes."},{"role":"user","content":"summarize"}],
		"response_format":{"type":"json_object"},"max_tokens":300}`)
	c, info, adapter := messagesBridgeContext(t, textgen.ProtocolOpenAIChat, "/v1/chat/completions", raw)
	if ids := info.ProtocolPlan.Degradations(); len(ids) != 1 || ids[0] != "json_object_to_instruction" {
		t.Fatalf("expected the json_object stand-in on the plan, got %v", info.ProtocolPlan.Warnings)
	}
	_ = TextHelper(c, info)
	body := adapter.body
	if len(body) == 0 {
		t.Fatal("request did not reach the adapter")
	}
	if got := gjson.GetBytes(body, "system.0.text").String(); got != "You write release notes.\n\nRespond with a single JSON object and nothing else." {
		t.Fatalf("system = %q (body %s)", got, body)
	}
	for _, absent := range []string{"output_format", "output_config", "response_format"} {
		if gjson.GetBytes(body, absent).Exists() {
			t.Errorf("%s must not reach the Messages API: %s", absent, body)
		}
	}
}
