package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/httperr"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type OpenAIModel struct {
	ID         string `json:"id"`
	Object     string `json:"object"`
	Created    int64  `json:"created"`
	OwnedBy    string `json:"owned_by"`
	Permission []struct {
		ID                 string `json:"id"`
		Object             string `json:"object"`
		Created            int64  `json:"created"`
		AllowCreateEngine  bool   `json:"allow_create_engine"`
		AllowSampling      bool   `json:"allow_sampling"`
		AllowLogprobs      bool   `json:"allow_logprobs"`
		AllowSearchIndices bool   `json:"allow_search_indices"`
		AllowView          bool   `json:"allow_view"`
		AllowFineTuning    bool   `json:"allow_fine_tuning"`
		Organization       string `json:"organization"`
		Group              string `json:"group"`
		IsBlocking         bool   `json:"is_blocking"`
	} `json:"permission"`
	Root   string `json:"root"`
	Parent string `json:"parent"`
}

type OpenAIModelsResponse struct {
	Data    []OpenAIModel `json:"data"`
	Success bool          `json:"success"`
}

type upstreamModelListResponse struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
	Models []struct {
		Name string `json:"name"`
	} `json:"models"`
}

func parseUpstreamModelIDs(body []byte) ([]string, error) {
	var result upstreamModelListResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	models := make([]string, 0, len(result.Data)+len(result.Models))
	appendModel := func(name string) {
		name = strings.TrimSpace(strings.TrimPrefix(name, "models/"))
		if name == "" {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		models = append(models, name)
	}
	for _, item := range result.Data {
		appendModel(item.ID)
	}
	for _, item := range result.Models {
		appendModel(item.Name)
	}
	return models, nil
}

func upstreamModelListURLs(baseURL string, channelType int, key string) []string {
	baseURL = strings.TrimRight(baseURL, "/")
	if channelType != constant.ChannelTypeGemini {
		return []string{baseURL + "/v1/models"}
	}
	urls := []string{baseURL + "/v1/models"}
	if key != "" {
		urls = append(urls, baseURL+"/v1beta/models?key="+url.QueryEscape(key))
	}
	urls = append(urls, baseURL+"/v1beta/models", baseURL+"/v1beta/openai/models")
	return urls
}

// GetAuthHeader returns a Bearer Authorization header for an upstream key.
func GetAuthHeader(token string) http.Header {
	h := http.Header{}
	h.Add("Authorization", fmt.Sprintf("Bearer %s", token))
	return h
}

// GetClaudeAuthHeader returns Anthropic auth headers for an upstream key.
func GetClaudeAuthHeader(token string) http.Header {
	h := http.Header{}
	h.Add("x-api-key", token)
	h.Add("anthropic-version", "2023-06-01")
	return h
}

// upstreamStatusError is a provider answering an operator lookup (model list)
// with a non-200 status.
type upstreamStatusError struct {
	status int
}

func (e *upstreamStatusError) Error() string {
	return fmt.Sprintf("status code: %d", e.status)
}

// upstreamFailure turns a failed provider lookup into its catalog error. The
// status is the provider's HTTP status, or 0 when no answer arrived; the
// cause (which may carry the URL) is logged, never sent.
func upstreamFailure(err error, code types.ErrorCode) error {
	if types.ErrCode(err) != "" {
		return err
	}
	status := 0
	var statusErr *upstreamStatusError
	if errors.As(err, &statusErr) {
		status = statusErr.status
	}
	return types.WrapErr(err, code, types.D{"status": status})
}

func getResponseBodyContext(ctx context.Context, method, url string, channel *model.Channel, headers http.Header) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	for k := range headers {
		req.Header.Add(k, headers.Get(k))
	}
	client, err := service.NewProxyHttpClient(channel.GetSetting().Proxy)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return nil, &upstreamStatusError{status: res.StatusCode}
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if err := res.Body.Close(); err != nil {
		return nil, err
	}
	return body, nil
}

// upstreamModelListTimeout bounds one model-list request. The relay client
// it goes through allows RELAY_TIMEOUT (up to ten minutes) for generation; a
// model list answers in seconds, and an admin waits on it in the form.
var upstreamModelListTimeout = 20 * time.Second // a variable so tests can lower it

func fetchUpstreamModelIDs(baseURL string, channelType int, key string, channel *model.Channel) ([]string, error) {
	key = strings.TrimSpace(strings.Split(key, "\n")[0])
	var lastErr error
	for _, endpoint := range upstreamModelListURLs(baseURL, channelType, key) {
		headers := GetAuthHeader(key)
		if channelType == constant.ChannelTypeAnthropic {
			headers = GetClaudeAuthHeader(key)
		}
		if channelType == constant.ChannelTypeGemini && strings.Contains(endpoint, "?key=") {
			headers = http.Header{}
		}
		ctx, cancel := context.WithTimeout(context.Background(), upstreamModelListTimeout)
		var body []byte
		var err error
		if channel != nil {
			body, err = getResponseBodyContext(ctx, http.MethodGet, endpoint, channel, headers)
		} else {
			body, err = getResponseBodyWithoutChannel(ctx, http.MethodGet, endpoint, headers)
		}
		cancel()
		if err != nil {
			lastErr = err
			continue
		}
		models, err := parseUpstreamModelIDs(body)
		if err != nil {
			lastErr = err
			continue
		}
		if len(models) > 0 || channelType != constant.ChannelTypeGemini {
			return models, nil
		}
		lastErr = fmt.Errorf("no models found in upstream response")
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return []string{}, nil
}

func getResponseBodyWithoutChannel(ctx context.Context, method, endpoint string, headers http.Header) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, nil)
	if err != nil {
		return nil, err
	}
	for k := range headers {
		req.Header.Add(k, headers.Get(k))
	}
	// The same client a saved channel's model list uses (GetResponseBody):
	// the relay timeout and redirect policy, not http.DefaultClient, which
	// waits forever on an upstream that never answers.
	client, err := service.NewProxyHttpClient("")
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &upstreamStatusError{status: resp.StatusCode}
	}
	return io.ReadAll(resp.Body)
}

// resolveChannelID turns a channel's public or numeric id into its row id.
// An id that names no channel is channel_not_found; a lookup failure stays
// internal.
func resolveChannelID(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, types.Err(types.ErrorCodeMissingRequiredParameter, types.D{"field": "id"})
	}
	id, err := resolveIDParam("channels", raw)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, types.Err(types.ErrorCodeChannelNotFound, types.D{"channel_id": raw})
	}
	return id, err
}

func clearChannelInfo(channel *model.Channel) {
	channel.Key = ""
	channel.OtherSettings = model.RedactChannelQuotaSettings(channel.OtherSettings)
	if channel.ChannelInfo.IsMultiKey {
		channel.ChannelInfo.MultiKeyDisabledReason = nil
		channel.ChannelInfo.MultiKeyDisabledTime = nil
	}
}

func FetchUpstreamModels(c *gin.Context) {
	id, err := resolveChannelID(c.Param("id"))
	if err != nil {
		httperr.Write(c, err)
		return
	}

	channel, err := model.GetChannelById(id, true)
	if err != nil {
		httperr.Write(c, err)
		return
	}
	baseURL := constant.ChannelBaseURLs[channel.Type]
	if channel.GetBaseURL() != "" {
		baseURL = channel.GetBaseURL()
	}

	key := strings.Split(channel.Key, "\n")[0]
	ids, err := fetchUpstreamModelIDs(baseURL, channel.Type, key, channel)
	if err != nil {
		httperr.Write(c, upstreamFailure(err, types.ErrorCodeChannelUpstreamModelsFailed))
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    ids,
	})
}

func GetChannel(c *gin.Context) {
	id, err := resolveChannelID(c.Param("id"))
	if err != nil {
		httperr.Write(c, err)
		return
	}
	channel, err := model.GetChannelById(id, false)
	if err != nil {
		httperr.Write(c, err)
		return
	}
	if channel != nil {
		clearChannelInfo(channel)
		costs, err := model.ListProviderCostPricesForChannel(channel.Id)
		if err != nil {
			httperr.Write(c, err)
			return
		}
		channel.ProviderCostPrices = costs
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    channel,
	})
	return
}

// GetChannelKey returns a channel key only for authenticated admins.
// Channel list/detail endpoints intentionally omit keys; this explicit action is audited.
func GetChannelKey(c *gin.Context) {
	userId := c.GetInt("id")
	channelId, err := resolveChannelID(c.Param("id"))
	if err != nil {
		httperr.Write(c, err)
		return
	}

	channel, err := model.GetChannelById(channelId, true)
	if err != nil {
		httperr.Write(c, err)
		return
	}
	targetID := channel.PublicID
	if targetID == "" {
		targetID = fmt.Sprintf("%d", channelId)
	}
	if err := model.WriteSecurityAuditLog(c, "channel.key.reveal", "channel", targetID, channel.Name, userId, c.GetString("username"), c.GetInt("role"),
		gin.H{"api_key": "***masked***"}, gin.H{"api_key": "***viewed***"}); err != nil {
		httperr.Write(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": map[string]interface{}{
			"key": channel.Key,
		},
	})
}

// validateChannel checks a channel before it is added or updated. Every
// failure is a catalog error the operator can act on.
func validateChannel(channel *model.Channel, isAdd bool) error {
	if channel == nil {
		return types.Err(types.ErrorCodeMissingRequiredParameter, types.D{"field": "channel"})
	}
	if err := channel.ValidateSettings(); err != nil {
		return err
	}
	// A source belongs to exactly one lane.
	if strings.Contains(channel.Group, ",") {
		return types.Err(types.ErrorCodeChannelLaneInvalid, types.D{"lane": channel.Group})
	}
	channel.Group = model.NormalizeChannelLane(channel.Group)
	// Known, not routable: a new lane starts stopped and can only be enabled
	// once sources supply it, so assignment has to be possible while it is off.
	if !model.IsKnownChannelLane(channel.Group) {
		return types.Err(types.ErrorCodeChannelLaneInvalid, types.D{"lane": channel.Group})
	}

	if isAdd {
		if channel.Key == "" {
			return types.Err(types.ErrorCodeMissingRequiredParameter, types.D{"field": "key"})
		}
		for _, m := range channel.GetModels() {
			if len(m) > 255 {
				return types.Err(types.ErrorCodeChannelModelNameTooLong, types.D{"model": m, "max": 255})
			}
		}
	}

	return nil
}

type AddChannelRequest struct {
	Mode                      string                `json:"mode"`
	MultiKeyMode              constant.MultiKeyMode `json:"multi_key_mode"`
	BatchAddSetKeyPrefix2Name bool                  `json:"batch_add_set_key_prefix_2_name"`
	Channel                   *model.Channel        `json:"channel"`
}

func AddChannel(c *gin.Context) {
	addChannelRequest := AddChannelRequest{}
	err := c.ShouldBindJSON(&addChannelRequest)
	if err != nil {
		httperr.Code(c, types.ErrorCodeBadRequestBody)
		return
	}

	if err := validateChannel(addChannelRequest.Channel, true); err != nil {
		httperr.Write(c, err)
		return
	}
	addChannelRequest.Channel.OtherSettings = model.MergeChannelQuotaToken(addChannelRequest.Channel.OtherSettings, "")
	addChannelRequest.Channel.OtherSettings, err = model.VersionPoolEdit(addChannelRequest.Channel.OtherSettings, "")
	if err != nil {
		httperr.Invalid(c, "pool", types.D{"reason": err.Error()})
		return
	}

	addChannelRequest.Channel.CreatedTime = common.GetTimestamp()
	keys := make([]string, 0)
	switch addChannelRequest.Mode {
	case "multi_to_single":
		addChannelRequest.Channel.ChannelInfo.IsMultiKey = true
		addChannelRequest.Channel.ChannelInfo.MultiKeyMode = addChannelRequest.MultiKeyMode
		cleanKeys := make([]string, 0)
		for _, key := range strings.Split(addChannelRequest.Channel.Key, "\n") {
			if key == "" {
				continue
			}
			key = strings.TrimSpace(key)
			cleanKeys = append(cleanKeys, key)
		}
		addChannelRequest.Channel.ChannelInfo.MultiKeySize = len(cleanKeys)
		addChannelRequest.Channel.Key = strings.Join(cleanKeys, "\n")
		keys = []string{addChannelRequest.Channel.Key}
	case "batch":
		keys = strings.Split(addChannelRequest.Channel.Key, "\n")
	case "single":
		keys = []string{addChannelRequest.Channel.Key}
	default:
		httperr.Invalid(c, "mode")
		return
	}

	channels := make([]model.Channel, 0, len(keys))
	for _, key := range keys {
		if key == "" {
			continue
		}
		localChannel := *addChannelRequest.Channel
		localChannel.Key = key
		if addChannelRequest.BatchAddSetKeyPrefix2Name && len(keys) > 1 {
			keyPrefix := localChannel.Key
			if len(localChannel.Key) > 8 {
				keyPrefix = localChannel.Key[:8]
			}
			localChannel.Name = fmt.Sprintf("%s %s", localChannel.Name, keyPrefix)
		}
		channels = append(channels, localChannel)
	}
	err = model.CoreDB().Transaction(func(tx *gorm.DB) error {
		if err := model.BatchInsertChannelsTx(tx, channels); err != nil {
			return err
		}
		for _, created := range channels {
			if err := model.ReplaceProviderCostPricesForChannelTx(tx, created.Id, created.ProviderCostPrices); err != nil {
				return err
			}
			if err := created.ParkUnpricedAdditionsTx(tx, nil); err != nil {
				return err
			}
		}
		return model.WriteAdminAuditLogTx(tx, c, "channel.create", "channel", "batch", addChannelRequest.Channel.Name, nil, gin.H{
			"mode":     addChannelRequest.Mode,
			"count":    len(channels),
			"channels": channels,
		})
	})
	if err != nil {
		httperr.Write(c, err)
		return
	}
	if addChannelRequest.Channel.ProviderCostPrices != nil {
		refreshChannelCostSnapshot()
	}
	service.InvalidateSharedChannelLimits()
	service.ResetProxyClientCache()
	ids := make([]string, 0, len(channels))
	for _, channel := range channels {
		ids = append(ids, channel.PublicID)
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    gin.H{"ids": ids},
	})
	return
}

func DeleteChannel(c *gin.Context) {
	id, err := resolveChannelID(c.Param("id"))
	if err != nil {
		httperr.Write(c, err)
		return
	}
	err = model.CoreDB().Transaction(func(tx *gorm.DB) error {
		channel, err := model.LockChannelTx(tx, id)
		if err != nil {
			return err
		}
		if err := channel.DeleteTx(tx); err != nil {
			return err
		}
		return model.WriteAdminAuditLogTx(tx, c, "channel.delete", "channel", channel.PublicID, channel.Name, channel, nil)
	})
	if err != nil {
		httperr.Write(c, err)
		return
	}
	model.ClearChannelRouteHealthCache(id)
	model.InitChannelCache()
	service.InvalidateSharedChannelLimits()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

type channelStatusRequest struct {
	Status *int   `json:"status"`
	Reason string `json:"reason"`
}

// UpdateChannelStatusById flips one upstream between enabled and manually
// disabled. It exists so an operator can take a failing source out of every
// pool it serves from wherever they spotted it — the provider ledger on the
// channel-health page is the case this was written for — without round-tripping
// the whole channel object through the edit form, which would risk overwriting
// unrelated fields with whatever the page happened to be holding.
//
// Setting a model route to zero leaves probes enabled. Disabling the channel
// stops every route and its probes without discarding their weights.
func UpdateChannelStatusById(c *gin.Context) {
	id, err := resolveChannelID(c.Param("id"))
	if err != nil {
		httperr.Write(c, err)
		return
	}
	var req channelStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httperr.Code(c, types.ErrorCodeBadRequestBody)
		return
	}
	// Only enable and manual disable: auto-disabled is the router's verdict.
	if req.Status == nil ||
		(*req.Status != common.ChannelStatusEnabled &&
			*req.Status != common.ChannelStatusManuallyDisabled) {
		httperr.Invalid(c, "status")
		return
	}

	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "manually updated from the console"
	}
	changed := false
	var channel *model.Channel
	err = model.CoreDB().Transaction(func(tx *gorm.DB) error {
		var err error
		channel, err = model.LockChannelTx(tx, id)
		if err != nil {
			return err
		}
		previousStatus := channel.Status
		if previousStatus == *req.Status {
			return nil
		}
		changed = true
		if err := model.UpdateWholeChannelStatusTx(tx, channel, *req.Status); err != nil {
			return err
		}
		return model.WriteAdminAuditLogTx(tx, c, "channel.status.update", "channel", channel.PublicID, channel.Name,
			gin.H{"status": previousStatus}, gin.H{"status": *req.Status, "reason": reason})
	})
	if err != nil {
		httperr.Write(c, err)
		return
	}
	if changed {
		model.InitChannelCache()
		service.InvalidateSharedChannelLimits()
		refreshChannelHealthInBackground("status update")
	}
	common.ApiSuccess(c, gin.H{"id": channel.PublicID, "status": channel.Status, "changed": changed})
}

type PatchChannel struct {
	model.Channel
	MultiKeyMode *string `json:"multi_key_mode"`
	KeyMode      *string `json:"key_mode"` // 多key模式下密钥覆盖或者追加
}

func UpdateChannel(c *gin.Context) {
	channel := PatchChannel{}
	err := c.ShouldBindJSON(&channel)
	if err != nil {
		httperr.Code(c, types.ErrorCodeBadRequestBody)
		return
	}

	if err := validateChannel(&channel.Channel, false); err != nil {
		httperr.Write(c, err)
		return
	}
	if channel.Id == 0 && channel.PublicID != "" {
		channel.Id, err = resolveChannelID(channel.PublicID)
		if err != nil {
			httperr.Write(c, err)
			return
		}
	}
	costRows := channel.ProviderCostPrices
	err = model.CoreDB().Transaction(func(tx *gorm.DB) error {
		originChannel, err := model.LockChannelTx(tx, channel.Id)
		if err != nil {
			return err
		}
		channel.OtherSettings = model.MergeChannelQuotaToken(channel.OtherSettings, originChannel.OtherSettings)
		channel.OtherSettings, err = model.VersionPoolEdit(channel.OtherSettings, originChannel.OtherSettings)
		if err != nil {
			return types.Err(types.ErrorCodeInvalidRequest, types.D{"field": "pool", "reason": err.Error()})
		}

		// Always copy the original ChannelInfo so that fields like IsMultiKey and MultiKeySize are retained.
		channel.ChannelInfo = originChannel.ChannelInfo

		// If the request explicitly specifies a new MultiKeyMode, apply it on top of the original info.
		if channel.MultiKeyMode != nil && *channel.MultiKeyMode != "" {
			channel.ChannelInfo.MultiKeyMode = constant.MultiKeyMode(*channel.MultiKeyMode)
		}

		// 处理多key模式下的密钥追加/覆盖逻辑
		if channel.KeyMode != nil && channel.ChannelInfo.IsMultiKey {
			switch *channel.KeyMode {
			case "append":
				// 追加模式：将新密钥添加到现有密钥列表
				if originChannel.Key != "" {
					var newKeys []string
					var existingKeys []string

					// 解析现有密钥
					if strings.HasPrefix(strings.TrimSpace(originChannel.Key), "[") {
						// JSON数组格式
						var arr []json.RawMessage
						if err := json.Unmarshal([]byte(strings.TrimSpace(originChannel.Key)), &arr); err == nil {
							existingKeys = make([]string, len(arr))
							for i, v := range arr {
								existingKeys[i] = string(v)
							}
						}
					} else {
						// 换行分隔格式
						existingKeys = strings.Split(strings.Trim(originChannel.Key, "\n"), "\n")
					}

					inputKeys := strings.Split(channel.Key, "\n")
					for _, key := range inputKeys {
						key = strings.TrimSpace(key)
						if key != "" {
							newKeys = append(newKeys, key)
						}
					}
					allKeys := append(existingKeys, newKeys...)
					channel.Key = strings.Join(allKeys, "\n")
				}
			case "replace":
				// 覆盖模式：直接使用新密钥（默认行为，不需要特殊处理）
			}
		}
		if err := channel.UpdateTx(tx); err != nil {
			return err
		}
		if costRows != nil {
			before, err := model.ListProviderCostPricesForChannelTx(tx, channel.Id)
			if err != nil {
				return err
			}
			originChannel.ProviderCostPrices = before
			if err := model.ReplaceProviderCostPricesForChannelTx(tx, channel.Id, costRows); err != nil {
				return err
			}
			channel.ProviderCostPrices, err = model.ListProviderCostPricesForChannelTx(tx, channel.Id)
			if err != nil {
				return err
			}
		}
		if err := channel.ParkUnpricedAdditionsTx(tx, originChannel); err != nil {
			return err
		}
		return model.WriteAdminAuditLogTx(tx, c, "channel.update", "channel", originChannel.PublicID, originChannel.Name, originChannel, channel.Channel)
	})
	if err != nil {
		httperr.Write(c, err)
		return
	}
	if costRows != nil {
		refreshChannelCostSnapshot()
	}
	model.InitChannelCache()
	service.InvalidateSharedChannelLimits()
	service.ResetProxyClientCache()
	channel.Key = ""
	clearChannelInfo(&channel.Channel)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    channel,
	})
	return
}

func refreshChannelCostSnapshot() {
	if err := model.RefreshPricingSnapshot(); err != nil {
		common.SysLog("failed to refresh pricing after channel cost change: " + err.Error())
	}
}

func FetchModels(c *gin.Context) {
	var req struct {
		BaseURL string `json:"base_url"`
		Type    int    `json:"type"`
		Key     string `json:"key"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		httperr.Code(c, types.ErrorCodeBadRequestBody)
		return
	}
	baseURL := req.BaseURL
	if baseURL == "" {
		baseURL = constant.ChannelBaseURLs[req.Type]
	}

	// remove line breaks and extra spaces.
	key := strings.TrimSpace(req.Key)
	// If the key contains a line break, only take the first part.
	key = strings.Split(key, "\n")[0]
	models, err := fetchUpstreamModelIDs(baseURL, req.Type, key, nil)
	if err != nil {
		httperr.Write(c, upstreamFailure(err, types.ErrorCodeChannelUpstreamModelsFailed))
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    models,
	})
}
