package model

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/types"
	"gorm.io/gorm"
)

// Client tags are exact, including untagged requests from before the column
// was populated. An absent selector leaves every tag in scope.
func filterLogClient(q *gorm.DB, client string, slice bool) *gorm.DB {
	if client == "" {
		return q
	}
	if client == "__none__" {
		client = ""
	}
	if slice {
		return q.Where("logs.client = ?", client)
	}
	// Match idx_logs_client_page for both NULL legacy tags and empty tags.
	return q.Where("COALESCE(logs.client_framework,'') = ?", client)
}

type AdminLogFilter struct {
	Start, End                                    int64
	ModelName, Username, TokenName, Group, Client string
	UserID, Channel, Type                         int
	Match                                         ResolvedLogMatch
}

func (f AdminLogFilter) raw() *gorm.DB {
	return filterLogClient(allLogsQuery(f.Type, f.Start, f.End, f.ModelName, f.Username, f.UserID, f.TokenName, f.Channel, f.Group, f.Match), f.Client, false)
}

// The slices and logs share dimension names except client, group and type.
// Aliasing slices to logs lets the two reads share project and match predicates.
func (f AdminLogFilter) applySlices(q *gorm.DB) *gorm.DB {
	switch f.Type {
	case LogTypeUnknown:
		q = q.Where("log_type IN ?", usageRequestLogTypes)
	case LogTypeError, LogTypeRefund:
		q = q.Where("log_type IN ?", []int{LogTypeError, LogTypeRefund})
	default:
		q = q.Where("log_type = ?", f.Type)
	}
	if f.UserID > 0 {
		q = q.Where("user_id = ?", f.UserID)
	} else if f.Username != "" {
		q = q.Where("username = ?", f.Username)
	}
	if f.ModelName != "" {
		q = q.Where("model_name LIKE ?", f.ModelName)
	}
	if f.TokenName != "" {
		q = q.Where("token_name = ?", f.TokenName)
	}
	if f.Channel != 0 {
		q = q.Where("channel_id = ?", f.Channel)
	}
	if f.Group != "" {
		q = q.Where("log_group = ?", NormalizeChannelLane(f.Group))
	}
	return ApplyLogMatch(filterLogClient(q, f.Client, true), f.Match)
}

type LogReport struct {
	filter  AdminLogFilter
	access  *ProjectLogAccess
	project ProjectLogFilter
}

func AdminLogReport(f AdminLogFilter) LogReport { return LogReport{filter: f} }
func ProjectLogReport(a ProjectLogAccess, f ProjectLogFilter) LogReport {
	f.RequestOnly = f.Type == LogTypeUnknown
	return LogReport{access: &a, project: f, filter: AdminLogFilter{
		Start: f.Start, End: f.End, Type: f.Type, ModelName: f.Model,
		TokenName: f.TokenName, Group: f.Group, Client: f.Client, Match: f.Match,
	}}
}

func (r LogReport) raw(ctx context.Context, start, end int64) *gorm.DB {
	if r.access != nil {
		f := r.project
		f.Start, f.End = start, end
		return ProjectLogsQuery(*r.access, f).WithContext(ctx)
	}
	f := r.filter
	f.Start, f.End = start, end
	return f.raw().WithContext(ctx)
}

type logPart struct {
	query  *gorm.DB
	hourly bool
}

// The same partition of the inclusive log window feeds the trend, every
// dimension and suggestions. Each raw branch carries its own time bounds.
func (r LogReport) parts(ctx context.Context, start, end int64) ([]logPart, error) {
	var parts []logPart
	raw := func(a, b int64) { parts = append(parts, logPart{query: r.raw(ctx, a, b)}) }
	now := time.Now()
	p := r.project
	if start <= 0 || end <= start || !usageSlicesAvailable() || p.Reason != "" || p.Rejected || p.Keyword != "" || p.EffortClamped {
		raw(start, end)
		return parts, nil
	}
	first := dashboardRollupHour(start-1) + 3600
	// Slices survive detail retention. Only the prefix that can have expired
	// must read retained detail, even for a long window crossing the cutoff.
	if common.LogRetentionDays > 0 {
		cutoff := now.AddDate(0, 0, 1-max(common.LogRetentionDays, MinimumLogRetentionDays)).Unix()
		first = max(first, dashboardRollupHour(cutoff)+3600)
	}
	last := min(dashboardRollupHour(min(end, now.Unix())+1), dashboardRollupHour(now.Unix()))
	if first >= last {
		raw(start, end)
		return parts, nil
	}
	db := TelemetryDB().WithContext(ctx)
	missing, err := missingUsageHours(db, first, last)
	if err != nil {
		return nil, err
	}
	q := db.Table("dashboard_usage_hourly_slices AS logs").Where("bucket_hour >= ? AND bucket_hour < ?", first, last)
	if r.access != nil {
		q = ApplyProjectLogAccess(q, *r.access)
	}
	if len(missing) > 0 {
		q = q.Where("bucket_hour NOT IN ?", missing)
	}
	if int64(len(missing))*3600 < last-first {
		parts = append(parts, logPart{r.filter.applySlices(q), true})
	}
	if start < first {
		raw(start, first-1)
	}
	for i := 0; i < len(missing); {
		a := missing[i]
		i++
		for i < len(missing) && missing[i] == missing[i-1]+3600 {
			i++
		}
		raw(a, missing[i-1]+3599)
	}
	if last <= end {
		raw(last, end)
	}
	return parts, nil
}

type logGroupKey struct {
	ID     int
	Name   string
	Bucket int64
}

type logGroup struct {
	ID                                                                                                      int
	Name                                                                                                    string
	Bucket                                                                                                  int64
	RequestCount, ErrorCount, AmountMicrousd, PromptTokens, CachedInputTokens, CompletionTokens, LastUsedAt int64
}

// Requests and tokens retain the stat strip's consume-only definition.
// Rejections and refund entries belong to the same failure filter as the list.
func (part logPart) grouped(dim string) *gorm.DB {
	q := part.query.Session(&gorm.Session{})
	kind, n, cache, at, client := "logs.type", "1", "logs.ro_cached_input_tokens", "logs.created_at", "logs.client_framework"
	if part.hourly {
		kind, n, cache, at, client = "log_type", "request_count", "cached_input_tokens", "last_used_at", "client"
	}
	var key string
	switch dim {
	case "hour":
		key = "logs.created_at - (logs.created_at % 3600) AS bucket"
		if part.hourly {
			key = "bucket_hour AS bucket"
		}
	case "model":
		key = "COALESCE(model_name,'') AS name"
	case "client":
		key = "COALESCE(" + client + ",'') AS name"
	case "user":
		key = "user_id AS id, MAX(username) AS name"
	case "key":
		key = "token_id AS id, MAX(token_name) AS name"
	case "channel":
		key = "channel_id AS id"
	case "spend":
		return q.Select("COALESCE(SUM(CASE WHEN " + kind + " = 2 THEN amount_microusd ELSE 0 END),0) AS amount_microusd")
	default:
		panic("unknown log dimension")
	}
	sum := func(column string) string { return "SUM(CASE WHEN " + kind + " = 2 THEN " + column + " ELSE 0 END)" }
	return q.Select(key + ", " + sum(n) + " AS request_count, SUM(CASE WHEN " + kind + " IN (5,6) THEN " + n + " ELSE 0 END) AS error_count, " +
		sum("amount_microusd") + " AS amount_microusd, " + sum("prompt_tokens") + " AS prompt_tokens, " + sum(cache) + " AS cached_input_tokens, " +
		sum("completion_tokens") + " AS completion_tokens, MAX(" + at + ") AS last_used_at").Group(strings.SplitN(key, " AS ", 2)[0])
}

func readLogGroups(parts []logPart, dim string) ([]logGroup, error) {
	merged := make(map[logGroupKey]logGroup)
	for _, part := range parts {
		var rows []logGroup
		if err := part.grouped(dim).Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, v := range rows {
			key := logGroupKey{v.ID, v.Name, v.Bucket}
			if dim == "user" || dim == "key" {
				key.Name = ""
			}
			g := merged[key]
			g.ID, g.Name, g.Bucket = v.ID, max(g.Name, v.Name), v.Bucket
			g.RequestCount += v.RequestCount
			g.ErrorCount += v.ErrorCount
			g.AmountMicrousd += v.AmountMicrousd
			g.PromptTokens += v.PromptTokens
			g.CachedInputTokens += v.CachedInputTokens
			g.CompletionTokens += v.CompletionTokens
			g.LastUsedAt = max(g.LastUsedAt, v.LastUsedAt)
			merged[key] = g
		}
	}
	result := make([]logGroup, 0, len(merged))
	for _, g := range merged {
		result = append(result, g)
	}
	return result, nil
}

func logDimensionRows(ctx context.Context, parts []logPart, dim string) ([]DashboardUsageDimensionRow, DashboardUsageTotals, error) {
	groups, err := readLogGroups(parts, dim)
	var totals DashboardUsageTotals
	if err != nil {
		return nil, totals, err
	}
	rows := make([]DashboardUsageDimensionRow, 0, len(groups))
	var channels []LogFacet
	for _, g := range groups {
		totals.RequestCount += g.RequestCount
		totals.ErrorCount += g.ErrorCount
		totals.AmountMicrousd += g.AmountMicrousd
		totals.PromptTokens += g.PromptTokens
		totals.CompletionTokens += g.CompletionTokens
		totals.CachedInputTokens += g.CachedInputTokens
		if dim == "channel" {
			channels = append(channels, LogFacet{ID: strconv.Itoa(g.ID), Name: strconv.Itoa(g.ID)})
		}
		rows = append(rows, DashboardUsageDimensionRow{
			ID: g.ID, Name: g.Name, RequestCount: g.RequestCount, ErrorCount: g.ErrorCount,
			AmountMicrousd: g.AmountMicrousd, PromptTokens: g.PromptTokens, CompletionTokens: g.CompletionTokens,
			CachedInputTokens: g.CachedInputTokens, LastUsedAt: g.LastUsedAt,
		})
	}
	if len(channels) > 0 {
		if err := resolveLogFacetChannelNames(ctx, channels); err != nil {
			return nil, totals, err
		}
		for i := range channels {
			rows[i].Name = channels[i].Name
		}
	}
	totals.OutcomeCount = totals.RequestCount + totals.ErrorCount
	populateDashboardUsageTotalsDerived(&totals)
	populateDashboardUsageRowsDerived(rows)
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.AmountMicrousd != b.AmountMicrousd {
			return a.AmountMicrousd > b.AmountMicrousd
		}
		if a.RequestCount != b.RequestCount {
			return a.RequestCount > b.RequestCount
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	return rows, totals, nil
}

// FitsOverview reports whether the legacy overview would preserve the
// log window. Its 90-day cap must not shorten a request-log report.
func (r LogReport) FitsOverview() bool {
	f := r.filter
	return normalizeDashboardUsageWindow(f.Start, f.End) == (DashboardUsageWindow{StartTimestamp: f.Start, EndTimestamp: f.End})
}

// Dashboard reads only the requested dimension. Totals include every
// matching group, even when the console shows only the top names.
func (r LogReport) Dashboard(ctx context.Context, view string) (DashboardUsage, error) {
	f := r.filter
	window := DashboardUsageWindow{StartTimestamp: f.Start, EndTimestamp: f.End}
	result := DashboardUsage{Window: window, Scope: "global", Role: "admin"}
	dims := []string{"client", "model", "key"}
	if r.access != nil {
		result.Scope, result.Role = "project", r.access.Viewer.Role
		if view == "user" || view == "channel" {
			return result, types.Err(types.ErrorCodeAccessDenied)
		}
	} else {
		dims = append(dims, "user", "channel")
	}
	if view != "" {
		dims = []string{view}
	}
	parts, err := r.parts(ctx, window.StartTimestamp, window.EndTimestamp)
	if err != nil {
		return result, err
	}
	for i, dim := range dims {
		var dst *[]DashboardUsageDimensionRow
		switch dim {
		case "model":
			dst = &result.ByModel
		case "key":
			dst = &result.ByKey
		case "user":
			dst = &result.ByUser
		case "channel":
			dst = &result.ByChannel
		case "client":
			dst = &result.ByClient
		default:
			return result, types.Err(types.ErrorCodeUsageRangeInvalid)
		}
		rows, totals, err := logDimensionRows(ctx, parts, dim)
		if err != nil {
			return result, err
		}
		*dst = rows
		if i == 0 {
			result.Totals = totals
		}
	}
	if view == "" {
		hours, err := readLogGroups(parts, "hour")
		if err != nil {
			return result, err
		}
		result.TimeSeries = []DashboardUsageTimeRow{}
		sort.Slice(hours, func(i, j int) bool { return hours[i].Bucket < hours[j].Bucket })
		for _, h := range hours {
			result.TimeSeries = append(result.TimeSeries, DashboardUsageTimeRow{Bucket: h.Bucket, RequestCount: h.RequestCount, ErrorCount: h.ErrorCount, AmountMicrousd: h.AmountMicrousd, PromptTokens: h.PromptTokens, CachedInputTokens: h.CachedInputTokens, CompletionTokens: h.CompletionTokens})
		}
	}
	return result, nil
}
