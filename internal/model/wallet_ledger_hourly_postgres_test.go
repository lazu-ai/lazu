package model

import (
	"net/url"
	"os"
	"os/exec"
	"reflect"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/pkg/billing"
)

func TestPostgresWalletHourBackfillAndLateChangesPreserveExactStatements(t *testing.T) {
	core, _ := postgresTelemetryFixture(t)
	if err := core.AutoMigrate(&WalletLedger{}, &TopUp{}); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("psql"); err != nil {
		t.Fatal("native PostgreSQL wallet test requires psql")
	}
	loc, err := time.LoadLocation("Australia/Lord_Howe")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 10, 2, 7, 35, 0, 0, time.UTC)
	end := start.Add(7 * 24 * time.Hour)
	row := func(ref, kind string, amount int64, at time.Time) WalletLedger {
		return WalletLedger{UserID: 17, RefID: ref, Kind: kind, RefType: kind, DeltaMicrousd: billing.MicroUSD(amount), CreatedAt: at}
	}
	rows := []WalletLedger{
		row("historical", "topup", 2_000_000, start.Add(-20*time.Minute)),
		row("seed", openingBalanceRefType, 47_000_000, start.Add(48*time.Hour)),
		row("range-start", "spend", -3_000_000, start),
		row("same-hour-different-local-date", "spend", -5_000_000, time.Date(2026, 10, 2, 13, 40, 0, 0, time.UTC)),
		row("same-hour-before-midnight", "refund", 4_000_000, time.Date(2026, 10, 2, 13, 20, 0, 0, time.UTC)),
		row("later", "spend", -7_000_000, start.Add(4*24*time.Hour+time.Minute)),
		row("outside", "topup", 1_000_000_000, end),
	}
	rows[1].Kind = WalletLedgerKindAdjustment
	if err := core.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	var schema string
	if err := core.Raw("SELECT current_schema()").Scan(&schema).Error; err != nil {
		t.Fatal(err)
	}
	dsn, err := url.Parse(os.Getenv("TEST_GATEWAY_CORE_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	params := dsn.Query()
	params.Del("search_path")
	dsn.RawQuery = params.Encode()
	install := func(args ...string) {
		t.Helper()
		command := exec.Command("psql", append([]string{"-Xq", "-d", dsn.String(), "-f", "../../ops/scripts/wallet-ledger-hourly.sql"}, args...)...)
		command.Env = append(os.Environ(), "PGOPTIONS=-c search_path="+schema)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("wallet additive migration: %v\n%s", err, output)
		}
	}
	read := func(useHourly string) WalletLedgerRange {
		t.Helper()
		t.Setenv("WALLET_LEDGER_HOURLY_ENABLED", useHourly)
		result, err := GetUserWalletLedgerRange(17, start, end, loc)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	// Remove the only pre-install entry for an hour after installing
	// the triggers but before the backfill observes its ledger ID.
	removed := row("removed-during-backfill", "spend", -123, start.Add(-48*time.Hour))
	if err := core.Create(&removed).Error; err != nil {
		t.Fatal(err)
	}
	install("-v", "wallet_projection_install_only=1")
	if err := core.Delete(&removed).Error; err != nil {
		t.Fatal(err)
	}
	want := read("false")
	if want.OpeningBalanceMicrousd != 49_000_000 || len(want.Items) != 3 {
		t.Fatalf("unexpected ledger statement before installing the projection: %+v", want)
	}
	if got := read("true"); !reflect.DeepEqual(got, want) {
		t.Fatalf("incomplete backfill changed statement: %+v, want %+v", got, want)
	}
	install()
	if got := read("true"); !reflect.DeepEqual(got, want) {
		t.Fatalf("backfilled statement differs: %+v, want %+v", got, want)
	}
	checkWalletStatement(t, core)
	late := row("late", "spend", -222, start.Add(-10*time.Minute))
	if err := core.Create(&late).Error; err != nil {
		t.Fatal(err)
	}
	if err := core.Model(&rows[3]).Updates(map[string]any{"created_at": start.Add(5 * time.Hour), "delta_microusd": -721}).Error; err != nil {
		t.Fatal(err)
	}
	if err := core.Delete(&rows[4]).Error; err != nil {
		t.Fatal(err)
	}
	install()
	want = read("false")
	if got := read("true"); !reflect.DeepEqual(got, want) {
		t.Fatalf("late entries or corrections diverged: %+v, want %+v", got, want)
	}
	checkWalletStatementLimit(t, core)
}
