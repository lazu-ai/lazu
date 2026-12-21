package model

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/pkg/billing"
	"gorm.io/gorm"
)

func TestGetUserWalletLedgerRangeAggregatesEveryMovementAndTreatsSeedAsBaseline(t *testing.T) {
	db := withPricingTestDB(t, "wallet_ledger_range")
	start := time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(31 * 24 * time.Hour)
	rows := []WalletLedger{
		{UserID: 7, DeltaMicrousd: 10_000_000, Kind: WalletLedgerKindTopup, RefType: "opening", RefID: "before", PricingVersion: 1, CreatedAt: start.Add(-time.Hour)},
		{UserID: 7, DeltaMicrousd: 20_000_000, Kind: WalletLedgerKindAdjustment, RefType: openingBalanceRefType, RefID: "user:7", PricingVersion: 1, CreatedAt: start.Add(30 * time.Minute)},
		{UserID: 7, DeltaMicrousd: -2_000_000, Kind: WalletLedgerKindSpend, RefType: "relay", RefID: "spend", PricingVersion: 1, Metadata: `{"secret":"hidden"}`, CreatedAt: start.Add(time.Hour)},
		{UserID: 7, DeltaMicrousd: 1_000_000, Kind: WalletLedgerKindRefund, RefType: "refund", RefID: "refund", PricingVersion: 1, CreatedAt: start.Add(2 * time.Hour)},
		{UserID: 7, DeltaMicrousd: 500_000, Kind: WalletLedgerKindBonus, RefType: "affiliate_transfer", RefID: "bonus", PricingVersion: 1, CreatedAt: start.Add(3 * time.Hour)},
		{UserID: 7, DeltaMicrousd: -250_000, Kind: WalletLedgerKindAdjustment, RefType: "admin", RefID: "adjustment", PricingVersion: 1, CreatedAt: start.Add(4 * time.Hour)},
		{UserID: 7, DeltaMicrousd: -1_000_000, Kind: WalletLedgerKindSpend, RefType: "relay", RefID: "late-spend", PricingVersion: 1, CreatedAt: start.Add(23*time.Hour + 30*time.Minute)},
		{UserID: 7, DeltaMicrousd: 99_000_000, Kind: WalletLedgerKindTopup, RefType: "later", RefID: "end-boundary", PricingVersion: 1, CreatedAt: end},
		{UserID: 8, DeltaMicrousd: 88_000_000, Kind: WalletLedgerKindTopup, RefType: "other", RefID: "other-user", PricingVersion: 1, CreatedAt: start.Add(time.Hour)},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("create wallet ledger rows: %v", err)
	}

	ledger, err := GetUserWalletLedgerRange(7, start, end, time.FixedZone("UTC+8", 8*60*60))
	if err != nil {
		t.Fatalf("query wallet ledger range: %v", err)
	}
	if ledger.OpeningBalanceMicrousd != billing.MicroUSD(30_000_000) {
		t.Fatalf("expected opening balance 30000000 including the migration seed, got %d", ledger.OpeningBalanceMicrousd)
	}
	if len(ledger.Items) != 2 {
		t.Fatalf("expected two daily aggregates, got %#v", ledger.Items)
	}
	first := ledger.Items[0]
	if first.Date != "2026-08-01" || first.CreditMicrousd != 1_500_000 || first.SpendMicrousd != 2_250_000 || first.ClosingBalanceMicrousd != 29_250_000 {
		t.Fatalf("unexpected first daily aggregate: %#v", first)
	}
	second := ledger.Items[1]
	if second.Date != "2026-08-02" || second.CreditMicrousd != 0 || second.SpendMicrousd != 1_000_000 || second.ClosingBalanceMicrousd != 28_250_000 {
		t.Fatalf("unexpected second daily aggregate: %#v", second)
	}
}

func TestGetUserWalletLedgerRangeUsesDSTOffsetAtEachMovement(t *testing.T) {
	db := withPricingTestDB(t, "wallet_ledger_dst_range")
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("load DST timezone: %v", err)
	}
	start := time.Date(2026, time.March, 7, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC)
	rows := []WalletLedger{
		// 23:30 EST on March 7. A fixed -04:00 offset would misbucket this as March 8.
		{UserID: 9, DeltaMicrousd: 1_000_000, Kind: WalletLedgerKindTopup, RefType: "topup", RefID: "before-dst", PricingVersion: 1, CreatedAt: time.Date(2026, time.March, 8, 4, 30, 0, 0, time.UTC)},
		// 00:30 EDT on March 9, after the spring-forward transition.
		{UserID: 9, DeltaMicrousd: -250_000, Kind: WalletLedgerKindSpend, RefType: "relay", RefID: "after-dst", PricingVersion: 1, CreatedAt: time.Date(2026, time.March, 9, 4, 30, 0, 0, time.UTC)},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("create DST wallet ledger rows: %v", err)
	}

	ledger, err := GetUserWalletLedgerRange(9, start, end, location)
	if err != nil {
		t.Fatalf("query DST wallet ledger range: %v", err)
	}
	if len(ledger.Items) != 2 || ledger.Items[0].Date != "2026-03-07" || ledger.Items[1].Date != "2026-03-09" {
		t.Fatalf("expected per-movement DST grouping, got %#v", ledger.Items)
	}
	if ledger.Items[0].ClosingBalanceMicrousd != 1_000_000 || ledger.Items[1].ClosingBalanceMicrousd != 750_000 {
		t.Fatalf("unexpected DST closing balances: %#v", ledger.Items)
	}
}

func TestGetUserWalletLedgerRangeRejectsInvalidRange(t *testing.T) {
	withPricingTestDB(t, "wallet_ledger_invalid_range")
	now := time.Now()
	if _, err := GetUserWalletLedgerRange(1, now, now, time.UTC); err == nil {
		t.Fatal("expected an invalid range error")
	}
}

func TestWalletStatementBalances(t *testing.T) {
	checkWalletStatement(t, withPricingTestDB(t, "statement_balances"))
}

// Run the same independent balance expectations on the stream, PostgreSQL
// raw aggregates, and the hourly projection. Lord Howe's midnight splits a
// UTC hour before the half-hour spring transition, then lands on the hour.
func checkWalletStatement(t *testing.T, db *gorm.DB) {
	t.Helper()
	loc, err := time.LoadLocation("Australia/Lord_Howe")
	if err != nil {
		t.Fatal(err)
	}
	const user = 71
	start := time.Date(2026, 10, 2, 13, 15, 0, 0, time.UTC)
	end := start.Add(96 * time.Hour)
	same := start.Add(67 * time.Minute)
	row := func(at time.Time, kind, refType, ref string, delta billing.MicroUSD) WalletLedger {
		return WalletLedger{UserID: user, Kind: kind, RefType: refType, RefID: ref, CreatedAt: at, DeltaMicrousd: delta}
	}
	rows := []WalletLedger{
		row(start.Add(-24*time.Hour), "topup", "topup", "old", 1000),
		row(start.Add(-time.Minute), "adjustment", "admin", "recent", 3),
		row(same, "adjustment", openingBalanceRefType, "seed", 7),
		row(start, "bonus", "user_signup", "welcome", 10),
		row(start.Add(time.Minute), "spend", "relay", "a", -2),
		row(start.Add(15*time.Minute), "adjustment", "admin", "midnight", -7),
		row(start.Add(16*time.Minute), "refund", "relay", "b", 3),
		row(start.Add(45*time.Minute), "spend", "relay", "c", -4),
		row(same, "topup", "topup", "hidden:order:paid", 100),
		row(same, "spend", "relay", "d", -9),
		row(same, "bonus", "topup", "hidden:order:bonus", 6),
		row(same, "refund", "relay", "e", 2),
		row(same, "payment_reversal", "dispute", "hidden:dispute", -30),
		row(same.Add(time.Microsecond), "spend", "relay", "f", -1),
		row(start.Add(24*time.Hour+25*time.Minute), "spend", "relay", "g", -20),
		row(start.Add(24*time.Hour+26*time.Minute), "refund", "relay", "h", 20),
		row(start.Add(27*time.Hour), "adjustment", "admin", "after-dst", -3),
		row(start.Add(48*time.Hour-10*time.Minute), "bonus", "affiliate_transfer", "referral", 1),
		row(start.Add(72*time.Hour-10*time.Minute), "refund", "relay", "i", 5),
		row(end, "adjustment", "admin", "end", 300),
		row(end, "adjustment", openingBalanceRefType, "late-seed", 500),
		row(same, "topup", "topup", "unrelated", 99),
	}
	rows[5].Metadata = `{"customer_note":"  correction  ","admin_username":"hidden"}`
	rows[12].Metadata = `{"top_up_id":"tu_order"}`
	rows[len(rows)-1].UserID++
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	stale := billing.MicroUSD(9999)
	order := TopUp{UserId: user, TradeNo: "hidden:order", PublicID: "tu_order", PaymentMethod: "card",
		Status: common.TopUpStatusSuccess, InvoiceStatus: "ready", StripeInvoiceID: "hidden", StripeInvoiceNumber: "INV",
		BalanceAfterMicrousd: &stale}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	modes := []string{"false"}
	if db.Dialector.Name() == "postgres" {
		modes = append(modes, "true")
	}
	for _, mode := range modes {
		t.Setenv("WALLET_LEDGER_HOURLY_ENABLED", mode)
		got, err := GetUserWalletLedgerRange(user, start, end, loc)
		if err != nil {
			t.Fatal(err)
		}
		if got.OpeningBalanceMicrousd != 1010 || got.ClosingBalanceMicrousd != 1081 ||
			got.TopupMicrousd != 70 || got.TopupCount != 1 || got.ReversalCount != 1 ||
			got.OtherMicrousd != 7 || got.OtherCount != 5 || got.UsageMicrousd != 6 || got.UsageDays != 4 ||
			got.EventsTruncated || got.OpeningBalanceMicrousd+got.TopupMicrousd+got.OtherMicrousd-got.UsageMicrousd != got.ClosingBalanceMicrousd {
			t.Fatalf("hourly=%s, wrong statement: %+v", mode, got)
		}
		wantDays := []WalletLedgerDailyMovement{
			{"2026-10-02", 10, 2, 1018, 2},
			{"2026-10-03", 111, 51, 1078, 9},
			{"2026-10-04", 20, 23, 1075, 0},
			{"2026-10-05", 1, 0, 1076, 0},
			{"2026-10-06", 5, 0, 1081, -5},
		}
		if !reflect.DeepEqual(got.Items, wantDays) {
			t.Fatalf("hourly=%s, days %+v, want %+v", mode, got.Items, wantDays)
		}
		// Each gap before an event is the signed sum of just the intervening
		// request rows. The final gap ends at that day's closing balance.
		gaps := [][]billing.MicroUSD{{0, -2}, {0, -1, -9, 2, -1}, {0, 0}, {0, 0}, {5}}
		eventRows := []int{3, 5, 8, 10, 12, 16, 17}
		if len(got.Events) != len(eventRows) {
			t.Fatalf("hourly=%s, events %+v", mode, got.Events)
		}
		balance := got.OpeningBalanceMicrousd
		var usage billing.MicroUSD
		n := 0
		for i, day := range got.Items {
			if balance+day.CreditMicrousd-day.SpendMicrousd != day.ClosingBalanceMicrousd {
				t.Fatalf("daily chain broken at %s", day.Date)
			}
			usage += day.UsageMicrousd
			for j, gap := range gaps[i] {
				balance += gap
				if j == len(gaps[i])-1 {
					break
				}
				event, original := got.Events[n], rows[eventRows[n]]
				if event.ID != fmt.Sprintf("wallet:%d", original.ID) || event.Kind != original.Kind || event.CreatedAt != original.CreatedAt.Unix() ||
					event.DeltaMicrousd != original.DeltaMicrousd || event.BalanceAfterMicrousd-event.DeltaMicrousd != balance {
					t.Fatalf("hourly=%s, event %d: %+v, want before %d", mode, n, event, balance)
				}
				balance = event.BalanceAfterMicrousd
				n++
			}
			if balance != day.ClosingBalanceMicrousd {
				t.Fatalf("incorrect final usage on %s", day.Date)
			}
		}
		if usage != got.UsageMicrousd || balance != got.ClosingBalanceMicrousd {
			t.Fatalf("daily totals differ from statement: %+v", got)
		}
		events := got.Events
		if events[0].Source != "signup" || events[1].Note != "correction" || events[2].TopUpID != "tu_order" ||
			events[2].InvoiceNumber != "INV" || events[2].PaymentMethod != "card" || events[3].Source != "topup" ||
			events[3].TopUpID != "tu_order" || events[4].TopUpID != "tu_order" || events[6].Source != "referral" {
			t.Fatalf("missing event details: %+v", events)
		}
		for i, event := range events {
			if i != 2 && (event.PaymentMethod != "" || event.InvoiceNumber != "") || i != 1 && event.Note != "" || event.Kind != "bonus" && event.Source != "" {
				t.Fatalf("unexpected event details: %+v", event)
			}
		}
		dayStart := time.Date(2026, 10, 3, 0, 0, 0, 0, loc)
		one, err := GetUserWalletLedgerRange(user, dayStart, dayStart.AddDate(0, 0, 1), loc)
		if err != nil || !reflect.DeepEqual(one.Events, events[1:5]) {
			t.Fatalf("single day differs: %+v, err=%v", one, err)
		}
	}
}

func TestWalletStatementEventLimitKeepsFullTotals(t *testing.T) {
	checkWalletStatementLimit(t, withPricingTestDB(t, "statement_limit"))
}

func checkWalletStatementLimit(t *testing.T, db *gorm.DB) {
	t.Helper()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(367 * 24 * time.Hour)
	rows := make([]WalletLedger, 1001)
	for i := range rows {
		rows[i] = WalletLedger{UserID: 73, Kind: WalletLedgerKindAdjustment, DeltaMicrousd: 1,
			RefType: "admin", RefID: fmt.Sprint(i), CreatedAt: start.Add(time.Duration(i) * time.Hour)}
	}
	if err := db.CreateInBatches(rows, 100).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&WalletLedger{UserID: 73, Kind: WalletLedgerKindSpend, RefType: "relay", RefID: "tail", DeltaMicrousd: -2, CreatedAt: end.Add(-time.Second)}).Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("WALLET_LEDGER_HOURLY_ENABLED", "true")
	atLimit, err := GetUserWalletLedgerRange(73, start, rows[1000].CreatedAt, time.UTC)
	if err != nil || len(atLimit.Events) != 1000 || atLimit.EventsTruncated || atLimit.UsageDays != 0 {
		t.Fatalf("at limit: %d events, truncated=%v, usage days=%d, err=%v", len(atLimit.Events), atLimit.EventsTruncated, atLimit.UsageDays, err)
	}
	reads := 0
	count := func(*gorm.DB) { reads++ }
	if err := db.Callback().Row().Before("gorm:row").Register("test:statement-rows", count); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Before("gorm:query").Register("test:statement-query", count); err != nil {
		t.Fatal(err)
	}
	got, err := GetUserWalletLedgerRange(73, start, end, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	wantReads := 2
	if db.Dialector.Name() == "postgres" {
		wantReads = 6 // two readiness checks, opening, events, hours, one batch of spans
	}
	if reads != wantReads {
		t.Fatalf("%d reads for a year with 1001 events, budget %d", reads, wantReads)
	}
	if !got.EventsTruncated || !reflect.DeepEqual(got.Events, atLimit.Events) || got.Events[999].BalanceAfterMicrousd != 1000 ||
		got.OtherCount != 1001 || got.OtherMicrousd != 1001 || got.UsageDays != 1 || got.UsageMicrousd != 2 || got.ClosingBalanceMicrousd != 999 {
		t.Fatalf("truncation changed totals or order: events=%d, adjustments=%d, usage=%d, closing=%d", len(got.Events), got.OtherCount, got.UsageMicrousd, got.ClosingBalanceMicrousd)
	}
}

// Exercise the PostgreSQL interval plan without a database. A year of full
// hours needs only one raw prefix per event, even at a shared timestamp.
func TestWalletStatementHourlyReadBudget(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(367 * 24 * time.Hour)
	s := walletStatement{location: time.UTC, days: make(map[string]walletDayCounts)}
	hours := make(map[time.Time]walletLedgerTotals)
	for hour := start; hour.Before(end); hour = hour.Add(time.Hour) {
		hours[hour] = walletLedgerTotals{SpendMicrousd: 1000, Movements: 1000}
	}
	for i := 0; i < 100; i++ {
		hour := start.Add(time.Duration(i/2) * time.Hour)
		s.addEvent(WalletLedger{ID: uint(2*i + 1), CreatedAt: hour.Add(time.Minute), Kind: WalletLedgerKindBonus, DeltaMicrousd: 10})
		hours[hour] = walletLedgerTotals{CreditMicrousd: 20, SpendMicrousd: 1000, Movements: 1002}
	}
	buckets := s.buckets(start, end, true)
	parts := make([]walletLedgerTotals, len(s.Events))
	spans := s.rawSpans(buckets, parts)
	if len(spans) != 100 {
		t.Fatalf("got %d raw spans for 100 events", len(spans))
	}
	for i, span := range spans {
		row := s.rows[i]
		if !span.end.Equal(row.CreatedAt) || span.endID != row.ID || (i%2 == 0 && (span.startID != 0 || !span.start.Equal(row.CreatedAt.Truncate(time.Hour)))) ||
			(i%2 == 1 && (span.startID != s.rows[i-1].ID || !span.start.Equal(row.CreatedAt))) {
			t.Fatalf("wrong bounds at event %d: %+v", i, span)
		}
		*span.totals = walletLedgerTotals{CreditMicrousd: 10, SpendMicrousd: 1, Movements: 2}
	}
	s.applyBuckets(buckets, hours, parts)
	s.finish()
	for i, event := range s.Events {
		want := billing.MicroUSD(-980*(i/2) + 9*(1+i%2))
		if event.BalanceAfterMicrousd != want {
			t.Fatalf("event %d balance %d, want %d", i, event.BalanceAfterMicrousd, want)
		}
	}
	if s.UsageDays != 367 || s.UsageMicrousd != 367*24*1000 || s.ClosingBalanceMicrousd != 1000-s.UsageMicrousd {
		t.Fatalf("usage days=%d usage=%d closing=%d", s.UsageDays, s.UsageMicrousd, s.ClosingBalanceMicrousd)
	}
}
