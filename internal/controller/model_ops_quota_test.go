package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
)

func quotaAdminRequest(t *testing.T, method, path, id string, body []byte, handler gin.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(method, path, bytes.NewReader(body))
	if body != nil {
		c.Request.Header.Set("Content-Type", "application/json")
	}
	if id != "" {
		c.Params = gin.Params{{Key: "id", Value: id}}
	}
	handler(c)
	return rec
}

func TestChannelQuotaTokenRedactionAndUpdate(t *testing.T) {
	setupModelOpsControllerTestDB(t)
	channel := &model.Channel{
		Id: 777001, Name: "Example channel", Type: constant.ChannelTypeOpenAI, Key: "fixture-channel-key",
		Models: "example-model", Group: model.ChannelLaneStable, Status: common.ChannelStatusEnabled,
		OtherSettings: `{"quota_pacing":{"enabled":true,"source":"response_header","status_token":"fixture-secret-old"},"extension":{"setting":5}}`,
	}
	if err := model.CoreDB().Create(channel).Error; err != nil {
		t.Fatal(err)
	}

	read := func(expected bool) {
		t.Helper()
		response := quotaAdminRequest(t, http.MethodGet, "/api/channel/"+channel.PublicID, channel.PublicID, nil, GetChannel)
		var decoded struct {
			Data model.Channel `json:"data"`
		}
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &decoded) != nil {
			t.Fatalf("GET failed: %d %s", response.Code, response.Body.String())
		}
		view := decoded.Data.GetOtherSettings().QuotaPacing
		if view == nil || view.StatusToken != "" || view.StatusTokenConfigured != expected || strings.Contains(response.Body.String(), "fixture-secret") {
			t.Fatalf("unexpected GET settings: %s", decoded.Data.OtherSettings)
		}
	}
	read(true)
	for _, step := range []struct {
		settings string
		token    string
	}{
		{`{"quota_pacing":{"enabled":true,"source":"response_header","status_token_configured":false},"extension":{"setting":5}}`, "fixture-secret-old"},
		{`{"extension":{"setting":9}}`, "fixture-secret-old"},
		{`{"quota_pacing":{"enabled":true,"source":"response_header","status_token":"fixture-secret-new"}}`, "fixture-secret-new"},
		{`{"quota_pacing":{"enabled":true,"source":"response_header","clear_status_token":true}}`, ""},
	} {
		payload, err := json.Marshal(map[string]any{
			"id": channel.PublicID, "type": channel.Type, "name": channel.Name,
			"group": channel.Group, "models": channel.Models, "settings": step.settings,
		})
		if err != nil {
			t.Fatal(err)
		}
		response := quotaAdminRequest(t, http.MethodPut, "/api/channel/", "", payload, UpdateChannel)
		if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "fixture-secret") {
			t.Fatalf("unexpected PUT response: %d %s", response.Code, response.Body.String())
		}
		var stored model.Channel
		if err := model.CoreDB().First(&stored, channel.Id).Error; err != nil {
			t.Fatal(err)
		}
		config := stored.GetOtherSettings().QuotaPacing
		if config == nil || config.StatusToken != step.token || config.ClearStatusToken ||
			strings.Contains(stored.OtherSettings, "clear_status_token") || strings.Contains(stored.OtherSettings, "status_token_configured") {
			t.Fatalf("token update did not preserve write semantics: %s", stored.OtherSettings)
		}
		read(step.token != "")
	}
	var rows []model.AdminAuditLog
	if err := model.CoreDB().Where("action = ?", "channel.update").Find(&rows).Error; err != nil || len(rows) != 4 {
		t.Fatalf("expected four audit rows: %d, %v", len(rows), err)
	}
	for _, row := range rows {
		raw, _ := json.Marshal(row)
		if strings.Contains(string(raw), "fixture-secret") {
			t.Fatal("audit log leaked the quota status token")
		}
	}
}

func TestModelOpsQuotaRuntimeAndMonitor(t *testing.T) {
	db := setupModelOpsControllerTestDB(t)
	channel := &model.Channel{
		Id: 777007, Name: "Example channel", Type: constant.ChannelTypeOpenAI, Key: "fixture-channel-key",
		Models: "example-model", Group: model.ChannelLaneStable, Status: common.ChannelStatusEnabled,
		OtherSettings: `{"quota_pacing":{"enabled":true,"source":"response_header","status_token":"fixture-secret"}}`,
	}
	settings := dto.ChannelSettings{MaxInFlight: 4, MaxRPM: 10, MaxTPM: 100}
	channel.SetSetting(settings)
	if err := db.Create(channel).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Ability{Group: channel.Group, Model: channel.Models, ChannelId: channel.Id, Enabled: true, Weight: 1}).Error; err != nil {
		t.Fatal(err)
	}
	lease, err := service.ReserveChannelCapacity(context.Background(), channel.Id, settings, channel.GetOtherSettings().QuotaPacing, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	lease.ReconcileTPM(12)
	lease.ObserveQuotaHeaders(http.Header{"X-Quota-Used-Percent": {"70"}})
	service.RecordQuotaFallbacks([]service.QuotaFallbackSource{{ChannelID: channel.Id, Trigger: service.CapacityQuotaPacing}},
		channel.Models, channel.Group, &model.Channel{Id: 777008, Name: "Fallback 1"})

	source := quotaAdminRequest(t, http.MethodGet, "/api/model_ops/sources", "", nil, GetModelOpsSources)
	pool := quotaAdminRequest(t, http.MethodGet, "/api/model_ops/pools?models="+channel.Models, "", nil, GetModelOpsPools)
	for _, response := range []*httptest.ResponseRecorder{source, pool} {
		body := response.Body.String()
		if response.Code != http.StatusOK || strings.Contains(body, "fixture-secret") ||
			!strings.Contains(body, `"status_token_configured":true`) || !strings.Contains(body, `"quota_runtime":`) ||
			!strings.Contains(body, `"current_tpm":12`) || !strings.Contains(body, `"pacing_state":"paced"`) {
			t.Fatalf("missing or unredacted list response: %d %s", response.Code, body)
		}
	}
	for period, buckets := range map[string]int{"1h": 12, "24h": 24, "7d": 168} {
		response := quotaAdminRequest(t, http.MethodGet, "/api/model_ops/sources/"+channel.PublicID+"/quota_monitor?range="+period, channel.PublicID, nil, GetModelOpsSourceQuotaMonitor)
		var result struct {
			Success bool                 `json:"success"`
			Data    service.QuotaMonitor `json:"data"`
		}
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil || !result.Success {
			t.Fatalf("monitor failed: %d %s", response.Code, response.Body.String())
		}
		got := result.Data
		if got.ChannelID != channel.Id || got.Range != period || len(got.Buckets) != buckets || got.Runtime.InFlight != 1 ||
			got.Runtime.EffectiveMaxInFlight != 2 || got.Runtime.EffectiveMaxRPM != 5 || got.Runtime.EffectiveMaxTPM != 50 ||
			got.Runtime.PacingState != service.QuotaPaced || got.Runtime.UsedPercent == nil || *got.Runtime.UsedPercent != 70 ||
			got.FallbackTotal != 1 || got.FallbackRatePct != 50 || got.P95InFlight != 1 || got.P95RPM != 1 ||
			got.P95TPM != 12 || got.PeakTPM != 12 || len(got.Reasons) != 4 || len(got.RecentEvents) != 1 ||
			got.RecentEvents[0].Trigger != service.CapacityQuotaPacing || got.RecentEvents[0].SwitchMS != 0 {
			t.Fatalf("unexpected monitor: %+v", got)
		}
	}
	response := quotaAdminRequest(t, http.MethodGet, "/api/model_ops/sources/"+channel.PublicID+"/quota_monitor?range=3d", channel.PublicID, nil, GetModelOpsSourceQuotaMonitor)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid range returned %d", response.Code)
	}
}
