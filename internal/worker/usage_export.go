package worker

import (
	"context"
	"errors"
	"time"

	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
)

type UsageExportTask struct{}

func (UsageExportTask) Name() string                  { return "usage_export" }
func (UsageExportTask) Interval() time.Duration       { return 3 * time.Second }
func (UsageExportTask) Run(ctx context.Context) error { return service.RunUsageExport(ctx) }

// Maintenance must keep running while an export is blocked on storage.
type UsageExportMaintenance struct{}

func (UsageExportMaintenance) Name() string            { return "usage_export_maintenance" }
func (UsageExportMaintenance) Interval() time.Duration { return time.Minute }
func (UsageExportMaintenance) Run(ctx context.Context) error {
	now := time.Now()
	return errors.Join(service.CleanupUsageExports(ctx, now.Unix()), service.ScheduleUsageExports(model.CoreDB().WithContext(ctx), now))
}
