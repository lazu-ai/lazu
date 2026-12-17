package service

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	responseRecycleWorkers = 8
	responseRecycleQueue   = 128
	responseRecycleBytes   = 32 << 10
	responseRecycleTimeout = 50 * time.Millisecond
)

type responseTail struct {
	body  io.ReadCloser
	until time.Time
}

var completedResponseBodies struct {
	once  sync.Once
	queue chan responseTail
}

type responseDrainKey struct{}

// WithResponseDrain ties the transfer to the caller up to a parsed terminal.
// A handler returning after [DONE] must not cancel the bounded read of the
// final HTTP chunks. Keep any explicit deadline even after that handoff.
func WithResponseDrain(parent context.Context) (context.Context, func()) {
	base := context.WithoutCancel(parent)
	var deadlineCancel context.CancelFunc
	if deadline, ok := parent.Deadline(); ok {
		base, deadlineCancel = context.WithDeadline(base, deadline)
	}
	ctx, cancel := context.WithCancelCause(base)
	stop := context.AfterFunc(parent, func() { cancel(context.Cause(parent)) })
	if err := context.Cause(parent); err != nil {
		cancel(err)
	}
	return context.WithValue(ctx, responseDrainKey{}, stop), func() {
		stop()
		cancel(context.Canceled)
		if deadlineCancel != nil {
			deadlineCancel()
		}
	}
}

// RecycleCompletedResponse relinquishes a successfully terminated SSE body.
// HTTP/1 needs the chunked transfer EOF before a connection becomes reusable;
// the protocol's [DONE] sentinel alone is insufficient. A bounded worker drain
// keeps a provider's delayed or missing EOF off the caller's completion path.
// Call only after the response's last reader has stopped.
func RecycleCompletedResponse(resp *http.Response) {
	if resp == nil || resp.Body == nil || resp.Body == http.NoBody {
		return
	}
	timeout := responseRecycleTimeout
	if resp.Request != nil {
		if stop, ok := resp.Request.Context().Value(responseDrainKey{}).(func() bool); ok {
			stop()
			// A capture needs transfer EOF after the protocol trailer. Budget
			// queue time too so abandoned connections cannot retain slots indefinitely.
			timeout = 500 * time.Millisecond
		}
	}
	body := resp.Body
	resp.Body = http.NoBody
	completedResponseBodies.once.Do(func() {
		completedResponseBodies.queue = make(chan responseTail, responseRecycleQueue)
		for i := 0; i < responseRecycleWorkers; i++ {
			go func() {
				buffer := make([]byte, 4096)
				for tail := range completedResponseBodies.queue {
					body := tail.body
					closeBody := sync.OnceFunc(func() { _ = body.Close() })
					timer := time.AfterFunc(time.Until(tail.until), closeBody)
					_, _ = io.CopyBuffer(io.Discard, io.LimitReader(body, responseRecycleBytes+1), buffer)
					timer.Stop()
					closeBody()
					diagnosticWork.Done()
				}
			}()
		}
	})
	// Closing may release a channel observation. Join that producer before
	// the diagnostic writer and Redis client shut down.
	diagnosticWork.Add(1)
	select {
	case completedResponseBodies.queue <- responseTail{body: body, until: time.Now().Add(timeout)}:
	default:
		_ = body.Close()
		diagnosticWork.Done()
	}
}
