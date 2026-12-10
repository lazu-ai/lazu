package controller

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
)

func parseAuditLogQuery(c *gin.Context) model.AuditLogListQuery {
	pageInfo := common.GetPageQuery(c)
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	return model.AuditLogListQuery{
		Category:       c.Query("category"),
		TargetType:     c.Query("target_type"),
		Actor:          c.Query("actor"),
		Status:         c.Query("status"),
		Keyword:        c.Query("q"),
		StartTimestamp: startTimestamp,
		EndTimestamp:   endTimestamp,
		Page:           pageInfo.GetPage(),
		PageSize:       pageInfo.GetPageSize(),
	}
}

func AdminListAuditLogs(c *gin.Context) {
	result, err := model.ListAuditLogs(c.Request.Context(), parseAuditLogQuery(c))
	if err != nil {
		logFailure(c, err)
		return
	}
	common.ApiSuccess(c, result)
}

func AdminExportAuditLogs(c *gin.Context) {
	const limit = 10000
	items, truncated, err := model.ExportAuditLogs(c.Request.Context(), parseAuditLogQuery(c), limit)
	if err != nil {
		logFailure(c, err)
		return
	}
	payload, err := model.BuildAuditLogsCSV(items)
	if err != nil {
		logFailure(c, err)
		return
	}
	filename := fmt.Sprintf("lazu-audit-logs-%s.csv", time.Now().UTC().Format("20060102-150405"))
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	if truncated {
		c.Header("X-Lazu-Export-Limit", strconv.Itoa(limit))
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/csv; charset=utf-8", payload)
}
