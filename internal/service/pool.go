package service

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
)

type poolModelKey struct{}

type poolRequest struct{ name, lane string }

func WithPoolModel(ctx context.Context, name, lane string) context.Context {
	return context.WithValue(ctx, poolModelKey{}, poolRequest{name, lane})
}

// PoolPreferred does not change protocol or health eligibility.
func PoolPreferred(ctx context.Context, s dto.ChannelSettings, name string) bool {
	if s.SharedLimitGroup == "" {
		return false
	}
	g, err := sharedChannelLimit(ctx, s.SharedLimitGroup, s)
	return err == nil && g.config != nil && g.config.Pool.Rank(name) > 0
}

type poolTier struct {
	rank, flight, rpm int
	borrow, block     bool
}

// Average positive deficits only: a nearly unused account must not hide
// another account that is burning its weekly allowance too quickly.
func windowPressure(windows []quotaWindow, now time.Time) float64 {
	var deficit float64
	n := 0
	for _, w := range windows {
		if w.Reset <= now.Unix() || w.Seconds <= 0 {
			continue
		}
		remaining := min(1.0, float64(w.Reset-now.Unix())/float64(w.Seconds))
		deficit += max(0.0, w.Used-100*(1-remaining))
		n++
	}
	return deficit / float64(max(1, n))
}

func makeTier(rank int, s channelLimitScope, p *dto.PoolPolicy, v quotaView, now time.Time) poolTier {
	rule := p.Tiers[rank-1]
	pressure := windowPressure(v.Windows, now)
	t := poolTier{rank: rank, flight: max(1, int(float64(s.inFlight)*rule.Flight/100)), rpm: max(1, int(float64(s.rpm)*rule.RPM/100))}
	t.block = v.statusStale || s.inFlight <= 0 || s.rpm <= 0 || v.MaxInFlight <= 0 || v.MaxRPM <= 0 ||
		rank == 4 && (pressure >= 20 || v.State == QuotaPaced) || rank >= 3 && (pressure >= 35 || v.State == QuotaTrickle) || rank >= 2 && pressure >= 50
	t.borrow = p.Borrow && v.State == QuotaNormal && pressure < 10
	return t
}

// Keep in sync with the atomic script. Unused RPM is lent in proportion
// to elapsed minute time because a spent request cannot be reclaimed.
func (t poolTier) check(s channelLimitScope, flight, hits int, idle, elapsed int64) string {
	f, r := t.flight, t.rpm
	if flight < f && hits < r {
		return "normal"
	}
	if t.borrow && idle >= 30000 {
		step := 1
		if idle >= 60000 {
			step = 2
		}
		f += (s.inFlight - f) * step / 2
		r += int(float64(s.rpm-r) * float64(step) * float64(elapsed) / 120000)
	}
	if flight >= f && f < s.inFlight || hits >= r && r < s.rpm {
		return "protected"
	}
	return "borrow"
}

// Routing, affinity and the final reservation share the gateway request ID.
// A missing ID opts out of partial rollout. The hash never leaves this process.
func trialSelected(ctx context.Context, percent int) bool {
	if percent == 100 {
		return true
	}
	id, _ := ctx.Value(common.RequestIdKey).(string)
	if percent == 0 || id == "" {
		return false
	}
	sum := sha256.Sum256([]byte(id))
	return (int(sum[0])*256+int(sum[1]))%100 < percent
}

func (t poolTier) trial(s channelLimitScope, rule *dto.PoolTrial, v quotaView, now time.Time) poolTier {
	i := t.rank - 1
	t.flight = max(1, int(float64(s.inFlight)*rule.Flight[i]/100))
	t.rpm = max(1, int(float64(s.rpm)*rule.RPM[i]/100))
	t.borrow = rule.Borrow && v.State == QuotaNormal && windowPressure(v.Windows, now) < 10
	return t
}
