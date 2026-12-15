package service

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
)

const (
	capacityWaitBudget = 800 * time.Millisecond
	capacityPoll       = 25 * time.Millisecond
)

var errQueueFull = errors.New("capacity wait queue full")

type capacityTicket struct {
	id      string
	expires time.Time
	joined  bool
}

// Prefer the aggregate pool over per-channel limits. Only one ticket is
// needed even if both limits bind. Admission still checks both atomically.
func waitScope(scopes []channelLimitScope) (string, int) {
	for i := len(scopes) - 1; i >= 0; i-- {
		if scopes[i].inFlight > 0 {
			return scopes[i].key, 2 * scopes[i].inFlight
		}
	}
	return "", 0
}

func (s *localChannelLimit) pruneWaiters(now time.Time) {
	s.waiters = slices.DeleteFunc(s.waiters, func(t capacityTicket) bool { return !t.expires.After(now) })
}

func (s *localChannelLimit) removeWaiter(id string) {
	s.waiters = slices.DeleteFunc(s.waiters, func(t capacityTicket) bool { return t.id == id })
}

type waitBudgetKey struct{}

// WithCapacityWaitBudget shares the remaining queue time across attempts.
// It never shortens the deadline of the actual upstream request or stream.
func WithCapacityWaitBudget(ctx context.Context, remaining time.Duration) context.Context {
	var budget atomic.Int64
	budget.Store(int64(remaining))
	return context.WithValue(ctx, waitBudgetKey{}, &budget)
}

// WaitForChannelCapacity is the last resort after compatible routes are
// exhausted. Admission and dequeue share the same lock or Redis script.
func WaitForChannelCapacity(parent context.Context, id int, setting dto.ChannelSettings, cfg *dto.QuotaPacingConfig, estimate int) (reservation *ChannelReservation, err error) {
	start := time.Now()
	budget := capacityWaitBudget
	if remaining, ok := parent.Value(waitBudgetKey{}).(*atomic.Int64); ok {
		budget = min(budget, time.Duration(remaining.Load()))
		if budget <= 0 {
			return nil, &ChannelCapacityError{Trigger: CapacityConcurrency, RetryAfter: time.Second}
		}
		defer func() { remaining.Add(-int64(time.Since(start))) }()
	}
	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()
	plan, err := channelCapacity(ctx, id, setting, cfg)
	if err != nil {
		return nil, err
	}
	scope, limit := waitScope(plan.scopes)
	if limit <= 0 {
		return nil, &ChannelCapacityError{Trigger: CapacityConcurrency, RetryAfter: time.Second}
	}
	ticket := capacityTicket{id: common.GenerateRequestID(), expires: start.Add(budget)}
	plan.scopes[0].wait = &ticket
	ttl := channelLeaseTTL(parent)
	defer func() {
		elapsed := time.Since(start)
		if reservation == nil {
			if client := quotaRedis(); client != nil {
				cleanup, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
				defer cancel()
				// A canceled Redis call may already have acquired the lease.
				_, _ = client.Pipelined(cleanup, func(pipe redis.Pipeliner) error {
					pipe.ZRem(cleanup, scope+":wait", ticket.id)
					for _, sc := range plan.scopes {
						pipe.ZRem(cleanup, sc.key+":leases", ticket.id)
					}
					return nil
				})
			} else {
				channelLimits.mu.Lock()
				if s := channelLimits.scopes[scope]; s != nil {
					s.removeWaiter(ticket.id)
				}
				channelLimits.mu.Unlock()
			}
		}
		recordCapacityWait(id, elapsed, err)
	}()
	tick := time.NewTicker(capacityPoll)
	defer tick.Stop()
	for {
		reservation, err = channelAdmission(ctx, plan.scopes, ticket.id, ttl, max(1, estimate))
		if ctx.Err() != nil {
			reservation.Release()
			return nil, ctx.Err()
		}
		if err == nil {
			reservation.quota = plan.target
			reservation.cooldownScope = plan.scopes[0].key
			return reservation, nil
		}
		var reason *ChannelCapacityError
		if !errors.As(err, &reason) || reason.Trigger != CapacityConcurrency {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-tick.C:
		}
	}
}
