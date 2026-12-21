package model

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/pkg/billing"
	"gorm.io/gorm"
)

// WalletLedgerDailyMovement keeps the original sign-based columns alongside
// net API usage. Individual request movements never leave the backend.
type WalletLedgerDailyMovement struct {
	Date                   string           `json:"date"`
	CreditMicrousd         billing.MicroUSD `json:"credit_microusd"`
	SpendMicrousd          billing.MicroUSD `json:"spend_microusd"`
	ClosingBalanceMicrousd billing.MicroUSD `json:"closing_balance_microusd"`
	UsageMicrousd          billing.MicroUSD `json:"usage_microusd"`
}

// WalletLedgerEvent contains only the owner-visible projection of a movement.
type WalletLedgerEvent struct {
	WalletEvent
	BalanceAfterMicrousd billing.MicroUSD `json:"balance_after_microusd"`
	TopUpID              string           `json:"top_up_id,omitempty"`
	PaymentMethod        string           `json:"payment_method,omitempty"`
	InvoiceNumber        string           `json:"invoice_number,omitempty"`
}

type WalletLedgerRange struct {
	OpeningBalanceMicrousd billing.MicroUSD            `json:"opening_balance_microusd"`
	ClosingBalanceMicrousd billing.MicroUSD            `json:"closing_balance_microusd"`
	TopupMicrousd          billing.MicroUSD            `json:"topup_microusd"`
	TopupCount             int                         `json:"topup_count"`
	ReversalCount          int                         `json:"reversal_count"`
	OtherMicrousd          billing.MicroUSD            `json:"other_microusd"`
	OtherCount             int                         `json:"other_count"`
	UsageMicrousd          billing.MicroUSD            `json:"usage_microusd"`
	UsageDays              int                         `json:"usage_days"`
	EventsTruncated        bool                        `json:"events_truncated"`
	Items                  []WalletLedgerDailyMovement `json:"items"`
	Events                 []WalletLedgerEvent         `json:"events"`
}

const maxWalletLedgerEvents = 1000

type walletLedgerTotals struct {
	CreditMicrousd billing.MicroUSD
	SpendMicrousd  billing.MicroUSD
	Movements      int64
}

type walletDayCounts struct {
	eventDelta        billing.MicroUSD
	events, movements int64
}

// The public event has second precision. Keep its exact ledger key and order
// lookup keys separate so neither private references nor metadata can escape.
type walletEventKey struct {
	ID                  uint
	CreatedAt           time.Time
	tradeNo, reversalID string
}

type walletStatement struct {
	WalletLedgerRange
	location *time.Location
	days     map[string]walletDayCounts
	rows     []walletEventKey
}

func (s *walletStatement) addEvent(row WalletLedger) {
	switch row.Kind {
	case WalletLedgerKindTopup:
		s.TopupMicrousd += row.DeltaMicrousd
		s.TopupCount++
	case WalletLedgerKindPaymentReversal:
		s.TopupMicrousd += row.DeltaMicrousd
		s.ReversalCount++
	case WalletLedgerKindBonus, WalletLedgerKindAdjustment:
		s.OtherMicrousd += row.DeltaMicrousd
		s.OtherCount++
	default:
		return
	}
	date := row.CreatedAt.In(s.location).Format(time.DateOnly)
	counts := s.days[date]
	counts.eventDelta += row.DeltaMicrousd
	counts.events++
	s.days[date] = counts
	if len(s.Events) == maxWalletLedgerEvents {
		s.EventsTruncated = true
		return
	}
	s.rows = append(s.rows, walletEventKey{
		ID: row.ID, CreatedAt: row.CreatedAt,
		tradeNo: statementTradeNo(row), reversalID: reversedTopUpID(row),
	})
	s.Events = append(s.Events, WalletLedgerEvent{WalletEvent: userWalletEvent(row), BalanceAfterMicrousd: s.ClosingBalanceMicrousd})
}

// addTotals consumes consecutive ledger intervals. Removing non-usage by
// kind from both the delta and the row count preserves zero-net usage days.
func (s *walletStatement) addTotals(date string, totals walletLedgerTotals) {
	if totals.Movements == 0 {
		return
	}
	if len(s.Items) == 0 || s.Items[len(s.Items)-1].Date != date {
		s.Items = append(s.Items, WalletLedgerDailyMovement{Date: date})
	}
	day := &s.Items[len(s.Items)-1]
	day.CreditMicrousd += totals.CreditMicrousd
	day.SpendMicrousd += totals.SpendMicrousd
	s.ClosingBalanceMicrousd += totals.CreditMicrousd - totals.SpendMicrousd
	day.ClosingBalanceMicrousd = s.ClosingBalanceMicrousd
	counts := s.days[date]
	counts.movements += totals.Movements
	s.days[date] = counts
}

func (s *walletStatement) finish() {
	for i := range s.Items {
		day := &s.Items[i]
		counts := s.days[day.Date]
		day.UsageMicrousd = counts.eventDelta + day.SpendMicrousd - day.CreditMicrousd
		s.UsageMicrousd += day.UsageMicrousd
		if counts.movements > counts.events {
			s.UsageDays++
		}
	}
}

// GetUserWalletLedgerRange returns the statement for [start, end).
func GetUserWalletLedgerRange(userID int, start, end time.Time, location *time.Location) (WalletLedgerRange, error) {
	return GetUserWalletLedgerRangeContext(context.Background(), userID, start, end, location)
}

func GetUserWalletLedgerRangeContext(ctx context.Context, userID int, start, end time.Time, location *time.Location) (WalletLedgerRange, error) {
	if location == nil {
		location = time.UTC
	}
	s := walletStatement{
		WalletLedgerRange: WalletLedgerRange{Items: []WalletLedgerDailyMovement{}, Events: []WalletLedgerEvent{}},
		location:          location, days: make(map[string]walletDayCounts),
	}
	if CoreDB() == nil {
		return s.WalletLedgerRange, nil
	}
	if userID <= 0 || !end.After(start) {
		return WalletLedgerRange{}, errors.New("invalid wallet ledger range")
	}
	start, end = start.UTC(), end.UTC()
	err := CoreDB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		postgres := tx.Dialector.Name() == "postgres"
		var hourly bool
		if postgres {
			var err error
			hourly, err = walletLedgerHoursReady(tx)
			if err != nil {
				return err
			}
		}
		if err := s.readOpening(tx, userID, start, end, hourly); err != nil {
			return err
		}
		if err := s.readMovements(tx, userID, start, end, postgres); err != nil {
			return err
		}
		if postgres {
			if err := s.readPostgresWalletLedgerRange(tx, userID, start, end, hourly); err != nil {
				return err
			}
		}
		s.finish()
		return s.loadOrders(tx, userID)
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return WalletLedgerRange{}, err
	}
	return s.WalletLedgerRange, nil
}

func (s *walletStatement) readOpening(tx *gorm.DB, userID int, start, end time.Time, hourly bool) error {
	// Seeds before end are baseline even when they fall inside the statement.
	// Keep this lookup separate so it can use (user_id, ref_type, ref_id).
	history := tx.Model(&WalletLedger{}).Where("user_id = ? AND created_at < ?", userID, start).
		Where("ref_type IS NULL OR ref_type <> ?", openingBalanceRefType)
	total := `COALESCE(SUM(delta_microusd), 0) +
		(SELECT COALESCE(SUM(delta_microusd), 0) FROM wallet_ledgers
		 WHERE user_id = ? AND ref_type = ? AND created_at < ?)`
	args := []any{userID, openingBalanceRefType, end}
	if hourly {
		hour := start.Truncate(time.Hour)
		history = history.Where("created_at >= ?", hour)
		total += ` + (SELECT COALESCE(SUM(credit_microusd::numeric - spend_microusd), 0)
			FROM wallet_ledger_hourly WHERE user_id = ? AND hour < ? AND movements > 0)`
		args = append(args, userID, hour)
	}
	if err := history.Select(total, args...).Scan(&s.OpeningBalanceMicrousd).Error; err != nil {
		return err
	}
	s.ClosingBalanceMicrousd = s.OpeningBalanceMicrousd
	return nil
}

func (s *walletStatement) readMovements(tx *gorm.DB, userID int, start, end time.Time, postgres bool) error {
	query := tx.Model(&WalletLedger{}).
		Where("user_id = ? AND created_at >= ? AND created_at < ?", userID, start, end).
		Where("ref_type IS NULL OR ref_type <> ?", openingBalanceRefType).
		Order("created_at ASC, id ASC")
	if postgres {
		// Keep the literal predicate for idx_wallet_ledgers_account_events.
		query = query.Where("kind <> 'spend'").Where("kind IN ?", []string{
			WalletLedgerKindTopup, WalletLedgerKindPaymentReversal, WalletLedgerKindBonus, WalletLedgerKindAdjustment,
		})
	}
	rows, err := query.Select(`id, created_at, delta_microusd, kind, COALESCE(ref_type, ''),
		CASE WHEN kind IN ('topup','bonus') THEN COALESCE(ref_id, '') ELSE '' END,
		CASE WHEN kind IN ('adjustment','payment_reversal') THEN COALESCE(metadata, '') ELSE '' END`).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var row WalletLedger
		if err := rows.Scan(&row.ID, &row.CreatedAt, &row.DeltaMicrousd, &row.Kind, &row.RefType, &row.RefID, &row.Metadata); err != nil {
			return err
		}
		if !postgres {
			s.addTotals(row.CreatedAt.In(s.location).Format(time.DateOnly), walletLedgerTotals{
				CreditMicrousd: max(row.DeltaMicrousd, 0), SpendMicrousd: max(-row.DeltaMicrousd, 0), Movements: 1,
			})
		}
		s.addEvent(row)
	}
	return rows.Err()
}

func statementTradeNo(row WalletLedger) string {
	if row.Kind == WalletLedgerKindTopup && strings.HasSuffix(row.RefID, ":paid") {
		return strings.TrimSuffix(row.RefID, ":paid")
	}
	if row.Kind == WalletLedgerKindBonus && row.RefType == "topup" && strings.HasSuffix(row.RefID, ":bonus") {
		return strings.TrimSuffix(row.RefID, ":bonus")
	}
	return ""
}

func (s *walletStatement) loadOrders(tx *gorm.DB, userID int) error {
	var trades, ids []string
	for _, row := range s.rows {
		if row.tradeNo != "" {
			trades = append(trades, row.tradeNo)
		} else if row.reversalID != "" {
			ids = append(ids, row.reversalID)
		}
	}
	if len(trades)+len(ids) == 0 {
		return nil
	}
	var orders []TopUp
	if err := tx.Select("trade_no", "public_id", "payment_method", "status", "invoice_status", "stripe_invoice_id", "stripe_invoice_number").
		Where("user_id = ? AND (trade_no IN ? OR public_id IN ?)", userID, trades, ids).Find(&orders).Error; err != nil {
		return err
	}
	byTrade := make(map[string]*TopUp)
	byID := make(map[string]*TopUp)
	for i := range orders {
		order := &orders[i]
		byTrade[order.TradeNo] = order
		byID[order.PublicID] = order
	}
	for i, row := range s.rows {
		var order *TopUp
		if row.tradeNo != "" {
			order = byTrade[row.tradeNo]
		} else if row.reversalID != "" {
			order = byID[row.reversalID]
		}
		if order == nil {
			continue
		}
		event := &s.Events[i]
		event.TopUpID = order.PublicID
		if event.Kind == WalletLedgerKindTopup {
			event.PaymentMethod = order.PaymentMethod
			if order.HasReadyInvoice() {
				event.InvoiceNumber = order.StripeInvoiceNumber
			}
		}
	}
	return nil
}
