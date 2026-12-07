package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	gormsqlite "github.com/glebarez/sqlite"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/setting/email_setting"
	"github.com/lazu-ai/lazu/pkg/billing"
	"gorm.io/gorm"
)

func setupWalletLowBalanceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	db, err := gorm.Open(gormsqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", name)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	previousDB, previousRedis := model.CoreDB(), common.RedisEnabled
	model.SetCoreDB(db)
	common.RedisEnabled = false
	model.EnsureColumnNamesInitialized()
	t.Cleanup(func() {
		model.SetCoreDB(previousDB)
		common.RedisEnabled = previousRedis
		raw, _ := db.DB()
		_ = raw.Close()
	})
	if err := db.AutoMigrate(&model.User{}, &model.TopUp{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestLowBalanceMailStateUsesTheAccountsThresholdAndSwitch(t *testing.T) {
	db := setupWalletLowBalanceTestDB(t)
	cfg := email_setting.GetEmailSetting()
	oldEnabled, oldThreshold := cfg.LowBalanceEnabled, cfg.LowBalanceThresholdUSD
	cfg.LowBalanceEnabled, cfg.LowBalanceThresholdUSD = true, 5
	t.Cleanup(func() { cfg.LowBalanceEnabled, cfg.LowBalanceThresholdUSD = oldEnabled, oldThreshold })

	users := []model.User{
		{Id: 1, Username: "plain", Status: common.UserStatusEnabled},
		{Id: 2, Username: "own", Status: common.UserStatusEnabled, Setting: fmt.Sprintf(`{"quota_warning_threshold":%d,"low_balance_off":true}`, billing.USD(20))},
	}
	if err := db.Create(&users).Error; err != nil {
		t.Fatal(err)
	}

	plain := lowBalanceMailState(1)
	if plain["available"] != true || plain["on"] != true || plain["threshold_microusd"] != billing.USD(5) {
		t.Fatalf("platform default = %+v", plain)
	}
	own := lowBalanceMailState(2)
	if own["available"] != true || own["on"] != false || own["threshold_microusd"] != billing.USD(20) {
		t.Fatalf("account's own threshold and switch = %+v", own)
	}

	cfg.LowBalanceEnabled = false
	if off := lowBalanceMailState(1); off["available"] != false {
		t.Fatalf("platform mail off still available: %+v", off)
	}
}

func TestUpdateSelfMailPrefsStoresTheLowBalanceSwitch(t *testing.T) {
	db := setupWalletLowBalanceTestDB(t)
	if err := db.Create(&model.User{Id: 3, Username: "switch", Status: common.UserStatusEnabled, Setting: `{"weekly_digest_off":true}`}).Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	put := func(body string) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPut, "/api/user/self/mail-prefs", bytes.NewBufferString(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("id", 3)
		UpdateSelfMailPrefs(c)
		if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"success":true`) {
			t.Fatalf("PUT %s = %d %s", body, recorder.Code, recorder.Body.String())
		}
	}
	read := func() map[string]any {
		var user model.User
		if err := db.First(&user, 3).Error; err != nil {
			t.Fatal(err)
		}
		out := map[string]any{}
		_ = json.Unmarshal([]byte(user.Setting), &out)
		return out
	}

	put(`{"low_balance":false}`)
	if got := read(); got["low_balance_off"] != true || got["weekly_digest_off"] != true {
		t.Fatalf("after turning off = %+v", got)
	}
	put(`{"low_balance":true}`)
	if got := read(); got["low_balance_off"] == true || got["weekly_digest_off"] != true {
		t.Fatalf("after turning on = %+v", got)
	}
}

func TestGetUserTopUpsRejectsAnUnboundedRange(t *testing.T) {
	setupWalletLowBalanceTestDB(t)
	gin.SetMode(gin.TestMode)
	for _, query := range []string{
		"start_timestamp=100",
		"end_timestamp=100",
		"start_timestamp=200&end_timestamp=100",
		fmt.Sprintf("start_timestamp=1&end_timestamp=%d", 1+401*24*60*60),
	} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/user/topup/self?"+query, nil)
		c.Set("id", 3)
		GetUserTopUps(c)
		if strings.Contains(recorder.Body.String(), `"success":true`) {
			t.Fatalf("%s accepted: %s", query, recorder.Body.String())
		}
	}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/user/topup/self?start_timestamp=100&end_timestamp=200", nil)
	c.Set("id", 3)
	GetUserTopUps(c)
	if !strings.Contains(recorder.Body.String(), `"success":true`) {
		t.Fatalf("bounded range refused: %s", recorder.Body.String())
	}
}

func TestGetUserTopUpsNamesDocumentsWithoutStripeURLs(t *testing.T) {
	db := setupWalletLowBalanceTestDB(t)
	if err := db.AutoMigrate(&model.Project{}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	project := model.Project{PublicID: "p_own", Name: "own", OwnerUserID: 3}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	orders := []model.TopUp{
		{UserId: 3, ProjectID: project.ID, TradeNo: "paid", PublicID: "t_paid", Status: common.TopUpStatusSuccess, CreateTime: 150, PaidAmount: 10,
			InvoiceStatus: "ready", StripeInvoiceID: "in_1", StripeInvoiceNumber: "INV-1", StripeInvoiceURL: "https://invoice.stripe.com/i/1",
			StripePaymentIntentID: "pi_1", StripeReceiptURL: "https://pay.stripe.com/receipts/1"},
		{UserId: 3, ProjectID: project.ID, TradeNo: "open", PublicID: "t_open", Status: common.TopUpStatusPending, CreateTime: 160,
			InvoiceStatus: "ready", StripeInvoiceID: "in_2", StripeInvoiceNumber: "INV-2"},
	}
	if err := db.Create(&orders).Error; err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/user/topup/self?start_timestamp=100&end_timestamp=200", nil)
	c.Set("id", 3)
	GetUserTopUps(c)
	body := recorder.Body.String()
	if strings.Contains(body, "stripe.com") {
		t.Fatalf("a Stripe URL leaked: %s", body)
	}
	var out struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]any{}
	for _, item := range out.Data.Items {
		got[fmt.Sprint(item["public_id"])] = item
	}
	paid, open := got["t_paid"], got["t_open"]
	if paid["project_id"] != "p_own" || paid["invoice_number"] != "INV-1" || paid["invoice_ready"] != true || paid["receipt_ready"] != true {
		t.Fatalf("paid order = %+v", paid)
	}
	if open["invoice_ready"] != false || open["receipt_ready"] != false || open["invoice_number"] != nil {
		t.Fatalf("pending order = %+v", open)
	}
}
