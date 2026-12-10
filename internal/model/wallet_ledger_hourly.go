package model

import (
	"sort"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/pkg/billing"
	"gorm.io/gorm"
)

type walletLedgerHour struct {
	Hour           time.Time
	CreditMicrousd billing.MicroUSD
	SpendMicrousd  billing.MicroUSD
}

type walletLedgerSpan struct {
	start time.Time
	end   time.Time
}

func readPostgresWalletLedgerRange(tx *gorm.DB, payerID int, start, end time.Time, location *time.Location) (WalletLedgerRange, error) {
	result := WalletLedgerRange{Items: []WalletLedgerDailyMovement{}}
	ready, err := walletLedgerHoursReady(tx)
	if err != nil {
		return result, err
	}
	historyEnd := start
	if ready {
		historyEnd = start.Truncate(time.Hour)
	}
	// Migration seeds are part of the opening balance even if they occur
	// within the requested range, provided they precede the range's end.
	var baseline billing.MicroUSD
	if err := tx.Model(&WalletLedger{}).
		Where("user_id = ? AND ref_type = ? AND created_at < ?", payerID, openingBalanceRefType, end).
		Select("COALESCE(SUM(delta_microusd), 0)").Scan(&baseline).Error; err != nil {
		return result, err
	}
	history := tx.Model(&WalletLedger{}).Where("user_id = ? AND created_at < ? AND ref_type IS DISTINCT FROM ?", payerID, start, openingBalanceRefType)
	delta := "COALESCE(SUM(delta_microusd), 0)"
	if ready {
		history = history.Where("created_at >= ?", historyEnd)
		delta += " + (SELECT COALESCE(SUM(credit_microusd::numeric - spend_microusd), 0) FROM wallet_ledger_hourly WHERE user_id = ? AND hour < ? AND movements > 0)"
		history = history.Select(delta, payerID, historyEnd)
	} else {
		history = history.Select(delta)
	}
	if err := history.Scan(&result.OpeningBalanceMicrousd).Error; err != nil {
		return result, err
	}
	result.OpeningBalanceMicrousd += baseline
	days := make(map[string]WalletLedgerDailyMovement)
	raw := []walletLedgerSpan{{start, end}}
	if ready {
		raw = nil
		for hour := start.Truncate(time.Hour); hour.Before(end); hour = hour.Add(time.Hour) {
			next := hour.Add(time.Hour)
			first, last := hour.In(location), next.Add(-time.Nanosecond).In(location)
			_, zoneEnd := first.ZoneBounds()
			if hour.Before(start) || next.After(end) || first.Day() != last.Day() || (!zoneEnd.IsZero() && zoneEnd.Before(next)) {
				raw = append(raw, walletLedgerSpan{laterWalletTime(hour, start), earlierWalletTime(next, end)})
			}
		}
		var hours []walletLedgerHour
		if err := tx.Table("wallet_ledger_hourly").
			Select("hour, credit_microusd, spend_microusd").
			Where("user_id = ? AND hour >= ? AND hour < ? AND movements > 0", payerID, start, end.Truncate(time.Hour)).
			Scan(&hours).Error; err != nil {
			return result, err
		}
		excluded := make(map[time.Time]bool, len(raw))
		for _, span := range raw {
			excluded[span.start.UTC().Truncate(time.Hour)] = true
		}
		for _, hour := range hours {
			if !excluded[hour.Hour.UTC()] {
				addWalletDay(days, hour.Hour.In(location).Format(time.DateOnly), hour.CreditMicrousd, hour.SpendMicrousd)
			}
		}
	}
	if err := readWalletLedgerSpans(tx, payerID, location, raw, days); err != nil {
		return result, err
	}
	for day := range days {
		result.Items = append(result.Items, days[day])
	}
	sort.Slice(result.Items, func(i, j int) bool { return result.Items[i].Date < result.Items[j].Date })
	balance := result.OpeningBalanceMicrousd
	for i := range result.Items {
		balance += result.Items[i].CreditMicrousd - result.Items[i].SpendMicrousd
		result.Items[i].ClosingBalanceMicrousd = balance
	}
	return result, nil
}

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

func addWalletDay(days map[string]WalletLedgerDailyMovement, date string, credit, spend billing.MicroUSD) {
	day := days[date]
	day.Date = date
	day.CreditMicrousd += credit
	day.SpendMicrousd += spend
	days[date] = day
}

func readWalletLedgerSpans(tx *gorm.DB, payerID int, location *time.Location, spans []walletLedgerSpan, days map[string]WalletLedgerDailyMovement) error {
	if len(spans) == 0 {
		return nil
	}
	// Use Go's timezone rules for local midnights. Intervals ending at a
	// timezone transition also stop there, including non-hour DST offsets.
	var ranges []string
	var args []any
	for _, span := range spans {
		for start := span.start; start.Before(span.end); {
			local := start.In(location)
			y, m, d := local.Date()
			_, offset := local.Zone()
			end := time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC).Add(-time.Duration(offset) * time.Second)
			_, zoneEnd := local.ZoneBounds()
			if !zoneEnd.IsZero() {
				end = earlierWalletTime(end, zoneEnd)
			}
			end = earlierWalletTime(end, span.end)
			ranges = append(ranges, "(?::date, ?::timestamptz, ?::timestamptz)")
			args = append(args, local.Format(time.DateOnly), start, end)
			start = end
		}
	}
	args = append(args, payerID, openingBalanceRefType)
	var rows []struct {
		Date           string
		CreditMicrousd billing.MicroUSD
		SpendMicrousd  billing.MicroUSD
	}
	err := tx.Raw(`SELECT bounds.day::text AS date,
		SUM(GREATEST(l.delta_microusd, 0)) AS credit_microusd,
		SUM(GREATEST(-l.delta_microusd::numeric, 0)) AS spend_microusd
		FROM (VALUES `+strings.Join(ranges, ",")+`) AS bounds(day, starts_at, ends_at)
		JOIN wallet_ledgers l ON l.created_at >= bounds.starts_at AND l.created_at < bounds.ends_at
		WHERE l.user_id = ? AND l.ref_type IS DISTINCT FROM ?
		GROUP BY bounds.day`, args...).Scan(&rows).Error
	if err != nil {
		return err
	}
	for _, row := range rows {
		addWalletDay(days, row.Date, row.CreditMicrousd, row.SpendMicrousd)
	}
	return nil
}

func earlierWalletTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func laterWalletTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
