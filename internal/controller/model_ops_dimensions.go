package controller

import (
	"strings"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/httperr"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/setting"
	"github.com/lazu-ai/lazu/internal/types"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// 档位 (lanes) are managed from the 来源 page's 线路 dialog. They are stored
// as an option rather than a table: a handful of entries read on every request
// and cached in memory.

func laneView(lane setting.ChannelLane) gin.H {
	sources, _ := model.CountChannelsInLane(lane.Slug)
	priced, _ := model.CountPricedModelsInLane(lane.Slug)
	following, fixed, _ := model.CountSellPriceModesInLane(lane.Slug)
	return gin.H{
		"slug":         lane.Slug,
		"name":         lane.Name,
		"note":         lane.Note,
		"color":        lane.Color,
		"enabled":      lane.Enabled,
		"builtin":      lane.Builtin,
		"ever_enabled": lane.EverEnabled,
		"sort":         lane.Sort,
		"sources":      sources,
		"priced":       priced,
		"price_ratio":  setting.LanePriceRatio(lane.Slug),
		"following":    following,
		"fixed":        fixed,
	}
}

func GetChannelLanes(c *gin.Context) {
	lanes := setting.AllChannelLanes()
	items := make([]gin.H, 0, len(lanes))
	for _, lane := range lanes {
		items = append(items, laneView(lane))
	}
	common.ApiSuccess(c, gin.H{"items": items})
}

type channelLanePayload struct {
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	Note    string `json:"note"`
	Color   string `json:"color"`
	Sort    int    `json:"sort"`
	Enabled *bool  `json:"enabled"`
	// PriceRatio is the lane's default price, percent of the official price.
	PriceRatio float64 `json:"price_ratio"`
}

func SaveChannelLane(c *gin.Context) {
	var payload channelLanePayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		httperr.Invalid(c, "body")
		return
	}
	if slug := strings.TrimSpace(c.Param("slug")); slug != "" {
		payload.Slug = slug
	}
	lane := setting.ChannelLane{
		Slug: payload.Slug, Name: payload.Name, Note: payload.Note,
		Color: payload.Color, Sort: payload.Sort, PriceRatio: payload.PriceRatio,
	}
	var saved setting.ChannelLane
	err := model.EditChannelLanes(func(tx *gorm.DB, lanes *setting.ChannelLaneRegistry) error {
		before, _ := lanes.BySlug(lane.Slug)
		var err error
		saved, err = lanes.Upsert(lane)
		if err != nil {
			return err
		}
		ratio := saved.PriceRatio
		if ratio <= 0 {
			ratio = 100
		}
		// Also recheck an unchanged ratio: rows left behind by the old two-step
		// save can be repaired by resubmitting the same lane settings.
		changes, err := model.RecomputeFollowingSellPricesTx(tx, nil, []string{saved.Slug}, ratio)
		if err != nil {
			return err
		}
		if err := model.WriteAdminAuditLogTx(tx, c, "model_ops.lane.save", "channel_lane", saved.Slug, saved.Name, before, saved); err != nil {
			return err
		}
		if len(changes) > 0 {
			return model.WriteAdminAuditLogTx(tx, c, "model_ops.lane.reprice", "channel_lane", saved.Slug, saved.Name,
				gin.H{"price_ratio": before.PriceRatio}, gin.H{"price_ratio": ratio, "changed": len(changes)})
		}
		return nil
	})
	if err != nil {
		httperr.Write(c, err)
		return
	}
	if err := model.RefreshPricingSnapshot(); err != nil {
		httperr.Write(c, err)
		return
	}
	refreshModelMarketplaceCaches()
	InvalidateModelDiscoveryCache()
	common.ApiSuccess(c, laneView(saved))
}

type laneEnabledPayload struct {
	Enabled bool `json:"enabled"`
}

func SetChannelLaneEnabled(c *gin.Context) {
	var payload laneEnabledPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		httperr.Invalid(c, "body")
		return
	}
	slug := strings.TrimSpace(c.Param("slug"))
	var lane setting.ChannelLane
	err := model.EditChannelLanes(func(tx *gorm.DB, lanes *setting.ChannelLaneRegistry) error {
		before, ok := lanes.BySlug(slug)
		if !ok {
			return types.Err(types.ErrorCodeLaneNotFound, types.D{"lane": slug})
		}
		if payload.Enabled {
			sources, err := model.CountChannelsInLaneTx(tx, slug)
			if err != nil {
				return err
			}
			if sources == 0 {
				return types.Err(types.ErrorCodeLaneHasNoSources, types.D{"lane": before.Slug})
			}
		}
		var err error
		lane, err = lanes.SetEnabled(slug, payload.Enabled)
		if err != nil {
			return err
		}
		action := "model_ops.lane.disable"
		if payload.Enabled {
			action = "model_ops.lane.enable"
		}
		return model.WriteAdminAuditLogTx(tx, c, action, "channel_lane", lane.Slug, lane.Name, before, lane)
	})
	if err != nil {
		httperr.Write(c, err)
		return
	}
	common.ApiSuccess(c, laneView(lane))
}

func DeleteChannelLane(c *gin.Context) {
	slug := setting.NormalizeLaneSlug(c.Param("slug"))
	err := model.EditChannelLanes(func(tx *gorm.DB, lanes *setting.ChannelLaneRegistry) error {
		before, ok := lanes.BySlug(slug)
		if !ok {
			return types.Err(types.ErrorCodeLaneNotFound, types.D{"lane": slug})
		}
		referenced, err := model.ChannelLaneHasReferencesTx(tx, slug)
		if err != nil {
			return err
		}
		if referenced {
			return types.Err(types.ErrorCodeLaneInUse, types.D{"lane": slug})
		}
		if err := lanes.Delete(slug); err != nil {
			return err
		}
		return model.WriteAdminAuditLogTx(tx, c, "model_ops.lane.delete", "channel_lane", slug, before.Name, before, nil)
	})
	if err != nil {
		httperr.Write(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"slug": slug})
}
