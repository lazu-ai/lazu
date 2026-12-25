package model

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

type ExportEstimate struct {
	Rows              int64 `json:"rows"`
	RowsAtLeast       bool  `json:"rows_at_least"`
	Bytes             int64 `json:"bytes"`
	EarliestRowsAt    int64 `json:"earliest_rows_at"`
	EarliestSummaryAt int64 `json:"earliest_summary_at"`
	MaxRows           int   `json:"max_rows"`
}

type ExportReader struct {
	// ScannedSeconds tracks completed raw windows on this job's reader.
	// Empty windows count too, so sparse exports can report progress.
	ScannedSeconds int64
	job            UsageExport
	db             *gorm.DB
	match          ResolvedLogMatch
	channel        int
	actor          int
	kind           int
	access         *ProjectLogAccess
}

// projectAccess is what a customer's export may read: the rows its owner's
// log shows. A manager's role is read again here, because it can change
// between the click and the run.
func (j UsageExport) projectAccess(ctx context.Context) (*ProjectLogAccess, error) {
	f := j.Filters
	viewer := ProjectMember{ProjectID: j.ProjectID, UserID: j.UserID, Role: ProjectRoleMember, Status: ProjectMemberActive}
	if f.Team || f.UserID != "" || f.TokenID != "" {
		viewer = ProjectMember{}
		if err := CoreDB().WithContext(ctx).Where("project_id = ? AND user_id = ?", j.ProjectID, j.UserID).Take(&viewer).Error; err != nil {
			return nil, err
		}
		if f.Team && !viewer.IsManager() {
			return nil, ErrProjectForbidden
		}
	}
	access, err := NewProjectLogAccess(Project{ID: j.ProjectID}, viewer)
	if err != nil {
		return nil, err
	}
	if !f.Team && f.UserID == "" {
		access.ActorID = &j.UserID
	}
	return &access, access.Narrow(ctx, string(f.UserID), f.TokenID)
}

// rowsOnly reports a filter that hourly slices do not record, so every
// figure must come from the requests themselves.
func (r *ExportReader) rowsOnly() bool {
	f := r.job.Filters
	return r.db.Dialector.Name() == "sqlite" || f.Result != "" || f.Reason != "" || f.EffortClamped
}

// NeedsDetails reports whether the export reads individual requests for its
// whole range, and so cannot reach past their retention.
func (j UsageExport) NeedsDetails() bool {
	return j.Content == "rows" || j.Filters.Result != "" || j.Filters.Reason != "" || j.Filters.EffortClamped
}

func (j UsageExport) Reader(ctx context.Context) (*ExportReader, error) {
	f := j.Filters
	r := &ExportReader{job: j, db: TelemetryDB().WithContext(ctx), kind: int(f.Type)}
	if f.Status == "failed" {
		r.kind = LogTypeError
	} else if f.Status == "success" {
		r.kind = LogTypeConsume
	}
	pattern := LogMatch{Any: f.Query, User: f.UserMatch, Key: f.TokenMatch, Model: f.ModelMatch, Channel: f.ChannelMatch}
	if j.Scope == "global" {
		if f.UserID != "" {
			id, err := strconv.Atoi(string(f.UserID))
			if err != nil {
				var user User
				if err := CoreDB().WithContext(ctx).Select("id").Where("public_id = ?", string(f.UserID)).Take(&user).Error; err != nil {
					return nil, err
				}
				id = user.Id
			}
			r.actor = id
		}
		raw := string(f.Channel)
		if raw != "" && raw != "null" {
			if n, e := strconv.Atoi(strings.TrimPrefix(raw, "#")); e == nil && n > 0 {
				r.channel = n
			} else if pattern.Channel == "" {
				pattern.Channel = raw
			}
		}
	} else {
		pattern.Channel = ""
		pattern.User = ""
		if j.ProjectID != 0 {
			var err error
			if r.access, err = j.projectAccess(ctx); err != nil {
				return nil, err
			}
		}
	}
	if pattern.Empty() {
		return r, nil
	}
	if j.Scope == "global" && usageSlicesAvailable() {
		var err error
		r.match, err = ResolveAdminLogMatchContext(ctx, pattern, j.StartAt, j.EndAt-1)
		return r, err
	}
	// Match names against the same dimensions as the log list, without
	// counting raw requests to build the project's search suggestions.
	q := r.slices(dashboardRollupHour(j.StartAt), j.EndAt)
	if r.rowsOnly() {
		q = r.raw(j.StartAt, j.EndAt)
	}
	var c logMatchCandidates
	var err error
	if c.models, err = groupLogFacets(q, "logs.model_name", "logs.model_name", "logs.model_name"); err != nil {
		return nil, err
	}
	if c.keys, err = groupLogFacets(q, "CAST(logs.token_id AS VARCHAR(32))", "MAX(logs.token_name)", "logs.token_id"); err != nil {
		return nil, err
	}
	if j.Scope == "global" {
		if c.users, err = groupLogFacets(q, "CAST(logs.user_id AS VARCHAR(32))", "MAX(logs.username)", "logs.user_id"); err != nil {
			return nil, err
		}
		if c.channels, err = groupLogFacets(q, "CAST(logs.channel_id AS VARCHAR(32))", "CAST(logs.channel_id AS VARCHAR(32))", "logs.channel_id"); err != nil {
			return nil, err
		}
		if err = resolveLogFacetChannelNames(ctx, c.channels); err != nil {
			return nil, err
		}
	}
	r.match = resolveLogMatch(pattern, c)
	return r, nil
}

func (r *ExportReader) scope(q *gorm.DB) *gorm.DB {
	if r.access != nil {
		return ApplyProjectLogAccess(q, *r.access)
	}
	if r.job.ProjectID != 0 {
		q = q.Where("logs.project_id = ?", r.job.ProjectID)
	}
	if r.job.Scope != "global" {
		q = q.Where("logs.user_id = ?", r.job.UserID)
	} else if r.actor > 0 {
		q = q.Where("logs.user_id = ?", r.actor)
	}
	return q
}

func (r *ExportReader) raw(from, to int64) *gorm.DB {
	f := r.job.Filters
	if r.access != nil {
		// The project log's own query, so the file and the list agree.
		return ProjectLogsQuery(*r.access, ProjectLogFilter{
			Type: r.kind, Start: from, End: to - 1, Model: f.Model, TokenName: f.Token, Group: f.Group,
			Reason: f.Reason, Client: f.Client, Rejected: f.Result == "rejected", EffortClamped: f.EffortClamped, Match: r.match,
		}).WithContext(r.db.Statement.Context).Where(exportableLogSQL)
	}
	q := allLogsQuery(r.kind, from, to-1, f.Model, f.Username, 0, f.Token, r.channel, f.Group, r.match).WithContext(r.db.Statement.Context)
	q = filterLogClient(q, f.Client, false)
	return r.scope(q.Where(exportableLogSQL))
}

func (r *ExportReader) slices(from, to int64) *gorm.DB {
	f := r.job.Filters
	q := r.scope(r.db.Table("dashboard_usage_hourly_slices AS logs").Where("bucket_hour >= ? AND bucket_hour < ?", from, to))
	if f.Result == "rejected" {
		q = q.Where("log_type = ?", LogTypeError)
	}
	return AdminLogFilter{Type: r.kind, Client: f.Client, ModelName: f.Model, Username: f.Username, TokenName: f.Token, Channel: r.channel, Group: f.Group, Match: r.match}.applySlices(q)
}

func (j UsageExport) Days(visit func(string, int64, int64) error) error {
	loc, err := time.LoadLocation(j.Timezone)
	if err != nil {
		return err
	}
	for start := j.StartAt; start < j.EndAt; {
		date := time.Unix(start, 0).In(loc)
		next := time.Date(date.Year(), date.Month(), date.Day()+1, 0, 0, 0, 0, loc)
		if next.Unix() <= start {
			next = next.Add(24 * time.Hour)
		}
		end := min(next.Unix(), j.EndAt)
		if err := visit(date.Format(time.DateOnly), start, end); err != nil {
			return err
		}
		start = end
	}
	return nil
}

func ExportHistory(ctx context.Context) (ExportEstimate, error) {
	db := TelemetryDB().WithContext(ctx)
	e := ExportEstimate{MaxRows: MaxUsageExportRows}
	if err := db.Model(&Log{}).Where(exportableLogSQL).Select("created_at").Order("created_at").Limit(1).Scan(&e.EarliestRowsAt).Error; err != nil {
		return e, err
	}
	if err := db.Model(&DashboardUsageHourlySlice{}).Select("bucket_hour").Order("bucket_hour").Limit(1).Scan(&e.EarliestSummaryAt).Error; err != nil {
		return e, err
	}
	if e.EarliestSummaryAt == 0 || (e.EarliestRowsAt > 0 && e.EarliestRowsAt < e.EarliestSummaryAt) {
		e.EarliestSummaryAt = e.EarliestRowsAt
	}
	return e, nil
}

var ErrExportHistory = errors.New("usage detail has expired")

// A queued or monthly job can cross the retention boundary. Do not hand
// out a partial month if slices prove that matching details were removed.
func (r *ExportReader) CheckDetails(from, to, oldest int64) error {
	if oldest > 0 && from >= oldest {
		return nil
	}
	if oldest > 0 {
		to = min(to, oldest)
	}
	var row DashboardUsageHourlySlice
	result := r.slices(dashboardRollupHour(from), to).Where("last_used_at >= ? AND last_used_at < ?", from, to).Select("id").Limit(1).Find(&row)
	if result.Error != nil {
		return result.Error
	}
	if row.ID != 0 {
		return ErrExportHistory
	}
	return nil
}

func (r *ExportReader) Estimate() (ExportEstimate, error) {
	j := r.job
	e, err := ExportHistory(r.db.Statement.Context)
	if err != nil {
		return e, err
	}
	var days int64
	if err := j.Days(func(string, int64, int64) error { days++; return nil }); err != nil {
		return e, err
	}
	q := r.slices(dashboardRollupHour(j.StartAt), j.EndAt)
	if r.rowsOnly() {
		// Without slices there is no summary older than the requests.
		e.EarliestSummaryAt = max(e.EarliestSummaryAt, e.EarliestRowsAt)
	}
	// SQLite has no telemetry slice writer, and slices do not record why a
	// request was refused. Keep the preview of the requests bounded.
	const previewLimit = 2000
	switch {
	case j.Content == "day":
		e.Rows = days
	case r.rowsOnly():
		sample := newestLogPage(r.raw(j.StartAt, j.EndAt), 0, previewLimit).Select("model_name")
		fields := "COUNT(*) AS sampled"
		if j.Content == "day_model" {
			fields += ", COUNT(DISTINCT model_name) AS models"
		}
		var preview struct{ Sampled, Models int64 }
		if err := r.db.Table("(?) AS preview", sample).Select(fields).Scan(&preview).Error; err != nil {
			return e, err
		}
		e.RowsAtLeast = preview.Sampled == previewLimit
		e.Rows = preview.Sampled
		if j.Content == "day_model" {
			e.Rows = days * preview.Models
		}
	case j.Content == "day_model":
		var models int64
		if err := q.Distinct("model_name").Count(&models).Error; err != nil {
			return e, err
		}
		e.Rows = days * models
	default:
		if err := q.Select("COALESCE(SUM(request_count),0)").Scan(&e.Rows).Error; err != nil {
			return e, err
		}
	}
	e.Bytes = 256 + e.Rows*int64(max(7, len(j.Columns))*15)
	return e, nil
}

const exportLogColumns = `logs.id, logs.created_at, logs.type, logs.request_id, logs.username, logs.token_name,
logs.model_name, logs."group", logs.prompt_tokens, logs.completion_tokens, logs.amount_microusd,
logs.use_time, logs.is_stream, logs.ro_was_streaming, logs.channel_id, logs.channel_name, logs.client_framework,
logs.client_version, logs.ip, logs.client_country, logs.session_id, logs.other, logs.line_items,
logs.ro_status_code, logs.ro_retry_count, logs.ro_cached_input_tokens, logs.ro_cache_write_tokens,
logs.ro_ttft_ms, logs.ro_answer_ttft_ms, logs.ro_reasoning_tokens, logs.ro_reasoning_kind,
logs.ro_output_span_ms, logs.ro_actual_output_tokens`

const exportPageSize = 2000

// Pages scans disjoint half-open windows newest first. A sparse filter
// may exhaust a window before filling a page, so bound the time range
// independently of LIMIT. Even an empty final page calls visit for the
// worker's cancellation check and heartbeat.
func (r *ExportReader) Pages(from, to int64, visit func([]Log) error) error {
	for to > from {
		start := max(from, to-secondsInDay)
		base := r.raw(start, to)
		// Keep admission-time pruning for ordinary windows. When there are
		// late rows, the list's UNION may walk the same day twice. Combine
		// its predicates in one scan over the exact created_at bounds.
		if value, late := base.Get(logDatePartitionWindowKey); late {
			window := value.(logDatePartitionWindow)
			base = base.Table("logs").Where("(("+window.ordinary+") OR "+logDateExceptionSQL+")", window.args...)
		}
		var last Log
		for {
			q := base.Session(&gorm.Session{})
			if last.Id != 0 {
				q = q.Where("(logs.created_at, logs.id) < (?, ?)", last.CreatedAt, last.Id)
			}
			var rows []Log
			if err := orderLogsNewestFirst(q).Limit(exportPageSize).Select(exportLogColumns).Find(&rows).Error; err != nil {
				return err
			}
			if len(rows) > 0 && r.job.Scope == "global" && r.job.Content == "rows" && slices.Contains(r.job.Columns, "channel") {
				ptrs := make([]*Log, len(rows))
				for i := range rows {
					ptrs[i] = &rows[i]
				}
				if err := resolveLogChannelNames(ptrs); err != nil {
					return err
				}
			}
			done := len(rows) < exportPageSize
			if done {
				r.ScannedSeconds += to - start
			}
			if err := visit(rows); err != nil {
				return err
			}
			if done {
				break
			}
			last = rows[len(rows)-1]
		}
		to = start
	}
	return nil
}

type ExportTotals struct {
	Model                                        string
	Requests, Failed, Input, Cache, Output, Cost int64
}

// Slices are written in the telemetry transaction. Read only partial hours
// from individual requests, including when local midnight splits a UTC hour.
func (r *ExportReader) Summary(from, to int64, add func(ExportTotals), raw func([]Log) error) error {
	first, last := dashboardRollupHour(from+3599), dashboardRollupHour(to)
	if first >= last || r.rowsOnly() {
		return r.Pages(from, to, raw)
	}
	if from < first {
		if err := r.Pages(from, first, raw); err != nil {
			return err
		}
	}
	if last < to {
		if err := r.Pages(last, to, raw); err != nil {
			return err
		}
	}
	missing, err := missingUsageHours(r.db, first, last)
	if err != nil {
		return err
	}
	q := r.slices(first, last)
	if len(missing) > 0 {
		q = q.Where("bucket_hour NOT IN ?", missing)
		for i := 0; i < len(missing); {
			start := missing[i]
			i++
			for i < len(missing) && missing[i] == missing[i-1]+3600 {
				i++
			}
			if err := r.Pages(start, missing[i-1]+3600, raw); err != nil {
				return err
			}
		}
	}
	fields := "SUM(request_count) AS requests, SUM(CASE WHEN log_type IN (5,6) THEN request_count ELSE 0 END) AS failed, SUM(prompt_tokens) AS input, SUM(cached_input_tokens) AS cache, SUM(completion_tokens) AS output, SUM(amount_microusd) AS cost"
	if r.job.Content == "day_model" {
		q = q.Group("model_name")
		fields = "model_name AS model, " + fields
	} else {
		q = q.Having("SUM(request_count)>0")
	}
	var totals []ExportTotals
	if err := q.Select(fields).Scan(&totals).Error; err != nil {
		return err
	}
	for _, t := range totals {
		add(t)
	}
	return nil
}

// Exclude routing-only carriers that remain after detail retention.
const exportableLogSQL = "type IN (2,5,6)"

func missingUsageHours(db *gorm.DB, first, last int64) ([]int64, error) {
	// A missing hourly marker is ambiguous on an idle installation. A
	// committed slice is already authoritative even if the marker is late.
	// Group adjacent uncovered hours and exclude them from the slice query
	// before raw fallback, so concurrent repairs cannot add a second copy.
	var missing []int64
	if err := db.Raw(`SELECT h FROM generate_series(?::bigint,?::bigint,3600) AS h
 WHERE NOT EXISTS (SELECT 1 FROM dashboard_usage_hourly_totals t
 WHERE t.bucket_hour=h AND t.scope_user_id=0 AND t.request_count=0 AND t.error_count=0)
 AND NOT EXISTS (SELECT 1 FROM dashboard_usage_hourly_slices s WHERE s.bucket_hour=h)
 ORDER BY h`, first, last-3600).Scan(&missing).Error; err != nil {
		return nil, err
	}
	return missing, nil
}
