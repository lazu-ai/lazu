package model

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
)

func TestPostgresManualLogTargetTimingSurvivesCompletionAndExpires(t *testing.T) {
	redisURL := os.Getenv("TEST_REDIS_URL")
	if redisURL == "" {
		t.Skip("isolated TEST_REDIS_URL is not configured")
	}
	options, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	_, db := postgresTelemetryFixture(t)
	client := redis.NewClient(options)
	previousClient, previousStream, previousRedis, previousQueue := common.RDB, common.RelayEventStream, common.RedisEnabled, common.RelayEventQueueEnabled
	stream := "lazu:test:media-timing-target:" + common.GenerateRequestID()
	common.RDB, common.RelayEventStream, common.RedisEnabled, common.RelayEventQueueEnabled = client, stream, true, true
	t.Cleanup(func() {
		_ = client.Del(context.Background(), stream, stream+":failures", stream+":dead", stream+":dead_count").Err()
		common.RDB, common.RelayEventStream, common.RedisEnabled, common.RelayEventQueueEnabled = previousClient, previousStream, previousRedis, previousQueue
		_ = client.Close()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	if err := ensureRelayEventGroup(ctx); err != nil {
		t.Fatal(err)
	}
	drain := func() {
		t.Helper()
		if err := consumeRelayEventBatch(ctx, "media-target", ">", relayEventReadNonBlocking); err != nil {
			t.Fatal(err)
		}
	}
	newCarrier := func() (string, *gin.Context, *RoutingOutcome) {
		t.Helper()
		requestID := common.GenerateRequestID()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set(common.RequestIdKey, requestID)
		status := 202
		outcome := &RoutingOutcome{RequestID: requestID, OutcomeAt: time.Now().UTC(), StatusCode: &status}
		if err := PersistManualRoutingOutcome(c, outcome, nil); err != nil || !HasRequestLogTarget(c) {
			t.Fatalf("successful PostgreSQL media publication lost its target: err=%v", err)
		}
		drain()
		return requestID, c, outcome
	}
	patch := func(requestID string, value int) {
		t.Helper()
		if err := PublishRelayEvent(RelayEventTypeRequestDiagnostics, RequestDiagnosticsEvent{RequestID: requestID, Fields: map[string]interface{}{"gateway_post_ms": value}}); err != nil {
			t.Fatal(err)
		}
		drain()
	}
	read := func(requestID string) Log {
		t.Helper()
		var row Log
		if err := db.Where("request_id = ?", requestID).First(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}

	t.Run("queued submission carries hold without synchronous SQL", func(t *testing.T) {
		id := common.GenerateRequestID()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set(common.RequestIdKey, id)
		now := time.Now().UTC()
		job := MediaJob{RequestID: id, UserID: 7, Kind: MediaJobKindImage, ModelName: "fixture", PublicID: "mjob_pending", CreatedAt: now}
		status := 202
		if err := PersistManualRoutingOutcome(c, &RoutingOutcome{RequestID: id, OutcomeAt: now, StatusCode: &status}, &job); err != nil {
			t.Fatal(err)
		}
		if row := findPendingMediaJobLog(job); row != nil {
			t.Fatal("request thread wrote pending log before consumer")
		}
		drain()
		if row := findPendingMediaJobLog(job); row == nil || row.AmountMicrousd != 0 || row.RoutingOutcome.StatusCode == nil || *row.RoutingOutcome.StatusCode != 202 {
			t.Fatalf("missing queued hold: %+v", row)
		}
	})

	requestID, _, _ := newCarrier()
	patch(requestID, 17)
	row := read(requestID)
	var fields map[string]interface{}
	if err := json.Unmarshal([]byte(row.Other), &fields); err != nil || row.Type != LogTypeUnknown || !hasProvisionalLogTarget(row.Other) || fields["gateway_post_ms"] != float64(17) {
		t.Fatalf("new provisional media carrier lost timing: type=%d other=%q err=%v", row.Type, row.Other, err)
	}
	if err := UpdateRequestLogDiagnostics(requestID, map[string]interface{}{"gateway_pre_ms": 3}); err != nil {
		t.Fatal(err)
	}
	final, _ := completeWriterFixture(requestID)
	if _, err := persistRelayWriterBatch(relayWriterBatch{results: []relayResultEvent{final}, diagnostics: []RequestDiagnosticsEvent{{RequestID: requestID, Fields: map[string]interface{}{"completion_diagnostic": true}}}}); err != nil {
		t.Fatal(err)
	}
	row = read(requestID)
	fields = nil
	if err := json.Unmarshal([]byte(row.Other), &fields); err != nil || row.Type != LogTypeConsume || row.AmountMicrousd != 123 || fields["gateway_post_ms"] != float64(17) || fields["gateway_pre_ms"] != float64(3) || fields["usage_source"] != "provider" || fields["completion_diagnostic"] != true {
		t.Fatalf("final consume lost carrier timing or facts: %+v type=%d amount=%d err=%v", fields, row.Type, row.AmountMicrousd, err)
	}
	if _, exists := fields[provisionalLogTargetKey]; exists {
		t.Fatal("final consume retained its provisional marker")
	}
	for i := 0; i < 2; i++ {
		if _, err := persistRelayWriterBatch(relayWriterBatch{results: []relayResultEvent{final}, diagnostics: []RequestDiagnosticsEvent{{RequestID: requestID, Fields: map[string]interface{}{"gateway_post_ms": 17}}}}); err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if err := db.Model(&TelemetryEventReceipt{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("media completion replay duplicated receipts: count=%d err=%v", count, err)
	}
	var counter ModelRequestCounter
	if err := db.Where("model_name = ?", "fixture").First(&counter).Error; err != nil || counter.TotalRequests != 1 {
		t.Fatalf("media completion replay duplicated counters: %+v err=%v", counter, err)
	}

	expiredID, expiredContext, expiredOutcome := newCarrier()
	patch(expiredID, 18)
	if _, err := expireRequestLogDetailsTableTx(db, "logs", time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	row = read(expiredID)
	if row.Type != LogTypeUnknown || row.Other != "" || row.RoutingOutcomeJSON == "" {
		t.Fatalf("retention did not strip only diagnostic details: type=%d other=%q routing=%q", row.Type, row.Other, row.RoutingOutcomeJSON)
	}
	patch(expiredID, 99)
	if err := UpdateRequestLogDiagnostics(expiredID, map[string]interface{}{"gateway_pre_ms": 99}); err != nil {
		t.Fatal(err)
	}
	// A late snapshot cannot restore the active marker on conflict.
	if err := PersistManualRoutingOutcome(expiredContext, expiredOutcome, nil); err != nil {
		t.Fatal(err)
	}
	drain()
	patch(expiredID, 100)
	row = read(expiredID)
	if row.Type != LogTypeUnknown || row.Other != "" {
		t.Fatalf("late diagnostic or snapshot resurrected an expired carrier: type=%d other=%q", row.Type, row.Other)
	}
	legacyID := common.GenerateRequestID()
	if err := db.Create(&Log{RequestID: legacyID, Type: LogTypeUnknown, Other: ""}).Error; err != nil {
		t.Fatal(err)
	}
	patch(legacyID, 99)
	if row := read(legacyID); row.Other != "" || row.Type != LogTypeUnknown {
		t.Fatal("an existing unknown carrier acquired diagnostic metadata")
	}
	if pending, err := client.XPending(ctx, stream, common.RelayEventGroup).Result(); err != nil || pending.Count != 0 {
		t.Fatalf("valid or expired diagnostics were not acknowledged: %+v err=%v", pending, err)
	}
	if dead, err := client.XLen(ctx, stream+":dead").Result(); err != nil || dead != 0 {
		t.Fatalf("media target generated a dead letter: dead=%d err=%v", dead, err)
	}
}

func TestPostgresMediaRoutingAndChargeConverge(t *testing.T) {
	_, db := postgresTelemetryFixture(t)
	if err := migrateTelemetryPartitions(db); err != nil {
		t.Fatal(err)
	}
	if err := migrateRoutingFactColumns(db); err != nil {
		t.Fatal(err)
	}
	for _, ordering := range []string{"routing-first", "pending-first", "ledger-first", "settled-before-route", "local-settlement", "combined", "combined-after-charge"} {
		t.Run(ordering, func(t *testing.T) {
			now := time.Now().UTC()
			requestID := common.GenerateRequestID()
			event, _ := completeWriterFixture(requestID)
			event.ConsumeLog = nil
			accepted := 202
			event.RoutingOutcome.StatusCode = &accepted
			job := MediaJob{RequestID: requestID, UserID: 7, ProjectID: 11, Kind: MediaJobKindImage, ModelName: "fixture", PublicID: "mjob_" + ordering, CreatedAt: now}
			if ordering == "combined" || ordering == "combined-after-charge" {
				hold := newRelayConsumeLogEvent(buildMediaJobPendingLog(job, now))
				event.MediaPending = &hold
			}
			route := func() {
				t.Helper()
				if err := persistRoutingSnapshotEvent(event); err != nil {
					t.Fatal(err)
				}
			}
			pending := func() { RecordMediaJobPendingLog(job, now) }
			if ordering == "routing-first" {
				route()
			}
			if ordering != "ledger-first" && ordering != "settled-before-route" && ordering != "combined-after-charge" {
				if ordering != "combined" {
					pending()
				}
				if ordering != "routing-first" {
					route()
				}
				if err := UpdateRequestLogDiagnostics(requestID, map[string]any{"gateway_post_ms": 17}); err != nil {
					t.Fatal(err)
				}
				if row := findPendingMediaJobLog(job); row == nil {
					t.Fatal("missing pending log after timing patch")
				}
			} else if ordering == "ledger-first" {
				route()
			}
			op := MediaOperation{Fingerprint: "request", Endpoint: "image", Phase: "stored", Files: []MediaOutput{{FileID: "controlled"}}, Dispatch: &dto.Dispatch{Sequence: 1, Model: "upstream-model", HTTPStatus: 200, CostState: "pending"}}
			job.Operation = op.snapshot()
			result := MediaJobBillingResult{CustomerCharge: 123, ChannelGroup: "stable"}
			log := buildMediaJobConsumeLog(job, result, now)
			settled := newRelayConsumeLogEvent(log)
			for range 2 {
				if ordering == "local-settlement" {
					recordMediaJobConsumeLog(job, result, now)
				} else if err := persistRelayResultBatch([]relayResultEvent{{ConsumeLog: &settled}}); err != nil {
					t.Fatal(err)
				}
			}
			pending()
			route()
			var rows []Log
			if err := db.Where("request_id = ?", requestID).Find(&rows).Error; err != nil || len(rows) != 1 {
				t.Fatalf("log count %d: %v", len(rows), err)
			}
			row := rows[0]
			var fields map[string]any
			if json.Unmarshal([]byte(row.Other), &fields) != nil || fields["pending"] != nil || fields["hold_microusd"] != nil || fields["admin_info"] == nil || fields["media_job_id"] != job.PublicID || (ordering != "ledger-first" && ordering != "settled-before-route" && ordering != "combined-after-charge" && fields["gateway_post_ms"] != float64(17)) || row.AmountMicrousd != 123 || row.RoutingOutcome.StatusCode == nil || *row.RoutingOutcome.StatusCode != 202 || row.RoutingDecisionJSON == "" {
				t.Fatalf("lost charge, evidence or routing: amount=%d route=%+v metadata=%+v", row.AmountMicrousd, row.RoutingOutcome.StatusCode, fields)
			}
			redactCustomerLog(&row)
			fields = nil
			if json.Unmarshal([]byte(row.Other), &fields) != nil || fields["admin_info"] != nil || fields["media_job_id"] != job.PublicID {
				t.Fatalf("invalid customer details: %v", fields)
			}
		})
	}
}
