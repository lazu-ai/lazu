package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/model"
)

// Saving a channel with cost rows writes them, on update as well as create.
func TestUpdateChannelKeepsProviderCostRows(t *testing.T) {
	cleanup := setupModelCatalogTestDB(t)
	defer cleanup()
	if err := model.CoreDB().AutoMigrate(&model.ProviderCostPrice{}, &model.ModelSellPrice{}); err != nil {
		t.Fatal(err)
	}
	channel := &model.Channel{Id: 9870, Type: constant.ChannelTypeAnthropic, Key: "synthetic", Status: common.ChannelStatusEnabled, Models: "m-a", Group: model.ChannelLaneStable, Name: "c"}
	if err := model.CoreDB().Create(channel).Error; err != nil {
		t.Fatal(err)
	}
	var stored model.Channel
	if err := model.CoreDB().First(&stored, channel.Id).Error; err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{
		"id": stored.PublicID, "type": stored.Type, "name": "c", "models": "m-a", "group": model.ChannelLaneStable,
		"provider_cost_prices": []map[string]any{{"model_name": "m-a", "input_per_mtok": 1.5, "output_per_mtok": 6}},
	})
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/channel/", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	UpdateChannel(c)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	rows, err := model.ListProviderCostPricesForChannel(channel.Id)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ModelName != "m-a" || rows[0].InputPerMtok == nil || *rows[0].InputPerMtok != 1.5 {
		t.Fatalf("cost rows = %+v body = %s", rows, recorder.Body.String())
	}
}

func TestAddChannelWritesProviderCostRows(t *testing.T) {
	cleanup := setupModelCatalogTestDB(t)
	defer cleanup()
	if err := model.CoreDB().AutoMigrate(&model.ProviderCostPrice{}, &model.ModelSellPrice{}); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{
		"mode": "single",
		"channel": map[string]any{
			"type": constant.ChannelTypeAnthropic, "key": "synthetic", "name": "c", "models": "m-b", "group": model.ChannelLaneStable,
			"provider_cost_prices": []map[string]any{{"model_name": "m-b", "request_usd": 0.02}},
		},
	})
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/channel/", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	AddChannel(c)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	var created model.Channel
	if err := model.CoreDB().Where("name = ?", "c").First(&created).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := model.ListProviderCostPricesForChannel(created.Id)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].RequestUSD == nil || *rows[0].RequestUSD != 0.02 {
		t.Fatalf("cost rows = %+v", rows)
	}
}

func TestUpdateChannelSavesFullCostFieldsRemarkAndClears(t *testing.T) {
	cleanup := setupModelCatalogTestDB(t)
	defer cleanup()
	if err := model.CoreDB().AutoMigrate(&model.ProviderCostPrice{}, &model.ModelSellPrice{}); err != nil {
		t.Fatal(err)
	}
	channel := &model.Channel{Id: 9871, Type: constant.ChannelTypeOpenAI, Key: "synthetic", Status: common.ChannelStatusEnabled, Models: "m-a,m-b", Group: model.ChannelLaneStable, Name: "c-full"}
	if err := model.CoreDB().Create(channel).Error; err != nil {
		t.Fatal(err)
	}
	var stored model.Channel
	if err := model.CoreDB().First(&stored, channel.Id).Error; err != nil {
		t.Fatal(err)
	}

	// 1. Save remark + both fixed-rate (manual) and list-discount (ratio) multi-field cost rows.
	body, _ := json.Marshal(map[string]any{
		"id": stored.PublicID, "type": stored.Type, "name": "c-full", "models": "m-a,m-b", "group": model.ChannelLaneStable,
		"remark": "USDT prepaid, 3% monthly rebate",
		"provider_cost_prices": []map[string]any{
			{
				"model_name":                   "m-a",
				"input_per_mtok":               1.1,
				"output_per_mtok":              5.5,
				"cache_read_per_mtok":          0.1,
				"cache_write_5m_per_mtok":      1.4,
				"cache_write_1h_per_mtok":      2.1,
				"context_tier_threshold":       200000,
				"context_tier_input_per_mtok":  2.2,
				"context_tier_output_per_mtok": 11.0,
				"source":                       "manual",
			},
			{
				"model_name":          "m-b",
				"input_per_mtok":      1.16,
				"output_per_mtok":     5.8,
				"cache_read_per_mtok": 0.116,
				"source":              "ratio",
			},
		},
	})
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/channel/", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	UpdateChannel(c)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}

	var refreshed model.Channel
	if err := model.CoreDB().First(&refreshed, channel.Id).Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.Remark == nil || *refreshed.Remark != "USDT prepaid, 3% monthly rebate" {
		t.Fatalf("remark = %v", refreshed.Remark)
	}
	rows, err := model.ListProviderCostPricesForChannel(channel.Id)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 cost rows, got %d", len(rows))
	}
	if rows[0].ModelName != "m-a" || rows[0].Source != "manual" ||
		rows[0].CacheReadPerMtok == nil || *rows[0].CacheReadPerMtok != 0.1 ||
		rows[0].CacheWrite5mPerMtok == nil || *rows[0].CacheWrite5mPerMtok != 1.4 ||
		rows[0].CacheWrite1hPerMtok == nil || *rows[0].CacheWrite1hPerMtok != 2.1 ||
		rows[0].ContextTierThreshold != 200000 ||
		rows[0].ContextTierInputPerMtok == nil || *rows[0].ContextTierInputPerMtok != 2.2 {
		t.Fatalf("row[0] mismatch: %+v", rows[0])
	}
	if rows[1].ModelName != "m-b" || rows[1].Source != "ratio" {
		t.Fatalf("row[1] mismatch: %+v", rows[1])
	}

	// 2. Clearing provider_cost_prices with [] and clearing remark with "" removes overrides and clears remark.
	clearBody, _ := json.Marshal(map[string]any{
		"id": stored.PublicID, "type": stored.Type, "name": "c-full", "models": "m-a,m-b", "group": model.ChannelLaneStable,
		"remark":               "",
		"provider_cost_prices": []map[string]any{},
	})
	clearRec := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(clearRec)
	c2.Request = httptest.NewRequest(http.MethodPut, "/api/channel/", bytes.NewReader(clearBody))
	c2.Request.Header.Set("Content-Type", "application/json")
	UpdateChannel(c2)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear status = %d body = %s", clearRec.Code, clearRec.Body.String())
	}
	if err := model.CoreDB().First(&refreshed, channel.Id).Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.Remark != nil && *refreshed.Remark != "" {
		t.Fatalf("expected cleared remark, got %q", *refreshed.Remark)
	}
	rows, err = model.ListProviderCostPricesForChannel(channel.Id)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("expected 0 cost rows after clear, got %+v", rows)
	}

	// 3. Negative cost prices are rejected cleanly.
	negBody, _ := json.Marshal(map[string]any{
		"id": stored.PublicID, "type": stored.Type, "name": "c-full", "models": "m-a", "group": model.ChannelLaneStable,
		"provider_cost_prices": []map[string]any{{"model_name": "m-a", "input_per_mtok": -1}},
	})
	negRec := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(negRec)
	c3.Request = httptest.NewRequest(http.MethodPut, "/api/channel/", bytes.NewReader(negBody))
	c3.Request.Header.Set("Content-Type", "application/json")
	UpdateChannel(c3)
	if negRec.Code == http.StatusOK {
		t.Fatalf("expected negative price error, got 200: %s", negRec.Body.String())
	}
}
