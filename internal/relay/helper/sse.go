package helper

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/assembly"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/tidwall/gjson"
)

type SSELines = assembly.SSELines

// ObserveStreamProgress runs before a client emitter, including when there
// is no emitter. Reading a role, ping, usage or comment is not generation.
func ObserveStreamProgress(info *relaycommon.RelayInfo, data string) bool {
	if info == nil || info.BufferedUpstream {
		return false
	}
	info.SetFirstResponseTime()
	if d := info.LastDispatch(); d != nil && strings.Contains(data, "usage") &&
		(gjson.Get(data, "usage").Exists() || gjson.Get(data, "response.usage").Exists() || gjson.Get(data, "usageMetadata").Exists() || gjson.Get(data, "message.usage").Exists()) {
		d.HasUsage = true
	}
	output, answer := streamOutput(data)
	if !output {
		return false
	}
	if !answer && info.FirstReasoningTime.IsZero() {
		info.FirstReasoningTime = time.Now()
	}
	info.MarkOutputChunk(answer)
	return true
}

// ObserveReceipt also runs for a hidden upstream stream, whose trailing
// provider metadata might be absent from the assembled JSON.
func ObserveReceipt(c *gin.Context, data string) {
	if r := openRouterCapture(c); r != nil {
		r.Observe(data)
	}
}
