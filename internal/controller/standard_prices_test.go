package controller

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/setting"
)

func TestStandardPriceRules(t *testing.T) {
	db := setupModelsErrorTestDB(t)
	initial := setting.ChannelLanes2JSONString()
	t.Cleanup(func() { checkPriceError(t, model.UpdateOption("ChannelLanes", initial)) })
	checkPriceError(t, model.UpdateOption("ChannelLanes", initial))
	vendor := model.Vendor{Name: "Fixture Labs", PublicID: "fixture-labs"}
	checkPriceError(t, db.Create(&vendor).Error)
	checkPriceError(t, db.Create(&[]model.Model{
		{ModelName: "alpha", VendorID: vendor.Id, OfficialInputPrice: 4e-6, OfficialOutputPrice: 8e-6},
		{ModelName: "beta", VendorID: vendor.Id, OfficialInputPrice: 3e-6},
	}).Error)
	input, output, peak := 1., 9., 2.
	checkPriceError(t, db.Create(&[]model.ModelSellPrice{
		{ModelName: "alpha", ChannelGroup: "stable", PricingVersion: 1, FollowOfficial: true, InputPerMtok: &input, OutputPerMtok: &output, PinnedFields: "output"},
		{ModelName: "beta", ChannelGroup: "stable", PricingVersion: 2, InputPerMtok: &input, PeakMultiplier: &peak, PeakHoursUTC: "1-4"},
		{ModelName: "gamma", ChannelGroup: "stable", PricingVersion: 3, RequestUSD: &input},
		{ModelName: "alpha", ChannelGroup: "agent", PricingVersion: 4, InputPerMtok: &input},
	}).Error)
	revision := ""
	call := func(lane, body string) *httptest.ResponseRecorder {
		method, handler := "GET", GetStandardPrices
		if body != "" {
			method, handler = "PUT", SaveStandardPrices
			body = strings.Replace(body, `{"ratio_pct"`, `{"revision":"`+revision+`","ratio_pct"`, 1)
		}
		return callModelsHandler(handler, handlerCall{method: method, target: "/api/price-plans/standard/" + lane, params: gin.Params{{Key: "lane", Value: lane}}, body: body})
	}
	check := func(body string) model.StandardPrices {
		t.Helper()
		w := call("stable", body)
		checkPriceValue(t, 200, w.Code, w.Body.String())
		var resp struct {
			Success bool
			Data    model.StandardPrices
		}
		checkPriceError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		checkPriceValue(t, true, resp.Success)
		checkPriceValue(t, 3, len(resp.Data.Models))
		if resp.Data.Revision == "" {
			t.Fatal("missing revision")
		}
		revision = resp.Data.Revision
		return resp.Data
	}
	active := func(name string) model.ModelSellPrice {
		var row model.ModelSellPrice
		checkPriceError(t, db.Where("model_name = ? AND channel_group = ? AND active = ?", name, "stable", true).Take(&row).Error)
		return row
	}
	checkPriceValue(t, 404, call("other", "").Code)
	checkPriceValue(t, 404, call("other", "{}").Code)
	before := check("")
	checkPriceValue(t, "gamma", before.Models[0].ModelName)
	checkPriceValue(t, nil, before.Models[0].VendorID)
	checkPriceValue(t, nil, before.Models[0].RatioPct)
	checkPriceValue(t, "fixture-labs", *before.Models[1].VendorID)
	checkPriceValue(t, "Fixture Labs", *before.Models[1].VendorName)
	checkPriceValue(t, "fixed", before.Models[2].Mode)
	checkPriceValue(t, 33.33, *before.Models[2].RatioPct)
	for _, name := range []string{"beta", "absent"} {
		w := call("stable", fmt.Sprintf(`{"ratio_pct":80,"exceptions":[{"model_name":%q,"ratio_pct":65}],"peaks":[]}`, name))
		checkPriceValue(t, 400, w.Code, w.Body.String())
		checkPriceValue(t, true, strings.Contains(w.Body.String(), name))
		checkPriceValue(t, before, check(""))
	}
	for _, body := range []string{
		`{"ratio_pct":80,"exceptions":[],"peaks":[{"model_name":"absent","multiplier":2,"hours_utc":"1-4"}]}`,
		`{"ratio_pct":80,"exceptions":[],"peaks":[{"model_name":"alpha","multiplier":-1,"hours_utc":"1-4"}]}`,
		`{"ratio_pct":80,"exceptions":[{"model_name":"alpha","ratio_pct":0}],"peaks":[]}`,
		`{"ratio_pct":1001,"exceptions":[],"peaks":[]}`,
	} {
		checkPriceValue(t, 400, call("stable", body).Code)
	}
	// Saving what is already there reprices nothing, even a following row
	// whose stored prices predate the current derivation.
	checkPriceValue(t, before, check(`{"ratio_pct":100,"exceptions":[],"peaks":[{"model_name":"beta","multiplier":2,"hours_utc":"1-4"}]}`))
	checkPriceValue(t, int64(1), active("alpha").PricingVersion)
	const body = `{"ratio_pct":80,"exceptions":[{"model_name":"alpha","ratio_pct":65}],"peaks":[{"model_name":"alpha","multiplier":2,"hours_utc":"1-4,6-10"},{"model_name":"beta","multiplier":2,"hours_utc":"1-4"}]}`
	checkPriceError(t, db.Exec("CREATE TRIGGER fail_audit BEFORE INSERT ON admin_audit_logs BEGIN SELECT RAISE(ABORT, 'fixture failure'); END").Error)
	checkPriceValue(t, 500, call("stable", body).Code)
	checkPriceValue(t, before, check(""))
	checkPriceError(t, db.Exec("DROP TRIGGER fail_audit").Error)
	saved := check(body)
	revision = before.Revision
	checkPriceValue(t, 409, call("stable", `{"ratio_pct":20,"exceptions":[],"peaks":[]}`).Code)
	checkPriceValue(t, saved, check(""))
	checkPriceValue(t, 80., saved.RatioPct)
	a := saved.Models[1]
	checkPriceValue(t, "own", a.Mode)
	checkPriceValue(t, 65., *a.RatioPct)
	checkPriceValue(t, 2.6, *a.InputPerMtok)
	checkPriceValue(t, 9., *a.OutputPerMtok)
	checkPriceValue(t, "1-4,6-10", *a.PeakHoursUTC)
	var logs []model.AdminAuditLog
	checkPriceError(t, db.Find(&logs).Error)
	checkPriceValue(t, 2, len(logs))
	checkPriceValue(t, true, strings.Contains(logs[1].DiffSummary, "before"))
	checkPriceValue(t, true, strings.Contains(logs[1].DiffSummary, "after"))
	version := active("alpha").PricingVersion
	checkPriceValue(t, true, version > 1)
	checkPriceValue(t, saved, check(body))
	checkPriceValue(t, version, active("alpha").PricingVersion)
	checkPriceValue(t, int64(2), active("beta").PricingVersion)
	var total int64
	checkPriceError(t, db.Model(&model.ModelSellPrice{}).Count(&total).Error)
	checkPriceValue(t, int64(5), total)
	reset := check(`{"ratio_pct":80,"exceptions":[],"peaks":[]}`)
	checkPriceValue(t, "follow", reset.Models[1].Mode)
	checkPriceValue(t, nil, active("alpha").PriceRatio)
	checkPriceValue(t, 3.2, *reset.Models[1].InputPerMtok)
	checkPriceValue(t, nil, reset.Models[1].PeakMultiplier)
	checkPriceValue(t, nil, reset.Models[2].PeakHoursUTC)
	checkPriceValue(t, int64(3), active("gamma").PricingVersion)
}

func TestPricePlanCosts(t *testing.T) {
	db := setupModelsErrorTestDB(t)
	checkPriceError(t, db.Create(&model.Model{ModelName: "alpha", OfficialInputPrice: 4e-6, OfficialOutputPrice: 8e-6}).Error)
	for i := 1; i <= 5; i++ {
		status := common.ChannelStatusEnabled
		if i == 5 {
			status = common.ChannelStatusManuallyDisabled
		}
		checkPriceError(t, db.Create(&model.Channel{Id: i, PublicID: fmt.Sprintf("fixture-%d", i), Name: fmt.Sprintf("fixture-%d", i), Group: "stable", Status: status, OtherSettings: `{"cost_multiplier":0.5}`}).Error)
	}
	low, high := int64(1), int64(2)
	checkPriceError(t, db.Create(&[]model.Ability{
		{Group: "stable", Model: "alpha", ChannelId: 1, Enabled: true, Priority: &low, Weight: 100},
		{Group: "stable", Model: "alpha", ChannelId: 2, Enabled: true, Priority: &high, Weight: 1},
		{Group: "stable", Model: "alpha", ChannelId: 3, Enabled: true, Priority: &high, Weight: 2},
		{Group: "stable", Model: "alpha", ChannelId: 4, Enabled: true, Priority: &high, Weight: 2},
		{Group: "stable", Model: "alpha", ChannelId: 5, Enabled: true, Priority: &high, Weight: 10},
		{Group: "stable", Model: "beta", ChannelId: 1, Enabled: true, Weight: 1},
		{Group: "stable", Model: "parked", ChannelId: 1, Enabled: true, Weight: 1, Role: model.AbilityRoleInventory},
		{Group: "stable", Model: "off", ChannelId: 2, Enabled: false, Weight: 1},
	}).Error)
	amount := 7.
	checkPriceError(t, db.Create(&[]model.ProviderCostPrice{
		{ModelName: "alpha", ChannelID: 0, InputPerMtok: &amount, PricingVersion: 1},
		{ModelName: "alpha", ChannelID: 1, InputPerMtok: &amount, PricingVersion: 1},
	}).Error)
	get := func() []model.PricePlanCost {
		w := callModelsHandler(PricePlanCosts, handlerCall{method: "GET", target: "/api/price-plans/costs"})
		checkPriceValue(t, 200, w.Code, w.Body.String())
		checkPriceValue(t, 2, strings.Count(w.Body.String(), `"second_usd":null`))
		var resp struct {
			Success bool
			Data    []model.PricePlanCost
		}
		checkPriceError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		checkPriceValue(t, true, resp.Success)
		checkPriceValue(t, 2, len(resp.Data))
		return resp.Data
	}
	rows := get()
	checkPriceValue(t, 3, rows[0].ChannelID)
	checkPriceValue(t, 2., *rows[0].InputPerMtok)
	checkPriceValue(t, 4., *rows[0].OutputPerMtok)
	checkPriceValue(t, nil, rows[1].InputPerMtok)
	checkPriceError(t, db.Create(&[]model.ProviderCostPrice{
		{ModelName: "alpha", ChannelID: 3, InputPerMtok: &amount, PricingVersion: 1},
		{ModelName: "alpha", ChannelID: 3, RequestUSD: &amount, PricingVersion: 2},
	}).Error)
	row := get()[0]
	checkPriceValue(t, nil, row.InputPerMtok)
	checkPriceValue(t, nil, row.OutputPerMtok)
	checkPriceValue(t, amount, *row.RequestUSD)
}

func checkPriceError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func checkPriceValue[T any](t *testing.T, want, got T, detail ...string) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("want %+v, got %+v %s", want, got, strings.Join(detail, " "))
	}
}
