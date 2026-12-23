package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	"github.com/tidwall/gjson"
)

func TestDistributeEndpointGate(t *testing.T) {
	t.Cleanup(setupDistributorTestDB(t))
	db := model.CoreDB()
	ch := model.Channel{Type: constant.ChannelTypeCustom, Status: common.ChannelStatusEnabled, Name: "fixture", Key: "fixture",
		Group: model.ChannelLaneStable, Models: "clip,picture,vector,clef,chat,mixed"}
	if err := db.Create(&ch).Error; err != nil {
		t.Fatal(err)
	}
	for _, meta := range []model.Model{
		{ModelName: "clip", Endpoints: `{"video-generation":"/private-submit"}`},
		{ModelName: "picture", Modalities: model.ModelModalities{Output: []string{"image"}}},
		{ModelName: "vector", Modalities: model.ModelModalities{Output: []string{"embedding"}}},
		{ModelName: "clef"}, {ModelName: "jev-1.14"}, {ModelName: "gpt-6-luna-decisions"},
		{ModelName: "chat"}, {ModelName: "offline"},
		{ModelName: "mixed", Modalities: model.ModelModalities{Output: []string{"text", "image"}}},
	} {
		meta.Status = 1
		if err := meta.Insert(); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.Ability{Group: ch.Group, Model: meta.ModelName, ChannelId: ch.Id, Enabled: meta.ModelName != "offline", Weight: 10}).Error; err != nil {
			t.Fatal(err)
		}
	}
	model.RefreshPricing()
	for _, name := range []string{"unknown", "chat", "mixed"} {
		if ep, exclusive := exclusiveModelEndpoint(name); exclusive {
			t.Fatalf("%s restricted to %s", name, ep)
		}
	}
	const chat = "/v1/chat/completions"
	for _, tc := range []struct {
		name, path, primary, extra string
		pin, restrict              bool
		status                     int
		want, endpoint             string
	}{
		{"video", chat, "clip", "", false, false, 400, "clip", "/v1/videos"},
		{"responses", "/v1/responses", "clip", "", false, false, 400, "clip", "/v1/videos"},
		{"bridge outranks unavailable and mismatch", "/v1/responses", "clip", `,"models":["chat","offline","picture"],"previous_response_id":"resp_fixture"`, false, false, 400, "protocol_bridge_unsupported", ""},
		{"messages", "/v1/messages", "picture", "", false, false, 400, "picture", "/v1/images/generations"},
		{"gemini", "/v1beta/models/vector:streamGenerateContent", "vector", "", false, false, 400, "vector", "/v1/embeddings"},
		{"decision alias", chat, "JEV-1-14", "", false, false, 400, "jev-1.14", "/v1/decisions"},
		{"decision", chat, "clef", "", false, false, 400, "clef", "/v1/decisions"},
		{"billing alias", chat, "gpt-6-luna-decisions", "", false, false, 400, "gpt-6-luna-decisions", "/v1/decisions"},
		{"pin ignores fallback", chat, "clip", `,"models":["chat"]`, true, false, 400, "clip", "/v1/videos"},
		{"fallback", chat, "clip", `,"models":["clef","JEV-1-14","chat"]`, false, false, 200, "chat", ""},
		{"legacy", chat, "picture", `,"metadata":{"lazu":{"fallback_models":["chat"]}}`, false, false, 200, "chat", ""},
		{"flat metadata", chat, "vector", `,"metadata":{"fallback_models":["chat"]}`, false, false, 200, "chat", ""},
		{"all incompatible", chat, "clip", `,"models":["clef","picture"]`, false, false, 400, "clip", "/v1/videos"},
		{"unknown then incompatible", chat, "unknown", `,"models":["vector"]`, false, false, 400, "vector", "/v1/embeddings"},
		{"unavailable outranks mismatch", chat, "clip", `,"models":["offline"]`, false, false, 503, "no_available_channel", ""},
		{"unknown", chat, "unknown", `,"models":["absent"]`, false, false, 404, "model_not_found", ""},
		{"forbidden primary", chat, "picture", "", false, true, 403, "model_not_allowed", ""},
		{"forbidden fallback", chat, "clip", `,"models":["picture","chat"]`, false, true, 403, "model_not_allowed", ""},
		{"auto skips dedicated", chat, "auto", "", false, false, 200, "chat", ""},
		{"multimodal", chat, "mixed", "", false, false, 200, "mixed", ""},
		{"valid pinned", "/v1/videos", "clip", "", true, false, 200, "clip", ""},
		{"image edit", "/v1/images/edits", "picture", "", false, false, 200, "picture", ""},
		{"vector", "/v1/embeddings", "vector", "", false, false, 200, "vector", ""},
		{"gemini vector", "/v1/models/vector:embedContent", "vector", "", false, false, 200, "vector", ""},
		{"unknown action", "/v1/models/vector:countTokens", "vector", "", false, false, 200, "vector", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"model":%q,"stream":false,"messages":[{"role":"user","content":"hi"}]%s}`, tc.primary, tc.extra)
			var parse gin.HandlerFunc
			switch tc.path {
			case chat:
				parse = TextgenParse(textgen.ProtocolOpenAIChat)
			case "/v1/responses":
				body = fmt.Sprintf(`{"model":%q,"input":"hi"%s}`, tc.primary, tc.extra)
				parse = TextgenParse(textgen.ProtocolOpenAIResponses)
			case "/v1/messages":
				parse = ClaudeClientParse()
			case "/v1beta/models/vector:streamGenerateContent":
				body = `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`
				parse = GeminiClientParse()
			}
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, tc.path+"?trace=1", strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			common.SetContextKey(c, constant.ContextKeySuppressRelayTelemetry, true)
			if tc.pin {
				common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, strconv.Itoa(ch.Id))
			}
			if tc.restrict {
				common.SetContextKey(c, constant.ContextKeyTokenModelLimitEnabled, true)
				common.SetContextKey(c, constant.ContextKeyTokenModelLimit, map[string]bool{"clip": true, "chat": true})
			}
			if parse != nil {
				parse(c)
				if c.IsAborted() {
					t.Fatalf("parse failed: %s", w.Body)
				}
			}
			Distribute()(c)
			if w.Code != tc.status || c.IsAborted() != (tc.status != 200) {
				t.Fatalf("status %d, body %s", w.Code, w.Body)
			}
			if tc.status == 200 {
				if got := common.ResolvedModelName(c); got != tc.want || common.GetContextKeyInt(c, constant.ContextKeyChannelId) != ch.Id {
					t.Fatalf("routed %q, want %q", got, tc.want)
				}
				return
			}
			if _, ok := c.Get("relay_result_decision"); ok || common.GetContextKeyInt(c, constant.ContextKeyChannelId) != 0 || common.GetContextKeyBool(c, constant.ContextKeyAnyProviderAttempted) {
				t.Fatal("rejected request reached channel selection")
			}
			e := gjson.GetBytes(w.Body.Bytes(), "error")
			if tc.endpoint == "" {
				if e.Get("code").Str != tc.want {
					t.Fatal(e.Raw)
				}
				return
			}
			if e.Get("code").Str != "model_endpoint_not_supported" || e.Get("lazu").Str != "LZ-1015" ||
				e.Get("type").Str != "invalid_request_error" || e.Get("details.model").Str != tc.want ||
				e.Get("details.path").Str != tc.path || e.Get("details.field").Str != "model" ||
				e.Get("details.supported_endpoints").Str != tc.endpoint || !strings.Contains(e.Get("message").Str, tc.endpoint) {
				t.Fatal(e.Raw)
			}
		})
	}
}
