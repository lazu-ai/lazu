package service

import (
	"fmt"
	"sync"
	"time"

	"github.com/lazu-ai/lazu/internal/capture"
	"github.com/lazu-ai/lazu/internal/common"
)

// diskAlertThreshold is when the root user hears about disk pressure: early
// enough to act before full-text capture pauses (85%) and long before the
// relay's own guard refuses traffic.
const diskAlertThreshold = 80.0

// diskAlertEvery keeps a full disk from sending one mail per check.
const diskAlertEvery = 6 * time.Hour

var diskWatchOnce sync.Once

// StartDiskWatch checks disk usage every five minutes and mails the root
// user when it crosses diskAlertThreshold.
func StartDiskWatch() {
	diskWatchOnce.Do(func() {
		common.SafeGo("disk-watch", func() {
			var lastAlert time.Time
			var delivery deliveryAlerts
			ticker := time.NewTicker(5 * time.Minute)
			defer ticker.Stop()
			for now := range ticker.C {
				delivery.check(now)
				usage := common.GetSystemStatus().DiskUsage
				if usage < diskAlertThreshold || time.Since(lastAlert) < diskAlertEvery {
					continue
				}
				lastAlert = time.Now()
				info := common.GetDiskSpaceInfo()
				node := common.NodeName
				title := fmt.Sprintf("%s 磁盘 %.0f%%", node, usage)
				if err := SendOpsMail(title, common.Mail{
					Source: "DISK", Severity: "ALERT", Title: title,
					Preheader: fmt.Sprintf("剩余 %.1f GB，85%% 时请求捕获暂停", float64(info.Free)/(1<<30)),
					Blocks: []common.MailBlock{
						{Facts: []common.MailFact{
							{Label: "使用率", Value: fmt.Sprintf("%.1f%%", usage)},
							{Label: "剩余", Value: fmt.Sprintf("%.1f GB", float64(info.Free)/(1<<30))},
							{Label: "请求捕获暂停", Value: "85%"},
							{Label: "下次提醒", Value: "6 小时后（若仍 ≥ 80%）"},
						}},
						{Text: "检查尚未完成上传校验的归档分片，避免磁盘空间不足影响请求。"},
					},
				}); err != nil {
					common.SysError("disk watch alert: " + err.Error())
				}
			}
		})
	})
}

type deliveryAlerts struct {
	lost, uploads, receipts int64
	lastBacklog             time.Time
}

func (a *deliveryAlerts) check(now time.Time) {
	counts := common.SnapshotHotPathMetrics().Counters
	receipts := counts["media.receipt.expired"] + counts["media.receipt.persist_failed"] + counts["media.submission.interrupted"]
	if receipts > a.receipts {
		title := fmt.Sprintf("%s 媒体任务回执需要核对", common.NodeName)
		if err := SendOpsMail(title, common.Mail{Source: "MEDIA", Severity: "ALERT", Title: title,
			Preheader: "核对原始任务和预扣状态，避免重复生成",
			Blocks: []common.MailBlock{{Facts: []common.MailFact{
				{Label: "新增异常事件", Value: fmt.Sprint(receipts - a.receipts)},
				{Label: "本进程累计超期待核事件", Value: fmt.Sprint(counts["media.receipt.expired"])},
			}}, {Text: "按任务 ID 查询原操作和扣款凭证。请勿再次提交生成。"}},
		}); err == nil {
			a.receipts = receipts
		} else {
			common.SysError("media receipt alert delivery failed")
		}
	}
	j := capture.Current()
	if j == nil {
		return
	}
	gauges := j.Gauges()
	lost := counts["capture.artifact_failed"] + counts["capture.missing"] + counts["capture.admission_failed"] + counts["capture.storage_failed"] + counts["capture.worker_failed"] + counts["capture.interrupted"] + counts["capture.input.orphan"] + counts["capture.pack.orphan"]
	uploads := counts["capture.upload_failed"] + counts["capture.scan_failed"]
	used, limit := gauges["bytes"], gauges["limit_bytes"]
	remaining := limit - used
	urgent := gauges["growth_bytes_per_second"] > 0 && remaining < 7200*gauges["growth_bytes_per_second"]
	stalled := gauges["oldest_ready_seconds"] >= 900 || gauges["pressure"] > 0 || gauges["reserve_bytes"] > 0 && (used >= limit/2 || urgent)
	if lost <= a.lost && (!(uploads > a.uploads || stalled) || now.Sub(a.lastBacklog) < time.Hour) {
		return
	}
	title := fmt.Sprintf("%s 请求归档积压", common.NodeName)
	if !stalled && uploads > a.uploads {
		title = fmt.Sprintf("%s 请求归档扫描或上传失败", common.NodeName)
	}
	if lost > a.lost {
		title = fmt.Sprintf("%s 请求归档不完整", common.NodeName)
	}
	if err := SendOpsMail(title, common.Mail{Source: "DISK", Severity: "ALERT", Title: title,
		Preheader: "暂停扩大流量，检查归档队列和存储空间",
		Blocks: []common.MailBlock{{Facts: []common.MailFact{
			{Label: "新增缺失或写入异常", Value: fmt.Sprint(lost - a.lost)},
			{Label: "进程累计准入失败", Value: fmt.Sprintf("并发 %d · 磁盘 %d · 存储 %d · 无效 %d · 过期或删除 %d · 正在关闭 %d", counts["capture.admission.slots"], counts["capture.admission.disk"], counts["capture.admission.storage"], counts["capture.admission.invalid"], counts["capture.admission.gone"], counts["capture.admission.closing"])},
			{Label: "新增扫描或上传失败", Value: fmt.Sprint(uploads - a.uploads)},
			{Label: "待上传分片或附件", Value: fmt.Sprint(gauges["backlog_files"])},
			{Label: "打包缓冲", Value: fmt.Sprintf("%.1f / %.1f MiB · 等待提交 %d", float64(gauges["pack_buffer_bytes"])/(1<<20), float64(gauges["queue_limit_bytes"])/(1<<20), gauges["pack_committing"])},
			{Label: "本进程累计归档异常", Value: fmt.Sprintf("缓冲耗尽 %d · 写锁超时 %d · 文件系统 %d · 远端响应异常 %d", counts["capture.pack.write.buffer"], counts["capture.pack.write.sqlite_busy"]+counts["capture.pack.maintenance.sqlite_busy"], counts["capture.pack.write.filesystem"]+counts["capture.pack.maintenance.filesystem"], counts["capture.pack.maintenance.remote"])},
			{Label: "最早待上传分片或附件已等待", Value: (time.Duration(gauges["oldest_ready_seconds"]) * time.Second).String()},
			{Label: "本地暂存", Value: fmt.Sprintf("%.1f / %.1f GiB", float64(used)/(1<<30), float64(limit)/(1<<30))},
			{Label: "应急预留", Value: fmt.Sprintf("%.1f GiB", float64(gauges["reserve_bytes"])/(1<<30))},
			{Label: "近期净增长", Value: fmt.Sprintf("%.2f MiB/s", float64(gauges["growth_bytes_per_second"])/(1<<20))},
		}}, {Text: "核对磁盘、上传状态和队列。不要重新发送原请求。"}},
	}); err == nil {
		a.lost, a.uploads, a.lastBacklog = lost, uploads, now
	} else {
		common.SysError("capture alert delivery failed")
	}
}
