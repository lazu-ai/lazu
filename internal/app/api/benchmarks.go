package api

import (
	"context"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
)

func benchmarkSyncEnabled() bool { return envBool("OPENROUTER_BENCHMARK_SYNC_ENABLED", true) }

func startBenchmarkSync(ctx context.Context) {
	if !benchmarkSyncEnabled() {
		return
	}
	common.SafeCtxGo(ctx, "openrouter-benchmarks", func() {
		timer := time.NewTimer(15 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				run, cancel := context.WithTimeout(ctx, 30*time.Second)
				err := model.SyncBenchmarks(run)
				cancel()
				if err != nil {
					common.SysLog("benchmark sync failed: " + err.Error())
				}
				timer.Reset(time.Until(time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)))
			}
		}
	})
}
