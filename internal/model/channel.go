package model

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/url"
	"strings"
	"sync"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/setting"
	"github.com/lazu-ai/lazu/internal/types"

	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ChannelLaneStable = setting.LaneSlugStable
	ChannelLaneAgent  = setting.LaneSlugAgent
)

func NormalizeChannelLane(group string) string {
	return setting.NormalizeLaneSlug(group)
}

// PublicLaneName is the lane's public name: "stable" or "agent" for the
// builtin lanes, the slug for a custom lane.
func PublicLaneName(group string) string {
	return setting.NormalizeLaneSlug(group)
}

// IsValidChannelLane reports whether new traffic may use the lane. A lane that
// was stopped is still *known* (its prices and discounts resolve) but is no
// longer routable, so callers on the request path fall back to 稳定.
func IsValidChannelLane(group string) bool {
	return setting.IsLaneEnabled(group)
}

// IsKnownChannelLane reports whether the lane is registered at all, stopped or
// not. Pricing, billing and the console use this: a stopped lane must keep
// resolving the sell prices and discounts already written against it.
func IsKnownChannelLane(group string) bool {
	return setting.IsLaneKnown(group)
}

// Where the supply comes from. This is orthogonal to Channel.Type (which is the
// API-protocol adapter id): a "cloud" source and an "official" source can both
// speak the Anthropic protocol, but they carry very different trust, price and
// stability profiles, and the 模型运营 console groups the source ledger by this.
const (
	// ChannelSourceUnclassified is a real state, not a placeholder: nothing a
	// channel stores reveals whether it is first-party or a resale, so a row
	// nobody has classified must say so rather than assert "官方". The console
	// renders it as 未分类 and offers it as a filter, which is how an operator
	// finds the rows still waiting on a decision.
	ChannelSourceUnclassified = "unclassified"
	ChannelSourceOfficial     = "official"     // 官方 — the model vendor's own API
	ChannelSourceCloud        = "cloud"        // 云厂商 — Bedrock / Vertex / Azure style resale
	ChannelSourceAggregator   = "aggregator"   // 聚合 — OpenRouter and friends
	ChannelSourceReverse      = "reverse"      // 非官方 — unofficial gateways; stored value predates the label
	ChannelSourceAccountPool  = "account_pool" // 号池 — several upstream accounts rotated behind one key
	ChannelSourceSelfHosted   = "self_hosted"  // 自建算力 — inference we run ourselves
)

// NormalizeChannelSourceType maps stored/user input onto the known source
// types. Anything unset or unrecognised is 未分类 — never silently promoted to
// 官方, which would turn "we do not know" into a confident claim about a
// supplier's provenance.
func NormalizeChannelSourceType(sourceType string) string {
	switch strings.ToLower(strings.TrimSpace(sourceType)) {
	case ChannelSourceOfficial:
		return ChannelSourceOfficial
	case ChannelSourceCloud:
		return ChannelSourceCloud
	case ChannelSourceAggregator, "agg":
		return ChannelSourceAggregator
	case ChannelSourceReverse, "rev":
		return ChannelSourceReverse
	case ChannelSourceAccountPool:
		return ChannelSourceAccountPool
	case ChannelSourceSelfHosted:
		return ChannelSourceSelfHosted
	default:
		return ChannelSourceUnclassified
	}
}

// IsValidChannelSourceType reports whether the value names a decided type.
// 未分类 is a legal stored value but not a decision, so it is excluded.
func IsValidChannelSourceType(sourceType string) bool {
	switch strings.ToLower(strings.TrimSpace(sourceType)) {
	case ChannelSourceOfficial, ChannelSourceCloud, ChannelSourceAggregator, ChannelSourceReverse,
		ChannelSourceAccountPool, ChannelSourceSelfHosted:
		return true
	default:
		return false
	}
}

func (channel *Channel) GetSourceType() string {
	if channel == nil {
		return ChannelSourceOfficial
	}
	return NormalizeChannelSourceType(channel.SourceType)
}

type Channel struct {
	Id                 int     `json:"-"`
	PublicID           string  `json:"id" gorm:"type:varchar(64);uniqueIndex"`
	Type               int     `json:"type" gorm:"default:0"`
	Key                string  `json:"key" gorm:"not null"`
	KeyDigest          string  `json:"-" gorm:"type:varchar(64);index"`
	KeyDigests         string  `json:"-" gorm:"column:key_digests;type:text"`
	OpenAIOrganization *string `json:"openai_organization"`
	TestModel          *string `json:"test_model"`
	Status             int     `json:"status" gorm:"default:1"`
	Name               string  `json:"name" gorm:"index"`
	Weight             *uint   `json:"weight" gorm:"default:10"`
	CreatedTime        int64   `json:"created_time" gorm:"bigint"`
	LastBusinessUsedAt int64   `json:"last_business_used_at" gorm:"bigint;default:0"`
	TestTime           int64   `json:"test_time" gorm:"bigint"`
	ResponseTime       int     `json:"response_time"` // in milliseconds
	BaseURL            *string `json:"base_url" gorm:"column:base_url;default:''"`
	// Other carries the Gemini API version for Gemini channels.
	Other  string `json:"other"`
	Models string `json:"models"`
	Group  string `json:"group" gorm:"type:varchar(64);default:'stable'"`
	// SourceType is 官方/云厂商/聚合/非官方/号池/自建算力. Column default is empty on purpose so the
	// one-time backfill (backfillChannelSourceTypes) can tell "never classified"
	// apart from "deliberately set to official"; reads go through GetSourceType.
	SourceType        string  `json:"source_type" gorm:"type:varchar(24);default:'';index"`
	ModelMapping      *string `json:"model_mapping" gorm:"type:text"`
	StatusCodeMapping *string `json:"status_code_mapping" gorm:"type:varchar(1024);default:''"`
	//MaxInputTokens     *int    `json:"max_input_tokens" gorm:"default:0"`
	Priority       *int64  `json:"priority" gorm:"bigint;default:0"`
	AutoBan        *int    `json:"auto_ban" gorm:"default:1"`
	Tag            *string `json:"tag" gorm:"index"`
	Setting        *string `json:"setting" gorm:"type:text"` // 渠道额外设置
	ParamOverride  *string `json:"param_override" gorm:"type:text"`
	HeaderOverride *string `json:"header_override" gorm:"type:text"`
	Remark         *string `json:"remark" gorm:"type:varchar(255)" validate:"max=255"`
	// add after v0.8.5
	ChannelInfo ChannelInfo `json:"channel_info" gorm:"type:json"`

	OtherSettings string `json:"settings" gorm:"column:settings"` // 其他设置，存储azure版本等不需要检索的信息，详见dto.ChannelOtherSettings
	// DeletedAt soft-deletes a channel so past logs, outcomes and costs keep
	// its name. A deleted channel is also disabled and loses its abilities, so
	// nothing routes to it.
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`

	// cache info
	Keys               []string            `json:"-" gorm:"-"`
	ProviderCostPrices []ProviderCostPrice `json:"provider_cost_prices,omitempty" gorm:"-"`
}

type ChannelInfo struct {
	IsMultiKey             bool                  `json:"is_multi_key"`                        // 是否多Key模式
	MultiKeySize           int                   `json:"multi_key_size"`                      // 多Key模式下的Key数量
	MultiKeyStatusList     map[int]int           `json:"multi_key_status_list"`               // key状态列表，key index -> status
	MultiKeyDisabledReason map[int]string        `json:"multi_key_disabled_reason,omitempty"` // key禁用原因列表，key index -> reason
	MultiKeyDisabledTime   map[int]int64         `json:"multi_key_disabled_time,omitempty"`   // key禁用时间列表，key index -> time
	MultiKeyPollingIndex   int                   `json:"multi_key_polling_index"`             // 多Key模式下轮询的key索引
	MultiKeyMode           constant.MultiKeyMode `json:"multi_key_mode"`
}

// Value implements driver.Valuer interface
func (c ChannelInfo) Value() (driver.Value, error) {
	body, err := common.Marshal(&c)
	return string(body), err
}

// Scan implements sql.Scanner interface
func (c *ChannelInfo) Scan(value interface{}) error {
	if value == nil {
		*c = ChannelInfo{}
		return nil
	}
	switch body := value.(type) {
	case []byte:
		return common.Unmarshal(body, c)
	case string:
		return common.Unmarshal([]byte(body), c)
	default:
		return fmt.Errorf("invalid ChannelInfo storage %T", value)
	}
}

func (channel *Channel) GetKeys() []string {
	if channel.Key == "" {
		return []string{}
	}
	if len(channel.Keys) > 0 {
		return channel.Keys
	}
	trimmed := strings.TrimSpace(channel.Key)
	// If the key starts with '[', try to parse it as a JSON array (e.g., for Vertex AI scenarios)
	if strings.HasPrefix(trimmed, "[") {
		var arr []json.RawMessage
		if err := common.Unmarshal([]byte(trimmed), &arr); err == nil {
			res := make([]string, len(arr))
			for i, v := range arr {
				res[i] = string(v)
			}
			return res
		}
	}
	// Otherwise, fall back to splitting by newline
	keys := strings.Split(strings.Trim(channel.Key, "\n"), "\n")
	return keys
}

func (channel *Channel) GetNextEnabledKey() (string, int, *types.LazuError) {
	// If not in multi-key mode, return the original key string directly.
	if !channel.ChannelInfo.IsMultiKey {
		return channel.Key, 0, nil
	}

	// Obtain all keys (split by \n)
	keys := channel.GetKeys()
	if len(keys) == 0 {
		// No keys available, return error, should disable the channel
		return "", 0, types.NewError(errors.New("no keys available"), types.ErrorCodeChannelNoAvailableKey)
	}

	lock := GetChannelPollingLock(channel.Id)
	lock.Lock()
	defer lock.Unlock()

	statusList := channel.ChannelInfo.MultiKeyStatusList
	// helper to get key status, default to enabled when missing
	getStatus := func(idx int) int {
		if statusList == nil {
			return common.ChannelStatusEnabled
		}
		if status, ok := statusList[idx]; ok {
			return status
		}
		return common.ChannelStatusEnabled
	}

	// Collect indexes of enabled keys
	enabledIdx := make([]int, 0, len(keys))
	for i := range keys {
		if getStatus(i) == common.ChannelStatusEnabled {
			enabledIdx = append(enabledIdx, i)
		}
	}
	// If no specific status list or none enabled, fall back to first key
	if len(enabledIdx) == 0 {
		return keys[0], 0, nil
	}

	switch channel.ChannelInfo.MultiKeyMode {
	case constant.MultiKeyModeRandom:
		// Randomly pick one enabled key
		selectedIdx := enabledIdx[rand.Intn(len(enabledIdx))]
		return keys[selectedIdx], selectedIdx, nil
	case constant.MultiKeyModePolling:
		// Use channel-specific lock to ensure thread-safe polling

		channelInfo, err := CacheGetChannelInfo(channel.Id)
		if err != nil {
			return "", 0, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
		}
		//println("before polling index:", channel.ChannelInfo.MultiKeyPollingIndex)
		defer func() {
			if common.DebugEnabled {
				println(fmt.Sprintf("channel %d polling index: %d", channel.Id, channel.ChannelInfo.MultiKeyPollingIndex))
			}
			if !common.MemoryCacheEnabled {
				_ = channel.SaveChannelInfo()
			} else {
				// CacheUpdateChannel(channel)
			}
		}()
		// Start from the saved polling index and look for the next enabled key
		start := channelInfo.MultiKeyPollingIndex
		if start < 0 || start >= len(keys) {
			start = 0
		}
		for i := 0; i < len(keys); i++ {
			idx := (start + i) % len(keys)
			if getStatus(idx) == common.ChannelStatusEnabled {
				// update polling index for next call (point to the next position)
				channel.ChannelInfo.MultiKeyPollingIndex = (idx + 1) % len(keys)
				return keys[idx], idx, nil
			}
		}
		// Fallback – should not happen, but return first enabled key
		return keys[enabledIdx[0]], enabledIdx[0], nil
	default:
		// Unknown mode, default to first enabled key (or original key string)
		return keys[enabledIdx[0]], enabledIdx[0], nil
	}
}

// EnabledKeyAt returns the key at index when it is still enabled, for a
// caller that must reuse the exact upstream credential an earlier request
// went out on (session affinity: an upstream account that issued a reasoning
// signature refuses or drops it from any other account). It does not advance
// the polling index, so pinning one session leaves rotation for the rest of
// the traffic unchanged. A single-key channel has only index 0.
func (channel *Channel) EnabledKeyAt(index int) (string, bool) {
	if channel == nil || index < 0 {
		return "", false
	}
	if !channel.ChannelInfo.IsMultiKey {
		return channel.Key, index == 0
	}
	keys := channel.GetKeys()
	if index >= len(keys) {
		return "", false
	}
	lock := GetChannelPollingLock(channel.Id)
	lock.Lock()
	defer lock.Unlock()
	if status, configured := channel.ChannelInfo.MultiKeyStatusList[index]; configured && status != common.ChannelStatusEnabled {
		return "", false
	}
	return keys[index], true
}

// EnabledKeyCount reports how many distinct attempts a channel can make before
// a retry should move to another channel. It shares the per-channel lock used
// by key selection because key status can change concurrently after failures.
func (channel *Channel) EnabledKeyCount() int {
	if channel == nil || !channel.ChannelInfo.IsMultiKey {
		return 1
	}
	keys := channel.GetKeys()
	if len(keys) == 0 {
		return 1
	}
	lock := GetChannelPollingLock(channel.Id)
	lock.Lock()
	defer lock.Unlock()
	enabled := 0
	for index := range keys {
		status, configured := channel.ChannelInfo.MultiKeyStatusList[index]
		if !configured || status == common.ChannelStatusEnabled {
			enabled++
		}
	}
	if enabled == 0 {
		return 1
	}
	return enabled
}

func (channel *Channel) SaveChannelInfo() error {
	return CoreDB().Model(channel).Update("channel_info", channel.ChannelInfo).Error
}

func (channel *Channel) GetModels() []string {
	if channel.Models == "" {
		return []string{}
	}
	return strings.Split(strings.Trim(channel.Models, ","), ",")
}

func (channel *Channel) GetGroups() []string {
	if channel.Group == "" {
		return []string{ChannelLaneStable}
	}
	rawGroups := strings.Split(strings.Trim(channel.Group, ","), ",")
	groups := make([]string, 0, len(rawGroups))
	seen := make(map[string]struct{}, len(rawGroups))
	for _, group := range rawGroups {
		group = NormalizeChannelLane(group)
		// Known, not routable: a source provisioned into a stopped lane keeps
		// that assignment (it is how the lane earns the right to be enabled).
		// Routing still ignores it — abilities are only built for enabled lanes.
		if !IsKnownChannelLane(group) {
			continue
		}
		if _, exists := seen[group]; exists {
			continue
		}
		seen[group] = struct{}{}
		groups = append(groups, group)
	}
	if len(groups) == 0 {
		return []string{ChannelLaneStable}
	}
	return groups
}

func (channel *Channel) GetTag() string {
	if channel.Tag == nil {
		return ""
	}
	return *channel.Tag
}

func (channel *Channel) SetTag(tag string) {
	channel.Tag = &tag
}

func (channel *Channel) GetAutoBan() bool {
	if channel.AutoBan == nil {
		return false
	}
	return *channel.AutoBan == 1
}

func (channel *Channel) Save() error {
	clearKey := channel.Key
	storageChannel, err := channel.storageCopyWithEncryptedKey()
	if err != nil {
		return err
	}
	err = CoreDB().Save(storageChannel).Error
	if err != nil {
		return err
	}
	*channel = *storageChannel
	channel.Key = clearKey
	return nil
}

func (channel *Channel) SaveWithoutKey() error {
	return CoreDB().Omit("key").Save(channel).Error
}

func GetAllChannels(startIdx int, num int, selectAll bool, idSort bool) ([]*Channel, error) {
	var channels []*Channel
	var err error
	order := "priority desc"
	if idSort {
		order = "id desc"
	}
	if selectAll {
		err = CoreDB().Order(order).Find(&channels).Error
	} else {
		err = CoreDB().Order(order).Limit(num).Offset(startIdx).Omit("key").Find(&channels).Error
	}
	if err == nil && selectAll {
		err = decryptChannelKeysForUse(channels)
	}
	return channels, err
}

func GetChannelById(id int, selectAll bool) (*Channel, error) {
	return getChannelByID(CoreDB(), id, selectAll)
}

func LockChannelTx(tx *gorm.DB, id int) (*Channel, error) {
	return getChannelByID(tx.Clauses(clause.Locking{Strength: "UPDATE"}), id, true)
}

func getChannelByID(db *gorm.DB, id int, selectAll bool) (*Channel, error) {
	channel := &Channel{Id: id}
	query := db
	if !selectAll {
		query = query.Omit("key")
	}
	err := query.First(channel, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, types.Err(types.ErrorCodeChannelNotFound, types.D{"channel_id": id})
	}
	if err != nil {
		return nil, err
	}
	if selectAll {
		if err := channel.decryptKeyForUse(); err != nil {
			return nil, err
		}
	}
	return channel, nil
}

func BatchInsertChannels(channels []Channel) error {
	if len(channels) == 0 {
		return nil
	}
	return CoreDB().Transaction(func(tx *gorm.DB) error {
		return BatchInsertChannelsTx(tx, channels)
	})
}

func BatchInsertChannelsTx(tx *gorm.DB, channels []Channel) error {
	offset := 0
	for _, chunk := range lo.Chunk(channels, 50) {
		storageChunk := make([]Channel, 0, len(chunk))
		for i := range chunk {
			if err := initializeMissingProtocolDialect(&chunk[i], nil); err != nil {
				return err
			}
			storageChannel, err := (&chunk[i]).storageCopyWithEncryptedKey()
			if err != nil {
				return err
			}
			storageChunk = append(storageChunk, *storageChannel)
		}
		if err := tx.Create(&storageChunk).Error; err != nil {
			return err
		}
		// Hand the new IDs back so the caller can name what it created.
		for i := range storageChunk {
			channels[offset+i].Id = storageChunk[i].Id
			channels[offset+i].PublicID = storageChunk[i].PublicID
		}
		offset += len(storageChunk)
		for _, channel_ := range storageChunk {
			if err := channel_.AddAbilities(tx); err != nil {
				return err
			}
		}
	}
	return nil
}

func (channel *Channel) GetPriority() int64 {
	if channel.Priority == nil {
		return 0
	}
	return *channel.Priority
}

func (channel *Channel) GetWeight() int {
	if channel.Weight == nil {
		return 10
	}
	return int(*channel.Weight)
}

func (channel *Channel) GetBaseURL() string {
	if channel.BaseURL != nil && *channel.BaseURL != "" {
		return *channel.BaseURL
	}
	if channel.Type >= 0 && channel.Type < len(constant.ChannelBaseURLs) {
		return constant.ChannelBaseURLs[channel.Type]
	}
	return ""
}

func (channel *Channel) GetModelMapping() string {
	if channel.ModelMapping == nil {
		return ""
	}
	return *channel.ModelMapping
}

func (a *Channel) IndependentUpstream(b *Channel) bool {
	if a == nil || b == nil || a.Id == b.Id {
		return false
	}
	sa, _, errA := a.ReadRoutingSettings()
	sb, _, errB := b.ReadRoutingSettings()
	if pool := strings.TrimSpace(sa.SharedLimitGroup); errA != nil || errB != nil || pool != "" && pool == strings.TrimSpace(sb.SharedLimitGroup) {
		return false
	}
	left, right := a.DispatchOrigin(), b.DispatchOrigin()
	return left != "" && right != "" && left != right
}

// DispatchOrigin ignores paths, case, default ports and a trailing root
// label. Two channel IDs alone do not establish failure independence.
func (channel *Channel) DispatchOrigin() string {
	u, err := url.Parse(channel.GetBaseURL())
	if err != nil || u.Hostname() == "" {
		return ""
	}
	port := u.Port()
	if port == "80" && u.Scheme == "http" || port == "443" && u.Scheme == "https" {
		port = ""
	}
	return strings.ToLower(strings.TrimSuffix(u.Hostname(), ".")) + ":" + port
}

// SameDispatchRoute permits a cache refresh of an identical route while
// rejecting stale credentials, destination or protocol settings. This is
// checked before spending a queued request's reservation.
func (channel *Channel) SameDispatchRoute(other *Channel) bool {
	if channel == nil || other == nil || channel.Status != common.ChannelStatusEnabled {
		return false
	}
	if channel == other {
		return true
	}
	equal := func(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }
	return channel.Id == other.Id && channel.PublicID == other.PublicID && channel.Group == other.Group &&
		channel.Type == other.Type && channel.SourceType == other.SourceType && channel.GetBaseURL() == other.GetBaseURL() &&
		channel.Name == other.Name && channel.GetTag() == other.GetTag() &&
		channel.Key == other.Key && equal(channel.Setting, other.Setting) && channel.OtherSettings == other.OtherSettings &&
		equal(channel.ParamOverride, other.ParamOverride) && equal(channel.HeaderOverride, other.HeaderOverride) &&
		channel.GetModelMapping() == other.GetModelMapping()
}

// DispatchCompatible allows a channel to qualify the same model with a
// namespace. A second mapping, an input rewrite, or a parameter override
// other than provider preferences changes the contract of the request.
func (channel *Channel) DispatchCompatible(name string) bool {
	_, other, err := channel.ReadRoutingSettings()
	if err != nil || other.ResponsesSingleUserText {
		return false
	}
	if raw := channel.GetModelMapping(); raw != "" {
		var mapping map[string]string
		if json.Unmarshal([]byte(raw), &mapping) != nil {
			return false
		}
		if target := mapping[name]; target != "" && target != name {
			namespace, suffix, ok := strings.Cut(target, "/")
			if !ok || namespace == "" || suffix != name || mapping[target] != "" {
				return false
			}
		}
	}
	if field := channel.ParamOverride; field != nil && *field != "" {
		var values map[string]json.RawMessage
		if json.Unmarshal([]byte(*field), &values) != nil {
			return false
		}
		for k := range values {
			if k != "provider" {
				return false
			}
		}
	}
	return true
}

func (channel *Channel) Insert() error {
	channel.SourceType = NormalizeChannelSourceType(channel.SourceType)
	if err := initializeMissingProtocolDialect(channel, nil); err != nil {
		return err
	}
	clearKey := channel.Key
	storageChannel, err := channel.storageCopyWithEncryptedKey()
	if err != nil {
		return err
	}
	err = CoreDB().Create(storageChannel).Error
	if err != nil {
		return err
	}
	*channel = *storageChannel
	channel.Key = clearKey
	err = channel.AddAbilities(nil)
	return err
}

func (channel *Channel) Update() error {
	updated := *channel
	err := CoreDB().Transaction(func(tx *gorm.DB) error {
		return updated.UpdateTx(tx)
	})
	if err == nil {
		*channel = updated
	}
	return err
}

func (channel *Channel) UpdateTx(tx *gorm.DB) error {
	var saved Channel
	if strings.TrimSpace(channel.SourceType) != "" {
		channel.SourceType = NormalizeChannelSourceType(channel.SourceType)
	}
	var existingIdentity Channel
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("type", "base_url", "settings", "key").First(&existingIdentity, "id = ?", channel.Id).Error; err != nil {
		return err
	}
	if err := initializeMissingProtocolDialect(channel, &existingIdentity); err != nil {
		return err
	}
	// If this is a multi-key channel, recalculate MultiKeySize based on the current key list to avoid inconsistency after editing keys
	if channel.ChannelInfo.IsMultiKey {
		keySource := Channel{Key: channel.Key}
		if keySource.Key == "" {
			if err := existingIdentity.decryptKeyForUse(); err != nil {
				return err
			}
			keySource.Key = existingIdentity.Key
		}
		channel.ChannelInfo.MultiKeySize = len(keySource.GetKeys())
		// Clean up status data that exceeds the new key count to prevent index out of range
		if channel.ChannelInfo.MultiKeyStatusList != nil {
			for idx := range channel.ChannelInfo.MultiKeyStatusList {
				if idx >= channel.ChannelInfo.MultiKeySize {
					delete(channel.ChannelInfo.MultiKeyStatusList, idx)
				}
			}
		}
	}
	storageChannel, err := channel.storageCopyWithEncryptedKey()
	if err != nil {
		return err
	}
	if err := tx.Model(channel).Updates(storageChannel).Error; err != nil {
		return err
	}
	if err := tx.First(&saved, channel.Id).Error; err != nil {
		return err
	}
	if err := saved.decryptKeyForUse(); err != nil {
		return err
	}
	if err := saved.UpdateAbilities(tx); err != nil {
		return err
	}
	*channel = saved
	return nil
}

func (channel *Channel) UpdateResponseTime(responseTime int64) {
	err := CoreDB().Model(channel).Select("response_time", "test_time").Updates(Channel{
		TestTime:     common.GetTimestamp(),
		ResponseTime: int(responseTime),
	}).Error
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to update response time: channel_id=%d, error=%v", channel.Id, err))
	}
}

func (channel *Channel) Delete() error {
	if err := CoreDB().Transaction(channel.DeleteTx); err != nil {
		return err
	}
	ClearChannelRouteHealthCache(channel.Id)
	return nil
}

func (channel *Channel) DeleteTx(tx *gorm.DB) error {
	if err := tx.Model(&Channel{}).Where("id = ?", channel.Id).Update("status", common.ChannelStatusManuallyDisabled).Error; err != nil {
		return err
	}
	if err := tx.Delete(channel).Error; err != nil {
		return err
	}
	if err := tx.Where("channel_id = ?", channel.Id).Delete(&Ability{}).Error; err != nil {
		return err
	}
	return deleteRouteHealthStatesTx(tx, []int{channel.Id})
}

var channelStatusLock sync.Mutex

// channelPollingLocks stores locks for each channel.id to ensure thread-safe polling
var channelPollingLocks sync.Map

// GetChannelPollingLock returns or creates a mutex for the given channel ID
func GetChannelPollingLock(channelId int) *sync.Mutex {
	if lock, exists := channelPollingLocks.Load(channelId); exists {
		return lock.(*sync.Mutex)
	}
	// Create new lock for this channel
	newLock := &sync.Mutex{}
	actual, _ := channelPollingLocks.LoadOrStore(channelId, newLock)
	return actual.(*sync.Mutex)
}

func handlerMultiKeyUpdate(channel *Channel, usingKey string, status int, reason string) {
	keys := channel.GetKeys()
	if len(keys) == 0 {
		channel.Status = status
	} else {
		var keyIndex int
		for i, key := range keys {
			if key == usingKey {
				keyIndex = i
				break
			}
		}
		if channel.ChannelInfo.MultiKeyStatusList == nil {
			channel.ChannelInfo.MultiKeyStatusList = make(map[int]int)
		}
		if status == common.ChannelStatusEnabled {
			delete(channel.ChannelInfo.MultiKeyStatusList, keyIndex)
		} else {
			channel.ChannelInfo.MultiKeyStatusList[keyIndex] = status
			if channel.ChannelInfo.MultiKeyDisabledReason == nil {
				channel.ChannelInfo.MultiKeyDisabledReason = make(map[int]string)
			}
			if channel.ChannelInfo.MultiKeyDisabledTime == nil {
				channel.ChannelInfo.MultiKeyDisabledTime = make(map[int]int64)
			}
			channel.ChannelInfo.MultiKeyDisabledReason[keyIndex] = reason
			channel.ChannelInfo.MultiKeyDisabledTime[keyIndex] = common.GetTimestamp()
		}
		if len(channel.ChannelInfo.MultiKeyStatusList) >= channel.ChannelInfo.MultiKeySize {
			channel.Status = common.ChannelStatusAutoDisabled
		}
	}
}

func UpdateChannelStatus(channelId int, usingKey string, status int, reason string, audits ...func(*gorm.DB) error) bool {
	if common.MemoryCacheEnabled {
		channelStatusLock.Lock()
		defer channelStatusLock.Unlock()
	}
	var channel *Channel
	changed := false
	err := CoreDB().Transaction(func(tx *gorm.DB) error {
		var err error
		channel, err = LockChannelTx(tx, channelId)
		if err != nil {
			return err
		}
		if channel.Status == status {
			return nil
		}
		previousStatus := channel.Status
		if channel.ChannelInfo.IsMultiKey {
			handlerMultiKeyUpdate(channel, usingKey, status, reason)
		} else {
			channel.Status = status
		}
		if err := tx.Model(channel).Select("status", "channel_info").Updates(channel).Error; err != nil {
			return err
		}
		if previousStatus != channel.Status {
			if err := tx.Model(&Ability{}).Where("channel_id = ?", channelId).
				Update("enabled", channel.Status == common.ChannelStatusEnabled).Error; err != nil {
				return err
			}
		}
		for _, audit := range audits {
			if err := audit(tx); err != nil {
				return err
			}
		}
		changed = true
		return nil
	})
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to update channel status: channel_id=%d, status=%d, error=%v", channelId, status, err))
		return false
	}
	if changed && common.MemoryCacheEnabled {
		if cached, _ := CacheGetChannel(channelId); cached != nil && channel.ChannelInfo.IsMultiKey {
			lock := GetChannelPollingLock(channelId)
			lock.Lock()
			handlerMultiKeyUpdate(cached, usingKey, status, reason)
			lock.Unlock()
		} else {
			CacheUpdateChannelStatus(channelId, channel.Status)
		}
	}
	return changed
}

func UpdateWholeChannelStatusTx(tx *gorm.DB, channel *Channel, status int) error {
	channel.Status = status
	if err := tx.Model(&Channel{}).Where("id = ?", channel.Id).Update("status", status).Error; err != nil {
		return err
	}
	return tx.Model(&Ability{}).Where("channel_id = ?", channel.Id).
		Select("enabled").Update("enabled", status == common.ChannelStatusEnabled).Error
}

func (channel *Channel) ValidateSettings() error {
	if channel.OtherSettings != "" {
		var other dto.ChannelOtherSettings
		if err := common.Unmarshal([]byte(channel.OtherSettings), &other); err != nil {
			return types.WrapErr(err, types.ErrorCodeChannelSettingsInvalid, types.D{"field": "settings"})
		}
		if err := other.ValidateClaudeCompatibility(); err != nil {
			field := "claude_omit_unused_system_beta_models"
			var configErr *dto.ClaudeCompatibilityConfigError
			if errors.As(err, &configErr) {
				field = configErr.Field
			}
			return types.WrapErr(err, types.ErrorCodeChannelSettingsInvalid, types.D{"field": field})
		}
		if other.QuotaPacing != nil {
			if err := other.QuotaPacing.Validate(); err != nil {
				return types.WrapErr(err, types.ErrorCodeChannelSettingsInvalid, types.D{"field": "quota_pacing"})
			}
		}
		if err := other.ValidateStreamSettings(); err != nil {
			return types.WrapErr(err, types.ErrorCodeChannelSettingsInvalid, types.D{"field": "first_event_timeout_seconds"})
		}
	}
	channelParams := &dto.ChannelSettings{}
	if channel.Setting != nil && *channel.Setting != "" {
		err := common.Unmarshal([]byte(*channel.Setting), channelParams)
		if err != nil {
			return types.WrapErr(err, types.ErrorCodeChannelSettingsInvalid, types.D{"field": "setting"})
		}
	}
	if err := channelParams.ValidateDecisionSettings(); err != nil {
		return types.WrapErr(err, types.ErrorCodeChannelSettingsInvalid, types.D{"field": "setting"})
	}
	return nil
}

// ReadRoutingSettings parses a snapshot without repairing the row. A preview,
// background sample or capacity check must never save a partial Channel.
func (channel *Channel) ReadRoutingSettings() (dto.ChannelSettings, dto.ChannelOtherSettings, error) {
	var s dto.ChannelSettings
	var other dto.ChannelOtherSettings
	if channel.Setting != nil && *channel.Setting != "" {
		if err := common.Unmarshal([]byte(*channel.Setting), &s); err != nil {
			return s, other, err
		}
	}
	if channel.OtherSettings != "" {
		if err := common.UnmarshalJsonStr(channel.OtherSettings, &other); err != nil {
			return s, other, err
		}
	}
	return s, other, nil
}

func (channel *Channel) GetSetting() dto.ChannelSettings {
	setting := dto.ChannelSettings{}
	if channel.Setting != nil && *channel.Setting != "" {
		err := common.Unmarshal([]byte(*channel.Setting), &setting)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal setting: channel_id=%d, error=%v", channel.Id, err))
			channel.Setting = nil // 清空设置以避免后续错误
			_ = channel.Save()    // 保存修改
		}
	}
	return setting
}

func (channel *Channel) SetSetting(setting dto.ChannelSettings) {
	settingBytes, err := common.Marshal(setting)
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to marshal setting: channel_id=%d, error=%v", channel.Id, err))
		return
	}
	channel.Setting = common.GetPointer[string](string(settingBytes))
}

func (channel *Channel) GetOtherSettings() dto.ChannelOtherSettings {
	setting := dto.ChannelOtherSettings{}
	if channel.OtherSettings != "" {
		err := common.UnmarshalJsonStr(channel.OtherSettings, &setting)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal setting: channel_id=%d, error=%v", channel.Id, err))
			channel.OtherSettings = "{}" // 清空设置以避免后续错误
			_ = channel.Save()           // 保存修改
		}
	}
	return setting
}

func (channel *Channel) SetOtherSettings(setting dto.ChannelOtherSettings) {
	settingBytes, err := common.Marshal(setting)
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to marshal setting: channel_id=%d, error=%v", channel.Id, err))
		return
	}
	channel.OtherSettings = string(settingBytes)
}

// GetCapabilities returns the channel's structured capability declaration,
// or nil if the operator hasn't filled one in. The composite router
// consumes the result to do capability-based candidate filtering. nil is
// the legacy default and intentionally means "assume fully capable" —
// every channel that existed before this field was added returns nil,
// preserving previous routing behaviour.
//
// Today this re-parses OtherSettings on every call; the cost is bounded
// by the size of the JSON blob (a few hundred bytes) and the call rate
// equals (# candidates × # routed requests). If router profiling later
// shows this is hot, the natural place to cache is the channel cache
// (internal/model/channel_cache.go) which already holds a *Channel
// reference per id — populate a cachedCapabilities field there.
func (channel *Channel) GetCapabilities() *dto.ChannelCapabilities {
	settings := channel.GetOtherSettings()
	return settings.GetCapabilities()
}

func (channel *Channel) GetParamOverride() map[string]interface{} {
	paramOverride := make(map[string]interface{})
	if channel.ParamOverride != nil && *channel.ParamOverride != "" {
		err := common.Unmarshal([]byte(*channel.ParamOverride), &paramOverride)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal param override: channel_id=%d, error=%v", channel.Id, err))
		}
	}
	return paramOverride
}

func (channel *Channel) GetHeaderOverride() map[string]interface{} {
	headerOverride := make(map[string]interface{})
	if channel.HeaderOverride != nil && *channel.HeaderOverride != "" {
		err := common.Unmarshal([]byte(*channel.HeaderOverride), &headerOverride)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal header override: channel_id=%d, error=%v", channel.Id, err))
		}
	}
	return headerOverride
}

func (channel *Channel) GetStatusCodeMapping() string {
	if channel.StatusCodeMapping == nil {
		return ""
	}
	return *channel.StatusCodeMapping
}
