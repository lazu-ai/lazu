package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/setting"
	"gorm.io/gorm"
)

func TestDispatchAdminValidationPreviewAndRollback(t *testing.T) {
	db := setupModelOpsControllerTestDB(t)
	before := common.OptionMap
	common.OptionMap = make(map[string]string)
	defer func() { common.OptionMap = before }()
	original := "https://primary.example.com"
	other := "https://backup.example.com"
	for i, base := range []*string{&original, &other} {
		row := model.Channel{Id: 86001 + i, PublicID: fmt.Sprintf("test-chan-%d", i), Name: "s", Key: "secret-test-value", Group: "stable", BaseURL: base, Status: common.ChannelStatusEnabled}
		if i == 0 {
			row.SetSetting(dto.ChannelSettings{SharedLimitGroup: "alpha"})
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.Ability{ChannelId: row.Id, Group: "stable", Model: "test-chat", Role: "primary", Weight: 3, Enabled: true}).Error; err != nil {
			t.Fatal(err)
		}
	}
	send := func(method, body string, handler gin.HandlerFunc, want int) string {
		t.Helper()
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(method, "/api/model_ops/dispatch", strings.NewReader(body))
		handler(c)
		value := recorder.Body.String()
		if strings.Contains(value, "secret-test-value") || strings.Contains(value, original) || recorder.Code != want {
			t.Fatalf("got %d %s", recorder.Code, value)
		}
		return value
	}
	rev := int64(1)
	if previous := setting.CurrentDispatch(); previous != nil {
		rev = previous.Revision + 1
		if err := db.Create(&model.Option{Key: setting.DispatchOption, Value: fmt.Sprintf(`{"revision":%d}`, rev-1)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	body := fmt.Sprintf(`{"revision":%d,"pools":[{"name":"alpha","channels":["test-chan-0"],"max_in_flight":4}],"policies":[{"name":"local","preferred":["alpha"],"backups":["test-chan-1"]}],"bindings":[{"lane":"stable","model":"test-chat","policy":"local","mode":"active","percent":100}]}`, rev)
	result := send(http.MethodPost, body, SaveChannelDispatch, 200)
	if !strings.Contains(result, `"backups":["test-chan-1"]`) {
		t.Fatal(result)
	}
	direct := strings.Replace(body, `"preferred":["alpha"]`, `"preferred":[]`, 1)
	if result = send(http.MethodPost, direct, SaveChannelDispatch, 200); !strings.Contains(result, `"preferred":[]`) || !strings.Contains(result, `"backups":["test-chan-1"]`) {
		t.Fatal(result)
	}
	alias := "https://BACKUP.example.com.:443/another/path"
	duplicate := model.Channel{Id: 86003, PublicID: "test-chan-2", Name: "second", Key: "fixture", Group: "stable", BaseURL: &alias, Status: common.ChannelStatusEnabled}
	duplicate.SetSetting(dto.ChannelSettings{SharedLimitGroup: "beta"})
	if err := db.Create(&duplicate).Error; err != nil {
		t.Fatal(err)
	}
	send(http.MethodPost, strings.Replace(body, `"backups":["test-chan-1"]`, `"backups":["test-chan-1","test-chan-2"]`, 1), SaveChannelDispatch, 400)
	send(http.MethodPut, strings.Replace(body, "test-chat", "no-supply", 1), SaveChannelDispatch, 400)
	send(http.MethodPut, strings.Replace(body, "test-chan-0", "test-chan-1", 1), SaveChannelDispatch, 400)
	send(http.MethodPut, body, SaveChannelDispatch, 200)
	send(http.MethodPut, body, SaveChannelDispatch, 400)
	if setting.CurrentDispatch().Revision != rev {
		t.Fatal("not activated")
	}
	send(http.MethodPut, fmt.Sprintf(`{"revision":%d,"pools":[],"bindings":[],"policies":[]}`, rev+1), SaveChannelDispatch, 200)
	if got := send(http.MethodGet, "", GetChannelDispatch, 200); !strings.Contains(got, `"test-chan-1"`) {
		t.Fatal("missing previous revision", got)
	}
	if got := send(http.MethodGet, "", GetOptions, 200); strings.Contains(got, "ChannelDispatch") {
		t.Fatal("routing state leaked")
	}
	var count int64
	db.Model(&model.AdminAuditLog{}).Count(&count)
	if count != 2 {
		t.Fatal("audit writes", count)
	}
}

func TestDispatchPreviewConstantQueries(t *testing.T) {
	for _, dialect := range []string{"sqlite", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db, _ := projectTokenBatchFixture(t, dialect)
			if err := db.AutoMigrate(&model.Channel{}, &model.Ability{}); err != nil {
				t.Fatal(err)
			}
			config := setting.DispatchConfig{Revision: 1, Pools: []setting.DispatchPool{{Name: "test", MaxInFlight: 4}}, Policies: []setting.DispatchPolicy{{Name: "p", Preferred: []string{"test"}}}}
			var abilities []model.Ability
			for i := 1; i <= 8; i++ {
				ch := model.Channel{Id: i, PublicID: fmt.Sprintf("test-channel-%d", i), Status: common.ChannelStatusEnabled, Group: "stable", Name: "test", Key: "test"}
				ch.SetSetting(dto.ChannelSettings{SharedLimitGroup: "test"})
				if err := db.Create(&ch).Error; err != nil {
					t.Fatal(err)
				}
				config.Pools[0].Channels = append(config.Pools[0].Channels, ch.PublicID)
				for j := 0; j < 128; j++ {
					name := fmt.Sprintf("model-%d", j)
					if i == 1 {
						config.Bindings = append(config.Bindings, setting.DispatchBinding{Lane: "stable", Model: name, Mode: "shadow", Policy: "p"})
					}
					r := model.Ability{ChannelId: i, Model: name, Group: "stable", Enabled: true, Weight: 10, Role: model.AbilityRolePrimary}
					if i == 8 {
						r.Role = model.AbilityRoleInventory
					}
					if j%2 == 0 && i == 7 {
						r.Enabled = false
					}
					abilities = append(abilities, r)
				}
			}
			if err := db.CreateInBatches(&abilities, 128).Error; err != nil {
				t.Fatal(err)
			}
			queries := 0
			if err := db.Callback().Query().After("gorm:query").Register("test:dispatch_budget", func(tx *gorm.DB) { queries++ }); err != nil {
				t.Fatal(err)
			}
			for _, size := range []int{1, 128} {
				cfg := config
				cfg.Bindings = cfg.Bindings[:size]
				raw, _ := json.Marshal(cfg)
				parsed, err := setting.ParseDispatchConfig(string(raw))
				if err != nil {
					t.Fatal(err)
				}
				queries = 0
				routes, err := dispatchPreviewFor(db, parsed)
				if err != nil || len(routes) != size || queries != 2 {
					t.Fatalf("queries=%d count=%d err=%v", queries, len(routes), err)
				}
				for i, row := range routes {
					if len(row.Preferred) != 6+i%2 || len(row.Inactive) != 2-i%2 || row.Reasons["test-channel-8"] != "unavailable" {
						t.Fatalf("row %d scope drift: %+v", i, row)
					}
				}
			}
		})
	}
}
