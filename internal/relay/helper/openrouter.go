package helper

import (
	"io"
	"net/url"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/usage"
)

func BeginOpenRouterReceipt(c *gin.Context, endpoint *url.URL, info *relaycommon.RelayInfo) {
	// Bind to the actual outbound origin, never a model alias or client field.
	if !usage.OpenRouterOrigin(endpoint) {
		if openRouterCapture(c) != nil {
			common.SetContextKey(c, constant.ContextKeyOpenRouterReceipt, nil)
		}
		return
	}
	// Standard plan credit purchases: https://openrouter.ai/pricing
	fee := 550
	settings := info.ChannelOtherSettings
	if settings.IsOpenRouterEnterprise() {
		fee = 0
	}
	if bps := settings.OpenRouterFundingFeeBPS; bps != nil && *bps >= 0 && *bps <= 10000 {
		fee = *bps
	}
	common.SetContextKey(c, constant.ContextKeyOpenRouterReceipt, usage.NewOpenRouterCapture(info.ChannelId, fee).WithQuotes(settings.OpenRouterQuotes[info.UpstreamModelName]))
}

func openRouterCapture(c *gin.Context) *usage.OpenRouterCapture {
	if c == nil {
		return nil
	}
	capture, _ := common.GetContextKeyType[*usage.OpenRouterCapture](c, constant.ContextKeyOpenRouterReceipt)
	return capture
}

// ReadProviderReply observes the same bytes consumed by the protocol decoder,
// before the relay annotates usage.cost with the customer's charge.
func ReadProviderReply(c *gin.Context, body io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(body)
	if capture := openRouterCapture(c); err == nil && capture != nil {
		capture.Observe(string(raw))
	}
	return raw, err
}
