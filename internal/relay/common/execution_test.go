package common

import (
	"testing"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
)

func TestTextOutcomeUsesConfirmedSends(t *testing.T) {
	price := 0.000003
	info := &RelayInfo{ProtocolPlan: &textgen.RelayPlan{}, Execution: &Execution{Sends: []Dispatch{
		{Sequence: 1},
		{Sequence: 2, HeadersWritten: true, HTTPStatus: 200, ClientStatus: 200, PlannedStream: true, Complete: true, Delivery: "written", CostState: "estimated", CostUSD: &price},
	}}}
	if info.ConfirmedSends() != 1 {
		t.Fatal("dial failure was counted as an execution")
	}
	before := common.SnapshotHotPathMetrics()
	info.RecordTextOutcome()
	info.Execution.Sends = []Dispatch{
		{Sequence: 1, HeadersWritten: true, HTTPStatus: 429, Rejected: true, CostState: "rejected"},
		{Sequence: 2, SentBody: true, PlannedStream: true, Canceled: true, Generated: true, HasUsage: true},
	}
	info.RecordTextOutcome()
	after := common.SnapshotHotPathMetrics()
	for name, want := range map[string]int64{"requests": 2, "sends": 3, "first_success": 1, "delivered": 1, "no_confirmed_send": 1, "canceled": 1, "interrupted": 1, "replayed": 1, "cost_unknown": 1, "cost_estimates": 1, "missing_usage": 1, "observed_cost_nano_usd": 3000} {
		key := "delivery.aggregate." + name
		if got := after.Counters[key] - before.Counters[key]; got != want {
			t.Errorf("%s: %d, want %d", name, got, want)
		}
	}
}

func TestStreamReceiptSeparatesChargeAndDelivery(t *testing.T) {
	for _, delivery := range []string{"interrupted", "write_failed", "written"} {
		info := &RelayInfo{IsStream: true, Execution: &Execution{Sends: []Dispatch{{Delivery: delivery, ClientStatus: 200}}}}
		other := map[string]any{"status_code": 200}
		info.StampPurchase(nil, false, other)
		if (other["delivery_status"] == "interrupted") != (delivery != "written") || other["status_code"] != 200 {
			t.Fatal(other)
		}
	}
}

func TestOutcomeCountsOnlyDeliveredChannelSwitches(t *testing.T) {
	info := &RelayInfo{ProtocolPlan: &textgen.RelayPlan{}, Execution: &Execution{Sends: []Dispatch{
		{ChannelID: 1, HeadersWritten: true, HTTPStatus: 429, Rejected: true},
		{ChannelID: 2, HeadersWritten: true, HTTPStatus: 200, Complete: true, Delivery: "written", ClientStatus: 200, CompleteMS: 30100},
	}}}
	before := common.SnapshotHotPathMetrics().Counters
	info.RecordTextOutcome()
	info.LastDispatch().Delivery = "interrupted"
	info.RecordTextOutcome()
	info.LastDispatch().ChannelID = 1
	info.RecordTextOutcome()
	after := common.SnapshotHotPathMetrics().Counters
	for k, n := range map[string]int64{"switched": 2, "switch_delivered": 1, "slow_sync": 1} {
		key := "delivery.sync." + k
		if after[key]-before[key] != n {
			t.Fatal(key)
		}
	}
}

func TestVideoReadRetryStaysOnOriginalChannel(t *testing.T) {
	info := &RelayInfo{Execution: &Execution{}, ChannelMeta: &ChannelMeta{ChannelId: 1}, ProtocolPlan: &textgen.RelayPlan{Native: true}}
	info.ProtocolPlan.Features.Add(textgen.FeatureInputVideo)
	info.ProtocolPlan.Features.Add(textgen.FeatureHostedToolNativeOnly)
	first, err := info.BeginDispatch()
	if err != nil {
		t.Fatal(err)
	}
	first.HTTPStatus = 422
	if _, err := info.BeginDispatch(); err == nil {
		t.Fatal("ordinary replay of a video request")
	}
	first.RetryReason = VideoReadRetry
	info.ChannelId++
	if _, err := info.BeginDispatch(); err == nil {
		t.Fatal("video retry changed channel")
	}
	info.ChannelId--
	second, err := info.BeginDispatch()
	if err != nil || info.CanSendAgain() {
		t.Fatalf("unexpected replay decision: %v", err)
	}
	second.HTTPStatus, second.RetryReason = 422, VideoReadRetry
	if _, err := info.BeginDispatch(); err == nil {
		t.Fatal("third video inference allowed")
	}
}
