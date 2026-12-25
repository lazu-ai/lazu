package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	gormsqlite "github.com/glebarez/sqlite"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/model"
	"gorm.io/gorm"
)

func hasRoute(routes []gin.RouteInfo, method string, path string) bool {
	for _, route := range routes {
		if route.Method == method && route.Path == path {
			return true
		}
	}
	return false
}

func setupModelCatalogRouteTestDB(t *testing.T) func() {
	t.Helper()
	drainRelayDiagnosticFixture(t)

	previousDB := model.CoreDB()
	previousRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false

	db, err := gorm.Open(gormsqlite.Open("file:"+common.GenerateRequestID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	// Shared-cache SQLite reports table-lock deadlocks (SQLITE_LOCKED) at
	// once instead of waiting. The global relay-diagnostics workers update
	// logs while the next request flushes its consume log, so one pooled
	// connection serializes those writers the way a busy timeout would.
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("failed to get sqlite handle: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	model.SetCoreDB(db)
	model.EnsureColumnNamesInitialized()

	if err := db.AutoMigrate(
		&model.Project{}, &model.ProjectMember{}, &model.ProjectRemoval{}, &model.ProjectRemovalKey{},
		&model.SpendBudget{}, &model.SpendBudgetCharge{}, &model.ProjectSpend{}, &model.SpendBudgetAlert{}, &model.SpendBudgetReservation{},
		&model.User{},
		&model.Token{},
		&model.Channel{},
		&model.Ability{},
		&model.Model{},
		&model.ModelMetadata{},
		&model.ModelSellPrice{},
		&model.MediaJob{},
		&model.EphemeralCredential{},
		&model.EphemeralCredentialAudit{},
		&model.Vendor{},
	); err != nil {
		t.Fatalf("failed to migrate test tables: %v", err)
	}

	return func() {
		drainRelayDiagnosticFixture(t)
		_ = sqlDB.Close()
		common.RedisEnabled = previousRedisEnabled
		model.SetCoreDB(previousDB)
		if previousDB != nil {
			model.RefreshPricing()
		}
	}
}

func TestSetApiRouter_RegistersCriticalRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()

	SetApiRouter(engine)
	routes := engine.Routes()

	criticalRoutes := []struct {
		method string
		path   string
	}{
		{method: "GET", path: "/api/public/status"},
		{method: "POST", path: "/api/stripe/webhook"},
		{method: "POST", path: "/api/telegram/webhook"},
		{method: "POST", path: "/api/user/stripe/pay"},
		{method: "GET", path: "/api/user/self"},
		{method: "GET", path: "/api/models/catalog"},
		{method: "GET", path: "/api/user/models/fingerprints"},
		{method: "POST", path: "/api/files"},
		{method: "GET", path: "/api/usage/summary"},
		{method: "GET", path: "/api/usage/requests/:request_id"},
		{method: "GET", path: "/api/status"},
		{method: "GET", path: "/api/auth/oauth/:provider/login"},
		{method: "GET", path: "/api/auth/oauth/:provider/callback"},
		{method: "GET", path: "/api/auth/google/one-tap"},
		{method: "POST", path: "/api/auth/google/one-tap"},
		{method: "POST", path: "/api/user/reset/v2"},
		{method: "POST", path: "/api/user/email/bind"},
	}

	for _, item := range criticalRoutes {
		if !hasRoute(routes, item.method, item.path) {
			t.Fatalf("missing route %s %s", item.method, item.path)
		}
	}

}

func TestUserModelFingerprintsRequireSession(t *testing.T) {
	engine := gin.New()
	engine.Use(sessions.Sessions("test-session", cookie.NewStore([]byte("test-secret"))))
	SetApiRouter(engine)
	for _, path := range []string{"/api/user/models/catalog", "/api/user/models/fingerprints"} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
}

func TestSetApiRouter_ModelCatalogAcceptsBearerAPIKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cleanup := setupModelCatalogRouteTestDB(t)
	defer cleanup()

	user := &model.User{
		Id:          2001,
		Username:    "catalog_tester",
		Password:    "password123",
		DisplayName: "catalog_tester",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
	}
	if err := model.CoreDB().Create(user).Error; err != nil {
		t.Fatalf("failed to insert user: %v", err)
	}

	token := &model.Token{
		Id:                 3001,
		UserId:             user.Id,
		Key:                "catalogtoken",
		Status:             common.TokenStatusEnabled,
		ExpiredTime:        -1,
		RemainQuota:        100,
		ModelLimitsEnabled: true,
		ModelLimits:        "catalog-gpt",
	}
	if err := token.Insert(); err != nil {
		t.Fatalf("failed to insert token: %v", err)
	}

	channel := &model.Channel{
		Id:     4001,
		Type:   constant.ChannelTypeOpenAI,
		Key:    "upstream-key",
		Status: common.ChannelStatusEnabled,
		Name:   "catalog-channel",
		Models: "catalog-gpt",
		Group:  model.ChannelLaneStable,
	}
	if err := model.CoreDB().Create(channel).Error; err != nil {
		t.Fatalf("failed to insert channel: %v", err)
	}

	ability := &model.Ability{
		Group:     model.ChannelLaneStable,
		Model:     "catalog-gpt",
		ChannelId: channel.Id,
		Enabled:   true, Weight: 10,
	}
	if err := model.CoreDB().Create(ability).Error; err != nil {
		t.Fatalf("failed to insert ability: %v", err)
	}
	if err := (&model.Model{
		ModelName:       "catalog-gpt",
		Status:          1,
		LifecycleStatus: model.ModelLifecycleActive,
	}).Insert(); err != nil {
		t.Fatalf("failed to insert model metadata: %v", err)
	}

	model.RefreshPricing()

	engine := gin.New()
	SetApiRouter(engine)

	req := httptest.NewRequest(http.MethodGet, "/api/models/catalog", nil)
	req.Header.Set("Authorization", "Bearer sk-catalogtoken")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d, body=%s", w.Code, w.Body.String())
	}

	var payload struct {
		Object string `json:"object"`
		Data   []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if payload.Object != "list" {
		t.Fatalf("expected object=list, got %q", payload.Object)
	}
	if len(payload.Data) != 1 || payload.Data[0].ID != "catalog-gpt" {
		t.Fatalf("expected catalog to contain catalog-gpt only, got %+v", payload.Data)
	}
}

func TestSetApiRouter_UserModelCatalogUsesPublishedLanesForSessionTiers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cleanup := setupModelCatalogRouteTestDB(t)
	defer cleanup()

	channels := []model.Channel{
		{
			Id:     4201,
			Type:   constant.ChannelTypeOpenAI,
			Key:    "session-stable-upstream",
			Status: common.ChannelStatusEnabled,
			Name:   "session-stable-channel",
			Models: "session-stable,session-shared",
			Group:  model.ChannelLaneStable,
		},
		{
			Id:     4202,
			Type:   constant.ChannelTypeOpenAI,
			Key:    "session-agent-upstream",
			Status: common.ChannelStatusEnabled,
			Name:   "session-agent-lane-channel",
			Models: "session-agent,session-shared",
			Group:  model.ChannelLaneAgent,
		},
	}
	if err := model.CoreDB().Create(&channels).Error; err != nil {
		t.Fatalf("failed to insert channels: %v", err)
	}

	abilities := []model.Ability{
		{Group: model.ChannelLaneStable, Model: "session-stable", ChannelId: 4201, Enabled: true, Weight: 10},
		{Group: model.ChannelLaneStable, Model: "session-shared", ChannelId: 4201, Enabled: true, Weight: 10},
		{Group: model.ChannelLaneAgent, Model: "session-agent", ChannelId: 4202, Enabled: true, Weight: 10},
		{Group: model.ChannelLaneAgent, Model: "session-shared", ChannelId: 4202, Enabled: true, Weight: 10},
	}
	if err := model.CoreDB().Create(&abilities).Error; err != nil {
		t.Fatalf("failed to insert abilities: %v", err)
	}

	models := []model.Model{
		{ModelName: "session-stable", Status: 1, LifecycleStatus: model.ModelLifecycleActive},
		{ModelName: "session-agent", Status: 1, LifecycleStatus: model.ModelLifecycleActive},
		{ModelName: "session-shared", Status: 1, LifecycleStatus: model.ModelLifecycleActive},
	}
	if err := model.CoreDB().Create(&models).Error; err != nil {
		t.Fatalf("failed to insert model metadata: %v", err)
	}
	model.RefreshPricing()

	for i, tier := range []string{"default", "Tier0"} {
		t.Run(tier, func(t *testing.T) {
			user := &model.User{
				Id:          2201 + i,
				Username:    "session_catalog_" + tier,
				Password:    "password123",
				DisplayName: "session catalog " + tier,
				Role:        common.RoleCommonUser,
				Status:      common.UserStatusEnabled,
			}
			if err := model.CoreDB().Create(user).Error; err != nil {
				t.Fatalf("failed to insert user: %v", err)
			}

			engine := gin.New()
			engine.Use(sessions.Sessions("test-session", cookie.NewStore([]byte("test-secret"))))
			engine.Use(func(c *gin.Context) {
				session := sessions.Default(c)
				session.Set("username", user.Username)
				session.Set("role", user.Role)
				session.Set("id", user.Id)
				session.Set("status", user.Status)
				session.Set("session_version", user.SessionVersion)
				c.Next()
			})
			SetApiRouter(engine)

			req := httptest.NewRequest(http.MethodGet, "/api/user/models/catalog", nil)
			req.Header.Set("X-Lazu-User", user.PublicID)
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("expected status 200, got %d, body=%s", w.Code, w.Body.String())
			}

			var payload struct {
				Object string `json:"object"`
				Data   []struct {
					ID         string `json:"id"`
					Accessible *bool  `json:"accessible"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
				t.Fatalf("failed to decode response: %v", err)
			}
			if payload.Object != "list" {
				t.Fatalf("expected object=list, got %q", payload.Object)
			}

			got := make([]string, 0, len(payload.Data))
			for _, item := range payload.Data {
				got = append(got, item.ID)
				if item.Accessible == nil || !*item.Accessible {
					t.Fatalf("expected %s to be accessible, got %+v", item.ID, item.Accessible)
				}
			}
			want := []string{"session-agent", "session-shared", "session-stable"}
			if len(got) != len(want) {
				t.Fatalf("expected session catalog %v, got %v", want, got)
			}
			for index := range want {
				if got[index] != want[index] {
					t.Fatalf("expected session catalog %v, got %v", want, got)
				}
			}
		})
	}
}

func TestSetApiRouter_ModelCatalogFiltersUnavailableAndVendorLimitedModels(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cleanup := setupModelCatalogRouteTestDB(t)
	defer cleanup()

	user := &model.User{
		Id:          2101,
		Username:    "catalog_filter_tester",
		Password:    "password123",
		DisplayName: "catalog_filter_tester",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
	}
	if err := model.CoreDB().Create(user).Error; err != nil {
		t.Fatalf("failed to insert user: %v", err)
	}

	token := &model.Token{
		Id:                  3101,
		UserId:              user.Id,
		Key:                 "catalogfiltertoken",
		Status:              common.TokenStatusEnabled,
		ExpiredTime:         -1,
		RemainQuota:         100,
		ModelLimitsEnabled:  true,
		ModelLimits:         "allowed-model,blocked-vendor-model,stale-model",
		VendorLimitsEnabled: true,
		VendorLimits:        model.IntSlice{202},
	}
	if err := token.Insert(); err != nil {
		t.Fatalf("failed to insert token: %v", err)
	}

	vendors := []*model.Vendor{
		{Id: 201, Name: "Allowed Vendor", Status: 1},
		{Id: 202, Name: "Blocked Vendor", Status: 1},
	}
	for _, vendor := range vendors {
		if err := vendor.Insert(); err != nil {
			t.Fatalf("failed to insert vendor: %v", err)
		}
	}

	models := []*model.Model{
		{Id: 5101, ModelName: "allowed-model", VendorID: 201, Status: 1},
		{Id: 5102, ModelName: "blocked-vendor-model", VendorID: 202, Status: 1},
		{Id: 5103, ModelName: "stale-model", VendorID: 201, Status: 1},
	}
	for _, meta := range models {
		if err := meta.Insert(); err != nil {
			t.Fatalf("failed to insert model metadata: %v", err)
		}
	}

	channels := []*model.Channel{
		{
			Id:     4101,
			Type:   constant.ChannelTypeOpenAI,
			Key:    "upstream-key-a",
			Status: common.ChannelStatusEnabled,
			Name:   "allowed-channel",
			Models: "allowed-model",
			Group:  model.ChannelLaneStable,
		},
		{
			Id:     4102,
			Type:   constant.ChannelTypeOpenAI,
			Key:    "upstream-key-b",
			Status: common.ChannelStatusEnabled,
			Name:   "blocked-channel",
			Models: "blocked-vendor-model",
			Group:  model.ChannelLaneStable,
		},
	}
	for _, channel := range channels {
		if err := model.CoreDB().Create(channel).Error; err != nil {
			t.Fatalf("failed to insert channel: %v", err)
		}
	}

	abilities := []*model.Ability{
		{Group: model.ChannelLaneStable, Model: "allowed-model", ChannelId: 4101, Enabled: true, Weight: 10},
		{Group: model.ChannelLaneStable, Model: "blocked-vendor-model", ChannelId: 4102, Enabled: true, Weight: 10},
	}
	for _, ability := range abilities {
		if err := model.CoreDB().Create(ability).Error; err != nil {
			t.Fatalf("failed to insert ability: %v", err)
		}
	}

	model.RefreshPricing()

	engine := gin.New()
	SetApiRouter(engine)

	req := httptest.NewRequest(http.MethodGet, "/api/models/catalog", nil)
	req.Header.Set("Authorization", "Bearer sk-catalogfiltertoken")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d, body=%s", w.Code, w.Body.String())
	}

	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if len(payload.Data) != 1 {
		t.Fatalf("expected only one visible model after filtering, got %+v", payload.Data)
	}
	if payload.Data[0].ID != "allowed-model" {
		t.Fatalf("expected catalog to contain allowed-model only, got %+v", payload.Data)
	}
}

func TestSetApiRouter_ModelCatalogExcludesAgentLaneWithoutVendorGroups(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cleanup := setupModelCatalogRouteTestDB(t)
	defer cleanup()

	user := &model.User{
		Id:          2401,
		Username:    "catalog_vendor_override_tester",
		Password:    "password123",
		DisplayName: "catalog_vendor_override_tester",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
	}
	if err := model.CoreDB().Create(user).Error; err != nil {
		t.Fatalf("failed to insert user: %v", err)
	}

	token := &model.Token{
		Id:          3401,
		UserId:      user.Id,
		Key:         "catalogvendoroverride",
		Status:      common.TokenStatusEnabled,
		ExpiredTime: -1,
		RemainQuota: 100,
	}
	if err := token.Insert(); err != nil {
		t.Fatalf("failed to insert token: %v", err)
	}

	vendors := []*model.Vendor{
		{Id: 500, Name: "Base Vendor", Status: 1},
		{Id: 501, Name: "Override Vendor", Status: 1},
	}
	for _, vendor := range vendors {
		if err := vendor.Insert(); err != nil {
			t.Fatalf("failed to insert vendor: %v", err)
		}
	}

	models := []*model.Model{
		{Id: 5201, ModelName: "base-model", VendorID: 500, Status: 1},
		{Id: 5202, ModelName: "vendor-override-model", VendorID: 501, Status: 1},
	}
	for _, meta := range models {
		if err := meta.Insert(); err != nil {
			t.Fatalf("failed to insert model metadata: %v", err)
		}
	}

	channels := []*model.Channel{
		{
			Id:     4401,
			Type:   constant.ChannelTypeOpenAI,
			Key:    "upstream-key-base",
			Status: common.ChannelStatusEnabled,
			Name:   "base-channel",
			Models: "base-model",
			Group:  model.ChannelLaneStable,
		},
		{
			Id:     4402,
			Type:   constant.ChannelTypeOpenAI,
			Key:    "upstream-key-override",
			Status: common.ChannelStatusEnabled,
			Name:   "vendor-channel",
			Models: "vendor-override-model",
			Group:  model.ChannelLaneAgent,
		},
	}
	for _, channel := range channels {
		if err := model.CoreDB().Create(channel).Error; err != nil {
			t.Fatalf("failed to insert channel: %v", err)
		}
	}

	abilities := []*model.Ability{
		{Group: model.ChannelLaneStable, Model: "base-model", ChannelId: 4401, Enabled: true, Weight: 10},
		{Group: model.ChannelLaneAgent, Model: "vendor-override-model", ChannelId: 4402, Enabled: true, Weight: 10},
	}
	for _, ability := range abilities {
		if err := model.CoreDB().Create(ability).Error; err != nil {
			t.Fatalf("failed to insert ability: %v", err)
		}
	}

	model.RefreshPricing()

	engine := gin.New()
	SetApiRouter(engine)

	req := httptest.NewRequest(http.MethodGet, "/api/models/catalog", nil)
	req.Header.Set("Authorization", "Bearer sk-catalogvendoroverride")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d, body=%s", w.Code, w.Body.String())
	}

	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if len(payload.Data) != 1 {
		t.Fatalf("expected only stable-lane model, got %+v", payload.Data)
	}
	if payload.Data[0].ID != "base-model" {
		t.Fatalf("expected catalog to exclude agent-lane model without vendor group, got %+v", payload.Data)
	}
}

func TestRouterDatabaseFixturesAreIsolated(t *testing.T) {
	cleanupFirst := setupModelCatalogRouteTestDB(t)
	defer cleanupFirst()
	if err := model.CoreDB().Create(&model.User{Id: 991, Username: "first-fixture"}).Error; err != nil {
		t.Fatal(err)
	}
	cleanupSecond := setupModelCatalogRouteTestDB(t)
	defer cleanupSecond()
	var count int64
	if err := model.CoreDB().Model(&model.User{}).Where("id = ?", 991).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("router fixture reused another test's live database")
	}
}

func TestPasswordRegistrationRouteIsAbsent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetApiRouter(engine)
	if hasRoute(engine.Routes(), http.MethodPost, "/api/user/register") {
		t.Fatal("password registration must not be exposed")
	}
	for _, path := range []string{"/api/auth/email/start", "/api/auth/email/verify", "/api/user/login"} {
		if !hasRoute(engine.Routes(), http.MethodPost, path) {
			t.Fatalf("missing retained authentication route %s", path)
		}
	}
}

func TestRemovedAccountRoutesHaveNoCompatibilityHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetApiRouter(engine)
	for _, route := range []struct{ method, path string }{
		{"GET", "/api/verification"}, {"GET", "/api/user/email/bind"},
		{"POST", "/api/user/reset"}, {"GET", "/api/log/token"},
		{"POST", "/api/user/self/stripe/pay"}, {"POST", "/api/user/stripe/amount"},
		{"GET", "/api/user/used-models"}, {"GET", "/api/user/models/classified"},
	} {
		if hasRoute(engine.Routes(), route.method, route.path) {
			t.Errorf("retired route still registered: %s %s", route.method, route.path)
		}
	}
	for _, path := range []string{"/api/user/email/bind/start", "/api/user/email/bind", "/api/user/reset/v2"} {
		if !hasRoute(engine.Routes(), "POST", path) {
			t.Errorf("missing replacement: %s", path)
		}
	}
}

func TestModelOpsQuotaRoutesRequireRootAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(sessions.Sessions("quota_fixture_session", cookie.NewStore([]byte("quota-fixture-secret"))))
	SetApiRouter(engine)
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/log/capture/req_lazu_sample"},
		{http.MethodPost, "/api/log/capture/req_lazu_sample/export/0"},
		{http.MethodDelete, "/api/log/capture/req_lazu_sample"},
		{http.MethodGet, "/api/model_ops/sources/1/quota_monitor?range=1h"},
		{http.MethodPost, "/api/model_ops/sources/test_quota_status"},
	} {
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, httptest.NewRequest(route.method, route.path, nil))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s returned %d: %s", route.path, response.Code, response.Body.String())
		}
	}
}

func TestAgentSessionFacetRouteAuthAndScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Cleanup(setupModelCatalogRouteTestDB(t))
	db := model.CoreDB()
	old := model.ConfiguredTelemetryDB()
	model.SetTelemetryDB(db)
	t.Cleanup(func() { model.SetTelemetryDB(old) })
	if err := db.AutoMigrate(&model.AgentSession{}); err != nil {
		t.Fatal(err)
	}
	users := []model.User{
		{Id: 31, Username: "viewer", Role: common.RoleCommonUser, Status: common.UserStatusEnabled},
		{Id: 32, Username: "operator", Role: common.RoleRootUser, Status: common.UserStatusEnabled},
	}
	if err := db.Create(&users).Error; err != nil {
		t.Fatal(err)
	}
	rows := []model.AgentSession{
		{UserID: 31, SessionID: "match-a", TokenName: "dev", StartedAt: 100, LastAt: 110},
		{UserID: 32, SessionID: "match-b", TokenName: "other", Client: "codex", StartedAt: 100, LastAt: 110},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}

	engine := gin.New()
	engine.Use(sessions.Sessions("session-facets", cookie.NewStore([]byte("test-secret"))))
	var viewer *model.User
	engine.Use(func(c *gin.Context) {
		if viewer != nil {
			session := sessions.Default(c)
			session.Set("username", viewer.Username)
			session.Set("role", viewer.Role)
			session.Set("id", viewer.Id)
			session.Set("status", viewer.Status)
			session.Set("session_version", viewer.SessionVersion)
		}
		c.Next()
	})
	SetApiRouter(engine)
	const root = "/api/log/sessions/facets"
	const self = "/api/log/self/sessions/facets"
	request := func(path string, user *model.User, status int) model.AgentSessionFacets {
		t.Helper()
		viewer = user
		req := httptest.NewRequest(http.MethodGet, path+"?user_id=32&start_timestamp=100&end_timestamp=120&keyword=match", nil)
		if user != nil {
			req.Header.Set("X-Lazu-User", user.PublicID)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s: got %d, want %d: %s", path, w.Code, status, w.Body)
		}
		var payload struct {
			Data model.AgentSessionFacets `json:"data"`
		}
		if status == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
		}
		return payload.Data
	}
	request(root, nil, http.StatusUnauthorized)
	request(self, nil, http.StatusUnauthorized)
	request(root, &users[0], http.StatusForbidden)
	got := request(self, &users[0], http.StatusOK)
	if got.Users.Total != 1 || got.Users.Items == nil || len(got.Users.Items) != 0 ||
		got.Clients.Total != 1 || len(got.Clients.Items) != 1 || got.Clients.Items[0].Name != "" ||
		got.Keys.Total != 1 || len(got.Keys.Items) != 1 || got.Keys.Items[0].Name != "dev" || got.Results.OK != 1 {
		t.Fatalf("self scope should ignore user_id: %+v", got)
	}
	got = request(root, &users[1], http.StatusOK)
	if got.Users.Total != 2 || len(got.Users.Items) != 2 || got.Users.Items[0].ID != 31 ||
		got.Clients.Total != 1 || len(got.Clients.Items) != 1 || got.Clients.Items[0].Name != "codex" ||
		len(got.Keys.Items) != 1 || got.Keys.Items[0].Name != "other" || got.Results.OK != 1 {
		t.Fatalf("root filter should affect all but the users menu: %+v", got)
	}
}
