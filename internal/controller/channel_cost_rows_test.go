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
	channel := &model.Channel{Id: 9870, Type: constant.ChannelTypeAnthropic, Key: "synthetic", Status: common.ChannelStatusEnabled, Models: "m-a", Group: model.ChannelLaneDirect, Name: "c"}
	if err := model.CoreDB().Create(channel).Error; err != nil {
		t.Fatal(err)
	}
	var stored model.Channel
	if err := model.CoreDB().First(&stored, channel.Id).Error; err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{
		"id": stored.PublicID, "type": stored.Type, "name": "c", "models": "m-a", "group": model.ChannelLaneDirect,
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
			"type": constant.ChannelTypeAnthropic, "key": "synthetic", "name": "c", "models": "m-b", "group": model.ChannelLaneDirect,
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
