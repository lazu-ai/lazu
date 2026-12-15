package controller

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	gormsqlite "github.com/glebarez/sqlite"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/model"
	"gorm.io/gorm"
)

type channelHealthReadContextKey struct{}

// A file-backed database survives cancellation discarding a pooled SQLite
// connection. Both stores belong to this test; no external Redis/PG is read.
func setupChannelHealthContextDB(t *testing.T) *gorm.DB {
	t.Helper()
	WaitForChannelHealthRefreshes()
	core, telemetry := model.CoreDB(), model.ConfiguredTelemetryDB()
	sqlite, postgres, redis := common.UsingSQLite, common.UsingPostgreSQL, common.RedisEnabled
	db, err := gorm.Open(gormsqlite.Open(filepath.Join(t.TempDir(), "channel-health.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	model.SetCoreDB(db)
	model.SetTelemetryDB(db)
	common.UsingSQLite, common.UsingPostgreSQL, common.RedisEnabled = true, false, false
	model.EnsureColumnNamesInitialized()
	channelHealthCache.Lock()
	oldItems, oldBuilding := channelHealthCache.items, channelHealthCache.building
	channelHealthCache.items = map[string]channelHealthSnapshot{}
	channelHealthCache.building = map[string]*sync.Mutex{}
	channelHealthCache.Unlock()
	t.Cleanup(func() {
		WaitForChannelHealthRefreshes()
		model.SetCoreDB(core)
		model.SetTelemetryDB(telemetry)
		common.UsingSQLite, common.UsingPostgreSQL, common.RedisEnabled = sqlite, postgres, redis
		channelHealthCache.Lock()
		channelHealthCache.items, channelHealthCache.building = oldItems, oldBuilding
		channelHealthCache.Unlock()
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
	})
	if err := db.AutoMigrate(
		&model.Channel{}, &model.Ability{}, &model.RoutingDecision{}, &model.RoutingOutcome{},
		&model.RoutingAttemptOutcome{}, &model.ChannelProbeResult{}, &model.ChannelProbeClaim{},
		&model.ChannelProbeBudget{}, &model.RouteHealthHourly{}, &model.RouteHealthRollupState{}, &model.RouteHealthState{},
	); err != nil {
		t.Fatal(err)
	}
	channel := model.Channel{Id: 811, PublicID: "ch_health_context_fixture", Key: "synthetic-fixture", Name: "health context fixture", Models: "context-health-model", Group: model.ChannelLaneStable, Status: common.ChannelStatusEnabled}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Ability{Group: model.ChannelLaneStable, Model: "context-health-model", ChannelId: channel.Id, Enabled: true, Weight: 10}).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func observeChannelHealthReads(t *testing.T, db *gorm.DB, observe func(*gorm.DB)) func() {
	t.Helper()
	const name = "test:channel-health-caller-context"
	if err := db.Callback().Query().Before("gorm:query").Register(name, observe); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Row().Before("gorm:row").Register(name, observe); err != nil {
		t.Fatal(err)
	}
	return func() {
		_ = db.Callback().Query().Remove(name)
		_ = db.Callback().Row().Remove(name)
	}
}

func TestChannelHealthControllersCanceledBeforeRead(t *testing.T) {
	cases := []struct {
		name string
		run  func(context.Context) error
	}{
		{"candidates", func(ctx context.Context) error {
			_, err := SelectChannelProbeCandidatesContext(ctx, time.Now().UTC())
			return err
		}},
		{"sweep", func(ctx context.Context) error { _, err := RunChannelProbeSweep(ctx, time.Now().UTC()); return err }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			db := setupChannelHealthContextDB(t)
			t.Setenv("CHANNEL_PROBE_DAILY_BUDGET_USD", "8")
			reads := 0
			remove := observeChannelHealthReads(t, db, func(tx *gorm.DB) {
				if !tx.DryRun {
					reads++
				}
			})
			defer remove()
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if err := test.run(ctx); !errors.Is(err, context.Canceled) {
				t.Fatalf("pre-canceled controller must return cancellation, got %v", err)
			}
			if reads != 0 {
				t.Fatalf("pre-canceled controller dispatched %d reads", reads)
			}
		})
	}
}

func TestChannelProbeSelectionDeadlineInterruptsExecutingRead(t *testing.T) {
	db := setupChannelHealthContextDB(t)
	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), channelHealthReadContextKey{}, "selection-owned"), 25*time.Millisecond)
	defer cancel()
	intercepted := 0
	remove := observeChannelHealthReads(t, db, func(tx *gorm.DB) {
		sql := tx.Statement.SQL.String()
		if !strings.Contains(sql, "WITH events AS") || tx.DryRun {
			return
		}
		intercepted++
		deadline, bounded := tx.Statement.Context.Deadline()
		if tx.Statement.Context.Value(channelHealthReadContextKey{}) != "selection-owned" || !bounded || time.Until(deadline) > time.Second {
			tx.AddError(errors.New("channel health read lost its caller deadline"))
			return
		}
		// Execute a real expensive read inside this driver's QueryContext
		// cancellation handler. No callback sleep or artificial timeout error.
		tx.Statement.SQL.Reset()
		tx.Statement.SQL.WriteString("WITH RECURSIVE slow(n) AS (VALUES(0) UNION ALL SELECT n+1 FROM slow WHERE n<1000000000) SELECT n FROM slow ORDER BY n DESC LIMIT 1; SELECT '' AS model_name")
		tx.Statement.Vars = nil
	})
	defer remove()
	started := time.Now()
	_, err := SelectChannelProbeCandidatesContext(ctx, time.Now().UTC())
	if !errors.Is(err, context.DeadlineExceeded) || intercepted != 1 {
		t.Fatalf("executing read must be canceled once: intercepted=%d err=%v", intercepted, err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("canceled health selection kept running for %s", elapsed)
	}
}

func TestBypassRecoveryUsesFailedRouteAndIsIncidentScoped(t *testing.T) {
	db := setupChannelHealthContextDB(t)
	old, cache := common.AutomaticEnableChannelEnabled, common.MemoryCacheEnabled
	common.AutomaticEnableChannelEnabled, common.MemoryCacheEnabled = true, false
	t.Cleanup(func() { common.AutomaticEnableChannelEnabled, common.MemoryCacheEnabled = old, cache })
	t.Setenv("CHANNEL_TEST_FREQUENCY", "0")
	const id = 811
	const failed = "failed-model"
	for _, row := range []model.Ability{
		{ChannelId: id, Group: "stable", Model: failed, Role: model.AbilityRoleBackup, Enabled: true},
		{ChannelId: id, Group: "stable", Model: "parked", Role: model.AbilityRoleInventory, Enabled: true},
		{ChannelId: id, Group: "stable", Model: "off", Role: model.AbilityRoleBackup},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	disable := func() {
		if !model.UpdateChannelStatus(id, "", common.ChannelStatusAutoDisabled, "billing", model.ChannelRecovery{Model: failed, Lane: "stable", Endpoint: string(constant.EndpointTypeOpenAIResponse)}) {
			t.Fatal("disable failed")
		}
	}
	candidates := func() []ChannelProbeCandidate {
		rows, err := SelectChannelProbeCandidates(time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	disable()
	common.AutomaticEnableChannelEnabled = false
	if rows := candidates(); len(rows) != 0 {
		t.Fatalf("switch off: %+v", rows)
	}
	common.AutomaticEnableChannelEnabled = true
	rows := candidates()
	if len(rows) != 1 || rows[0].ModelName != failed || rows[0].Lane != "stable" || rows[0].recoveryID == "" || !rows[0].InRetreat {
		t.Fatalf("unexpected probes: %+v", rows)
	}
	enable := func(incident string) bool {
		return model.UpdateChannelStatus(id, "", common.ChannelStatusEnabled, "", model.ChannelRecovery{ID: incident})
	}
	incident := rows[0].recoveryID
	if err := db.AutoMigrate(&model.AdminAuditLog{}); err != nil {
		t.Fatal(err)
	}
	if enable("") {
		t.Fatal("unguarded recovery")
	}
	t.Setenv("CHANNEL_PROBE_DAILY_BUDGET_USD", "1")
	for _, ok := range []bool{false, true} {
		calls := 0
		result, err := runChannelProbeSweep(context.Background(), time.Now(), func(ctx context.Context, c ChannelProbeCandidate, cost float64) model.ChannelProbeResult {
			calls++
			if c.recoveryID != incident || c.ModelName != failed {
				t.Fatalf("wrong recovery target: %+v", c)
			}
			return model.ChannelProbeResult{ChannelId: id, Lane: c.Lane, ModelName: failed, Success: ok, ProbedAt: time.Now().Add(-2 * time.Minute), CostUSD: cost}
		})
		if err != nil || result.Probed != 1 || calls != 1 {
			t.Fatalf("sweep %+v, %v, calls %d", result, err, calls)
		}
		var count int64
		if err := db.Model(&model.AdminAuditLog{}).Where("action = ?", "system.channel.auto_enable").Count(&count).Error; err != nil || (count == 1) != ok {
			t.Fatalf("audit count %d: %v", count, err)
		}
	}
	if enable(incident) {
		t.Fatal("expected exactly one guarded recovery")
	}
	var routes []model.Ability
	if err := db.Find(&routes).Error; err != nil {
		t.Fatal(err)
	}
	for _, r := range routes {
		if r.Enabled != (r.Model == failed || r.Model == "context-health-model") {
			t.Fatalf("unexpected state: %+v", r)
		}
	}
	disable()
	if enable(incident) {
		t.Fatal("old probe reopened a newer incident")
	}
	current := candidates()[0].recoveryID
	if err := db.Model(&model.Ability{}).Where("model = ?", failed).Update("role", model.AbilityRoleInventory).Error; err != nil {
		t.Fatal(err)
	}
	if enable(current) {
		t.Fatal("route edit was ignored")
	}
	var ch model.Channel
	if err := db.First(&ch, id).Error; err != nil || ch.Status != common.ChannelStatusAutoDisabled {
		t.Fatal("channel update did not roll back", err)
	}
	if err := db.Model(&ch).Update("status", common.ChannelStatusManuallyDisabled).Error; err != nil {
		t.Fatal(err)
	}
	if enable(current) || len(candidates()) != 0 {
		t.Fatal("manual disable overridden")
	}
}
