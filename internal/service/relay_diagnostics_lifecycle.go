package service

import (
	"context"
	"sync"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
)

var legacyRefundWork sync.WaitGroup
var tokenShadowWork sync.WaitGroup
var diagnosticWork sync.WaitGroup

// DrainRelayDiagnosticWork joins legacy refunds and queued tokenizer, health
// and timing work before closing or replacing the core and telemetry stores.
// Call after request producers have stopped. This never blocks a request or
// stops the process-wide workers.
func DrainRelayDiagnosticWork(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		legacyRefundWork.Wait()
		tokenShadowWork.Wait()
		diagnosticWork.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// RecordHealthAsync accepts immutable attempt evidence. Only exceptional
// route states reach here. Do not retain errors, credentials or Gin state.
func RecordHealthAsync(name, lane string, channelID int, success bool, status int, reason string, at time.Time) {
	diagnosticWork.Add(1)
	common.SafeGo("route-health-evidence", func() {
		defer diagnosticWork.Done()
		if err := model.RecordRouteHealthEvidence(name, lane, channelID, success, status, reason, at); err != nil {
			common.SysLog("failed to record route health evidence: " + err.Error())
		}
	})
}
