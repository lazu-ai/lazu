package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
	"gorm.io/gorm"
)

func setupWalletLedgerControllerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	previousDB := model.CoreDB()
	db, err := gorm.Open(sqlite.Open("file:wallet_ledger_controller?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open wallet ledger test database: %v", err)
	}
	if err := db.AutoMigrate(&model.WalletLedger{}, &model.TopUp{}); err != nil {
		t.Fatalf("migrate wallet ledger: %v", err)
	}
	model.SetCoreDB(db)
	t.Cleanup(func() {
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
		model.SetCoreDB(previousDB)
	})
	return db
}

func TestGetUserWalletLedgerScopesAggregatesAndRedactsMovements(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupWalletLedgerControllerTestDB(t)
	start := time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	rows := []model.WalletLedger{
		{UserID: 3, DeltaMicrousd: 2_000_000, Kind: model.WalletLedgerKindBonus, RefType: "affiliate_transfer", RefID: "private-ref", PricingVersion: 1, Metadata: `{"private":"value"}`, CreatedAt: start.Add(time.Hour)},
		{UserID: 4, DeltaMicrousd: 9_000_000, Kind: model.WalletLedgerKindTopup, RefType: "topup", RefID: "other-user", PricingVersion: 1, CreatedAt: start.Add(time.Hour)},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("create wallet ledger rows: %v", err)
	}

	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(
		http.MethodGet,
		fmt.Sprintf("/?start_timestamp=%d&end_timestamp=%d&timezone=Asia%%2FTaipei", start.Unix(), end.Unix()),
		nil,
	)
	context.Set("id", 3)

	GetUserWalletLedger(context)

	var payload struct {
		Success bool `json:"success"`
		Data    struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode wallet ledger response: %v", err)
	}
	if !payload.Success || len(payload.Data.Items) != 1 {
		t.Fatalf("expected one current-user movement, got %s", recorder.Body.String())
	}
	item := payload.Data.Items[0]
	if item["date"] != "2026-08-01" || item["credit_microusd"] != float64(2_000_000) || item["spend_microusd"] != float64(0) || item["closing_balance_microusd"] != float64(2_000_000) {
		t.Fatalf("unexpected movement: %#v", item)
	}
	for _, privateField := range []string{"id", "user_id", "delta_microusd", "kind", "created_at", "ref_type", "ref_id", "metadata", "pricing_version"} {
		if _, exists := item[privateField]; exists {
			t.Fatalf("response leaked %s: %#v", privateField, item)
		}
	}
}

func TestGetUserWalletLedgerRejectsUnknownTimezone(t *testing.T) {
	gin.SetMode(gin.TestMode)
	start := time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(
		http.MethodGet,
		fmt.Sprintf("/?start_timestamp=%d&end_timestamp=%d&timezone=Mars%%2FOlympus", start.Unix(), start.Add(24*time.Hour).Unix()),
		nil,
	)
	context.Set("id", 3)

	GetUserWalletLedger(context)

	assertConsoleError(t, recorder, http.StatusBadRequest, "wallet_ledger_range_invalid")
}

func TestGetUserWalletLedgerRejectsUnboundedRange(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(
		http.MethodGet,
		"/?start_timestamp=1&end_timestamp=9999999999",
		nil,
	)
	context.Set("id", 3)

	GetUserWalletLedger(context)

	assertConsoleError(t, recorder, http.StatusBadRequest, "wallet_ledger_range_invalid")
}

func TestWalletStatementContractAndRange(t *testing.T) {
	db := setupWalletLedgerControllerTestDB(t)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(367 * 24 * time.Hour)
	call := func(end time.Time) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/?start_timestamp=%d&end_timestamp=%d", start.Unix(), end.Unix()), nil)
		c.Set("id", 3)
		GetUserWalletLedger(c)
		return w
	}
	assertConsoleError(t, call(end.Add(time.Second)), http.StatusBadRequest, "wallet_ledger_range_invalid")
	empty := call(end).Body.String()
	for _, field := range []string{`"events":[]`, `"items":[]`, `"events_truncated":false`, `"opening_balance_microusd":0`, `"closing_balance_microusd":0`, `"topup_microusd":0`, `"topup_count":0`, `"reversal_count":0`, `"other_microusd":0`, `"other_count":0`, `"usage_microusd":0`, `"usage_days":0`} {
		if !strings.Contains(empty, field) {
			t.Fatalf("missing %s in %s", field, empty)
		}
	}
	orders := []model.TopUp{
		{UserId: 3, PublicID: "tu_paid", TradeNo: "private_trade", PaymentMethod: "card", Status: common.TopUpStatusSuccess, InvoiceStatus: "ready", StripeInvoiceID: "private_invoice", StripeInvoiceNumber: "INV"},
		{UserId: 3, PublicID: "tu_pending", TradeNo: "private_pending", Status: common.TopUpStatusSuccess, InvoiceStatus: "pending", StripeInvoiceID: "private_invoice", StripeInvoiceNumber: "private_number"},
		{UserId: 4, PublicID: "private_other", TradeNo: "private_foreign", PaymentMethod: "private_method"},
	}
	if err := db.Create(&orders).Error; err != nil {
		t.Fatal(err)
	}
	rows := []model.WalletLedger{
		{Kind: "topup", RefType: "topup", RefID: "private_trade:paid", DeltaMicrousd: 11},
		{Kind: "spend", RefType: "relay", RefID: "private_request", DeltaMicrousd: -3},
		{Kind: "adjustment", RefType: "admin", RefID: "private_ref", DeltaMicrousd: -1},
		{Kind: "topup", RefType: "topup", RefID: "private_pending:paid", DeltaMicrousd: 2},
		{Kind: "topup", RefType: "topup", RefID: "private_foreign:paid", DeltaMicrousd: 1},
		{Kind: "payment_reversal", RefType: "dispute", RefID: "private_dispute", DeltaMicrousd: -1},
	}
	for i := range rows {
		rows[i].UserID, rows[i].CreatedAt = 3, start
		rows[i].Metadata = `{"admin_username":"private_actor","reason":"private_reason","top_up_id":"private_other","customer_note":"visible"}`
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	body := call(end).Body.String()
	for _, forbidden := range []string{"private", "ref_id", "ref_type", "metadata", "user_id", "admin_username", "trade_no", "reversed_top_up_time"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("leaked %q in %s", forbidden, body)
		}
	}
	if strings.Count(body, `"note":"visible"`) != 1 || strings.Count(body, `"top_up_id"`) != 2 {
		t.Fatalf("unexpected notes or order links: %s", body)
	}
	for _, expected := range []string{`"id":"wallet:1"`, `"kind":"topup"`, `"top_up_id":"tu_paid"`, `"payment_method":"card"`, `"invoice_number":"INV"`, `"balance_after_microusd":11`, `"balance_after_microusd":7`, `"usage_microusd":3`} {
		if !strings.Contains(body, expected) {
			t.Fatalf("missing %s in %s", expected, body)
		}
	}
}
