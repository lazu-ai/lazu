package controller

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/internal/model"
)

func TestLaneHistoricalBackupTrafficDoesNotAdmitLaterFailedProbes(t *testing.T) {
	lane := model.ChannelLaneStable
	input := channelHealthFoldInput{bucketCount: 30, bucketSeconds: 3600, grid: []model.ChannelHealthLaneCell{
		healthGridCell("test-model", lane, 1, "primary", model.AbilityRolePrimary),
		healthGridCell("test-model", lane, 2, "backup", model.AbilityRoleBackup),
	}, evidence: []model.ChannelHealthEvidenceRow{
		healthEvidence("test-model", lane, 1, model.ChannelHealthKindTraffic, 10, 0),
		healthEvidence("test-model", lane, 1, model.ChannelHealthKindProbe, 29, 0),
		healthEvidence("test-model", lane, 2, model.ChannelHealthKindTraffic, 1, 0),
		healthEvidence("test-model", lane, 2, model.ChannelHealthKindProbe, 29, 29),
	}}
	for _, id := range []int{1, 2} {
		count := int64(1)
		if id == 1 {
			count = 10
		}
		input.buckets = append(input.buckets, model.ChannelHealthBucketRow{ModelName: "test-model", Lane: lane, ChannelId: id, Kind: model.ChannelHealthKindTraffic, RequestCount: count})
		for n := 1; n <= 29; n++ {
			errors := int64(0)
			if id == 2 {
				errors = 1
			}
			input.buckets = append(input.buckets, model.ChannelHealthBucketRow{ModelName: "test-model", Lane: lane, ChannelId: id, Kind: model.ChannelHealthKindProbe, BucketIndex: n, RequestCount: 1, ErrorCount: errors})
		}
	}
	rows := foldHealthForTest(input)
	row := rows[0]
	if row.SuccessRate == nil || *row.SuccessRate != 1 || row.Status != publicStatusOperational || row.RequestCount != 11 || row.ProbeCount != 29 {
		t.Fatalf("lane: %+v", row)
	}
	for _, bucket := range row.Buckets {
		if bucket.Tone != "ok" {
			t.Fatalf("lane bucket: %+v", bucket)
		}
	}
	if len(row.Sources) != 2 || row.Sources[1].ProbeCount != 29 || row.Sources[1].SuccessRate == nil || *row.Sources[1].SuccessRate >= 0.04 {
		t.Fatalf("backup evidence lost: %+v", row.Sources)
	}
	attachChannelHealthProbeStreaks(rows, []model.ChannelHealthProbeStreak{{ModelName: "test-model", Lane: lane, ChannelID: 2, ConsecutiveFailures: 29, LastError: "timeout"}}, nil)
	if !rows[0].RedundancyDegraded || rows[0].Sources[1].Status != publicStatusOutage || rows[0].Status != publicStatusOperational {
		t.Fatalf("redundancy: %+v", rows[0])
	}
}

func TestLaneCustomerFailuresWinOverHealthyProbes(t *testing.T) {
	lane := model.ChannelLaneStable
	cells := map[string]bool{model.ChannelHealthCellKey("test-model", lane, 1): true, model.ChannelHealthCellKey("test-model", lane, 2): true}
	rows := []model.ChannelHealthBucketRow{
		{ModelName: "test-model", Lane: lane, ChannelId: 9, Kind: model.ChannelHealthKindTraffic, RequestCount: 3, ErrorCount: 3},
		{ModelName: "test-model", Lane: lane, ChannelId: 1, Kind: model.ChannelHealthKindProbe, RequestCount: 1},
		{ModelName: "test-model", Lane: lane, ChannelId: 2, Kind: model.ChannelHealthKindProbe, RequestCount: 1, ErrorCount: 1},
		{ModelName: "test-model", Lane: lane, ChannelId: 2, Kind: model.RouteHealthKindAttempt, RequestCount: 100, ErrorCount: 100},
	}
	bucket := foldChannelHealthBuckets(rows, cells, nil, time.Now(), 3600, 24)[model.ChannelHealthLaneKey("test-model", lane)][0]
	if bucket.Source != channelHealthSourceTraffic || bucket.RequestCount != 3 || bucket.ErrorCount != 3 || bucket.Tone != "bad" {
		t.Fatalf("traffic failure hidden: %+v", bucket)
	}
	rows = rows[1:3]
	bucket = foldChannelHealthBuckets(rows, cells, nil, time.Now(), 3600, 24)[model.ChannelHealthLaneKey("test-model", lane)][0]
	if bucket.Tone != "ok" || bucket.RequestCount != 1 {
		t.Fatalf("probe best-of: %+v", bucket)
	}
}

func TestRejectedAndRedundancyDiagnosticsAreAdminOnly(t *testing.T) {
	row := channelHealthLaneView{ModelName: "test-model", Lane: "stable", LaneSlug: model.ChannelLaneStable, Source: channelHealthSourceTraffic, RequestCount: 1, RedundancyDegraded: true, DegradedSources: []channelHealthDegradedSource{{ChannelID: 2}}, Sources: []channelHealthSourceView{{ChannelID: 1}}}
	admin := attachChannelHealthRejections([]channelHealthLaneView{row}, []model.ChannelHealthRejectedRow{{ModelName: "test-model", Lane: model.ChannelLaneStable, ChannelID: 1, ErrorCode: "bad_request_body", Count: 7}}, nil)
	if admin[0].RejectedCount != 7 || admin[0].Sources[0].RejectedCount != 7 || admin[0].RejectedTop[0].Code != "bad_request_body" {
		t.Fatalf("admin diagnostics: %+v", admin)
	}
	history := attachChannelHealthRejections([]channelHealthLaneView{row}, []model.ChannelHealthRejectedRow{{ModelName: "test-model", Lane: model.ChannelLaneStable, ChannelID: 9, ErrorCode: "bad_request_body", Count: 2}}, nil)
	if len(history[0].Sources) != 2 || history[0].Sources[1].RejectedCount != 2 || !history[0].Sources[1].Disabled {
		t.Fatalf("removed rejection-only source missing: %+v", history[0].Sources)
	}
	member := neutralizeChannelHealthProvenance(redactChannelHealthAdminFields(admin[0]))
	raw, err := json.Marshal(member)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"rejected_count", "rejected_top", "redundancy_degraded", "degraded_sources", "sources"} {
		if strings.Contains(string(raw), `"`+field+`"`) {
			t.Fatalf("member leaked %s: %s", field, raw)
		}
	}
	if row.RejectedCount != 0 {
		t.Fatal("admin decoration mutated snapshot")
	}
}

func TestRedundancyExcludesInventoryRemovedAndShortStreaks(t *testing.T) {
	for _, tc := range []struct {
		role     string
		disabled bool
		failures int
		fallback bool
		want     bool
	}{
		{model.AbilityRoleBackup, false, 3, false, true},
		{model.AbilityRoleBackup, false, 2, false, false},
		{model.AbilityRoleInventory, false, 4, false, false},
		{model.AbilityRoleBackup, true, 4, false, false},
		{model.AbilityRolePrimary, false, 3, true, true},
		{model.AbilityRolePrimary, false, 3, false, false},
	} {
		row := channelHealthLaneView{FallbackActive: tc.fallback, Sources: []channelHealthSourceView{{ChannelID: 1, Role: tc.role, Disabled: tc.disabled, ProbeConsecutiveFailures: tc.failures, ConsecutiveFailures: tc.failures}}}
		setChannelHealthRedundancy(&row)
		if row.RedundancyDegraded != tc.want {
			t.Errorf("case %+v: %+v", tc, row)
		}
	}
}

func TestChannelHealthAPIKeepsRejectionsOutOfMemberPayload(t *testing.T) {
	db := setupModelOpsControllerTestDB(t)
	if err := db.AutoMigrate(&model.ModelMetadata{}, &model.Model{}, &model.ModelSellPrice{}, &model.Vendor{}, &model.RouteHealthState{}, &model.RoutingDecision{}, &model.RoutingOutcome{}); err != nil {
		t.Fatal(err)
	}
	name := "test-health-api"
	channel := model.Channel{Id: 41, Name: "primary", Key: "test", Status: common.ChannelStatusEnabled, Group: model.ChannelLaneStable, Models: name}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Ability{Group: model.ChannelLaneStable, Model: name, ChannelId: 41, Enabled: true, Weight: 100, Role: model.AbilityRolePrimary}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Model{ModelName: name, Status: 1, NameRule: model.NameRuleExact}).Error; err != nil {
		t.Fatal(err)
	}
	model.RefreshPricing()
	decision := model.RoutingDecision{RequestID: "health-api-reject", RequestedModel: name, ResolvedModel: name}
	if err := db.Create(&decision).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := db.Create(&model.RoutingOutcome{RequestID: decision.RequestID, DecisionID: decision.ID, OutcomeAt: now.Add(-time.Minute), ChannelID: &channel.Id, FinalGroup: model.ChannelLaneStable, ErrorCode: "bad_request_body"}).Error; err != nil {
		t.Fatal(err)
	}
	row := channelHealthLaneView{ModelName: name, Lane: "stable", LaneSlug: model.ChannelLaneStable, Status: publicStatusOperational, Source: channelHealthSourceTraffic, RequestCount: 1, Sources: []channelHealthSourceView{{ChannelID: 41, RequestCount: 1, Role: model.AbilityRolePrimary}}, RedundancyDegraded: true, DegradedSources: []channelHealthDegradedSource{{ChannelID: 42}}}
	channelHealthCache.Lock()
	previous := channelHealthCache.items
	channelHealthCache.items = map[string]channelHealthSnapshot{"24h": {rows: []channelHealthLaneView{row}, since: now.Add(-time.Hour), updatedAt: now, windowSeconds: 86400, bucketSeconds: 3600}}
	channelHealthCache.Unlock()
	t.Cleanup(func() { channelHealthCache.Lock(); channelHealthCache.items = previous; channelHealthCache.Unlock() })
	for _, role := range []int{common.RoleRootUser, common.RoleCommonUser} {
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest("GET", "/api/channel_health", nil)
		c.Set("role", role)
		GetChannelHealth(c)
		if response.Code != 200 {
			t.Fatalf("response: %s", response.Body.String())
		}
		var envelope struct {
			Data channelHealthResponse `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		if len(envelope.Data.Rows) != 1 {
			t.Fatalf("missing visible lane: %s", response.Body.String())
		}
		if role == common.RoleRootUser {
			if envelope.Data.Rows[0].RejectedCount != 1 || envelope.Data.Rows[0].Sources[0].RejectedCount != 1 {
				t.Fatalf("admin rejections missing: %s", response.Body.String())
			}
		} else {
			for _, field := range []string{"rejected_count", "rejected_top", "redundancy_degraded", "degraded_sources"} {
				if strings.Contains(response.Body.String(), `"`+field+`"`) {
					t.Fatalf("member leaked %s", field)
				}
			}
		}
	}
}

func TestPublicModelHealthReadsTheCustomerOutcomeSnapshot(t *testing.T) {
	setupChannelHealthContextDB(t)
	rate := 0.9
	now := time.Now().UTC()
	row := channelHealthLaneView{ModelName: "context-health-model", Lane: "stable", LaneSlug: model.ChannelLaneStable, Status: publicStatusOperational, Source: channelHealthSourceTraffic, RequestCount: 10, ErrorCount: 1, SuccessRate: &rate}
	channelHealthCache.Lock()
	channelHealthCache.items["7d"] = channelHealthSnapshot{rows: []channelHealthLaneView{row}, updatedAt: now}
	channelHealthCache.Unlock()
	health := loadCatalogHealthByModel([]string{row.ModelName})[row.ModelName]
	if health.Availability == nil || *health.Availability != rate || health.Status != "available" {
		t.Fatalf("public model health did not reuse lane outcomes: %+v", health)
	}
}
