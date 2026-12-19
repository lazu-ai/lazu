package model

import (
	"context"
	"fmt"
	"sort"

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
	ErrorCount     int64            `json:"error_count"`
}

func (r LogReport) stat(ctx context.Context) (LogRangeStat, error) {
	start, end := r.filter.Start, r.filter.End
	stat := LogRangeStat{Series: []LogStatBucket{}}
	parts, err := r.parts(ctx, start, end)
	if err != nil {
		return stat, err
	}
	hours, err := readLogGroups(parts, "hour")
	if err != nil {
		return stat, err
	}
	sort.Slice(hours, func(i, j int) bool { return hours[i].Bucket < hours[j].Bucket })
	for _, h := range hours {
		stat.ErrorCount += h.ErrorCount
		stat.RequestCount += h.RequestCount
		stat.PromptTokens += h.PromptTokens
		stat.CachedInputTokens += h.CachedInputTokens
		stat.AmountMicrousd += billing.MicroUSD(h.AmountMicrousd)
		stat.Series = append(stat.Series, LogStatBucket{Bucket: h.Bucket, RequestCount: h.RequestCount, ErrorCount: h.ErrorCount, AmountMicrousd: billing.MicroUSD(h.AmountMicrousd)})
	}
	stat.CacheHitRatio = dashboardCacheHitRatio(stat.CachedInputTokens, stat.PromptTokens)
	if start > 1 {
		parts, err = r.parts(ctx, max(int64(1), start-(max(start, end)-start)-1), start-1)
		if err != nil {
			return stat, err
		}
		spend, err := readLogGroups(parts, "spend")
		if err != nil {
			return stat, err
		}
		var previous billing.MicroUSD
		for _, row := range spend {
			previous += billing.MicroUSD(row.AmountMicrousd)
		}
		stat.PreviousAmountMicrousd = &previous
	}
	// Slices contain no TTFT distribution. Keep the exact median over measured first tokens.
	if stat.RequestCount > 0 {
		stat.MedianTTFTMs, err = medianOf(func() *gorm.DB {
			return r.raw(ctx, start, end).Where(`logs.type = ?
				AND (logs.ro_status_code IS NULL OR logs.ro_status_code BETWEEN 200 AND 299)
				AND NOT COALESCE(logs.ro_stream_aborted,FALSE)
				AND COALESCE(logs.ro_audio_output_tokens,0)=0 AND COALESCE(logs.ro_image_output_tokens,0)=0
				AND logs.ro_ttft_ms IS NOT NULL AND logs.ro_ttft_ms >= 0`, LogTypeConsume)
		}, "logs.ro_ttft_ms")
	}
	return stat, err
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
	return ProjectLogReport(access, filter).stat(ctx)
}

// AdminLogsRangeStat answers the strip for the operator's log.
func AdminLogsRangeStat(filter AdminLogFilter) (LogRangeStat, error) {
	return AdminLogsRangeStatContext(context.Background(), filter)
}

func AdminLogsRangeStatContext(ctx context.Context, filter AdminLogFilter) (LogRangeStat, error) {
	return AdminLogReport(filter).stat(ctx)
}
