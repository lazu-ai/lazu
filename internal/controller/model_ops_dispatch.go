package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/httperr"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Both snapshots live in the existing, private options store. A rollback is
// a new revision validated against today's channels, never a version rewind.
const previousDispatchOption = setting.DispatchOption + "Previous"

type dispatchPreview struct {
	Preferred []string          `json:"preferred"`
	Backups   []string          `json:"backups"`
	Inactive  []string          `json:"inactive"`
	Reasons   map[string]string `json:"reasons,omitempty"`
}

func GetChannelDispatch(c *gin.Context) {
	cfg := setting.CurrentDispatch()
	if cfg.Unavailable() {
		httperr.Write(c, settingFormatInvalid(setting.DispatchOption, errors.New("no valid dispatch snapshot")))
		return
	}
	if cfg == nil {
		cfg = &setting.DispatchConfig{}
	}
	if c.Query("summary") == "lanes" {
		counts := map[string]int{}
		for _, b := range cfg.Bindings {
			if b.Mode != "off" {
				counts[b.Lane]++
			}
		}
		common.ApiSuccess(c, counts)
		return
	}
	var previous model.Option
	result := model.CoreDB().WithContext(c.Request.Context()).Where("key = ?", previousDispatchOption).Limit(1).Find(&previous)
	if result.Error != nil {
		httperr.Write(c, result.Error)
		return
	}
	var last *setting.DispatchConfig
	if previous.Value != "" {
		if err := json.Unmarshal([]byte(previous.Value), &last); err != nil {
			httperr.Write(c, err)
			return
		}
	}
	common.ApiSuccess(c, gin.H{"config": cfg, "previous": last, "runtime": service.DispatchReportFor(c.Request.Context(), cfg)})
}

func dispatchPreviewFor(db *gorm.DB, cfg *setting.DispatchConfig) ([]dispatchPreview, error) {
	ids := make([]string, 0)
	for _, pool := range cfg.Pools {
		ids = append(ids, pool.Channels...)
	}
	for _, policy := range cfg.Policies {
		ids = append(ids, policy.Backups...)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) > 1024 {
		return nil, errors.New("too many channel references")
	}
	rows := make([]model.Channel, 0)
	// Indexed, bounded by the submitted IDs. Never return keys, URLs or settings.
	if len(ids) > 0 {
		if err := db.Select("id", "public_id", "status", "group", "setting", "source_type", "base_url", "type", "settings", "model_mapping", "param_override").Where("public_id IN ?", ids).Find(&rows).Error; err != nil {
			return nil, err
		}
	}
	byID := make(map[string]*model.Channel, len(rows))
	internal := make([]int, 0, len(rows))
	for i := range rows {
		byID[rows[i].PublicID] = &rows[i]
		internal = append(internal, rows[i].Id)
	}
	for _, p := range cfg.Pools {
		var source string
		var shared [3]int
		for _, id := range p.Channels {
			ch := byID[id]
			if ch == nil {
				return nil, errors.New("unknown pool member")
			}
			settings, other, err := ch.ReadRoutingSettings()
			if err != nil || strings.TrimSpace(settings.SharedLimitGroup) != p.Name {
				return nil, errors.New("unknown pool member or group mismatch")
			}
			for i, n := range []int{settings.SharedMaxInFlight, settings.SharedMaxRPM, settings.SharedMaxRPS} {
				if n > 0 && shared[i] > 0 && n != shared[i] {
					return nil, errors.New("conflicting shared hard limits")
				}
				if n > 0 {
					shared[i] = n
				}
			}
			if p.RequireFresh && ch.Status == common.ChannelStatusEnabled && other.QuotaPacing != nil && other.QuotaPacing.Enabled {
				q := other.QuotaPacing.WithDefaults()
				if q.Source != dto.QuotaSourceStatusURL || !q.SyncUpstreamLimits || q.Validate() != nil || source != "" && source != q.StatusURL {
					return nil, errors.New("inconsistent capacity source")
				}
				if !p.Drain && cfg.ActivePool(p.Name) != nil && !service.DispatchPollFits(q.PollIntervalSeconds) {
					return nil, errors.New("capacity poll must finish before the fresh reading expires")
				}
				source = q.StatusURL
			}
		}
		if p.RequireFresh && !p.Drain && cfg.ActivePool(p.Name) != nil && source == "" {
			return nil, errors.New("missing synchronized capacity source")
		}
	}
	// Check the whole set, including two purportedly independent backups
	// and two different pool names backed by the same origin.
	for _, policy := range cfg.Policies {
		origins := make(map[string]string)
		groups := make(map[string]bool)
		for _, name := range policy.Preferred {
			for _, id := range cfg.Pool(name).Channels {
				origin := byID[id].DispatchOrigin()
				if len(policy.Preferred)+len(policy.Backups) > 1 && (origin == "" || origins[origin] != "" && origins[origin] != name) {
					return nil, errors.New("preferred pools need independent origins")
				}
				origins[origin] = name
			}
		}
		for _, id := range policy.Backups {
			ch := byID[id]
			if ch == nil {
				return nil, errors.New("unknown backup")
			}
			settings, _, err := ch.ReadRoutingSettings()
			group := strings.TrimSpace(settings.SharedLimitGroup)
			origin := ch.DispatchOrigin()
			if err != nil || origin == "" || origins[origin] != "" || cfg.Pool(group) != nil || groups[group] {
				return nil, errors.New("backup shares a pool or origin")
			}
			origins[origin] = id
			if group != "" {
				groups[group] = true
			}
		}
	}
	previews := make([]dispatchPreview, len(cfg.Bindings))
	var names, lanes, defaults []string
	for _, b := range cfg.Bindings {
		if !setting.IsLaneKnown(b.Lane) {
			return nil, errors.New("unknown lane")
		}
		if b.Mode == "off" {
			continue
		}
		lanes = append(lanes, b.Lane)
		if b.Model != "*" {
			names = append(names, b.Model)
		} else {
			defaults = append(defaults, b.Lane)
		}
	}
	slices.Sort(lanes)
	lanes = slices.Compact(lanes)
	slices.Sort(names)
	names = slices.Compact(names)
	type route struct {
		channel     int
		lane, model string
	}
	ready := make(map[route]bool)
	if len(internal) > 0 && len(lanes) > 0 {
		var rows []model.Ability
		query := db.Select("channel_id", "model", "group").Where("channel_id IN ? AND enabled = ? AND weight > 0 AND role IN ?", internal, true, []string{model.AbilityRolePrimary, model.AbilityRoleBackup})
		if len(defaults) == 0 {
			query = query.Where(`"group" IN ? AND model IN ?`, lanes, names)
		} else {
			query = query.Where(`("group" IN ? AND model IN ?) OR "group" IN ?`, lanes, names, defaults)
		}
		if err := query.Limit(32769).Find(&rows).Error; err != nil {
			return nil, err
		}
		if len(rows) > 32768 {
			return nil, errors.New("too many candidate routes")
		}
		for _, row := range rows {
			ready[route{row.ChannelId, row.Group, row.Model}] = true
			if slices.Contains(defaults, row.Group) {
				ready[route{row.ChannelId, row.Group, "*"}] = true
			}
		}
	}
	for i, b := range cfg.Bindings {
		preview := &previews[i]
		preview.Preferred, preview.Backups, preview.Inactive = []string{}, []string{}, []string{}
		if b.Mode == "off" {
			continue
		}
		rule := cfg.Resolve(b.Lane, b.Model, 1, "")
		if rule == nil {
			return nil, errors.New("unknown dispatch policy")
		}
		add := func(id string, preferred bool) error {
			ch := byID[id]
			if !slices.Contains(ch.GetGroups(), b.Lane) {
				return nil
			}
			if b.Lane == model.ChannelLaneAgent && ch.GetSourceType() != model.ChannelSourceAccountPool {
				return errors.New("restricted lane requires a pool member")
			}
			reason := ""
			switch {
			case ch.Status != common.ChannelStatusEnabled:
				reason = "disabled"
			case !ready[route{ch.Id, b.Lane, b.Model}]:
				reason = "unavailable"
			case !ch.DispatchCompatible(b.Model):
				reason = "incompatible"
			}
			if reason != "" {
				if preview.Reasons == nil {
					preview.Reasons = make(map[string]string)
				}
				preview.Inactive = append(preview.Inactive, id)
				preview.Reasons[id] = reason
			} else if preferred {
				preview.Preferred = append(preview.Preferred, id)
			} else {
				preview.Backups = append(preview.Backups, id)
			}
			return nil
		}
		for _, name := range rule.Policy.Preferred {
			for _, id := range cfg.Pool(name).Channels {
				if err := add(id, true); err != nil {
					return nil, err
				}
			}
		}
		for _, id := range rule.Policy.Backups {
			if err := add(id, false); err != nil {
				return nil, err
			}
		}
	}
	return previews, nil
}

var errDispatchConflict = errors.New("dispatch revision changed")

func SaveChannelDispatch(c *gin.Context) {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10))
	if err != nil {
		httperr.Invalid(c, "config")
		return
	}
	cfg, err := setting.ParseDispatchConfig(string(raw))
	if err != nil {
		httperr.Write(c, settingFormatInvalid(setting.DispatchOption, err))
		return
	}
	preview, err := dispatchPreviewFor(model.CoreDB().WithContext(c.Request.Context()), cfg)
	if err != nil {
		httperr.Write(c, settingFormatInvalid(setting.DispatchOption, err))
		return
	}
	if c.Request.Method == http.MethodPost {
		common.ApiSuccess(c, preview)
		return
	}
	for i, route := range preview {
		if cfg.Bindings[i].Mode == "active" && len(route.Preferred)+len(route.Backups) == 0 {
			httperr.Invalid(c, fmt.Sprintf("bindings[%d]", i))
			return
		}
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		httperr.Write(c, err)
		return
	}
	value := string(encoded)
	err = model.UpdateOption(setting.DispatchOption, value, func(tx *gorm.DB, before string) error {
		var old setting.DispatchConfig
		if before != "" {
			if err := json.Unmarshal([]byte(before), &old); err != nil {
				return err
			}
		}
		if cfg.Revision != old.Revision+1 {
			return errDispatchConflict
		}
		if before == "" {
			before = `{"revision":0,"pools":[],"policies":[],"bindings":[]}`
		}
		previous := model.Option{Key: previousDispatchOption, Value: before}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}}, DoUpdates: clause.AssignmentColumns([]string{"value"})}).Create(&previous).Error; err != nil {
			return err
		}
		return model.WriteAdminAuditLogTx(tx, c, "settings.update", "option", setting.DispatchOption, setting.DispatchOption,
			gin.H{setting.DispatchOption: before}, gin.H{setting.DispatchOption: value})
	})
	if errors.Is(err, errDispatchConflict) {
		httperr.Invalid(c, "revision")
		return
	}
	if err != nil {
		httperr.Write(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"revision": cfg.Revision, "updated_at": time.Now().Unix()})
}
