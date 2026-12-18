package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	relaymetrics "github.com/lazu-ai/lazu/internal/relay/metrics"
	"github.com/lazu-ai/lazu/internal/service/alerting"
	"github.com/lazu-ai/lazu/internal/service/uploader"
	"github.com/lazu-ai/lazu/internal/storage"
	"gorm.io/gorm"
)

// Thresholds for the attention items the daily digest raises. They flag a
// day worth a look, not an outage: outages page through incidents.
const (
	opsDigestMinSuccessRate     = 0.98
	opsDigestMinOutcomes        = 100
	opsDigestDropRatio          = 0.5
	opsDigestMinAverageRequests = 100
	opsDigestMinAverageAmount   = 10_000_000 // $10 in microUSD
	opsDigestZeroTokenRate      = 0.01
	opsDigestMinZeroTokenTotal  = 1000
	opsDigestBackupMaxAge       = 36 * time.Hour
	opsDigestBackupShrinkRatio  = 0.8
	opsDigestDiskWarnPercent    = 85
	opsDigestDiskWarnDays       = 14
	opsDigestRedisWarnRatio     = 0.85
	opsDigestCapacityKey        = "lazu:ops:capacity:v1"
	opsDigestCapacityDays       = 15
)

// These are swapped in tests to fail one read independently of the others.
var (
	queryDigestZeroTokenRate = relaymetrics.QueryZeroTokenQuotaZeroRate
	buildDigestOverview      = model.BuildOverviewContext
)

// RegisterOpsDigestSections adds yesterday's business numbers and the data
// and capacity checks to the daily operations digest.
func RegisterOpsDigestSections() {
	alerting.RegisterDigestSection("昨日业务", buildBusinessDigestSection)
	alerting.RegisterDigestSection("数据与容量", buildCapacityDigestSection)
	alerting.RegisterDigestSection("网关交付", func(context.Context, time.Time) (alerting.DigestSection, error) {
		return gatewayDigest(common.SnapshotHotPathMetrics(), model.CachedAggregationRoutes()), nil
	})
}

func buildBusinessDigestSection(ctx context.Context, now time.Time) (alerting.DigestSection, error) {
	todayStart, dayStart := digestDayWindow(now)
	_, offset := now.Zone()
	day, err := buildDigestOverview(ctx, model.OverviewRequest{
		Platform: true,
		Start:    dayStart.Unix(),
		End:      todayStart.Unix(),
		Bucket:   model.OverviewBucketDay,
		TZOffset: int64(offset),
		Now:      now.Unix(),
	})
	if err != nil {
		return alerting.DigestSection{}, fmt.Errorf("yesterday overview: %w", err)
	}
	// The week only supplies the comparison; if it cannot be read, yesterday
	// still shows, uncompared.
	week, weekErr := buildDigestOverview(ctx, model.OverviewRequest{
		Start:    digestLocalMidnight(now, -8).Unix(),
		End:      dayStart.Unix(),
		Bucket:   model.OverviewBucketDay,
		TZOffset: int64(offset),
		Now:      now.Unix(),
	})
	if weekErr != nil {
		week = model.Overview{}
	}
	db := model.TelemetryDB()
	if db == nil {
		db = model.CoreDB()
	}
	// The zero-token share reads raw logs, separately from the rollups, so
	// its failure costs only that line, not the rest of the section.
	zero, zeroErr := queryDigestZeroTokenRate(ctx, db, dayStart.Unix(), todayStart.Unix())
	section := formatBusinessDigest(time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, now.Location()), day, week.Totals, 7, zero)
	if weekErr != nil {
		section.Attention = append(section.Attention, "无法读取前 7 天数据，昨日没有和平时对比："+truncateOpsDigestError(weekErr))
	}
	if zeroErr != nil {
		section.Attention = append(section.Attention, "无法读取昨日 0 token 计费比例："+truncateOpsDigestError(zeroErr))
	}
	return section, nil
}

// digestDayWindow returns yesterday as [dayStart, todayStart). The rollups
// are whole UTC hours, so in a zone whose offset is not a whole hour (such
// as Asia/Kolkata) local midnight is floored to the hour; otherwise the
// reader would drop the bucket before the start but keep the one before the
// end, and the comparison window would not match.
//
// Each boundary is its own local midnight, so a day that changes daylight
// saving time keeps all of its 23 or 25 hours.
func digestDayWindow(now time.Time) (todayStart time.Time, dayStart time.Time) {
	return digestLocalMidnight(now, 0), digestLocalMidnight(now, -1)
}

// digestLocalMidnight is local midnight daysBack days from now, floored to
// a whole rollup hour.
func digestLocalMidnight(now time.Time, daysBack int) time.Time {
	midnight := time.Date(now.Year(), now.Month(), now.Day()+daysBack, 0, 0, 0, 0, now.Location())
	return time.Unix(midnight.Unix()-midnight.Unix()%3600, 0).In(now.Location())
}

// formatBusinessDigest compares yesterday with the average day of the
// previous week, so a weekday dip reads against a full week rather than
// against a single neighbouring day.
func formatBusinessDigest(day time.Time, current model.Overview, previous model.OverviewTotals, previousDays int, zero relaymetrics.ZeroTokenQuotaZeroSnapshot) alerting.DigestSection {
	section := alerting.DigestSection{Title: "昨日业务（" + day.Format("01-02") + "）"}
	totals := current.Totals
	avgRequests := float64(previous.RequestCount) / float64(previousDays)
	avgAmount := float64(previous.AmountMicrousd) / float64(previousDays)

	requestLine := "请求 " + formatDigestCount(totals.RequestCount) + compareDigestAverage(float64(totals.RequestCount), avgRequests, formatDigestCount(int64(avgRequests+0.5)))
	if totals.SuccessRate != nil {
		requestLine += fmt.Sprintf(" · 成功率 %.1f%%", *totals.SuccessRate*100)
	}
	if totals.P95LatencyMs != nil {
		requestLine += " · P95 延迟 " + formatDigestMillis(*totals.P95LatencyMs)
	}
	section.Lines = append(section.Lines, requestLine)

	amountLine := "消耗 " + formatDigestUSD(totals.AmountMicrousd) + compareDigestAverage(float64(totals.AmountMicrousd), avgAmount, formatDigestUSD(int64(avgAmount+0.5)))
	// The rollup only adds margin for requests with cost data, so a margin
	// over part of the traffic is labelled as such and never compared with
	// the whole day's spend.
	marginComplete := totals.CostSampleCount > 0 && totals.CostSampleCount >= totals.RequestCount
	switch {
	case marginComplete:
		amountLine += " · 毛利 " + formatDigestUSD(totals.GrossMarginMicrousd)
		if totals.AmountMicrousd > 0 {
			amountLine += fmt.Sprintf("（%.0f%%）", float64(totals.GrossMarginMicrousd)/float64(totals.AmountMicrousd)*100)
		}
	case totals.CostSampleCount > 0:
		amountLine += fmt.Sprintf(" · 毛利 %s（仅 %s / %s 个请求有成本数据）",
			formatDigestUSD(totals.GrossMarginMicrousd), formatDigestCount(totals.CostSampleCount), formatDigestCount(totals.RequestCount))
	}
	section.Lines = append(section.Lines, amountLine)

	var people []string
	if current.Topups != nil {
		people = append(people, fmt.Sprintf("充值 %s（%d 笔）", formatDigestUSD(current.Topups.AmountMicrousd), current.Topups.Count))
	}
	if growth := current.Growth; growth != nil {
		people = append(people, fmt.Sprintf("新注册 %d 人（已付费 %d）", growth.NewUsers, growth.Paid))
		people = append(people, fmt.Sprintf("活跃用户 %d", growth.ActiveUsers))
	}
	if len(people) > 0 {
		section.Lines = append(section.Lines, strings.Join(people, " · "))
	}

	models := append([]model.DashboardUsageDimensionRow(nil), current.Models...)
	sort.SliceStable(models, func(i, j int) bool { return models[i].AmountMicrousd > models[j].AmountMicrousd })
	if len(models) > 3 {
		models = models[:3]
	}
	if len(models) > 0 {
		names := make([]string, 0, len(models))
		for _, row := range models {
			names = append(names, row.Name+" "+formatDigestUSD(row.AmountMicrousd))
		}
		section.Lines = append(section.Lines, "消耗最多："+strings.Join(names, "、"))
	}
	if zero.Total > 0 {
		section.Lines = append(section.Lines, fmt.Sprintf("0 token 计费：%.2f%%（%s / %s 个请求）",
			zero.Rate*100, formatDigestCount(zero.Zero), formatDigestCount(zero.Total)))
	}

	if totals.SuccessRate != nil && totals.OutcomeCount >= opsDigestMinOutcomes && *totals.SuccessRate < opsDigestMinSuccessRate {
		section.Attention = append(section.Attention, fmt.Sprintf("昨日成功率 %.1f%%，低于 %.0f%%，请看错误最多的渠道和模型",
			*totals.SuccessRate*100, opsDigestMinSuccessRate*100))
	}
	if avgRequests >= opsDigestMinAverageRequests && float64(totals.RequestCount) < avgRequests*opsDigestDropRatio {
		section.Attention = append(section.Attention, fmt.Sprintf("昨日请求 %s，比前 7 天日均 %s 少了 %.0f%%",
			formatDigestCount(totals.RequestCount), formatDigestCount(int64(avgRequests+0.5)), (1-float64(totals.RequestCount)/avgRequests)*100))
	}
	if avgAmount >= opsDigestMinAverageAmount && float64(totals.AmountMicrousd) < avgAmount*opsDigestDropRatio {
		section.Attention = append(section.Attention, fmt.Sprintf("昨日消耗 %s，比前 7 天日均 %s 少了 %.0f%%",
			formatDigestUSD(totals.AmountMicrousd), formatDigestUSD(int64(avgAmount+0.5)), (1-float64(totals.AmountMicrousd)/avgAmount)*100))
	}
	if marginComplete && totals.GrossMarginMicrousd < 0 {
		section.Attention = append(section.Attention, "昨日毛利为负（"+formatDigestUSD(totals.GrossMarginMicrousd)+"），请检查定价和上游成本")
	}
	if zero.Total >= opsDigestMinZeroTokenTotal && zero.Rate >= opsDigestZeroTokenRate {
		section.Attention = append(section.Attention, fmt.Sprintf("昨日 0 token 计费比例 %.2f%%（%s 个请求），高于 %.0f%%，可能有请求没收到费",
			zero.Rate*100, formatDigestCount(zero.Zero), opsDigestZeroTokenRate*100))
	}
	return section
}

// opsCapacitySample is one day's footprint, kept for a couple of weeks so
// the digest can show growth and estimate when the disk fills.
type opsCapacitySample struct {
	DiskUsed  uint64 `json:"disk_used"`
	DiskTotal uint64 `json:"disk_total"`
	// DiskFree is what unprivileged writers can still use; it excludes the
	// filesystem's reserved blocks, so it can be less than total minus used.
	DiskFree       uint64 `json:"disk_free,omitempty"`
	CoreBytes      int64  `json:"core_bytes,omitempty"`
	TelemetryBytes int64  `json:"telemetry_bytes,omitempty"`
}

func buildCapacityDigestSection(ctx context.Context, now time.Time) (alerting.DigestSection, error) {
	section := alerting.DigestSection{Title: "数据与容量"}

	// pg_dump only runs for PostgreSQL into the artifact bucket; anywhere
	// else an empty pg-dump/ prefix is expected, not a missing backup.
	if (common.UsingPostgreSQL || uploader.HasTelemetryBackupTarget()) && common.AppConfig.ArtifactStorage.S3.IsConfigured() {
		backups, err := listDigestBackups(ctx)
		if err != nil {
			section.Attention = append(section.Attention, "无法读取 R2 备份列表，备份是否存在没有检查："+truncateOpsDigestError(err))
		} else {
			core, telemetry := splitDigestBackups(backups)
			appendBackup := func(label string, objects []storage.ObjectInfo) {
				line, attention := formatBackupDigest(now, objects)
				section.Lines = append(section.Lines, label+" · "+line)
				for _, warning := range attention {
					section.Attention = append(section.Attention, label+" · "+warning)
				}
			}
			if common.UsingPostgreSQL {
				appendBackup("Core", core)
			}
			if uploader.HasTelemetryBackupTarget() {
				appendBackup("Telemetry", telemetry)
			}
		}
	}

	disk := common.GetDiskSpaceInfo()
	sample := opsCapacitySample{DiskUsed: disk.Used, DiskTotal: disk.Total, DiskFree: disk.Free}
	if disk.Total == 0 {
		// The probe reports failure only as a zero total; without this the
		// disk line and its alerts would just disappear.
		section.Attention = append(section.Attention, "无法读取磁盘容量（"+disk.Path+"），磁盘是否将满没有检查")
	}
	// Each store is probed by its own dialect: a SQLite core can sit next to
	// a PostgreSQL telemetry store, which is the one most likely to grow.
	var err error
	if sample.CoreBytes, err = digestDatabaseSize(ctx, model.CoreDB()); err != nil {
		section.Attention = append(section.Attention, "无法读取主库大小："+truncateOpsDigestError(err))
	}
	if telemetry := model.TelemetryDB(); telemetry != nil && telemetry != model.CoreDB() {
		if sample.TelemetryBytes, err = digestDatabaseSize(ctx, telemetry); err != nil {
			section.Attention = append(section.Attention, "无法读取遥测库大小："+truncateOpsDigestError(err))
		}
	}
	history, err := recordCapacitySample(ctx, now, sample)
	if err != nil {
		section.Attention = append(section.Attention, "容量历史读写失败，增长和写满时间没有检查："+truncateOpsDigestError(err))
	}
	lines, attention := formatCapacityDigest(now, sample, history)
	section.Lines = append(section.Lines, lines...)
	section.Attention = append(section.Attention, attention...)

	line, warn := redisMemoryDigest(ctx)
	if line != "" {
		section.Lines = append(section.Lines, line)
	}
	if warn != "" {
		section.Attention = append(section.Attention, warn)
	}
	return section, nil
}

func listDigestBackups(ctx context.Context) ([]storage.ObjectInfo, error) {
	client, err := storage.NewS3(common.AppConfig.ArtifactStorage.S3)
	if err != nil {
		return nil, err
	}
	return client.ListByPrefix(ctx, "pg-dump/")
}

func splitDigestBackups(backups []storage.ObjectInfo) (core, telemetry []storage.ObjectInfo) {
	for _, object := range backups {
		if strings.HasPrefix(object.Key, uploader.TelemetryBackupPrefix) {
			telemetry = append(telemetry, object)
		} else {
			core = append(core, object)
		}
	}
	return core, telemetry
}

// formatBackupDigest checks the bucket itself, not the task's own report:
// the newest dump must be recent and about as large as the ones before it.
func formatBackupDigest(now time.Time, objects []storage.ObjectInfo) (string, []string) {
	dumps := make([]storage.ObjectInfo, 0, len(objects))
	for _, object := range objects {
		if strings.HasSuffix(object.Key, ".sql.gz") {
			dumps = append(dumps, object)
		}
	}
	if len(dumps) == 0 {
		return "数据库备份：R2 里没有备份文件", []string{"R2 的 pg-dump/ 下没有任何数据库备份"}
	}
	sort.Slice(dumps, func(i, j int) bool { return dumps[i].LastModified.After(dumps[j].LastModified) })
	newest := dumps[0]
	age := now.Sub(newest.LastModified)
	line := fmt.Sprintf("最新备份：%s，%s", newest.LastModified.In(now.Location()).Format("01-02 15:04"), formatDigestBytes(newest.Size))
	var attention []string
	if age > opsDigestBackupMaxAge {
		attention = append(attention, fmt.Sprintf("最新的数据库备份是 %d 天前（%s），之后没有新备份",
			int(age/(24*time.Hour)), newest.LastModified.In(now.Location()).Format("01-02 15:04")))
	}
	previous := dumps[1:]
	if len(previous) > 7 {
		previous = previous[:7]
	}
	if len(previous) > 0 {
		sizes := make([]int64, 0, len(previous))
		for _, object := range previous {
			sizes = append(sizes, object.Size)
		}
		sort.Slice(sizes, func(i, j int) bool { return sizes[i] < sizes[j] })
		median := sizes[len(sizes)/2]
		line += fmt.Sprintf("（此前 %d 份中位数 %s）", len(sizes), formatDigestBytes(median))
		if median > 0 && float64(newest.Size) < float64(median)*opsDigestBackupShrinkRatio {
			attention = append(attention, fmt.Sprintf("最新数据库备份 %s，比此前中位数 %s 小了 %.0f%%，可能不完整",
				formatDigestBytes(newest.Size), formatDigestBytes(median), (1-float64(newest.Size)/float64(median))*100))
		}
	}
	return line, attention
}

func digestDatabaseSize(ctx context.Context, db *gorm.DB) (int64, error) {
	if db == nil {
		return 0, nil
	}
	if db.Dialector.Name() != "postgres" {
		return 0, nil
	}
	var size int64
	if err := db.WithContext(ctx).Raw("SELECT pg_database_size(current_database())").Scan(&size).Error; err != nil {
		return 0, err
	}
	return size, nil
}

func truncateOpsDigestError(err error) string {
	runes := []rune(strings.TrimSpace(err.Error()))
	if len(runes) > 160 {
		return string(runes[:160]) + "…"
	}
	return string(runes)
}

// recordCapacitySample stores today's sample and returns the stored history
// by date. Without Redis there is no history and only today's numbers show.
func recordCapacitySample(ctx context.Context, now time.Time, sample opsCapacitySample) (map[string]opsCapacitySample, error) {
	history := map[string]opsCapacitySample{}
	if !common.RedisEnabled || common.RDB == nil {
		return history, nil
	}
	today := now.Format("2006-01-02")
	raw, err := json.Marshal(sample)
	if err != nil {
		return history, err
	}
	// A sample that cannot be stored lets the history age out silently, so
	// it fails the read the same way a history that cannot be loaded does.
	if err := common.RDB.HSet(ctx, opsDigestCapacityKey, today, raw).Err(); err != nil {
		return history, fmt.Errorf("store today's sample: %w", err)
	}
	values, err := common.RDB.HGetAll(ctx, opsDigestCapacityKey).Result()
	if err != nil {
		return history, err
	}
	cutoff := now.AddDate(0, 0, -opsDigestCapacityDays).Format("2006-01-02")
	for date, raw := range values {
		if date < cutoff {
			_ = common.RDB.HDel(ctx, opsDigestCapacityKey, date).Err()
			continue
		}
		var stored opsCapacitySample
		if json.Unmarshal([]byte(raw), &stored) == nil {
			history[date] = stored
		}
	}
	return history, nil
}

// formatCapacityDigest shows today's footprint with its growth over the last
// week, and estimates when the disk fills at that pace.
func formatCapacityDigest(now time.Time, today opsCapacitySample, history map[string]opsCapacitySample) ([]string, []string) {
	var lines, attention []string
	base, baseDays, hasBase := capacityBaseline(now, history)
	if today.DiskTotal > 0 {
		percent := float64(today.DiskUsed) / float64(today.DiskTotal) * 100
		free := today.DiskFree
		if free == 0 && today.DiskTotal > today.DiskUsed {
			free = today.DiskTotal - today.DiskUsed
		}
		line := fmt.Sprintf("磁盘已用 %.0f%%（剩余 %s）", percent, formatDigestBytes(int64(free)))
		daysLeft := -1.0
		// The digest runs on whichever API replica wins the daily claim, so
		// only compare against a sample from a filesystem of the same size.
		if hasBase && base.DiskTotal == today.DiskTotal && today.DiskUsed > base.DiskUsed {
			perDay := float64(today.DiskUsed-base.DiskUsed) / baseDays
			daysLeft = float64(free) / perDay
			line += fmt.Sprintf(" · 近 %.0f 天每天多用 %s，约 %.0f 天写满", baseDays, formatDigestBytes(int64(perDay)), daysLeft)
		}
		lines = append(lines, line)
		switch {
		case percent >= opsDigestDiskWarnPercent:
			attention = append(attention, fmt.Sprintf("磁盘已用 %.0f%%，只剩 %s", percent, formatDigestBytes(int64(free))))
		case daysLeft >= 0 && daysLeft < opsDigestDiskWarnDays:
			attention = append(attention, fmt.Sprintf("按近 %.0f 天的增速，磁盘约 %.0f 天后写满", baseDays, daysLeft))
		}
	}
	var dbParts []string
	if today.CoreBytes > 0 {
		part := "主库 " + formatDigestBytes(today.CoreBytes)
		if hasBase && base.CoreBytes > 0 {
			part += "（" + formatDigestGrowth(today.CoreBytes-base.CoreBytes, baseDays) + "）"
		}
		dbParts = append(dbParts, part)
	}
	if today.TelemetryBytes > 0 {
		part := "遥测库 " + formatDigestBytes(today.TelemetryBytes)
		if hasBase && base.TelemetryBytes > 0 {
			part += "（" + formatDigestGrowth(today.TelemetryBytes-base.TelemetryBytes, baseDays) + "）"
		}
		dbParts = append(dbParts, part)
	}
	if len(dbParts) > 0 {
		lines = append(lines, "数据库："+strings.Join(dbParts, " · "))
	}
	return lines, attention
}

// capacityBaseline picks the oldest sample within the last week, at least a
// day old, to measure growth against.
func capacityBaseline(now time.Time, history map[string]opsCapacitySample) (opsCapacitySample, float64, bool) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for back := 7; back >= 1; back-- {
		date := today.AddDate(0, 0, -back).Format("2006-01-02")
		if sample, ok := history[date]; ok {
			return sample, float64(back), true
		}
	}
	return opsCapacitySample{}, 0, false
}

func redisMemoryDigest(ctx context.Context) (string, string) {
	if !common.RedisEnabled || common.RDB == nil {
		return "", ""
	}
	info, err := common.RDB.Info(ctx, "memory").Result()
	if err != nil {
		return "", "无法读取 Redis 内存：" + truncateOpsDigestError(err)
	}
	used, max := redisInfoInt(info, "used_memory"), redisInfoInt(info, "maxmemory")
	if used <= 0 {
		return "", ""
	}
	if max <= 0 {
		return "Redis 内存 " + formatDigestBytes(used) + "（未设上限）", ""
	}
	ratio := float64(used) / float64(max)
	line := fmt.Sprintf("Redis 内存 %s / 上限 %s（%.0f%%）", formatDigestBytes(used), formatDigestBytes(max), ratio*100)
	if ratio >= opsDigestRedisWarnRatio {
		return line, fmt.Sprintf("Redis 内存已用到上限的 %.0f%%，满了会开始淘汰或拒绝写入", ratio*100)
	}
	return line, ""
}

func redisInfoInt(info string, field string) int64 {
	for _, line := range strings.Split(info, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), field+":"); ok {
			n, _ := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			return n
		}
	}
	return 0
}

func compareDigestAverage(value float64, average float64, averageText string) string {
	if average <= 0 {
		return ""
	}
	return fmt.Sprintf("（前 7 天日均 %s，%+.0f%%）", averageText, (value/average-1)*100)
}

// formatDigestCount writes counts the way a Chinese reader scans them:
// thousands separators below ten thousand, then 万.
func formatDigestCount(n int64) string {
	if n >= 10_000 || n <= -10_000 {
		return strconv.FormatFloat(float64(n)/10_000, 'f', 1, 64) + " 万"
	}
	return groupDigestDigits(strconv.FormatInt(n, 10))
}

func formatDigestUSD(microusd int64) string {
	sign := ""
	if microusd < 0 {
		sign, microusd = "-", -microusd
	}
	cents := (microusd + 5_000) / 10_000
	return fmt.Sprintf("%s$%s.%02d", sign, groupDigestDigits(strconv.FormatInt(cents/100, 10)), cents%100)
}

func groupDigestDigits(digits string) string {
	negative := strings.HasPrefix(digits, "-")
	digits = strings.TrimPrefix(digits, "-")
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	if negative {
		return "-" + digits
	}
	return digits
}

func formatDigestMillis(ms float64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.1f 秒", ms/1000)
	}
	return fmt.Sprintf("%.0f 毫秒", ms)
}

func formatDigestGrowth(delta int64, days float64) string {
	if delta >= 0 {
		return fmt.Sprintf("%.0f 天 +%s", days, formatDigestBytes(delta))
	}
	return fmt.Sprintf("%.0f 天 -%s", days, formatDigestBytes(-delta))
}

func formatDigestBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

// Compare client coverage across enabled primary and backup routes. A gap
// calls for a probe, never automatic enrollment of an unverified route.
func aggregationGaps(routes []model.AggregationRoute) []string {
	type pair struct{ model, client string }
	type target struct {
		id int
		pair
	}
	expected := map[string]map[string]bool{}
	covered := map[target]bool{}
	settings := map[int]dto.ChannelOtherSettings{}
	mapping := map[int]map[string]string{}
	for _, r := range routes {
		s, ok := settings[r.ChannelID]
		if !ok {
			if r.Settings != "" && json.Unmarshal([]byte(r.Settings), &s) != nil {
				continue
			}
			var names map[string]string
			if r.Mapping != "" && json.Unmarshal([]byte(r.Mapping), &names) != nil {
				continue
			}
			settings[r.ChannelID] = s
			mapping[r.ChannelID] = names
		}
		upstream := mapping[r.ChannelID][r.Model]
		if upstream == "" {
			upstream = r.Model
		}
		for _, rule := range s.StreamAggregation {
			if rule.Shadow || rule.Percent <= 0 || rule.Client == "" {
				continue
			}
			resolved := rule.Model
			if rule.ModelPairs != nil {
				resolved = rule.ModelPairs[r.Model]
			} else if rule.ClientModel != "" && rule.ClientModel != r.Model {
				continue
			}
			if resolved == "" || (rule.ModelPairs == nil && rule.ClientModel == "" && resolved != upstream) {
				continue
			}
			if expected[r.Model] == nil {
				expected[r.Model] = map[string]bool{}
			}
			expected[r.Model][rule.Client] = true
			if resolved == upstream && (s.ProtocolDialect == "" || rule.Dialect == s.ProtocolDialect) {
				covered[target{r.ChannelID, pair{r.Model, rule.Client}}] = true
			}
		}
	}
	gaps := []string{}
	for _, r := range routes {
		for client := range expected[r.Model] {
			key := target{r.ChannelID, pair{r.Model, client}}
			if !covered[key] {
				gaps = append(gaps, fmt.Sprintf("#%d %s %s", r.ChannelID, r.Model, client))
				covered[key] = true
			}
		}
	}
	sort.Strings(gaps)
	return gaps
}

func gatewayDigest(snapshot common.HotPathMetricsSnapshot, routes []model.AggregationRoute) alerting.DigestSection {
	s := alerting.DigestSection{Title: "网关交付（当前实例，自启动以来）"}
	c := snapshot.Counters
	sum := func(name string) int64 {
		var n int64
		for _, mode := range []string{"sync", "stream", "aggregate", "shadow"} {
			n += c["delivery."+mode+"."+name]
		}
		return n
	}
	converted := c["delivery.aggregate.requests"]
	syncTotal := converted + c["delivery.sync.requests"]
	busy := c["aggregation.sync.aggregate_busy"]
	slow := sum("slow_sync")
	s.Lines = append(s.Lines, "统计起点 "+time.Unix(snapshot.SinceUnix, 0).UTC().Format(time.RFC3339))
	if syncTotal > 0 {
		s.Lines = append(s.Lines, fmt.Sprintf("非流式请求中最终采用聚合 %d/%d（%.2f%%），末次调用耗时至少 30 秒且交付成功 %d 次", converted, syncTotal, 100*float64(converted)/float64(syncTotal), slow))
		if syncTotal >= 100 && slow*20 >= syncTotal {
			s.Attention = append(s.Attention, "至少 5% 的非流式请求末次调用耗时达到 30 秒")
		}
	}
	if n := sum("switched"); n > 0 {
		s.Lines = append(s.Lines, fmt.Sprintf("跨渠道后成功交付 %d/%d", sum("switch_delivered"), n))
	}
	s.Lines = append(s.Lines, fmt.Sprintf("未聚合次数 · 并发或容量 %d，大小 %d，特性 %d，规则范围 %d，未配置 %d，安全限制 %d", busy, c["aggregation.sync.size"], c["aggregation.sync.features"], c["aggregation.sync.scope"], c["aggregation.sync.unconfigured"], c["aggregation.sync.unsafe"]))
	if busy > 0 {
		s.Attention = append(s.Attention, "出现聚合容量回退，请检查并发和内存预算")
	}
	if routes == nil {
		s.Lines = append(s.Lines, "无路由快照，未检查规则覆盖")
	} else if gaps := aggregationGaps(routes); len(gaps) > 0 {
		s.Attention = append(s.Attention, fmt.Sprintf("同模型渠道间有 %d 项转换规则差异，需验证 %s", len(gaps), strings.Join(gaps[:min(5, len(gaps))], "、")))
	}
	return s
}
