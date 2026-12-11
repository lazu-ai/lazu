package service

import (
	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
)

const channelReservationKey = "channel_capacity_reservation"

func ChannelInputTokenEstimate(c *gin.Context) int {
	if c == nil || c.Request == nil {
		return 1
	}
	if parsed, ok := common.GetContextKeyType[*textgen.ParsedRequest](c, constant.ContextKeyTextgenParsed); ok && parsed != nil && parsed.InputTokens > 0 {
		return parsed.InputTokens
	}
	if value, ok := c.Get(common.KeyRequestBody); ok {
		if raw, ok := value.([]byte); ok {
			return EstimateChannelInputTokens(int64(len(raw)))
		}
	}
	return EstimateChannelInputTokens(c.Request.ContentLength)
}

func SetChannelReservation(c *gin.Context, reservation *ChannelReservation) {
	c.Set(channelReservationKey, reservation)
}

func ReconcileChannelUsage(c *gin.Context, usage *dto.Usage) {
	if usage == nil {
		return
	}
	total := usage.TotalTokens
	if total <= 0 || usage.PromptExcludesCache {
		input := max(usage.PromptTokens, usage.InputTokens)
		if usage.PromptExcludesCache {
			input += usage.PromptTokensDetails.CachedTokens + usage.PromptTokensDetails.CachedCreationTokens
		}
		total = max(total, input+max(usage.CompletionTokens, usage.OutputTokens))
	}
	ReconcileChannelTokens(c, total)
}

func ReconcileChannelTokens(c *gin.Context, total int) {
	if c == nil || total <= 0 {
		return
	}
	channelReservation(c).ReconcileTPM(total)
}

func channelReservation(c *gin.Context) *ChannelReservation {
	value, _ := c.Get(channelReservationKey)
	reservation, _ := value.(*ChannelReservation)
	return reservation
}

func ReleaseChannelReservation(c *gin.Context) {
	channelReservation(c).Release()
}
