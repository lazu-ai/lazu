package controller

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/httperr"
	"github.com/lazu-ai/lazu/internal/model"

	"github.com/gin-gonic/gin"
)

// logFailure answers a log, usage or report route.
func logFailure(c *gin.Context, err error) {
	writeDomainFailure(c, err, "")
}

func GetAllLogs(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	logType, _ := strconv.Atoi(c.Query("type"))
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	username := c.Query("username")
	userID, _ := strconv.Atoi(c.Query("user_id"))
	tokenName := c.Query("token_name")
	modelName := c.Query("model_name")
	pattern := logMatchFromQuery(c)
	channel := logChannelParam(c, &pattern)
	group := c.Query("group")
	match, err := model.ResolveAdminLogMatchContext(c.Request.Context(), pattern, startTimestamp, endTimestamp)
	if err != nil {
		logFailure(c, err)
		return
	}
	logs, total, atLeast, err := model.GetAllLogs(logType, startTimestamp, endTimestamp, modelName, username, userID, tokenName, pageInfo.GetStartIdx(), pageInfo.GetPageSize(), channel, group, match)
	if err != nil {
		logFailure(c, err)
		return
	}
	// Only the administrator endpoint may expose internal identifiers.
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
	filter, err := resolvedProjectLogFilter(c, access)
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

func SearchAllLogs(c *gin.Context) {
	keyword := c.Query("keyword")
	logs, err := model.SearchAllLogs(keyword)
	if err != nil {
		logFailure(c, err)
		return
	}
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
	start, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	end, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	userID, _ := strconv.Atoi(c.Query("user_id"))
	pattern := logMatchFromQuery(c)
	channel := logChannelParam(c, &pattern)
	match, err := model.ResolveAdminLogMatchContext(c.Request.Context(), pattern, start, end)
	if err != nil {
		logFailure(c, err)
		return
	}
	stat, err := model.AdminLogsRangeStatContext(c.Request.Context(), model.AdminLogFilter{Start: start, End: end, ModelName: c.Query("model_name"), Username: c.Query("username"),
		TokenName: c.Query("token_name"), Group: c.Query("group"), UserID: userID, Channel: channel, Match: match})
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
	filter, err := resolvedProjectLogFilter(c, access)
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
func resolvedProjectLogFilter(c *gin.Context, access model.ProjectLogAccess) (model.ProjectLogFilter, error) {
	filter := projectLogFilter(c)
	match, err := model.ResolveProjectLogMatchContext(c.Request.Context(), access, filter, logMatchFromQuery(c))
	filter.Match = match
	return filter, err
}

// GetLogFacets lists the users, models, Keys and channels with traffic in
// the window, for the platform log's search suggestions.
func GetLogFacets(c *gin.Context) {
	start, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	end, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	facets, err := model.AdminLogFacetsContext(c.Request.Context(), start, end)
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
	facets, err := model.ProjectLogFacetsContext(c.Request.Context(), access, projectLogFilter(c))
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
