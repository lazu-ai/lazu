package service

import (
	"context"
	"sync"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
)

var pendingRelayRefunds sync.WaitGroup
var tokenShadowWork sync.WaitGroup
var diagnosticWork sync.WaitGroup

// RecordRelayRouteHealth tracks final and retried attempts through shutdown.
// Copy only the evidence needed by the writer. It can outlive the HTTP handler.
func RecordRelayRouteHealth(name, lane string, channelID int, success bool, status int, reason string, at time.Time) {
	diagnosticWork.Add(1)
	common.SafeGo("route-breaker-evidence", func() {
		defer diagnosticWork.Done()
		if err := model.RecordRouteHealthEvidence(name, lane, channelID, success, status, reason, at); err != nil {
			common.SysLog("failed to record route health evidence: " + err.Error())
		}
	})
}

// DrainRelayDiagnosticWork waits for pending SQL refunds, tokenizer, timing,
// quota monitoring and route health work before closing shared stores. Call after
// stopping request producers. The process-wide workers remain available.
func DrainRelayDiagnosticWork(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		pendingRelayRefunds.Wait()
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
