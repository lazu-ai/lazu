package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"github.com/lazu-ai/lazu/internal/capture"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/httperr"
	"github.com/lazu-ai/lazu/internal/model"

	"github.com/gin-gonic/gin"
)

// logFailure answers a log, usage or report route.
func logFailure(c *gin.Context, err error) {
	writeDomainFailure(c, err, "")
}

func logKind(c *gin.Context) int {
	switch c.Query("status") {
	case "failed":
		return model.LogTypeError
	case "success":
		return model.LogTypeConsume
	}
	kind, _ := strconv.Atoi(c.Query("type"))
	return kind
}

func resolvedAdminLogFilter(c *gin.Context, analytics bool) (model.AdminLogFilter, error) {
	start, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	end, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	if analytics && start == 0 && end == 0 {
		window := model.DashboardUsageWindowFor(start, end)
		start, end = window.StartTimestamp, window.EndTimestamp
	}
	userID, _ := strconv.Atoi(c.Query("user_id"))
	pattern := logMatchFromQuery(c)
	channel := logChannelParam(c, &pattern)
	match, err := model.ResolveAdminLogMatchContext(c.Request.Context(), pattern, start, end)
	return model.AdminLogFilter{Start: start, End: end, Type: logKind(c), Client: c.Query("client"), ModelName: c.Query("model_name"), Username: c.Query("username"), TokenName: c.Query("token_name"), Group: c.Query("group"), UserID: userID, Channel: channel, Match: match}, err
}

func GetAllLogs(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	filter, err := resolvedAdminLogFilter(c, false)
	if err != nil {
		logFailure(c, err)
		return
	}
	logs, total, atLeast, err := model.GetAllLogs(filter, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		logFailure(c, err)
		return
	}
	labelUnnamedErrorRows(logs)
	pageInfo.SetTotal(int(total))
	pageInfo.TotalAtLeast = atLeast
	pageInfo.SetItems(logs)
	common.ApiSuccess(c, pageInfo)
	return
}

func GetUserLogs(c *gin.Context) {
	access, ok := projectLogAccess(c)
	if !ok {
		return
	}
	page := common.GetPageQuery(c)
	filter, err := resolvedProjectLogFilter(c, access, false)
	if err != nil {
		logFailure(c, err)
		return
	}
	logs, total, atLeast, err := model.ListProjectLogsCappedContext(c.Request.Context(), access, filter, page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		logFailure(c, err)
		return
	}
	items, err := model.ProjectLogViews(access.Project, logs)
	if err != nil {
		logFailure(c, err)
		return
	}
	page.SetTotal(int(total))
	page.TotalAtLeast = atLeast
	page.SetItems(items)
	common.ApiSuccess(c, page)
}

// labelUnnamedErrorRows names a failed request's user and Key by number when
// it was refused before either was resolved. Only the administrator
// endpoints may expose internal identifiers.
func labelUnnamedErrorRows(logs []*model.Log) {
	for _, row := range logs {
		if row.Type != model.LogTypeError {
			continue
		}
		if row.Username == "" && row.UserId > 0 {
			row.Username = "#" + strconv.Itoa(row.UserId)
		}
		if row.TokenName == "" && row.TokenId > 0 {
			row.TokenName = "#" + strconv.Itoa(row.TokenId)
		}
	}
}

func SearchAllLogs(c *gin.Context) {
	keyword := c.Query("keyword")
	logs, err := model.SearchAllLogs(keyword)
	if err != nil {
		logFailure(c, err)
		return
	}
	labelUnnamedErrorRows(logs)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    logs,
	})
	return
}

func SearchUserLogs(c *gin.Context) {
	access, ok := projectLogAccess(c)
	if !ok {
		return
	}
	logs, err := model.SearchProjectLogs(c.Request.Context(), access, projectLogFilter(c))
	if err != nil {
		logFailure(c, err)
		return
	}
	items, err := model.ProjectLogViews(access.Project, logs)
	if err != nil {
		logFailure(c, err)
		return
	}
	common.ApiSuccess(c, items)
}

func GetLogsStat(c *gin.Context) {
	filter, err := resolvedAdminLogFilter(c, true)
	if err != nil {
		logFailure(c, err)
		return
	}
	stat, err := model.AdminLogsRangeStatContext(c.Request.Context(), filter)
	if err != nil {
		logFailure(c, err)
		return
	}
	common.ApiSuccess(c, stat)
}

func GetLogsSelfStat(c *gin.Context) {
	access, ok := projectLogAccess(c)
	if !ok {
		return
	}
	filter, err := resolvedProjectLogFilter(c, access, true)
	if err != nil {
		logFailure(c, err)
		return
	}
	stat, err := model.ProjectLogsRangeStatContext(c.Request.Context(), access, filter)
	if err != nil {
		logFailure(c, err)
		return
	}
	common.ApiSuccess(c, stat)
}

// logMatchFromQuery reads the search box's typed patterns: q matches any of
// user, model, Key and channel; the others one dimension each.
func logMatchFromQuery(c *gin.Context) model.LogMatch {
	return model.LogMatch{
		Any:     c.Query("q"),
		User:    c.Query("user_match"),
		Model:   c.Query("model_match"),
		Key:     c.Query("token_match"),
		Channel: c.Query("channel_match"),
	}
}

// logChannelParam reads channel as an id ("47" or "#47"). Anything else is a
// pattern for the channel's name, not a filter to drop.
func logChannelParam(c *gin.Context, pattern *model.LogMatch) int {
	raw := strings.TrimSpace(c.Query("channel"))
	if raw == "" {
		return 0
	}
	if id, err := strconv.Atoi(strings.TrimPrefix(raw, "#")); err == nil && id > 0 {
		return id
	}
	if pattern.Channel == "" {
		pattern.Channel = raw
	}
	return 0
}

// resolvedProjectLogFilter is projectLogFilter with its typed patterns
// resolved against the viewer's own models and Keys.
func resolvedProjectLogFilter(c *gin.Context, access model.ProjectLogAccess, analytics bool) (model.ProjectLogFilter, error) {
	filter := projectLogFilter(c)
	if analytics && filter.Start == 0 && filter.End == 0 {
		window := model.DashboardUsageWindowFor(filter.Start, filter.End)
		filter.Start, filter.End = window.StartTimestamp, window.EndTimestamp
	}
	match, err := model.ResolveProjectLogMatchContext(c.Request.Context(), access, filter, logMatchFromQuery(c))
	filter.Match = match
	return filter, err
}

// GetLogFacets lists the users, models, Keys and channels with traffic in
// the window, for the platform log's search suggestions.
func GetLogFacets(c *gin.Context) {
	filter, err := resolvedAdminLogFilter(c, true)
	if err != nil {
		logFailure(c, err)
		return
	}
	facets, err := model.AdminLogReport(filter).Facets(c.Request.Context())
	if err != nil {
		logFailure(c, err)
		return
	}
	common.ApiSuccess(c, facets)
}

// GetSelfLogFacets lists the models and Keys in the viewer's own log.
func GetSelfLogFacets(c *gin.Context) {
	access, ok := projectLogAccess(c)
	if !ok {
		return
	}
	filter, err := resolvedProjectLogFilter(c, access, true)
	if err != nil {
		logFailure(c, err)
		return
	}
	facets, err := model.ProjectLogReport(access, filter).Facets(c.Request.Context())
	if err != nil {
		logFailure(c, err)
		return
	}
	common.ApiSuccess(c, facets)
}

func DeleteHistoryLogs(c *gin.Context) {
	targetTimestamp, _ := strconv.ParseInt(c.Query("target_timestamp"), 10, 64)
	if targetTimestamp == 0 {
		httperr.Invalid(c, "target_timestamp")
		return
	}
	count, err := model.DeleteOldLog(c.Request.Context(), targetTimestamp, 100)
	if err != nil {
		logFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    count,
	})
	return
}

// AdminExchange never accepts a storage key or a principal from the caller.
// Metadata omits body content. Raw content requires its own audited
// POST and is always downloaded as an attachment with caching disabled.
func AdminExchange(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	if c.GetInt("role") != common.RoleRootUser {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	journal := capture.Current()
	if journal == nil {
		c.JSON(http.StatusOK, gin.H{"state": "disabled"})
		return
	}
	ctx := c.Request.Context()
	log, err := model.LookupCaptureOwner(ctx, c.Param("request_id"))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if c.Request.Method == http.MethodDelete {
			id := c.Param("request_id")
			if err := model.WriteAdminAuditLog(c, "capture.delete", "request", id, "", nil, map[string]any{"unindexed": true}); err != nil {
				writeInternalControlPlaneError(c, err)
				return
			}
			err = journal.DeleteUnindexed(ctx, id)
			if err == nil {
				c.Status(http.StatusNoContent)
				return
			}
			if !errors.Is(err, capture.ErrGone) && !errors.Is(err, capture.ErrInvalid) {
				c.AbortWithStatus(http.StatusServiceUnavailable)
				return
			}
		}
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if err != nil {
		writeInternalControlPlaneError(c, err)
		return
	}
	part, err := strconv.Atoi(c.DefaultQuery("part", "0"))
	if err != nil || part < 0 || part > 999999 {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	ref := capture.Ref{ID: log.RequestID, Started: log.CreatedAt, Project: log.ProjectID, Actor: log.UserId, Token: log.TokenId, Part: part}
	action := "inspect"
	index := -1
	switch c.Request.Method {
	case http.MethodDelete:
		action = "delete"
	case http.MethodPost:
		index, err = strconv.Atoi(c.Param("index"))
		if err != nil || index < 0 {
			c.AbortWithStatus(http.StatusBadRequest)
			return
		}
		action = "export"
	}
	if err := model.WriteAdminAuditLog(c, "capture."+action, "request", log.RequestID, "", nil, map[string]any{"project_id": log.ProjectID, "part": part, "index": index}); err != nil {
		writeInternalControlPlaneError(c, err)
		return
	}
	if action == "delete" {
		if err := journal.Delete(ctx, ref); err != nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		c.Status(http.StatusNoContent)
		return
	}
	manifest, err := journal.Inspect(ctx, ref)
	if err != nil {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	if action == "inspect" {
		var parts []int
		if part == 0 && c.Query("parts") == "1" {
			if parts, err = journal.Parts(ctx, ref); err != nil {
				c.AbortWithStatus(http.StatusServiceUnavailable)
				return
			}
		}
		c.JSON(http.StatusOK, gin.H{"version": manifest.Version, "dispatches": manifest.Dispatches, "state": manifest.State, "missing": manifest.Missing, "reason": manifest.Reason, "part": part, "parts": parts, "bodies": manifest.Bodies})
		return
	}
	if index >= len(manifest.Bodies) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	b := manifest.Bodies[index]
	if b.Representation == "media_metadata" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"capture-%d-%d.bin\"", part, index))
	c.Header("Content-Length", strconv.FormatInt(b.Bytes, 10))
	c.Header("X-Lazu-SHA256", b.Digest)
	if err := journal.ExportManifest(ctx, manifest, index, c.Writer); err != nil {
		common.IncrementOperationalCounter("capture.export_failed")
		if !c.Writer.Written() {
			c.Header("Content-Length", "")
			c.AbortWithStatus(http.StatusServiceUnavailable)
		}
	}
}
