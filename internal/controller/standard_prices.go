package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/httperr"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/types"
	"gorm.io/gorm"
)

func PricePlanCosts(c *gin.Context) {
	costs, err := model.PricePlanCosts()
	if err != nil {
		httperr.Write(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": costs})
}

func standardLane(c *gin.Context) string {
	lane := c.Param("lane")
	if lane != model.ChannelLaneStable && lane != model.ChannelLaneAgent {
		httperr.Code(c, types.ErrorCodeLaneNotFound, types.D{"lane": lane})
		return ""
	}
	return lane
}

func GetStandardPrices(c *gin.Context) {
	lane := standardLane(c)
	if lane == "" {
		return
	}
	prices, err := model.GetStandardPrices(lane)
	if err != nil {
		httperr.Write(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": prices})
}

func SaveStandardPrices(c *gin.Context) {
	lane := standardLane(c)
	if lane == "" {
		return
	}
	var rules model.StandardPriceRules
	if err := c.ShouldBindJSON(&rules); err != nil || rules.RatioPct == nil || rules.Exceptions == nil || rules.Peaks == nil {
		httperr.Invalid(c, "body")
		return
	}
	prices, err := model.SaveStandardPrices(lane, rules, func(tx *gorm.DB, name string, before, after model.StandardPrices) error {
		return model.WriteAdminAuditLogTx(tx, c, "model_ops.lane.save", "channel_lane", lane, name, before, after)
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
	c.JSON(http.StatusOK, gin.H{"success": true, "data": prices})
}
