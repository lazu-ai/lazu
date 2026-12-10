package worker

import (
	"context"
	"time"

	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
)

type LogRetentionTask struct{}

func NewLogRetentionTask() *LogRetentionTask { return &LogRetentionTask{} }
func (t *LogRetentionTask) Name() string     { return "log_retention" }
func (t *LogRetentionTask) Interval() time.Duration {
	return 24 * time.Hour
}
func (t *LogRetentionTask) Run(ctx context.Context) error {
	service.RunLogRetentionOnce(time.Now())
	if store := model.TelemetryDB(); store != nil && store.Dialector.Name() == "postgres" {
		// The explicit one-shot name still expires request details. Both
		// task names now share the same partitioned retention and lease.
		return NewRoutingRetentionTask().Run(ctx)
	}
	return nil
}

type UserFileCleanupTask struct{}

func NewUserFileCleanupTask() *UserFileCleanupTask { return &UserFileCleanupTask{} }
func (t *UserFileCleanupTask) Name() string        { return "user_file_cleanup" }
func (t *UserFileCleanupTask) Interval() time.Duration {
	return 24 * time.Hour
}
func (t *UserFileCleanupTask) Run(_ context.Context) error {
	return service.RunUserFileCleanupOnce(service.NowUnix())
}
