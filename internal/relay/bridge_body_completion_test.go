package relay

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"

	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	openaichannel "github.com/lazu-ai/lazu/internal/relay/channel/openai"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
)

// A Claude model on the Text Completions API is never a Messages bridge:
// its adaptor posts a prompt to /v1/complete.
func TestPlanBridgesExcludesLegacyCompletionModels(t *testing.T) {
	info := func(model string) *relaycommon.RelayInfo {
		return &relaycommon.RelayInfo{
			ProtocolPlan: &textgen.RelayPlan{
				ClientProtocol:   textgen.Protocol{Family: textgen.ProtocolOpenAIChat},
				UpstreamProtocol: textgen.Protocol{Family: textgen.ProtocolAnthropic},
			},
			ProtocolRequest: &textgen.Request{},
			ChannelMeta:     &relaycommon.ChannelMeta{UpstreamModelName: model},
		}
	}
	for _, model := range []string{"claude-2.1", "claude-instant-1.2"} {
		if planBridges(info(model)) {
			t.Fatalf("%s must not be bridged to Messages", model)
		}
	}
	if !planBridges(info("claude-haiku-5-5")) {
		t.Fatal("a Messages model is bridged")
	}
}

// After a raw override the plan still holds: the client's transport, the
// Messages thinking constraints, and a stateless Responses body.
func TestAfterRawOverrideKeepsThePlan(t *testing.T) {
	plan := func(upstream textgen.ProtocolFamily) *relaycommon.RelayInfo {
		return &relaycommon.RelayInfo{IsStream: true, ProtocolPlan: &textgen.RelayPlan{
			ClientProtocol:   textgen.Protocol{Family: textgen.ProtocolOpenAIChat},
			UpstreamProtocol: textgen.Protocol{Family: upstream},
		}}
	}
	body, err := afterRawOverride(plan(textgen.ProtocolAnthropic), []byte(`{"stream":false,"temperature":0.2,"top_p":0.5,"max_tokens":100,"thinking":{"type":"enabled","budget_tokens":2048}}`))
	if err != nil {
		t.Fatal(err)
	}
	if gjson.GetBytes(body, "stream").Bool() != true || gjson.GetBytes(body, "temperature").Float() != 1 || gjson.GetBytes(body, "top_p").Exists() || gjson.GetBytes(body, "max_tokens").Int() < 2048 {
		t.Fatalf("messages body: %s", body)
	}
	if _, err := afterRawOverride(plan(textgen.ProtocolOpenAIResponses), []byte(`{"stream":true,"store":true}`)); err == nil {
		t.Fatal("store=true from an override must refuse a stateless bridge")
	}
}

// An override that deletes stream does not turn a streaming client's
// request into a whole one.
func TestAfterRawOverrideRestoresADeletedStream(t *testing.T) {
	info := &relaycommon.RelayInfo{IsStream: true, ProtocolPlan: &textgen.RelayPlan{
		ClientProtocol:   textgen.Protocol{Family: textgen.ProtocolAnthropic},
		UpstreamProtocol: textgen.Protocol{Family: textgen.ProtocolOpenAIChat},
	}}
	body, err := afterRawOverride(info, []byte(`{"model":"m"}`))
	if err != nil || !gjson.GetBytes(body, "stream").Bool() {
		t.Fatalf("body %s err %v", body, err)
	}
}

func TestBridgeBodyPreservesOperatorServiceTierOverrideOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	adaptor := &openaichannel.Adaptor{}
	makeInfo := func(tier string, override map[string]interface{}) *relaycommon.RelayInfo {
		req := &textgen.Request{
			Model:        textgen.ModelRef{Canonical: "m", Upstream: "m"},
			Conversation: []textgen.InputItem{{Kind: textgen.InputMessage, Role: "user", Content: []textgen.ContentPart{{Kind: textgen.ContentText, Text: "hi"}}}},
		}
		req.Metadata.ServiceTier = tier
		return &relaycommon.RelayInfo{
			ProtocolPlan: &textgen.RelayPlan{
				ClientProtocol:   textgen.Protocol{Family: textgen.ProtocolOpenAIResponses},
				UpstreamProtocol: textgen.Protocol{Family: textgen.ProtocolOpenAIChat, Dialect: "openai_chat_compatible"},
				Native:           false,
			},
			ProtocolRequest: req,
			ChannelMeta: &relaycommon.ChannelMeta{
				ChannelType:          constant.ChannelTypeOpenAI,
				UpstreamModelName:    "m",
				ChannelOtherSettings: dto.ChannelOtherSettings{AllowServiceTier: false},
				ParamOverride:        override,
			},
		}
	}

	// Client-supplied service_tier without operator override must still be stripped.
	clientOnly, bridged, err := BridgeBody(c, makeInfo("priority", nil), adaptor)
	if err != nil || !bridged {
		t.Fatalf("clientOnly bridged=%v err=%v", bridged, err)
	}
	if gjson.GetBytes(clientOnly, "service_tier").Exists() {
		t.Fatalf("client service_tier must be stripped when allow_service_tier=false: %s", clientOnly)
	}

	// Operator param_override setting service_tier=flex must survive RemoveDisabledFields.
	operatorFlex, bridged, err := BridgeBody(c, makeInfo("flex", map[string]interface{}{"service_tier": "flex"}), adaptor)
	if err != nil || !bridged {
		t.Fatalf("operatorFlex bridged=%v err=%v", bridged, err)
	}
	if got := gjson.GetBytes(operatorFlex, "service_tier").String(); got != "flex" {
		t.Fatalf("expected operator service_tier=flex, got %q in %s", got, operatorFlex)
	}
}
