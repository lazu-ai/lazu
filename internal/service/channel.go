package service

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/setting/operation_setting"
	"github.com/lazu-ai/lazu/internal/types"
	"gorm.io/gorm"
)

// notifyChannelStatus tells operators in Feishu that a channel changed state.
// Channel health lives on the health page; this is not mail.
func notifyChannelStatus(text string) {
	common.SafeGo("channel-status-feishu", func() {
		_ = common.PostFeishuText("[Lazu] " + text)
	})
}

// disable & notify
func DisableChannel(channelError types.ChannelError, reason string, failed model.ChannelRecovery) {
	common.SysLog(fmt.Sprintf("Channel %q (#%d) reported an error and will be disabled, reason: %s", channelError.ChannelName, channelError.ChannelId, reason))

	// 检查是否启用自动禁用功能
	if !channelError.AutoBan {
		common.SysLog(fmt.Sprintf("Channel %q (#%d) does not have auto-disable enabled, skipping disable action", channelError.ChannelName, channelError.ChannelId))
		return
	}

	success := model.UpdateChannelStatus(channelError.ChannelId, channelError.UsingKey, common.ChannelStatusAutoDisabled, reason, failed, func(tx *gorm.DB) error {
		return model.WriteSystemAuditLogTx(tx, "system.channel.auto_bypass", "channel", strconv.Itoa(channelError.ChannelId), channelError.ChannelName,
			map[string]any{"status": "enabled"}, map[string]any{"status": "auto_bypassed", "reason": reason})
	})
	if success {
		notifyChannelStatus(fmt.Sprintf("渠道「%s」（#%d）已自动绕过，原因：%s", channelError.ChannelName, channelError.ChannelId, reason))
	}
}

func EnableChannel(channelId int, usingKey string, channelName string, incident string) {
	success := model.UpdateChannelStatus(channelId, usingKey, common.ChannelStatusEnabled, "", model.ChannelRecovery{ID: incident}, func(tx *gorm.DB) error {
		return model.WriteSystemAuditLogTx(tx, "system.channel.auto_enable", "channel", strconv.Itoa(channelId), channelName,
			map[string]any{"status": "auto_bypassed"}, map[string]any{"status": "enabled"})
	})
	if success {
		notifyChannelStatus(fmt.Sprintf("渠道「%s」（#%d）已启用", channelName, channelId))
	}
}

func ShouldDisableChannel(channelType int, err *types.LazuError) bool {
	if !common.AutomaticDisableChannelEnabled {
		return false
	}
	if err == nil {
		return false
	}
	if types.IsChannelError(err) {
		return true
	}
	// The provider account behind this channel cannot pay (prepaid credit
	// used up, billing suspended). It will refuse every request until someone
	// tops it up, so keeping it in rotation only spends an attempt, and often
	// the request's one channel switch, on a certain failure. The scheduled
	// channel test re-enables it once a test request succeeds again.
	if err.GetErrorCode() == types.ErrorCodeUpstreamBillingFailed {
		return true
	}
	if types.IsSkipRetryError(err) {
		return false
	}
	if err.StatusCode == http.StatusUnauthorized {
		return true
	}
	if err.StatusCode == http.StatusForbidden {
		switch channelType {
		case constant.ChannelTypeGemini:
			return true
		}
	}
	oaiErr := err.ToOpenAIError()
	switch oaiErr.Code {
	case "invalid_api_key":
		return true
	case "account_deactivated":
		return true
	case "billing_not_active":
		return true
	case "pre_consume_token_quota_failed":
		return true
	case "Arrearage":
		return true
	}
	switch oaiErr.Type {
	case "insufficient_quota":
		return true
	// https://docs.anthropic.com/claude/reference/errors
	case "authentication_error":
		return true
	case "permission_error":
		return true
	case "forbidden":
		return true
	}

	lowerMessage := strings.ToLower(err.Error())
	search, _ := AcSearch(lowerMessage, operation_setting.AutomaticDisableKeywords, true)
	return search
}

func ShouldEnableChannel(lazuErr *types.LazuError, status int) bool {
	if !common.AutomaticEnableChannelEnabled {
		return false
	}
	if lazuErr != nil {
		return false
	}
	if status != common.ChannelStatusAutoDisabled {
		return false
	}
	return true
}
