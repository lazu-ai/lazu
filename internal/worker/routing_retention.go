package worker

import (
	"context"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
)

type RoutingRetentionTask struct{}

func NewRoutingRetentionTask() *RoutingRetentionTask {
	return &RoutingRetentionTask{}
}

func (t *RoutingRetentionTask) Name() string {
	return "routing_retention"
}

func (t *RoutingRetentionTask) Interval() time.Duration {
	if common.RedisEnabled && common.RDB != nil {
		return time.Hour
	}
	return 24 * time.Hour
}

func (t *RoutingRetentionTask) Run(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		if common.RedisEnabled && common.RDB != nil {
			// Hosted jobs restart on releases. Keep the daily cadence outside
			// the process so another start does not sweep the same partitions.
			return runLeasedRoutingRetention(ctx)
		}
		return purgeOldRoutingDataContext(ctx, time.Now().UTC())
	}
}

func runLeasedRoutingRetention(ctx context.Context) error {
	key := hostedTaskLeasePrefix + "routing-retention"
	token := time.Now().UTC().Format(time.RFC3339Nano)
	ok, err := common.RDB.SetNX(ctx, key, token, 24*time.Hour).Result()
	if err != nil || !ok {
		return err
	}

	runCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	err = purgeOldRoutingDataContext(runCtx, time.Now().UTC())
	cancel()
	if err != nil {
		// On a failed or canceled run, make the next scheduled tick
		// eligible. A different holder's lease is never disturbed.
		cleanup, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		_ = common.RDB.Eval(cleanup, `if redis.call("GET",KEYS[1]) == ARGV[1] then return redis.call("DEL",KEYS[1]) end return 0`, []string{key}, token).Err()
	}
	return err
}

func PurgeOldRoutingData() error {
	return PurgeOldRoutingDataAt(time.Now().UTC())
}

func PurgeOldRoutingDataAt(now time.Time) error {
	return purgeOldRoutingDataContext(context.Background(), now)
}

func purgeOldRoutingDataContext(ctx context.Context, now time.Time) error {
	if model.TelemetryDB() == nil {
		return nil
	}
	if model.TelemetryDB().Dialector.Name() == "postgres" {
		if err := model.MaintainTelemetryPartitions(ctx, now, common.LogRetentionDays); err != nil {
			return err
		}
	} else {
		for _, entry := range []struct {
			row    interface{}
			column string
			days   int
		}{{&model.RoutingAttemptOutcome{}, "outcome_at", model.RoutingAttemptRetentionDays}, {&model.RoutingDecision{}, "decision_at", model.RoutingDecisionRetentionDays}, {&model.RoutingOutcome{}, "outcome_at", model.RoutingOutcomeRetentionDays}} {
			if model.TelemetryDB().Migrator().HasTable(entry.row) {
				if err := model.TelemetryDB().Where(entry.column+" < ?", now.AddDate(0, 0, -entry.days)).Delete(entry.row).Error; err != nil {
					return err
				}
			}
		}
	}
	if err := model.PurgeOldChannelProbeResults(now.AddDate(0, 0, -model.ChannelProbeRetentionDays)); err != nil {
		return err
	}
	if err := model.PurgeOrphanRouteHealthStates(); err != nil {
		return err
	}
	return model.PurgeStaleRouteHealthStates(now.AddDate(0, 0, -7))
}
