package alerting

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/lazu-ai/lazu/internal/types"
)

type StandbyObservation struct {
	Model               string
	Lane                string
	ChannelID           int
	ChannelName         string
	Role                string
	Degraded            bool
	Recovered           bool
	ConsecutiveFailures int
	Error               string
	ServingChannelID    int
}

var standbyStatusPattern = regexp.MustCompile(`(?i)(?:status[ :]+)([45][0-9]{2})`)

func standbyErrorClass(message string) string {
	lower := strings.ToLower(message)
	if match := standbyStatusPattern.FindStringSubmatch(lower); len(match) > 1 {
		return "status:" + match[1]
	}
	for _, token := range []string{"timeout", "deadline exceeded", "connection refused", "connection reset", "no such host", "stream produced no output"} {
		if strings.Contains(lower, token) {
			return token
		}
	}
	for _, code := range []types.ErrorCode{types.ErrorCodeChannelInvalidKey, types.ErrorCodeUpstreamBillingFailed, types.ErrorCodeBadResponseBody} {
		if strings.HasPrefix(lower, strings.ToLower(types.CatalogMessage(code, nil))) {
			return string(code)
		}
	}
	return "channel_fault"
}

// ObserveStandby deliberately only reports facts. Routing roles, enablement and
// breaker state remain the responsibility of their existing owners.
func ObserveStandby(o StandbyObservation) {
	key := fmt.Sprintf("standby:%s:%s:%d", o.Model, o.Lane, o.ChannelID)
	if o.Degraded {
		role := "备用渠道"
		if o.Role == "primary" {
			role = "主渠道"
		}
		impact := "请检查渠道配置与最近错误"
		if o.ServingChannelID > 0 && o.ServingChannelID != o.ChannelID {
			impact = fmt.Sprintf("当前由 #%d 正常服务，用户无影响；请检查故障渠道", o.ServingChannelID)
		}
		Report(Incident{Key: key, Fingerprint: standbyErrorClass(o.Error), Priority: PriorityMaintenance,
			Message: fmt.Sprintf("%s · %s：%s #%d %s 连续 %d 次失败（%s），%s", o.Model, o.Lane, role, o.ChannelID, o.ChannelName, o.ConsecutiveFailures, o.Error, impact)})
	} else if o.Recovered {
		Resolve(key, fmt.Sprintf("%s · %s：渠道 #%d %s 探测已恢复，冗余受损告警解除", o.Model, o.Lane, o.ChannelID, o.ChannelName))
	}
}
