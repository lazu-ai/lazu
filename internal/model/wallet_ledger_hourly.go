package model

import (
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/pkg/billing"
	"gorm.io/gorm"
)

func walletLedgerHoursReady(tx *gorm.DB) (bool, error) {
	if !common.GetEnvOrDefaultBool("WALLET_LEDGER_HOURLY_ENABLED", false) {
		return false, nil
	}
	var ready bool
	err := tx.Raw("SELECT to_regclass('wallet_ledger_hourly_backfill') IS NOT NULL AND to_regclass('wallet_ledger_hourly') IS NOT NULL").Scan(&ready).Error
	if err != nil || !ready {
		return false, err
	}
	ready = false
	err = tx.Raw("SELECT ready FROM wallet_ledger_hourly_backfill WHERE singleton").Scan(&ready).Error
	return ready, err
}

// Each bucket is within one local date. With the projection enabled it
// also fits in one UTC hour. Only full hours can use the projection.
type walletLedgerBucket struct {
	start, end   time.Time
	first, limit int // displayed events in this bucket
	fullHour     bool
	totals       walletLedgerTotals
}

// A raw span is (start, end] in (created_at, id) order. ID zero sorts
// before every ledger ID, so time-only bounds give [start, end).
type walletLedgerSpan struct {
	start, end     time.Time
	startID, endID uint
	totals         *walletLedgerTotals
}

func (s *walletStatement) readPostgresWalletLedgerRange(tx *gorm.DB, userID int, start, end time.Time, hourly bool) error {
	hours := make(map[time.Time]walletLedgerTotals)
	if hourly {
		var rows []struct {
			Hour           time.Time
			CreditMicrousd billing.MicroUSD
			SpendMicrousd  billing.MicroUSD
			Movements      int64
		}
		if err := tx.Table("wallet_ledger_hourly").
			Select("hour, credit_microusd, spend_microusd, movements").
			Where("user_id = ? AND hour >= ? AND hour < ? AND movements > 0", userID, start, end.Truncate(time.Hour)).
			Scan(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			hours[row.Hour.UTC()] = walletLedgerTotals{row.CreditMicrousd, row.SpendMicrousd, row.Movements}
		}
	}

	buckets := s.buckets(start, end, hourly)
	parts := make([]walletLedgerTotals, len(s.rows))
	spans := s.rawSpans(buckets, parts)
	if err := readWalletLedgerSpans(tx, userID, spans); err != nil {
		return err
	}
	s.applyBuckets(buckets, hours, parts)
	return nil
}

func (s *walletStatement) rawSpans(buckets []walletLedgerBucket, parts []walletLedgerTotals) []walletLedgerSpan {
	var spans []walletLedgerSpan
	for i := range buckets {
		b := &buckets[i]
		from, id := b.start, uint(0)
		// Prefixes are disjoint even when several events share a timestamp.
		// A complete hour already includes its tail after the last event.
		for j := b.first; j < b.limit; j++ {
			row := s.rows[j]
			spans = append(spans, walletLedgerSpan{from, row.CreatedAt, id, row.ID, &parts[j]})
			from, id = row.CreatedAt, row.ID
		}
		if !b.fullHour {
			spans = append(spans, walletLedgerSpan{from, b.end, id, 0, &b.totals})
		}
	}
	return spans
}

func (s *walletStatement) applyBuckets(buckets []walletLedgerBucket, hours map[time.Time]walletLedgerTotals, parts []walletLedgerTotals) {
	for _, b := range buckets {
		if b.fullHour {
			b.totals = hours[b.start]
		}
		balance := s.ClosingBalanceMicrousd
		for j := b.first; j < b.limit; j++ {
			part := parts[j]
			balance += part.CreditMicrousd - part.SpendMicrousd
			s.Events[j].BalanceAfterMicrousd = balance
			if !b.fullHour {
				b.totals.CreditMicrousd += part.CreditMicrousd
				b.totals.SpendMicrousd += part.SpendMicrousd
				b.totals.Movements += part.Movements
			}
		}
		s.addTotals(b.start.In(s.location).Format(time.DateOnly), b.totals)
	}
}

func (s *walletStatement) buckets(start, end time.Time, hourly bool) []walletLedgerBucket {
	var buckets []walletLedgerBucket
	event := 0
	for start.Before(end) {
		// Use the offset valid at the start, stopping at any change before
		// local midnight (including half-hour DST transitions).
		local := start.In(s.location)
		y, m, d := local.Date()
		_, offset := local.Zone()
		next := time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC).Add(-time.Duration(offset) * time.Second)
		if _, change := local.ZoneBounds(); change.After(start) && change.Before(next) {
			next = change.UTC()
		}
		if hourly {
			if hourEnd := start.Truncate(time.Hour).Add(time.Hour); hourEnd.Before(next) {
				next = hourEnd
			}
		}
		if next.After(end) {
			next = end
		}
		first := event
		for event < len(s.rows) && s.rows[event].CreatedAt.Before(next) {
			event++
		}
		buckets = append(buckets, walletLedgerBucket{
			start: start, end: next, first: first, limit: event,
			fullHour: hourly && next.Sub(start) == time.Hour,
		})
		start = next
	}
	return buckets
}

func readWalletLedgerSpans(tx *gorm.DB, userID int, spans []walletLedgerSpan) error {
	if len(spans) == 0 {
		return nil
	}
	var ranges []string
	var args []any
	for i, span := range spans {
		ranges = append(ranges, "(?::int, ?::timestamptz, ?::bigint, ?::timestamptz, ?::bigint)")
		args = append(args, i, span.start, span.startID, span.end, span.endID)
	}
	args = append(args, userID, openingBalanceRefType)
	// Keep the aggregate inside LATERAL so every scan is parameterized by
	// payer and time bounds, even for a long list of sparse intervals.
	var rows []walletLedgerTotals
	err := tx.Raw(`SELECT totals.* FROM (VALUES `+strings.Join(ranges, ",")+`)
		AS bounds(seq, starts_at, start_id, ends_at, end_id)
		CROSS JOIN LATERAL (
			SELECT COALESCE(SUM(GREATEST(delta_microusd, 0)), 0) AS credit_microusd,
				COALESCE(SUM(GREATEST(-delta_microusd::numeric, 0)), 0) AS spend_microusd,
				COUNT(*) AS movements
			FROM wallet_ledgers
			WHERE user_id = ? AND ref_type IS DISTINCT FROM ?
				AND created_at >= bounds.starts_at AND created_at <= bounds.ends_at
				AND (created_at, id) > (bounds.starts_at, bounds.start_id)
				AND (created_at, id) <= (bounds.ends_at, bounds.end_id)
		) AS totals ORDER BY bounds.seq`, args...).Scan(&rows).Error
	if err != nil {
		return err
	}
	for i, totals := range rows {
		*spans[i].totals = totals
	}
	return nil
}
