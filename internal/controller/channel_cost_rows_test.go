package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	if err := model.CoreDB().AutoMigrate(&model.ProviderCostPrice{}, &model.ModelSellPrice{}, &model.AdminAuditLog{}); err != nil {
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
	if err := model.CoreDB().AutoMigrate(&model.ProviderCostPrice{}, &model.ModelSellPrice{}, &model.AdminAuditLog{}); err != nil {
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
	if err := model.CoreDB().AutoMigrate(&model.ProviderCostPrice{}, &model.ModelSellPrice{}, &model.AdminAuditLog{}); err != nil {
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

func TestChannelMutationRollsBackOnCostOrAuditFailure(t *testing.T) {
	for _, failure := range []string{"provider_cost_prices", "admin_audit_logs"} {
		t.Run(failure, func(t *testing.T) {
			defer setupModelCatalogTestDB(t)()
			db := model.CoreDB()
			if err := db.AutoMigrate(&model.ProviderCostPrice{}, &model.AdminAuditLog{}); err != nil {
				t.Fatal(err)
			}
			channel := model.Channel{Type: constant.ChannelTypeOpenAI, Key: "synthetic", Status: common.ChannelStatusEnabled, Models: "original-model", Group: model.ChannelLaneStable, Name: "original"}
			if err := model.BatchInsertChannels([]model.Channel{channel}); err != nil {
				t.Fatal(err)
			}
			if err := db.Where("name = ?", "original").First(&channel).Error; err != nil {
				t.Fatal(err)
			}
			cost := 1.0
			if err := db.Create(&model.ProviderCostPrice{ChannelID: channel.Id, ModelName: "original-model", RequestUSD: &cost}).Error; err != nil {
				t.Fatal(err)
			}

			// A trigger fails the write after the channel and routing rows have
			// been changed inside the transaction.
			if err := db.Exec("CREATE TRIGGER reject_insert BEFORE INSERT ON " + failure + " BEGIN SELECT RAISE(ABORT, 'fixture write failure'); END").Error; err != nil {
				t.Fatal(err)
			}
			patch := fmt.Sprintf(`{"id":%q,"type":%d,"name":"changed","models":"changed-model","group":"stable","provider_cost_prices":[{"model_name":"changed-model","request_usd":2}]}`, channel.PublicID, channel.Type)
			updated := callModelsHandler(UpdateChannel, handlerCall{method: http.MethodPut, target: "/api/channel/", body: patch})
			if updated.Code != http.StatusInternalServerError {
				t.Fatalf("update status = %d: %s", updated.Code, updated.Body)
			}
			saved, err := model.GetChannelById(channel.Id, false)
			if err != nil || saved.Name != "original" || saved.Models != "original-model" {
				t.Fatalf("channel = %+v, err = %v", saved, err)
			}
			rows, err := model.ListProviderCostPricesForChannel(channel.Id)
			if err != nil || len(rows) != 1 || rows[0].ModelName != "original-model" {
				t.Fatalf("costs = %+v, err = %v", rows, err)
			}
			var abilities []model.Ability
			if err := db.Where("channel_id = ?", channel.Id).Find(&abilities).Error; err != nil || len(abilities) != 1 || abilities[0].Model != "original-model" {
				t.Fatalf("abilities = %+v, err = %v", abilities, err)
			}

			insert := fmt.Sprintf(`{"mode":"single","channel":{"type":%d,"name":"new","key":"synthetic","models":"new-model","group":"stable","provider_cost_prices":[{"model_name":"new-model","request_usd":2}]}}`, channel.Type)
			created := callModelsHandler(AddChannel, handlerCall{method: http.MethodPost, target: "/api/channel/", body: insert})
			var count int64
			if err := db.Model(&model.Channel{}).Count(&count).Error; err != nil || created.Code != http.StatusInternalServerError || count != 1 {
				t.Fatalf("create = %d: %s, count = %d, err = %v", created.Code, created.Body, count, err)
			}
		})
	}
}

func TestGetChannelReportsCostReadFailure(t *testing.T) {
	defer setupModelCatalogTestDB(t)()
	channel := model.Channel{Type: constant.ChannelTypeOpenAI, Name: "broken-cost-read"}
	if err := model.CoreDB().Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	response := callModelsHandler(GetChannel, handlerCall{
		method: http.MethodGet, target: "/api/channel/" + channel.PublicID,
		params: gin.Params{{Key: "id", Value: channel.PublicID}},
	})
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d: %s", response.Code, response.Body)
	}
}
