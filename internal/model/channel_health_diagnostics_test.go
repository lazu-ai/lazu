package model

import (
	"context"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/internal/types"
)

func TestHistoricalCallerFaultIsExcludedDespiteStoredEligibility(t *testing.T) {
	db := setupChannelHealthTestDB(t)
	now := time.Now().UTC()
	decision := RoutingDecision{RequestID: "caller-rejection", RequestedModel: "test-model", ResolvedModel: "test-model"}
	if err := db.Create(&decision).Error; err != nil {
		t.Fatal(err)
	}
	channel, status, yes := 11, 200, true
	outcome := RoutingOutcome{RequestID: decision.RequestID, DecisionID: decision.ID, OutcomeAt: now, FinalGroup: ChannelLaneStable, ChannelID: &channel, StatusCode: &status, ErrorCode: string(types.ErrorCodeBadRequestBody), ProviderAttempted: &yes, HealthEligible: &yes, HealthFailed: &yes}
	if err := db.Create(&outcome).Error; err != nil {
		t.Fatal(err)
	}
	from, to := now.Add(-time.Hour), now.Add(time.Hour)
	hours, err := ComputeRouteHealthHours(context.Background(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(hours) != 0 {
		t.Fatalf("historical caller fault entered reliability: %+v", hours)
	}
	rejected, err := QueryChannelHealthRejectedContext(context.Background(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(rejected) != 1 || rejected[0].Count != 1 || rejected[0].ErrorCode != "bad_request_body" || rejected[0].ChannelID != 11 {
		t.Fatalf("rejected: %+v", rejected)
	}
	var stored RoutingOutcome
	if err := db.First(&stored, "request_id = ?", decision.RequestID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.HealthEligible == nil || !*stored.HealthEligible {
		t.Fatal("reader mutated raw history")
	}
}

func TestProbeCallerFaultsExcludedFromSamplesAndStreaks(t *testing.T) {
	db := setupChannelHealthTestDB(t)
	now := time.Now().UTC()
	messages := []string{types.CatalogMessage(types.ErrorCodeBadRequestBody, nil) + " (upstream status 400)", "blocked by the model's safety filter", types.CatalogMessage(types.ErrorCodeContextLengthExceeded, nil), types.CatalogMessage(types.ErrorCodeProtocolBridgeUnsupported, nil)}
	for n, message := range messages {
		if err := RecordChannelProbe(ChannelProbeResult{Lane: ChannelLaneStable, ModelName: "test-model", ChannelId: 11, ProbedAt: now.Add(time.Duration(n) * time.Second), ErrorMessage: message}); err != nil {
			t.Fatal(err)
		}
	}
	rows := queryChannelHealthProbesForTest(t, now.Add(-time.Hour))
	if len(rows) != 0 {
		t.Fatalf("caller probes entered population: %+v", rows)
	}
	for n := 0; n < 3; n++ {
		if err := RecordChannelProbe(ChannelProbeResult{Lane: ChannelLaneStable, ModelName: "test-model", ChannelId: 11, ProbedAt: now.Add(-time.Duration(n+1) * time.Minute), ErrorMessage: "upstream timeout"}); err != nil {
			t.Fatal(err)
		}
	}
	streaks, err := QueryChannelHealthProbeStreaksContext(context.Background(), now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(streaks) != 1 || streaks[0].ConsecutiveFailures != 3 || streaks[0].LastError != "upstream timeout" {
		t.Fatalf("streaks: %+v", streaks)
	}
	if err := RecordChannelProbe(ChannelProbeResult{Lane: ChannelLaneStable, ModelName: "test-model", ChannelId: 11, ProbedAt: now.Add(time.Minute), Success: true}); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&ChannelProbeResult{}).Where("success = ?", false).Update("lane", "direct").Error; err != nil {
		t.Fatal(err)
	}
	streaks, err = QueryChannelHealthProbeStreaksContext(context.Background(), now.Add(-time.Hour))
	if err != nil || len(streaks) != 1 || streaks[0].ConsecutiveFailures != 0 {
		t.Fatalf("recovered streak: %+v, %v", streaks, err)
	}
}
