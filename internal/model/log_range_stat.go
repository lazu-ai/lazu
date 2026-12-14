package model

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/lazu-ai/lazu/pkg/billing"
	"gorm.io/gorm"
)

// LogRangeStat is the strip above the API log: the range's spend and its
// hourly series, what the range before it cost, and how the requests went.
// Every figure honors the log's filters; none looks at only the last minute.
type LogRangeStat struct {
	AmountMicrousd billing.MicroUSD `json:"amount_microusd"`
	// The same filters over the window just before this one, as long as it.
	// Absent when the range has no start.
	PreviousAmountMicrousd *billing.MicroUSD `json:"previous_amount_microusd,omitempty"`
	RequestCount           int64             `json:"request_count"`
	ErrorCount             int64             `json:"error_count"`
	PromptTokens           int64             `json:"prompt_tokens"`
	CachedInputTokens      int64             `json:"cached_input_tokens"`
	CacheHitRatio          float64           `json:"cache_hit_ratio"`
	// Median time to the first token of streamed requests; absent when none
	// streamed.
	MedianTTFTMs *float64 `json:"median_ttft_ms,omitempty"`
	// Hour buckets (unix seconds at the top of the hour), oldest first. The
	// console folds them into the reader's own days.
	Series []LogStatBucket `json:"series"`
}

type LogStatBucket struct {
	Bucket         int64            `json:"bucket"`
	AmountMicrousd billing.MicroUSD `json:"amount_microusd"`
	RequestCount   int64            `json:"request_count"`
}

// logStatQuery returns the caller's filtered logs of one type within
// [start, end]; zero bounds are open.
type logStatQuery func(logType int, start, end int64) *gorm.DB

type logStatHour struct {
	LogStatBucket
	ErrorCount        int64
	PromptTokens      int64
	CachedInputTokens int64
}

func rawLogHours(query logStatQuery, start, end int64) ([]logStatHour, error) {
	var buckets []logStatHour
	hour := "logs.created_at - (logs.created_at % 3600)"
	if err := query(LogTypeUnknown, start, end).Where("logs.type IN ?", []int{LogTypeConsume, LogTypeError}).
		Select(hour+" AS bucket, "+
			"COALESCE(SUM(CASE WHEN logs.type = ? THEN logs.amount_microusd ELSE 0 END),0) AS amount_microusd, "+
			"COUNT(CASE WHEN logs.type = ? THEN 1 END) AS request_count, "+
			"COUNT(CASE WHEN logs.type = ? THEN 1 END) AS error_count, "+
			"COALESCE(SUM(CASE WHEN logs.type = ? THEN logs.prompt_tokens ELSE 0 END),0) AS prompt_tokens, "+
			"COALESCE(SUM(CASE WHEN logs.type = ? THEN logs.ro_cached_input_tokens ELSE 0 END),0) AS cached_input_tokens",
			LogTypeConsume, LogTypeConsume, LogTypeError, LogTypeConsume, LogTypeConsume).
		Group(hour).Order("bucket ASC").Scan(&buckets).Error; err != nil {
		return nil, err
	}
	return buckets, nil
}

// scope is nil when the filter needs raw fields. The bounds on the log
// API are inclusive. Only closed, fully covered hours can replace raw rows.
func logStatHours(ctx context.Context, query logStatQuery, scope func(*gorm.DB) *gorm.DB, start, end int64, spendOnly bool) ([]logStatHour, error) {
	raw := func(a, b int64) ([]logStatHour, error) {
		if !spendOnly {
			return rawLogHours(query, a, b)
		}
		var total billing.MicroUSD
		err := query(LogTypeConsume, a, b).Select("COALESCE(SUM(logs.amount_microusd),0)").Scan(&total).Error
		return []logStatHour{{LogStatBucket: LogStatBucket{AmountMicrousd: total}}}, err
	}
	now := time.Now()
	if scope == nil || start <= 0 || end <= start || !usageSlicesAvailable() || dashboardHourPastLogRetention(time.Unix(start, 0), now) {
		return raw(start, end)
	}
	first := dashboardRollupHour(start-1) + dashboardRollupHourSeconds
	last := dashboardRollupHour(min(end, now.Unix()) + 1)
	last = min(last, dashboardRollupHour(now.Unix()))
	if first >= last {
		return raw(start, end)
	}
	ok, err := dashboardRollupCoverageReadyContext(ctx, DashboardUsageWindow{StartTimestamp: first, EndTimestamp: last - 1})
	if err != nil {
		return nil, err
	}
	if !ok {
		return raw(start, end)
	}
	var rows []logStatHour
	tx := scope(TelemetryDB().WithContext(ctx).Model(&DashboardUsageHourlySlice{}))
	err = tx.Where("bucket_hour >= ? AND bucket_hour < ?", first, last).Select(`bucket_hour AS bucket,
 SUM(amount_microusd) FILTER(WHERE log_type=?) AS amount_microusd,
 SUM(request_count) FILTER(WHERE log_type=?) AS request_count,
 SUM(request_count) FILTER(WHERE log_type=?) AS error_count,
 SUM(prompt_tokens) FILTER(WHERE log_type=?) AS prompt_tokens,
 SUM(cached_input_tokens) FILTER(WHERE log_type=?) AS cached_input_tokens`,
		LogTypeConsume, LogTypeConsume, LogTypeError, LogTypeConsume, LogTypeConsume).Group("bucket_hour").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, bounds := range [][2]int64{{start, first - 1}, {last, end}} {
		if bounds[0] > bounds[1] {
			continue
		}
		edge, err := raw(bounds[0], bounds[1])
		if err != nil {
			return nil, err
		}
		rows = append(rows, edge...)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Bucket < rows[j].Bucket })
	return rows, nil
}

func buildLogRangeStat(ctx context.Context, scope func(*gorm.DB) *gorm.DB, query logStatQuery, start, end int64) (LogRangeStat, error) {
	stat := LogRangeStat{Series: []LogStatBucket{}}
	buckets, err := logStatHours(ctx, query, scope, start, end, false)
	if err != nil {
		return stat, err
	}
	for _, bucket := range buckets {
		stat.ErrorCount += bucket.ErrorCount
		stat.PromptTokens += bucket.PromptTokens
		stat.CachedInputTokens += bucket.CachedInputTokens
		if bucket.RequestCount > 0 {
			stat.AmountMicrousd += bucket.AmountMicrousd
			stat.RequestCount += bucket.RequestCount
			stat.Series = append(stat.Series, bucket.LogStatBucket)
		}
	}
	stat.CacheHitRatio = dashboardCacheHitRatio(stat.CachedInputTokens, stat.PromptTokens)

	if start > 0 {
		upper := end
		if upper <= start {
			upper = start
		}
		var previous billing.MicroUSD
		hours, err := logStatHours(ctx, query, scope, start-(upper-start)-1, start-1, true)
		if err != nil {
			return stat, err
		}
		for _, h := range hours {
			previous += h.AmountMicrousd
		}
		stat.PreviousAmountMicrousd = &previous
	}

	streamed := func() *gorm.DB {
		return query(LogTypeConsume, start, end).Where("logs.ro_was_streaming = ? AND logs.ro_ttft_ms IS NOT NULL AND logs.ro_ttft_ms >= 0", true)
	}
	median, err := medianOf(streamed, "logs.ro_ttft_ms")
	if err != nil {
		return stat, err
	}
	stat.MedianTTFTMs = median
	return stat, nil
}

// medianOf is the median of column over the rows query returns, nil when
// there are none. PostgreSQL computes it; elsewhere the middle rows are read.
func medianOf(query func() *gorm.DB, column string) (*float64, error) {
	if dashboardUsingPostgreSQL() {
		var row struct {
			Count  int64
			Median float64
		}
		if err := query().Select(fmt.Sprintf("COUNT(*) AS count, COALESCE(PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY %s), 0) AS median", column)).Scan(&row).Error; err != nil {
			return nil, err
		}
		if row.Count == 0 {
			return nil, nil
		}
		return &row.Median, nil
	}
	var count int64
	if err := query().Count(&count).Error; err != nil || count == 0 {
		return nil, err
	}
	var samples []float64
	if err := query().Order(column+" ASC").Offset(int((count-1)/2)).Limit(int(2-count%2)).Pluck(column, &samples).Error; err != nil {
		return nil, err
	}
	if len(samples) == 0 {
		return nil, nil
	}
	value := samples[0]
	if len(samples) > 1 {
		value = (samples[0] + samples[1]) / 2
	}
	return &value, nil
}

// ProjectLogsRangeStatContext answers the strip for a project's log under
// the same filters as the list.
func ProjectLogsRangeStatContext(ctx context.Context, access ProjectLogAccess, filter ProjectLogFilter) (LogRangeStat, error) {
	var scope func(*gorm.DB) *gorm.DB
	if filter.Model == "" && filter.TokenName == "" && filter.Group == "" && filter.Reason == "" && filter.Keyword == "" && !filter.EffortClamped && !filter.Match.Active() {
		scope = func(tx *gorm.DB) *gorm.DB {
			return usageSliceProjectRead(access).slices(tx).Where("project_id = ?", access.Project.ID)
		}
	}
	return buildLogRangeStat(ctx, scope, func(logType int, start, end int64) *gorm.DB {
		f := filter
		f.Type, f.Rejected, f.Start, f.End = logType, false, start, end
		return ProjectLogsQuery(access, f).WithContext(ctx)
	}, filter.Start, filter.End)
}

// AdminLogFilter is the operator log's filter set.
type AdminLogFilter struct {
	Start, End                     int64
	ModelName, Username, TokenName string
	Group                          string
	UserID, Channel                int
	Match                          ResolvedLogMatch
}

// AdminLogsRangeStat answers the strip for the operator's log.
func AdminLogsRangeStat(filter AdminLogFilter) (LogRangeStat, error) {
	return AdminLogsRangeStatContext(context.Background(), filter)
}

func AdminLogsRangeStatContext(ctx context.Context, filter AdminLogFilter) (LogRangeStat, error) {
	var scope func(*gorm.DB) *gorm.DB
	if filter.ModelName == "" && filter.Username == "" && filter.TokenName == "" && filter.Group == "" && filter.Channel == 0 && !filter.Match.Active() {
		scope = func(tx *gorm.DB) *gorm.DB {
			if filter.UserID > 0 {
				return tx.Where("user_id = ?", filter.UserID)
			}
			return tx
		}
	}
	return buildLogRangeStat(ctx, scope, func(logType int, start, end int64) *gorm.DB {
		tx := TelemetryDB().WithContext(ctx).Model(&Log{})
		if logType != LogTypeUnknown {
			tx = tx.Where("logs.type = ?", logType)
		}
		if filter.UserID > 0 {
			tx = tx.Where("logs.user_id = ?", filter.UserID)
		} else if filter.Username != "" {
			tx = tx.Where("logs.username = ?", filter.Username)
		}
		if filter.TokenName != "" {
			tx = tx.Where("logs.token_name = ?", filter.TokenName)
		}
		if start > 0 {
			tx = tx.Where("logs.created_at >= ?", start)
		}
		if end > 0 {
			tx = tx.Where("logs.created_at <= ?", end)
		}
		if filter.ModelName != "" {
			tx = tx.Where("logs.model_name LIKE ?", filter.ModelName)
		}
		if filter.Channel != 0 {
			tx = tx.Where("logs.channel_id = ?", filter.Channel)
		}
		if filter.Group != "" {
			tx = tx.Where("logs."+logGroupCol+" = ?", NormalizeChannelLane(filter.Group))
		}
		tx = ApplyLogMatch(tx, filter.Match)
		return logDatePartitions(tx, start, end)
	}, filter.Start, filter.End)
}
