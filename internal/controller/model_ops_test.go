package controller

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	gormsqlite "github.com/glebarez/sqlite"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/setting"
	"gorm.io/gorm"
)

func setupModelOpsControllerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	previousDB := model.CoreDB()
	previousSQLite := common.UsingSQLite
	previousPostgreSQL := common.UsingPostgreSQL
	db, err := gorm.Open(gormsqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatalf("open model ops test database: %v", err)
	}
	model.SetCoreDB(db)
	common.UsingSQLite = true
	common.UsingPostgreSQL = false
	if err := db.AutoMigrate(
		&model.Channel{}, &model.Ability{}, &model.ProviderCostPrice{}, &model.Option{}, &model.AdminAuditLog{},
		&model.ChannelProbeResult{}, &model.ChannelProbeBudget{}, &model.ChannelProbeClaim{},
		&model.RouteHealthHourly{}, &model.RouteHealthRollupState{},
	); err != nil {
		t.Fatalf("migrate model ops test database: %v", err)
	}
	t.Cleanup(func() {
		// A handler here starts a health refresh in the background. Close the
		// connection out from under it and the next test's setup races it, so
		// let anything this test started finish first.
		WaitForChannelHealthRefreshes()
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
		model.SetCoreDB(previousDB)
		common.UsingSQLite = previousSQLite
		common.UsingPostgreSQL = previousPostgreSQL
	})
	return db
}

func TestModelOpsModelsWithoutStablePoolRequiresAChannelThatCanReceiveTraffic(t *testing.T) {
	db := setupModelOpsControllerTestDB(t)
	channels := []model.Channel{
		{Id: 1, PublicID: "ready-source", Key: "test", Name: "ready", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Group: model.ChannelLaneStable},
		{Id: 2, PublicID: "disabled-source", Key: "test", Name: "disabled", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusManuallyDisabled, Group: model.ChannelLaneStable},
	}
	if err := db.Create(&channels).Error; err != nil {
		t.Fatalf("create channels: %v", err)
	}
	abilities := []model.Ability{
		{Group: model.ChannelLaneStable, Model: "ready-model", ChannelId: 1, Enabled: true, Weight: 10},
		{Group: model.ChannelLaneStable, Model: "disabled-model", ChannelId: 2, Enabled: true, Weight: 10},
		{Group: model.ChannelLaneAgent, Model: "agent-lane-only-model", ChannelId: 1, Enabled: true, Weight: 10},
		{Group: model.ChannelLaneStable, Model: "ability-off-model", ChannelId: 1, Enabled: false, Weight: 10},
		{Group: model.ChannelLaneStable, Model: "stopped-model", ChannelId: 1, Enabled: true},
		{Group: model.ChannelLaneStable, Model: "observing-model", ChannelId: 1, Enabled: true, Weight: 10, Role: model.AbilityRoleInventory},
		{Group: model.ChannelLaneStable, Model: "backup-model", ChannelId: 1, Enabled: true, Weight: 10, Role: model.AbilityRoleBackup},
	}
	if err := db.Create(&abilities).Error; err != nil {
		t.Fatalf("create abilities: %v", err)
	}

	missing, err := modelOpsModelsWithoutStablePool([]string{"ready-model", "disabled-model", "agent-lane-only-model", "ability-off-model", "stopped-model", "observing-model", "backup-model"})
	if err != nil {
		t.Fatalf("check stable pools: %v", err)
	}
	want := []string{"ability-off-model", "agent-lane-only-model", "disabled-model", "observing-model", "stopped-model"}
	if !reflect.DeepEqual(missing, want) {
		t.Fatalf("expected missing stable pools %#v, got %#v", want, missing)
	}
	agentMissing, err := modelOpsModelsWithoutLanePool([]string{"agent-lane-only-model", "ready-model"}, model.ChannelLaneAgent)
	if err != nil {
		t.Fatalf("check agent-lane pools: %v", err)
	}
	if !reflect.DeepEqual(agentMissing, []string{"ready-model"}) {
		t.Fatalf("expected only the Stable-only model to lack an agent-lane pool, got %#v", agentMissing)
	}
}

func TestAgentMissingSourceFilterUsesTheRoutingPool(t *testing.T) {
	db := setupModelOpsControllerTestDB(t)
	if err := db.AutoMigrate(&model.Model{}, &model.ModelSellPrice{}); err != nil {
		t.Fatal(err)
	}
	channel := model.Channel{Id: 1, PublicID: "filter-source", Key: "test", Status: common.ChannelStatusEnabled}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	routes := []model.Ability{
		{Group: model.ChannelLaneAgent, Model: "listed-agent-backup", ChannelId: 1, Enabled: true, Weight: 10, Role: model.AbilityRoleBackup},
		{Group: model.ChannelLaneAgent, Model: "listed-agent-stopped", ChannelId: 1, Enabled: true},
	}
	input := 1.0
	for _, route := range routes {
		if err := db.Create(&model.Model{ModelName: route.Model}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.ModelSellPrice{ModelName: route.Model, ChannelGroup: model.ChannelLaneAgent, Active: true, InputPerMtok: &input}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&routes).Error; err != nil {
		t.Fatal(err)
	}
	rows, total, err := model.SearchModelsWithFilters("", "", "", "agentMissingSource", 0, 10, "")
	if err != nil || total != 1 || len(rows) != 1 || rows[0].ModelName != "listed-agent-stopped" {
		t.Fatalf("expected only the stopped Agent model, got %d rows, %d total and %v", len(rows), total, err)
	}
}

func TestModelOpsCostBasisIncludesRequestAndSecondPrices(t *testing.T) {
	db := setupModelOpsControllerTestDB(t)
	requestA, requestB := 0.1, 0.5
	secondA, secondB := 0.01, 0.05
	rows := []model.ProviderCostPrice{
		{ModelName: "media-a", Provider: "test", ChannelID: 1, RequestUSD: &requestA, SecondUSD: &secondA, PricingVersion: 1},
		{ModelName: "media-b", Provider: "test", ChannelID: 1, RequestUSD: &requestB, SecondUSD: &secondB, PricingVersion: 1},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("create provider costs: %v", err)
	}

	costs, err := modelOpsChannelCostBasis([]int{1})
	if err != nil {
		t.Fatalf("build channel cost basis: %v", err)
	}
	cost := costs[1]
	if cost.request == nil || math.Abs(*cost.request-0.3) > 1e-9 || cost.second == nil || math.Abs(*cost.second-0.03) > 1e-9 {
		t.Fatalf("expected request/second medians 0.3/0.03, got %#v", cost)
	}
	exact, err := modelOpsModelChannelCosts([]string{"media-a"}, []int{1})
	if err != nil {
		t.Fatalf("build exact model-channel costs: %v", err)
	}
	row := exact[modelOpsCostKey("media-a", 1)]
	if row.request == nil || *row.request != requestA || row.second == nil || *row.second != secondA {
		t.Fatalf("expected exact request/second costs, got %#v", row)
	}
}

func TestModelOpsModelChannelCostsNormalizesVariantNames(t *testing.T) {
	db := setupModelOpsControllerTestDB(t)
	input := 3.5
	if err := db.Create(&model.ProviderCostPrice{
		ModelName:      "gpt-4o-gizmo-*",
		Provider:       "test",
		ChannelID:      1,
		InputPerMtok:   &input,
		PricingVersion: 4,
	}).Error; err != nil {
		t.Fatalf("create wildcard provider cost: %v", err)
	}

	costs, err := modelOpsModelChannelCosts([]string{"gpt-4o-gizmo-custom"}, []int{1})
	if err != nil {
		t.Fatalf("build normalized model-channel costs: %v", err)
	}
	cost := costs[modelOpsCostKey("gpt-4o-gizmo-custom", 1)]
	if cost.input == nil || *cost.input != input {
		t.Fatalf("expected normalized wildcard cost %v, got %#v", input, cost)
	}
}

// The provider ledger shifts a failing upstream's traffic off every model it
// serves at once. That has to be all-or-nothing: a half-applied move leaves the
// pool in a state the operator did not ask for and was not told about.
func TestBatchUpdateModelOpsPoolWeightIsAtomic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupModelOpsControllerTestDB(t)

	channel := model.Channel{Id: 41, Name: "reseller", Status: common.ChannelStatusEnabled}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	abilities := []model.Ability{
		{Group: model.ChannelLaneAgent, Model: "deepseek-v4-pro", ChannelId: 41, Enabled: true, Weight: 70},
		{Group: model.ChannelLaneAgent, Model: "glm-5.3", ChannelId: 41, Enabled: true, Weight: 40},
	}
	if err := db.Create(&abilities).Error; err != nil {
		t.Fatalf("create abilities: %v", err)
	}

	call := func(body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(
			http.MethodPut, "/api/model_ops/pool_weight/batch", strings.NewReader(body),
		)
		c.Request.Header.Set("Content-Type", "application/json")
		BatchUpdateModelOpsPoolWeight(c)
		return recorder
	}

	weightOf := func(modelName string) uint {
		t.Helper()
		var ability model.Ability
		if err := db.Where("model = ? AND channel_id = ?", modelName, 41).
			First(&ability).Error; err != nil {
			t.Fatalf("read ability %s: %v", modelName, err)
		}
		return ability.Weight
	}

	// One unknown route in the set must roll the whole batch back.
	recorder := call(`{"channel_id":"41","weight":0,"routes":[
		{"lane":"agent","model":"deepseek-v4-pro"},
		{"lane":"agent","model":"not-served-here"}
	]}`)
	if recorder.Code == http.StatusOK &&
		!strings.Contains(recorder.Body.String(), `"success":false`) {
		t.Fatalf("partial batch was accepted: %s", recorder.Body.String())
	}
	if got := weightOf("deepseek-v4-pro"); got != 70 {
		t.Fatalf("weight = %d after a failed batch, want the original 70", got)
	}

	// A batch naming only real routes applies to all of them.
	recorder = call(`{"channel_id":"41","weight":0,"routes":[
		{"lane":"agent","model":"deepseek-v4-pro"},
		{"lane":"agent","model":"glm-5.3"}
	]}`)
	if recorder.Code != http.StatusOK ||
		!strings.Contains(recorder.Body.String(), `"success":true`) {
		t.Fatalf("valid batch rejected: %d %s", recorder.Code, recorder.Body.String())
	}
	if got := weightOf("deepseek-v4-pro"); got != 0 {
		t.Fatalf("deepseek weight = %d, want 0", got)
	}
	if got := weightOf("glm-5.3"); got != 0 {
		t.Fatalf("glm weight = %d, want 0", got)
	}
}

// Taking an upstream out of rotation is a narrow, explicit act: it flips one
// channel's status and nothing else. Routing it through the full edit form
// would risk writing back whatever unrelated fields the caller happened to
// hold, which is exactly what the ledger must not do.
func TestUpdateChannelStatusByIdRejectsUnknownStatus(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupModelOpsControllerTestDB(t)
	if err := db.Create(&model.Channel{
		Id: 77, Name: "reseller", Status: common.ChannelStatusEnabled,
	}).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}

	call := func(body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Params = gin.Params{{Key: "id", Value: "77"}}
		c.Request = httptest.NewRequest(
			http.MethodPut, "/api/channel/77/status", strings.NewReader(body),
		)
		c.Request.Header.Set("Content-Type", "application/json")
		UpdateChannelStatusById(c)
		return recorder
	}

	// Auto-disabled is the router's own verdict, not something an operator
	// asserts by hand, so only enable/manual-disable are accepted.
	if body := call(`{"status":3}`).Body.String(); !strings.Contains(body, `"success":false`) {
		t.Fatalf("auto-disabled status was accepted: %s", body)
	}
	if body := call(`{}`).Body.String(); !strings.Contains(body, `"success":false`) {
		t.Fatalf("missing status was accepted: %s", body)
	}

	var channel model.Channel
	if err := db.First(&channel, 77).Error; err != nil {
		t.Fatalf("reload channel: %v", err)
	}
	if channel.Status != common.ChannelStatusEnabled {
		t.Fatalf("status = %d after rejected requests, want it untouched", channel.Status)
	}
}

func TestUpdateChannelStatusByIdStopsWholeMultiKeyChannel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupModelOpsControllerTestDB(t)
	if err := db.Create(&model.Channel{
		Id: 78, Name: "multi-key-upstream", Key: "first\nsecond",
		Status: common.ChannelStatusEnabled,
		ChannelInfo: model.ChannelInfo{
			IsMultiKey: true, MultiKeySize: 2,
		},
	}).Error; err != nil {
		t.Fatalf("create multi-key channel: %v", err)
	}

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Params = gin.Params{{Key: "id", Value: "78"}}
	c.Request = httptest.NewRequest(
		http.MethodPut, "/api/channel/78/status",
		strings.NewReader(`{"status":2}`),
	)
	c.Request.Header.Set("Content-Type", "application/json")
	UpdateChannelStatusById(c)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"success":true`) {
		t.Fatalf("multi-key pause rejected: %d %s", recorder.Code, recorder.Body.String())
	}

	var channel model.Channel
	if err := db.First(&channel, 78).Error; err != nil {
		t.Fatalf("reload multi-key channel: %v", err)
	}
	if channel.Status != common.ChannelStatusManuallyDisabled {
		t.Fatalf("channel status = %d, want whole upstream manually disabled", channel.Status)
	}
	if len(channel.ChannelInfo.MultiKeyStatusList) != 0 {
		t.Fatalf("whole-channel pause must not masquerade as a per-key update: %+v", channel.ChannelInfo.MultiKeyStatusList)
	}
}

func TestLaneRepriceFailureLeavesOldRatioAndSameRatioRetryRepairs(t *testing.T) {
	db := setupModelsErrorTestDB(t)
	initial := setting.ChannelLanes2JSONString()
	t.Cleanup(func() { _ = setting.UpdateChannelLanesByJSONString(initial) })
	if err := model.UpdateOption("ChannelLanes", initial); err != nil {
		t.Fatal(err)
	}
	const name = "lane-reprice-fixture"
	if err := db.Create(&model.Model{ModelName: name, OfficialInputPrice: 2 / 1e6, OfficialOutputPrice: 4 / 1e6}).Error; err != nil {
		t.Fatal(err)
	}
	price := 1.0
	if err := db.Create(&model.ModelSellPrice{ModelName: name, ChannelGroup: model.ChannelLaneStable, PricingVersion: 1, Active: true,
		FollowOfficial: true, InputPerMtok: &price}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TRIGGER reject_reprice BEFORE INSERT ON model_sell_prices BEGIN SELECT RAISE(ABORT, 'fixture write failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	save := func(ratio float64) *httptest.ResponseRecorder {
		return callModelsHandler(SaveChannelLane, handlerCall{method: http.MethodPut, target: "/api/model_ops/lanes/stable",
			params: gin.Params{{Key: "slug", Value: "stable"}}, body: fmt.Sprintf(`{"name":"Stable","price_ratio":%g}`, ratio)})
	}
	before := setting.LanePriceRatio(model.ChannelLaneStable)
	failure := save(75)
	if failure.Code != http.StatusInternalServerError || setting.LanePriceRatio(model.ChannelLaneStable) != before {
		t.Fatalf("failure changed ratio: status=%d, ratio=%g", failure.Code, setting.LanePriceRatio(model.ChannelLaneStable))
	}
	var option model.Option
	if err := db.Where("key = ?", "ChannelLanes").First(&option).Error; err != nil || option.Value != initial {
		t.Fatalf("failed price write changed stored lane option: %v, %q", err, option.Value)
	}
	if err := db.Exec("DROP TRIGGER reject_reprice").Error; err != nil {
		t.Fatal(err)
	}
	// A row already out of sync from an older save also gets repaired.
	same := save(before)
	if same.Code != http.StatusOK {
		t.Fatalf("same-ratio save = %d: %s", same.Code, same.Body)
	}
	var stored model.ModelSellPrice
	if err := db.Where("model_name = ? AND active = ?", name, true).First(&stored).Error; err != nil ||
		stored.InputPerMtok == nil || math.Abs(*stored.InputPerMtok-2*before/100) > 1e-9 || stored.PricingVersion == 1 {
		t.Fatalf("same-ratio retry left stale price: %+v, err = %v", stored, err)
	}
}

func TestModelOpsPoolsStreamFiguresUseOnlyTrafficForModelAndChannel(t *testing.T) {
	db := setupModelOpsControllerTestDB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.AutoMigrate(&model.RouteObservation{}))
	must(db.Create(&model.Channel{Id: 1, PublicID: "source", Key: "test", Name: "source", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Group: model.ChannelLaneStable}).Error)
	must(db.Create(&[]model.Ability{
		{Group: model.ChannelLaneStable, Model: "m", ChannelId: 1, Enabled: true, Weight: 10},
		{Group: model.ChannelLaneStable, Model: "empty", ChannelId: 1, Enabled: true, Weight: 10},
	}).Error)
	now := time.Now().UTC().Truncate(time.Hour)
	must(db.Create(&model.RouteHealthRollupState{Name: "hourly", ThroughHour: now.Unix(), RefreshedAtMs: time.Now().UnixMilli()}).Error)
	row := model.RouteHealthHourly{Hour: now.Add(-time.Hour).Unix(), ModelName: "m", ChannelID: 1, Lane: model.ChannelLaneStable, Kind: model.ChannelHealthKindTraffic, Samples: 10, Streamed: 10, Interrupted: 1, TTFTHist: "13:9", SpeedHist: "25:9"}
	must(db.Create(&row).Error)
	want := row.StreamMetrics()
	row.Hour -= 3600
	row.Lane, row.Samples, row.Streamed, row.Interrupted = model.ChannelLaneAgent, 2, 2, 0
	row.TTFTHist, row.SpeedHist = "25:2", "13:2"
	must(db.Create(&row).Error)
	second := row.StreamMetrics()
	want.Merge(&second)
	// Both would dominate the percentiles if pooled with traffic.
	row.Samples, row.Streamed, row.Interrupted = 100, 100, 100
	row.TTFTHist, row.SpeedHist = "45:100", "45:100"
	for _, kind := range []string{model.RouteHealthKindAttempt, model.ChannelHealthKindProbe} {
		row.Kind = kind
		must(db.Create(&row).Error)
	}
	row.Kind, row.ChannelID = model.ChannelHealthKindTraffic, 2
	must(db.Create(&row).Error)
	row.ModelName, row.ChannelID, row.TTFTHist, row.SpeedHist, row.Streamed, row.Interrupted = "empty", 1, "", "", 0, 0
	must(db.Create(&row).Error)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/model_ops/pools?models=m,empty", nil)
	GetModelOpsPools(c)
	var response struct {
		Data struct {
			Items map[string]map[string][]struct{ Health map[string]json.RawMessage }
		}
	}
	must(json.Unmarshal(w.Body.Bytes(), &response))
	f := want.Figures()
	for name, expected := range map[string]float64{"ttft_p50_ms": f.TTFTP50Ms, "ttft_p95_ms": f.TTFTP95Ms, "output_tps": f.OutputTPS, "interruption_rate": 1.0 / 12} {
		for _, modelName := range []string{"m", "empty"} {
			entries := response.Data.Items[modelName][model.ChannelLaneStable]
			if len(entries) != 1 {
				t.Fatal(w.Body.String())
			}
			value, present := entries[0].Health[name]
			if modelName == "empty" {
				if present {
					t.Fatalf("unexpected %s=%s", name, value)
				}
				continue
			}
			var got float64
			must(json.Unmarshal(value, &got))
			if got != expected || got == 0 {
				t.Fatalf("%s=%v, want %v", name, got, expected)
			}
		}
	}
}
