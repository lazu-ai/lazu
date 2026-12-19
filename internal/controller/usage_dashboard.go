package controller

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/httperr"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/types"
)

func GetUserDashboardUsage(c *gin.Context) {
	role := resolveDashboardScopeRole(c.GetInt("role"), c.Query("scope"))
	serveUsageDashboard(c, c.Query("project_id") != "" || role < common.RoleRootUser)
}

func GetSelfDashboardUsage(c *gin.Context) {
	serveUsageDashboard(c, true)
}

func serveUsageDashboard(c *gin.Context, project bool) {
	ctx := c.Request.Context()
	view := c.Query("view")
	switch view {
	case "user", "users", "channel":
		if project {
			httperr.Code(c, types.ErrorCodeAccessDenied)
			return
		}
	case "", "model", "key", "client":
	default:
		httperr.Invalid(c, "view")
		return
	}
	var report model.LogReport
	var usage model.DashboardUsage
	var err error
	// Preserve the overview's additional economics and latency fields when
	// serving the full unfiltered dashboard. Singular reads never build it.
	overview := false
	if project {
		access, ok := projectLogAccess(c)
		if !ok {
			return
		}
		f, e := resolvedProjectLogFilter(c, access, true)
		if e != nil {
			logFailure(c, e)
			return
		}
		report = model.ProjectLogReport(access, f)
		overview = view == "" && report.FitsOverview() && f.Type == 0 && f.Model == "" && f.TokenName == "" && f.Group == "" && f.Client == "" && !f.Match.Active() && f.Reason == "" && !f.Rejected && f.Keyword == "" && !f.EffortClamped
		if overview {
			usage, err = model.BuildProjectDashboardUsageContext(ctx, access, f.Start, f.End)
			usage.ByUser = nil
		}
	} else {
		f, e := resolvedAdminLogFilter(c, true)
		if e != nil {
			logFailure(c, e)
			return
		}
		report = model.AdminLogReport(f)
		if view == "users" {
			if report.FitsOverview() && f.Client == "" && f.Type == 0 {
				filters := model.DashboardUsageLogFilters{ChannelID: f.Channel, Group: f.Group, ModelName: f.ModelName, TokenName: f.TokenName, UserID: f.UserID, Username: f.Username, Match: f.Match}
				rows, e := model.BuildAdminDashboardUsersContext(ctx, filters, f.Start, f.End)
				if e != nil {
					logFailure(c, e)
					return
				}
				common.ApiSuccess(c, model.DashboardUsage{Role: "admin", Scope: "global", ByUser: rows})
				return
			}
			view = "user"
		}
		overview = view == "" && report.FitsOverview() && f.Type == 0 && f.Client == "" && f.ModelName == "" && f.Username == "" && f.UserID == 0 && f.TokenName == "" && f.Group == "" && f.Channel == 0 && !f.Match.Active()
		if overview {
			usage, err = model.BuildDashboardUsageForRoleContext(ctx, c.GetInt("id"), common.RoleRootUser, f.Start, f.End)
		}
	}
	if err != nil {
		logFailure(c, err)
		return
	}
	if overview {
		client, e := report.Dashboard(ctx, "client")
		if e != nil {
			logFailure(c, e)
			return
		}
		usage.ByClient = client.ByClient
		usage.Totals.RequestCount = client.Totals.RequestCount
		usage.Totals.AmountMicrousd = client.Totals.AmountMicrousd
		usage.Totals.ErrorCount = client.Totals.ErrorCount
		common.ApiSuccess(c, usage)
		return
	}
	usage, err = report.Dashboard(ctx, view)
	if err != nil {
		logFailure(c, err)
		return
	}
	if view != "" {
		rows := map[string][]model.DashboardUsageDimensionRow{"model": usage.ByModel, "key": usage.ByKey, "user": usage.ByUser, "channel": usage.ByChannel, "client": usage.ByClient}
		common.ApiSuccess(c, gin.H{"totals": usage.Totals, "by_" + view: rows[view]})
		return
	}
	common.ApiSuccess(c, usage)
}

func ExportUserUsage(c *gin.Context) {
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	format := strings.ToLower(strings.TrimSpace(c.Query("format")))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "xlsx" {
		httperr.Code(c, types.ErrorCodeUsageExportFormatInvalid, types.D{"field": "format", "format": format})
		return
	}
	dataset := strings.ToLower(strings.TrimSpace(c.Query("dataset")))
	role := resolveDashboardScopeRole(c.GetInt("role"), c.Query("scope"))
	logType, _ := strconv.Atoi(c.Query("type"))
	pattern := logMatchFromQuery(c)
	channelID := logChannelParam(c, &pattern)
	userID, _ := strconv.Atoi(c.Query("user_id"))
	logFilters := model.DashboardUsageLogFilters{
		ChannelID: channelID,
		Group:     c.Query("group"),
		LogType:   logType,
		ModelName: c.Query("model_name"),
		TokenName: c.Query("token_name"),
		UserID:    userID,
		Username:  c.Query("username"),
	}
	var usage model.DashboardUsage
	var err error
	var projectAccess *model.ProjectLogAccess
	if c.Query("project_id") != "" || role < common.RoleRootUser {
		access, ok := projectLogAccess(c)
		if !ok {
			return
		}
		projectAccess = &access
	}
	// A log export needs only the window; building the dashboard for it read
	// every routing outcome of the range.
	switch {
	case dataset == "logs":
		if startTimestamp > 0 && endTimestamp >= startTimestamp {
			usage.Window = model.DashboardUsageWindow{StartTimestamp: startTimestamp, EndTimestamp: endTimestamp}
		} else {
			usage.Window = model.DashboardUsageWindowFor(startTimestamp, endTimestamp)
		}
	case projectAccess != nil:
		usage, err = model.BuildProjectDashboardUsageContext(c.Request.Context(), *projectAccess, startTimestamp, endTimestamp)
	default:
		usage, err = model.BuildDashboardUsageForRoleContext(c.Request.Context(), c.GetInt("id"), role, startTimestamp, endTimestamp)
	}
	if err != nil {
		logFailure(c, err)
		return
	}

	switch format {
	case "csv":
		var payload []byte
		var err error
		prefix := "usage"
		if dataset == "logs" {
			logs, logErr := listExportUsageLogs(c, projectAccess, role, usage.Window, logFilters)
			if logErr != nil {
				logFailure(c, logErr)
				return
			}
			payload, err = model.BuildUsageLogsCSV(logs)
			prefix = "usage-logs"
		} else {
			payload, err = model.BuildDashboardUsageCSV(usage)
		}
		if err != nil {
			logFailure(c, err)
			return
		}
		filename := model.UsageFilename(prefix, usage.Window, "csv")
		c.Header("Content-Disposition", "attachment; filename="+filename)
		c.Data(http.StatusOK, "text/csv; charset=utf-8", payload)
	default: // xlsx
		var payload []byte
		var err error
		prefix := "usage"
		if dataset == "logs" {
			logs, logErr := listExportUsageLogs(c, projectAccess, role, usage.Window, logFilters)
			if logErr != nil {
				logFailure(c, logErr)
				return
			}
			payload, err = model.BuildUsageLogsXLSX(logs)
			prefix = "usage-logs"
		} else {
			payload, err = model.BuildDashboardUsageXLSX(usage)
		}
		if err != nil {
			logFailure(c, err)
			return
		}
		filename := model.UsageFilename(prefix, usage.Window, "xlsx")
		c.Header("Content-Disposition", "attachment; filename="+filename)
		c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", payload)
	}
}

func resolveDashboardScopeRole(sessionRole int, requestedScope string) int {
	if strings.EqualFold(strings.TrimSpace(requestedScope), "self") {
		return common.RoleCommonUser
	}
	return sessionRole
}

// usageLogExportSlowQueryThreshold is the slow-SQL alert threshold for a log
// export. Reading and scanning up to 50,000 full rows takes seconds by
// design; the default one-second threshold reported every large export.
const usageLogExportSlowQueryThreshold = 15 * time.Second

func listExportUsageLogs(c *gin.Context, access *model.ProjectLogAccess, role int, window model.DashboardUsageWindow, filters model.DashboardUsageLogFilters) ([]model.Log, error) {
	ctx := model.WithSlowQueryThreshold(c.Request.Context(), usageLogExportSlowQueryThreshold)
	if access == nil {
		if role >= common.RoleRootUser {
			pattern := logMatchFromQuery(c)
			logChannelParam(c, &pattern)
			match, err := model.ResolveAdminLogMatchContext(ctx, pattern, window.StartTimestamp, window.EndTimestamp)
			if err != nil {
				return nil, err
			}
			filters.Match = match
		}
		return model.ListDashboardUsageLogsContext(ctx, c.GetInt("id"), role, window, filters, 50000)
	}
	filter := projectLogFilter(c)
	filter.Start = window.StartTimestamp
	filter.End = window.EndTimestamp
	match, err := model.ResolveProjectLogMatchContext(ctx, *access, filter, logMatchFromQuery(c))
	if err != nil {
		return nil, err
	}
	filter.Match = match
	rows, err := model.ReadProjectUsageLogExport(ctx, *access, filter, 50000)
	if err != nil {
		return nil, err
	}
	logPointers := make([]*model.Log, len(rows))
	for i := range rows {
		logPointers[i] = &rows[i]
	}
	views, err := model.ProjectLogViews(access.Project, logPointers)
	if err != nil {
		return nil, err
	}
	logs := make([]model.Log, 0, len(views))
	for _, view := range views {
		logs = append(logs, view.Log)
	}
	return logs, nil
}
