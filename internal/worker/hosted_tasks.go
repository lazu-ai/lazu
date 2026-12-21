package worker

import (
	"context"
	"fmt"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/controller"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/service/uploader"
	"github.com/lazu-ai/lazu/internal/setting/operation_setting"
)

func runHostedTaskWhenDue(ctx context.Context, name string, interval time.Duration, run func() error) error {
	acquired, err := service.ClaimJobLease(ctx, name, interval)
	if err != nil || !acquired {
		return err
	}
	return run()
}

type ChannelMaintenanceTask struct{}

func NewChannelMaintenanceTask() *ChannelMaintenanceTask  { return &ChannelMaintenanceTask{} }
func (t *ChannelMaintenanceTask) Name() string            { return "channel_maintenance" }
func (t *ChannelMaintenanceTask) Interval() time.Duration { return time.Minute }
func (t *ChannelMaintenanceTask) Run(ctx context.Context) error {
	monitor := operation_setting.GetMonitorSetting()
	if monitor.AutoTestChannelEnabled && monitor.AutoTestChannelMinutes > 0 {
		if err := runHostedTaskWhenDue(
			ctx,
			"channel-auto-test",
			time.Duration(monitor.AutoTestChannelMinutes)*time.Minute,
			controller.RunChannelAutoTestOnce,
		); err != nil {
			return fmt.Errorf("channel auto-test: %w", err)
		}
	}
	return nil
}

type PgDumpBackupTask struct{}

func NewPgDumpBackupTask() *PgDumpBackupTask        { return &PgDumpBackupTask{} }
func (t *PgDumpBackupTask) Name() string            { return "pg_dump_backup" }
func (t *PgDumpBackupTask) Interval() time.Duration { return 24 * time.Hour }
func (t *PgDumpBackupTask) Run(ctx context.Context) error {
	if !common.AppConfig.ArtifactStorage.S3.IsConfigured() {
		return nil
	}
	return uploader.RunScheduledPgDumps(ctx)
}

type ArchiveCompactorTask struct{}

func NewArchiveCompactorTask() *ArchiveCompactorTask    { return &ArchiveCompactorTask{} }
func (t *ArchiveCompactorTask) Name() string            { return "archive_compactor" }
func (t *ArchiveCompactorTask) Interval() time.Duration { return 24 * time.Hour }
func (t *ArchiveCompactorTask) Run(ctx context.Context) error {
	if !common.AppConfig.ArtifactStorage.S3.IsConfigured() {
		return nil
	}
	result := uploader.RunCompactorOnce(ctx)
	uploader.NotifyCompactorResult(result)
	return result.Err
}
