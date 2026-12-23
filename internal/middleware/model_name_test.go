package middleware

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/fixtures"
	"github.com/lazu-ai/lazu/internal/relay"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/relay/helper"
	"github.com/lazu-ai/lazu/internal/types"
	"github.com/tidwall/gjson"
)

func modelSpellingCatalog(t *testing.T) int {
	t.Helper()
	t.Cleanup(setupDistributorTestDB(t))
	db := model.CoreDB()
	ch := model.Channel{Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Name: "fixture", Group: model.ChannelLaneStable, Key: "test"}
	if err := db.Create(&ch).Error; err != nil {
		t.Fatal(err)
	}
	for author, names := range map[string][]string{
		"Anthropic":   {"claude-sonnet-5-5"},
		"OpenAI":      {"gpt-5.5", "gpt-5.2"},
		"Example Lab": {"example-1-2", "example-1.2", "example-2-3", "BAAI/bge-m3", "offline-1", "orphan-1", "retired-1"},
	} {
		v := model.Vendor{Name: author}
		if err := v.Insert(); err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			meta := model.Model{ModelName: name, VendorID: v.Id, Status: 1}
			if name == "retired-1" {
				meta.LifecycleStatus = model.ModelLifecycleRetired
			}
			if err := meta.Insert(); err != nil {
				t.Fatal(err)
			}
			if name == "orphan-1" {
				continue
			}
			enabled := name != "offline-1" && meta.LifecycleStatus != model.ModelLifecycleRetired
			if err := db.Create(&model.Ability{Group: ch.Group, Model: name, ChannelId: ch.Id, Enabled: enabled, Weight: 10}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	model.RefreshPricing()
	return ch.Id
}

func TestDistributeModelSpellings(t *testing.T) {
	checkModelSpellings(t, modelSpellingCatalog(t))
}

func TestDistributeModelSpellingsFromRedis(t *testing.T) {
	// The catalog key is shared by all readers. Use a private Redis socket
	// so this test cannot overwrite another package's control-plane fixture.
	path, err := exec.LookPath("redis-server")
	if err != nil {
		t.Skip("redis-server required for catalog snapshot integration")
	}
	dir, err := os.MkdirTemp("", "catalog-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "redis.sock")
	cmd := exec.Command(path, "--port", "0", "--unixsocket", socket, "--save", "", "--appendonly", "no")
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	client := redis.NewClient(&redis.Options{Network: "unix", Addr: socket})
	t.Cleanup(func() { _ = client.Close() })
	deadline := time.Now().Add(3 * time.Second)
	for client.Ping(t.Context()).Err() != nil {
		if time.Now().After(deadline) {
			t.Fatal("catalog Redis did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}

	channelID := modelSpellingCatalog(t)
	previous := common.RDB
	common.RDB = client
	t.Cleanup(func() { common.RDB = previous })
	db := model.CoreDB()
	// Select the PostgreSQL publisher while retaining the SQLite fixture.
	dialect := db.Dialector
	db.Dialector = decisionTelemetryRequiredDialect{dialect}
	model.RefreshPricing()
	db.Dialector = dialect

	// Remove the disabled route locally, without publishing. Only the
	// snapshot can now establish that it was configured.
	if err := db.Where("model = ?", "offline-1").Delete(&model.Ability{}).Error; err != nil {
		t.Fatal(err)
	}
	model.RefreshPricing()
	if model.ModelInCatalog("offline-1") {
		t.Fatal("removed route survived catalog refresh")
	}
	if err := model.RefreshCatalogCacheFromRedis(); err != nil {
		t.Fatal(err)
	}
	checkModelSpellings(t, channelID)
}

func checkModelSpellings(t *testing.T, channelID int) {
	t.Helper()
	const sonnet = "claude-sonnet-5-5"
	for _, tc := range []struct {
		requested, want, limit string
		status                 int
	}{
		{sonnet, sonnet, "", 200},
		{"Claude-Sonnet-5-5", sonnet, "", 200},
		{"claude-sonnet-5.5", sonnet, sonnet, 200},
		{"anthropic/claude-sonnet-5.5", sonnet, "pinned", 200},
		{"  ANTHROPIC/Claude-Sonnet-5.5 ", sonnet, "", 200},
		{"openai/gpt-5.5", "gpt-5.5", "", 200},
		{"  gpt-5.5 ", "gpt-5.5", "", 200},
		{"examplelab/example-2.3", "", "", 404},
		{"example-lab/example-2.3", "example-2-3", "", 200},
		{"BAAI/bge-m3", "BAAI/bge-m3", "", 200},
		{"baai/bge-m3", "BAAI/bge-m3", "", 200},
		{"openai/claude-sonnet-5-5", "", "", 404},
		{"claude-sonet-5-5", sonnet, "", 404},
		{"claude-sonnet", "", "", 404},
		{"example-1.2", "example-1.2", "", 200},
		{"Example-1-2", "", "", 404},
		{"example-lab/Example-1.2", "", "", 404},
		{"gpt-5.2", "", "", 404},
		{"retired-1", "", "", 404},
		{"orphan-1", "", "", 404},
		{"offline-1", "", "", 503},
		{"offline-1", "", "pinned", 503},
		{"offline-1", sonnet, "fallback", 200},
		{"openai/gpt-5-5", "", sonnet, 403},
		{"anthropic/claude-sonnet-5.5", "", "member", 403},
		{"anthropic/claude-sonnet-5.5", "", "vendor", 403},
	} {
		t.Run(tc.requested+"/"+tc.limit, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hi"}]}`, tc.requested)
			if tc.limit == "fallback" {
				body = `{"models":["anthropic/claude-sonnet-5.5","gpt-5.5"],` + body[1:]
			}
			path := "/v1/chat/completions"
			if tc.want == "BAAI/bge-m3" {
				path = "/v1/embeddings"
				body = fmt.Sprintf(`{"model":%q,"input":"hi"}`, tc.requested)
			}
			c.Request = httptest.NewRequest("POST", path, strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			peekRequestedModel(c)
			common.SetContextKey(c, constant.ContextKeySuppressRelayTelemetry, true)
			switch tc.limit {
			case "", "fallback":
			case "pinned":
				common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, strconv.Itoa(channelID))
			case "member":
				common.SetContextKey(c, constant.ContextKeyMemberModelLimit, map[string]bool{"gpt-5.5": true})
			case "vendor":
				id, _ := model.GetModelVendorMeta(sonnet)
				common.SetContextKey(c, constant.ContextKeyTokenVendorLimitEnabled, true)
				common.SetContextKey(c, constant.ContextKeyTokenVendorLimits, model.IntSlice{id})
			default:
				common.SetContextKey(c, constant.ContextKeyTokenModelLimitEnabled, true)
				common.SetContextKey(c, constant.ContextKeyTokenModelLimit, map[string]bool{tc.limit: true})
			}
			Distribute()(c)
			if w.Code != tc.status || c.IsAborted() != (tc.status != 200) {
				t.Fatalf("status %d: %s", w.Code, w.Body)
			}
			if got := common.GetContextKeyString(c, constant.ContextKeyOriginalModel); got != tc.requested {
				t.Fatalf("original=%q", got)
			}
			e := gjson.Get(w.Body.String(), "error")
			switch tc.status {
			case 200:
				d, ok := common.GetContextKeyType[*model.RoutingDecision](c, "relay_result_decision")
				if !ok || d.RequestedModel != tc.requested || d.ResolvedModel != tc.want || d.ChoseModel != tc.want || common.ResolvedModelName(c) != tc.want {
					t.Fatalf("decision=%+v", d)
				}
			case 404:
				message := e.Get("message").String()
				if e.Get("lazu").Str != "LZ-4001" || e.Get("code").Str != "model_not_found" ||
					!strings.Contains(message, "GET /v1/models") || e.Get("details.suggestion").Str != tc.want ||
					(tc.want != "" && !strings.Contains(message, tc.want)) {
					t.Fatal(e.Raw)
				}
			case 503:
				if e.Get("lazu").Str != "LZ-4101" || e.Get("code").Str != "no_available_channel" || w.Header().Get("Retry-After") != "" {
					t.Fatal(e.Raw)
				}
			}
		})
	}
}

func TestResolvedModelOnRelayWires(t *testing.T) {
	id := modelSpellingCatalog(t)
	const canonical = "example-2-3"
	for _, tc := range []struct {
		path, body                    string
		parse                         gin.HandlerFunc
		format                        types.RelayFormat
		channel                       int
		reply, recording, streamField string
	}{
		{
			path: "/v1/chat/completions", body: `{"model":"Example-2.3","messages":[{"role":"user","content":"hi"}]}`,
			parse: TextgenParse(textgen.ProtocolOpenAIChat), format: types.RelayFormatOpenAI, channel: constant.ChannelTypeOpenAI,
			reply:     `{"model":"reply","choices":[{"message":{"role":"assistant","content":"hi"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`,
			recording: "deepseek/chat_text.sse", streamField: "model",
		},
		{
			path: "/v1/messages", body: `{"model":"Example-2.3","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`,
			parse: ClaudeClientParse(), format: types.RelayFormatClaude, channel: constant.ChannelTypeAnthropic,
			reply:     `{"model":"reply","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":1,"output_tokens":1}}`,
			recording: "anthropic/text.sse", streamField: "message.model",
		},
		{
			path: "/v1/responses", body: `{"model":"Example-2.3","input":"hi"}`,
			parse: TextgenParse(textgen.ProtocolOpenAIResponses), format: types.RelayFormatOpenAIResponses, channel: constant.ChannelTypeOpenAI,
			reply:     `{"model":"reply","object":"response","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1}}`,
			recording: "deepseek/responses_text.sse", streamField: "response.model",
		},
		{
			path: "/v1beta/models/Example-2.3:generateContent", body: `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`,
			parse: GeminiClientParse(), format: types.RelayFormatGemini, channel: constant.ChannelTypeGemini,
			reply:     `{"modelVersion":"reply","candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]}}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":1}}`,
			recording: "gemini/text.sse", streamField: "modelVersion",
		},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.path, stream), func(t *testing.T) {
				engine := gin.New()
				engine.POST("/*path", func(c *gin.Context) {
					peekRequestedModel(c)
					common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, strconv.Itoa(id))
					common.SetContextKey(c, constant.ContextKeySuppressRelayTelemetry, true)
				}, tc.parse, Distribute(), func(c *gin.Context) {
					common.SetContextKey(c, constant.ContextKeyChannelType, tc.channel)
					req, err := helper.GetAndValidateRequest(c, tc.format)
					if err != nil {
						t.Fatal(err)
					}
					info, err := relaycommon.GenRelayInfo(c, tc.format, req, nil)
					if err != nil {
						t.Fatal(err)
					}
					// Retry on an unmapped channel after a mapped attempt.
					mapping := `{"example-2-3":"fixture-upstream"}`
					common.SetContextKey(c, constant.ContextKeyChannelModelMapping, mapping)
					info.InitChannelMeta(c)
					if err := helper.ModelMappedHelper(c, info, req); err != nil || info.UpstreamModelName != "fixture-upstream" {
						t.Fatalf("mapped upstream %q: %v", info.UpstreamModelName, err)
					}
					retry := &model.Channel{Id: id, Type: tc.channel, Key: "test"}
					if err := SetupContextForSelectedChannel(c, retry, canonical); err != nil {
						t.Fatal(err)
					}
					if got := common.RequestedModelName(c); got != "Example-2.3" {
						t.Fatalf("retry lost requested model: %q", got)
					}
					info.InitChannelMeta(c)
					if err := helper.ModelMappedHelper(c, info, req); err != nil {
						t.Fatal(err)
					}
					if info.OriginModelName != canonical || info.UpstreamModelName != canonical || info.IsStream != stream {
						t.Fatalf("relay info: %s", info.ToString())
					}
					adapter := relay.GetAdaptor(info.ApiType)
					adapter.Init(info)
					switch tc.format {
					case types.RelayFormatGemini:
						url, err := adapter.GetRequestURL(info)
						if err != nil || !strings.Contains(url, "/models/"+canonical+":") {
							t.Fatalf("upstream URL %q: %v", url, err)
						}
					case types.RelayFormatClaude:
						if req.(*dto.ClaudeRequest).Model != canonical {
							t.Fatal("Messages request still carries the alias")
						}
					default:
						native := adapter.(interface {
							ConvertNativeRequest([]byte, *relaycommon.RelayInfo, bool) ([]byte, error)
						})
						raw, err := common.GetRequestBody(c)
						if err != nil {
							t.Fatal(err)
						}
						wire, err := native.ConvertNativeRequest(raw, info, tc.format == types.RelayFormatOpenAIResponses)
						if err != nil || gjson.GetBytes(wire, "model").Str != canonical {
							t.Fatalf("upstream body %s: %v", wire, err)
						}
					}
					reply := tc.reply
					if stream {
						reply = fixtures.Raw(t, tc.recording)
					}
					resp := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(reply))}
					if _, err := adapter.DoResponse(c, resp, info); err != nil {
						t.Fatal(err)
					}
				})
				body, path := tc.body, tc.path
				field := "model"
				if tc.format == types.RelayFormatGemini {
					field = "modelVersion"
				}
				if stream {
					field = tc.streamField
					if tc.format == types.RelayFormatGemini {
						path += "?alt=sse"
					} else {
						body = `{"stream":true,` + body[1:]
					}
				}
				w := httptest.NewRecorder()
				r := httptest.NewRequest("POST", path, strings.NewReader(body))
				r.Header.Set("Content-Type", "application/json")
				engine.ServeHTTP(w, r)
				found := false
				for _, line := range strings.Split(w.Body.String(), "\n") {
					val := gjson.Get(strings.TrimSpace(strings.TrimPrefix(line, "data:")), field)
					if val.Exists() {
						found = true
						if val.Str != canonical {
							t.Fatalf("%s=%q", field, val.Str)
						}
					}
				}
				if !found || w.Code != 200 {
					t.Fatalf("missing canonical %s: %d %.250s", field, w.Code, w.Body.String())
				}
			})
		}
	}
}

func TestResolvedModelInUpstreamURL(t *testing.T) {
	modelSpellingCatalog(t)
	for _, tc := range []struct {
		path, body, want string
		format           types.RelayFormat
	}{
		{"/v1/realtime?model=EXAMPLE-2.3&other=ok", "", "/v1/realtime?model=example-2-3&other=ok", types.RelayFormatOpenAIRealtime},
		{"/v1/engines/EXAMPLE-2.3/embeddings", `{"input":"hi"}`, "/v1/engines/example-2-3/embeddings", types.RelayFormatEmbedding},
	} {
		t.Run(tc.path, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
			if tc.format == types.RelayFormatEmbedding {
				c.Params = gin.Params{{Key: "model", Value: "EXAMPLE-2.3"}}
				c.Request.Header.Set("Content-Type", "application/json")
			} else {
				c.Request.Method = "GET"
			}
			common.SetContextKey(c, constant.ContextKeySuppressRelayTelemetry, true)
			peekRequestedModel(c)
			Distribute()(c)
			if c.IsAborted() {
				t.Fatalf("status %d", c.Writer.Status())
			}
			info, err := relaycommon.GenRelayInfo(c, tc.format, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if info.RequestURLPath != tc.want || c.Request.URL.String() != tc.path {
				t.Fatalf("upstream=%q original=%q", info.RequestURLPath, c.Request.URL)
			}
		})
	}
}

func TestModelSpellingFollowsCatalogRefresh(t *testing.T) {
	modelSpellingCatalog(t)
	for _, enabled := range []bool{false, true, false} {
		if err := model.CoreDB().Model(&model.Ability{}).Where("model = ?", "offline-1").Update("enabled", enabled).Error; err != nil {
			t.Fatal(err)
		}
		model.RefreshPricing()
		name, ok := model.ResolveRequestedModel("OFFLINE-1")
		if ok != enabled || (ok && name != "offline-1") || !model.ModelInCatalog("offline-1") {
			t.Fatalf("enabled=%t: resolved %q, requestable=%t", enabled, name, ok)
		}
	}
}
