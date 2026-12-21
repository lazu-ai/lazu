package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	lmfpd "github.com/Ikaleio/dubias/sdk/go"
	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/publicsite"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/setting/email_setting"
	"gorm.io/gorm"
)

func TestFingerprintWeeklyCadence(t *testing.T) {
	useTestSourceChecks(t)
	common.AppConfig.SourceChecks.FingerprintEveryHours = 168
	at := time.Now().UTC()
	r := model.FingerprintRoute{CheckedAt: &at}
	if fingerprintDue(r, at.Add(168*time.Hour-time.Second)) || !fingerprintDue(r, at.Add(168*time.Hour)) {
		t.Fatal("weekly boundary")
	}
}

func TestFingerprintReferenceID(t *testing.T) {
	b := fingerprintBank{ids: map[string]bool{"claude-opus-5.5": true, "gpt-6.2-sol": true, "qwen3.8-max-0902": true, "claude-haiku-4.5": true}}
	shape := regexp.MustCompile(`^[a-z0-9]+([.-][a-z0-9]+)+$`)
	for name, id := range fingerprintAliases {
		if !shape.MatchString(id) || !b.ids[id] {
			t.Errorf("%s -> %q", name, id)
		}
	}
	for name, want := range map[string]string{"claude-opus-5-5": "claude-opus-5.5", "gpt-6.2-sol": "gpt-6.2-sol", "qwen3.8-max": "qwen3.8-max-0902", "claude-opus-5-6": "", "gpt-6-2-sol": "", "unknown": ""} {
		if id, ok := b.fingerprintReferenceID(name); id != want || ok != (want != "") {
			t.Errorf("%s -> %s,%v", name, id, ok)
		}
	}
	b.ids["claude-opus-5-5"] = true
	if id, _ := b.fingerprintReferenceID("claude-opus-5-5"); id != "claude-opus-5-5" {
		t.Fatal("exact match must win")
	}
	delete(b.ids, "qwen3.8-max-0902")
	if _, ok := b.fingerprintReferenceID("qwen3.8-max"); ok {
		t.Fatal("alias target absent")
	}
}

func TestFingerprintVerdict(t *testing.T) {
	scored := func(id string, p float64) *lmfpd.Analysis {
		q := .25
		return &lmfpd.Analysis{Decision: "scored", UsedOutputs: 3, Results: []lmfpd.AnalysisResult{{Model: id, Probability: &p}, {Model: "second", Probability: &q}}}
	}
	match, other := scored("claim", .75), scored("other", .75)
	short := scored("claim", .75)
	short.UsedOutputs = 2
	for _, tc := range []struct {
		a, b          *lmfpd.Analysis
		state, reason string
		confirm       bool
	}{
		{nil, nil, "inconclusive", "few_answers", false},
		{short, nil, "inconclusive", "few_answers", false},
		{&lmfpd.Analysis{Decision: "not_model", UsedOutputs: 3}, nil, "inconclusive", "few_answers", false},
		{match, nil, "consistent", "", false},
		{scored("claim", .375), nil, "consistent", "", false},
		{scored("claim", .34), nil, "inconclusive", "close_margin", false},
		{other, nil, "inconclusive", "unconfirmed", true},
		{other, short, "inconclusive", "unconfirmed", false},
		{other, other, "inconsistent", "", false},
		{other, scored("third", .4), "inconsistent", "", false},
		{other, match, "inconclusive", "unconfirmed", false},
	} {
		if state, reason, confirm := fingerprintVerdict("claim", tc.a, tc.b, .125); state != tc.state || reason != tc.reason || confirm != tc.confirm {
			t.Errorf("got %s/%q/%v want %s/%q/%v", state, reason, confirm, tc.state, tc.reason, tc.confirm)
		}
	}
}

func TestFingerprintLane(t *testing.T) {
	a := time.Date(2026, 12, 18, 1, 0, 0, 0, time.UTC)
	b := a.Add(time.Hour)
	good := model.FingerprintRoute{State: "consistent", CheckedAt: &a}
	newer := model.FingerprintRoute{State: "consistent", CheckedAt: &b}
	bad := model.FingerprintRoute{State: "inconsistent", CheckedAt: &a, ClosestID: "old"}
	worst := model.FingerprintRoute{State: "inconsistent", CheckedAt: &b, ClosestID: "new"}
	empty := model.FingerprintRoute{}
	unclear := model.FingerprintRoute{State: "inconclusive", CheckedAt: &b}
	if state, closest, at := fingerprintLane([]model.FingerprintRoute{bad}, ""); state != "uncovered" || closest != "" || !at.IsZero() {
		t.Fatalf("uncovered: %q %q %v", state, closest, at)
	}
	for _, tc := range []struct {
		x, y           model.FingerprintRoute
		state, closest string
		date           time.Time
	}{
		{good, newer, "consistent", "claim", a},
		{good, empty, "pending", "", a},
		{empty, bad, "inconsistent", "old", a},
		{worst, bad, "inconsistent", "new", b},
		{empty, empty, "pending", "", time.Time{}},
		{good, unclear, "inconclusive", "", b},
		{unclear, empty, "pending", "", b},
		{unclear, bad, "inconsistent", "old", a},
	} {
		if s, c, d := fingerprintLane([]model.FingerprintRoute{tc.x, tc.y}, "claim"); s != tc.state || c != tc.closest || !d.Equal(tc.date) {
			t.Fatalf("%s %s %s", s, c, d)
		}
	}
}

func TestFingerprintDailyBudget(t *testing.T) {
	useTestSourceChecks(t)
	t.Setenv("CHANNEL_PROBE_DAILY_BUDGET_USD", "8")
	common.AppConfig.SourceChecks.FingerprintDailyBudgetUSD = nil
	if fingerprintDailyBudgetUSD() != 8 {
		t.Fatal("missing fallback")
	}
	for _, limit := range []float64{15, 0} {
		common.AppConfig.SourceChecks.FingerprintDailyBudgetUSD = &limit
		if fingerprintDailyBudgetUSD() != limit || channelProbeDailyBudgetUSD() != 8 {
			t.Fatal("limits not independent")
		}
	}
}

func setupFingerprintTest(t *testing.T, dir, base string) (*gorm.DB, model.RouteObservationCell) {
	t.Helper()
	useTestSourceChecks(t)
	t.Setenv("CHANNEL_PROBE_DAILY_BUDGET_USD", "10")
	common.AppConfig.SourceChecks = common.SourceChecksConfig{FingerprintBankDir: dir, FingerprintEveryHours: 24, FingerprintMaxPerSweep: 6, FingerprintMaxOutputTokens: 6000, FingerprintMinMargin: .1}
	service.InitTokenEncoders()
	db := setupMediaJobControllerTestDB(t)
	if err := db.AutoMigrate(&model.RouteFingerprintCheck{}, &model.FingerprintBudget{}, &model.ChannelProbeBudget{}, &model.ChannelProbeClaim{}); err != nil {
		t.Fatal(err)
	}
	cell := seedObservationUpstreamRoute(t, db, base)
	if err := db.Model(&model.Ability{}).Where("channel_id=?", cell.ChannelId).Update("role", model.AbilityRoleBackup).Error; err != nil {
		t.Fatal(err)
	}
	return db, cell
}

func fingerprintHTTP(t *testing.T, handler gin.HandlerFunc, status int) string {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Set("role", common.RoleRootUser)
	c.Request = httptest.NewRequest("GET", "/api/model_ops/fingerprints/detail?channel_id=70&lane=agent&model=gpt-6-sol", nil)
	handler(c)
	if rec.Code != status {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	t.Log(rec.Body.String())
	return rec.Body.String()
}

func fingerprintPost(c *gin.Context) {
	c.Request = httptest.NewRequest("POST", "/api/model_ops/fingerprints/run", strings.NewReader(`{"channel_id":70,"lane":"agent","model":"gpt-6-sol"}`))
	RunFingerprint(c)
}

func TestFingerprintHandlersAndHistory(t *testing.T) {
	dir := t.TempDir()
	db, cell := setupFingerprintTest(t, "", "")
	if body := fingerprintHTTP(t, GetFingerprints, 200); !strings.Contains(body, `"configured":false,"bank_built_at":null,"cells":[]`) {
		t.Fatal(body)
	}
	common.AppConfig.SourceChecks.FingerprintBankDir = dir
	if !strings.Contains(fingerprintHTTP(t, GetFingerprints, 200), `"configured":false`) {
		t.Fatal("bad directory")
	}
	fingerprintHTTP(t, fingerprintPost, 400)
	dir = t.TempDir()
	common.AppConfig.SourceChecks.FingerprintBankDir = dir
	fingerprintBanks.Store(dir, func() (*fingerprintBank, error) {
		return &fingerprintBank{ids: map[string]bool{cell.ModelName: true}, built: "2026-12-18T17:45:14.810Z"}, nil
	})
	t.Cleanup(func() { fingerprintBanks.Delete(dir) })
	for _, name := range []string{"unknown", "image-test", "clef"} {
		if err := db.Create(&model.Ability{Group: cell.Lane, Model: name, ChannelId: 70, Enabled: true, Role: model.AbilityRolePrimary}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.Model{ModelName: "image-test", Modalities: model.ModelModalities{Output: []string{"image"}}}).Error; err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"image-test", "unknown", "clef"} {
		fingerprintHTTP(t, func(c *gin.Context) {
			c.Request = httptest.NewRequest("POST", "/api/model_ops/fingerprints/run", strings.NewReader(fmt.Sprintf(`{"channel_id":70,"lane":"agent","model":%q}`, name)))
			RunFingerprint(c)
		}, 400)
	}
	list := fingerprintHTTP(t, GetFingerprints, 200)
	if !strings.Contains(list, `"bank_built_at":"2026-12-18T17:45:14.810Z"`) || strings.Count(list, `"closest":"","top_ids":[],"reason":""`) != 2 || strings.Count(list, "channel_id") != 2 || !strings.Contains(list, "pending") || !strings.Contains(list, "uncovered") {
		t.Fatal(list)
	}
	if body := fingerprintHTTP(t, GetFingerprintDetail, 200); !strings.Contains(body, `"closest":"","top_ids":[],"reason":""`) || !strings.Contains(body, `"ranking":[],"answers":[]`) {
		t.Fatal(body)
	}
	key := "fingerprint\x1f" + cell.Key()
	now := time.Date(2026, 12, 20, 0, 1, 12, 123000000, time.UTC)
	if ok, err := model.ClaimChannelProbe(key, "test", time.Now(), time.Now().Add(time.Hour)); !ok || err != nil {
		t.Fatal(err)
	}
	fingerprintHTTP(t, fingerprintPost, 409)
	if err := model.ReleaseChannelProbeClaim(key, "test"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHANNEL_PROBE_DAILY_BUDGET_USD", "0")
	fingerprintHTTP(t, fingerprintPost, 400)
	for i := -15; i <= 1; i++ {
		row := model.RouteFingerprintCheck{ChannelId: 70, Lane: cell.Lane, ModelName: cell.ModelName, State: "consistent", CheckedAt: now.Add(time.Duration(i) * time.Minute), ReferenceID: cell.ModelName, Skipped: i == 1}
		if i == -2 {
			row.State = "inconsistent"
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	var out struct {
		Data fingerprintDetail `json:"data"`
	}
	if err := json.Unmarshal([]byte(fingerprintHTTP(t, GetFingerprintDetail, 200)), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data.History) != 14 || !out.Data.CheckedAt.Equal(now) || !out.Data.History[0].CheckedAt.Before(now) {
		t.Fatal(out)
	}
	// A skipped check on the following day must leave the previous
	// mismatch in place right up to the current round.
	for _, daysAgo := range []int{2, 1} {
		row := model.RouteFingerprintCheck{ChannelId: cell.ChannelId, Lane: cell.Lane, ModelName: cell.ModelName,
			CheckedAt: now.AddDate(0, 0, -daysAgo), State: "inconsistent"}
		if daysAgo == 1 {
			row.State, row.Skipped = "inconclusive", true
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	withPublicCatalog(t, publicsite.Model{ID: cell.ModelName, Lanes: []publicsite.Lane{{Key: cell.Lane}}})
	catalog, err := publicCatalog()
	if err != nil || catalog.Models[0].Fingerprint != nil {
		t.Fatalf("private results leaked or failed: %v", err)
	}
	common.AppConfig.SourceChecks.FingerprintPublic = true
	bank, _ := configuredFingerprintBank()
	publicCatalogCache.Lock()
	catalog, err = fingerprintCatalog(catalog, bank, now.Add(time.Hour))
	publicCatalogCache.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	fp := catalog.Models[0].Fingerprint
	if fp == nil || fp.BankBuiltAt != "2026-12-18" || len(fp.Lanes) != 1 {
		t.Fatal(fp)
	}
	lane := fp.Lanes[0]
	if strings.Join(lane.History, " ") != "none none none none none inconsistent inconsistent consistent" ||
		lane.CheckedAt != "2026-12-20 00:01 UTC" || lane.CheckedAtRFC3339 != "2026-12-20T00:01:12Z" {
		t.Fatal(lane)
	}
}

func TestFingerprintDue(t *testing.T) {
	useTestSourceChecks(t)
	common.AppConfig.SourceChecks.FingerprintEveryHours = 24
	now := time.Now()
	recent := now.Add(-time.Minute)
	hour := now.Add(-time.Hour)
	day := now.Add(-24 * time.Hour)
	for _, tc := range []struct {
		last, checked *time.Time
		want          bool
	}{{nil, nil, true}, {&recent, nil, false}, {&hour, nil, true}, {&day, &day, true}, {&recent, &day, false}, {&hour, &hour, false}} {
		if fingerprintDue(model.FingerprintRoute{LastAttempt: tc.last, CheckedAt: tc.checked}, now) != tc.want {
			t.Fatal(tc)
		}
	}
}

// ops/scripts/fetch-fingerprint-bank.sh .local-results/fingerprint-bank
// FINGERPRINT_TEST_BANK_DIR="$PWD/.local-results/fingerprint-bank" go test ./internal/controller -run TestFingerprintUpstream
func TestFingerprintUpstream(t *testing.T) {
	dir := os.Getenv("FINGERPRINT_TEST_BANK_DIR")
	if dir == "" {
		t.Skip("set FINGERPRINT_TEST_BANK_DIR to the absolute directory from ops/scripts/fetch-fingerprint-bank.sh")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "unified_bank.json"))
	if err != nil {
		t.Fatal(err)
	}
	var bank struct {
		Models []struct {
			ID     string
			Counts [][]int `json:"frequency_references"`
		}
	}
	if err = json.Unmarshal(raw, &bank); err != nil {
		t.Fatal(err)
	}
	var samples []string
	rng := rand.New(rand.NewPCG(13, 44))
	for _, m := range bank.Models {
		if m.ID != "gpt-6-sol" {
			continue
		}
		for _, counts := range m.Counts {
			var values []string
			for n, count := range counts {
				for range count {
					values = append(values, strconv.Itoa(n+1))
				}
			}
			if len(values) < 200 {
				continue
			}
			// The bank retains histograms, not order. Interleave the two
			// shuffled halves to reproduce the model-like preference for large steps.
			mid := len(values) / 2
			for _, half := range [][]string{values[:mid], values[mid:]} {
				rng.Shuffle(len(half), func(i, j int) { half[i], half[j] = half[j], half[i] })
			}
			ordered := make([]string, 0, len(values))
			for i := range mid {
				ordered = append(ordered, values[i], values[mid+i])
			}
			if len(values)%2 == 1 {
				ordered = append(ordered, values[len(values)-1])
			}
			values = ordered
			samples = append(samples, strings.Join(values, ","))
		}
	}
	if len(samples) < 3 {
		t.Fatal("no reference samples")
	}
	var calls atomic.Int32
	var short atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages      []struct{ Role, Content string }
			Max           int `json:"max_tokens"`
			MaxCompletion int `json:"max_completion_tokens"`
			Temperature   *float64
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !strings.HasSuffix(r.URL.Path, "/chat/completions") || len(req.Messages) != 1 || req.Messages[0].Role != "user" || req.Temperature != nil || max(req.Max, req.MaxCompletion) != 6000 || fingerprintLanguage(req.Messages[0].Content) == "" {
			t.Errorf("bad prompt %s %+v %v", r.URL.Path, req, err)
		}
		idx := int(calls.Add(1) - 1)
		w.Header().Set("Content-Type", "application/json")
		reply := samples[idx%3]
		if short.Load() {
			reply = "1,2,3"
		}
		fmt.Fprintf(w, `{"id":"chatcmpl-test","object":"chat.completion","model":"reply-%d","choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":80,"completion_tokens":800,"total_tokens":880}}`, idx, reply)
	}))
	defer server.Close()
	db, cell := setupFingerprintTest(t, dir, server.URL)
	b, err := configuredFingerprintBank()
	if err != nil {
		t.Fatal(err)
	}
	check, err := runFingerprintCheck(context.Background(), b, cell, time.Time{})
	if err != nil || check.Skipped || check.ValidAnswers != 3 || check.ClosestID != cell.ModelName || check.ClaimedRank != 1 || check.State != "consistent" || check.ReturnedModel != "reply-0" || check.CostUSD <= 0 {
		t.Fatalf("%+v %v", check, err)
	}
	if calls.Load() != 3 {
		t.Fatal(calls.Load())
	}
	if result, err := RunFingerprintSweep(context.Background(), time.Now()); err != nil || result.Probed != 0 {
		t.Fatal(result, err)
	}
	var out struct{ Data fingerprintDetail }
	if err = json.Unmarshal([]byte(fingerprintHTTP(t, fingerprintPost, 200)), &out); err != nil || len(out.Data.Answers) != 3 || len(out.Data.Ranking) < 4 || len(out.Data.History) != 2 {
		t.Fatal(out, err)
	}
	if out.Data.Closest != out.Data.Ranking[0].ID || len(out.Data.TopIDs) != 2 || out.Data.TopIDs[0] != out.Data.Closest || out.Data.TopIDs[1] != out.Data.Ranking[1].ID || out.Data.Reason != "" {
		t.Fatal(out)
	}
	short.Store(true)
	invalid, err := runFingerprintCheck(context.Background(), b, cell, time.Time{})
	if err != nil || invalid.Reason != "few_answers" || invalid.RunnerUpID != "" || invalid.ValidAnswers != 0 || invalid.State != "inconclusive" || invalid.Skipped || calls.Load() != 9 {
		t.Fatal(invalid, err)
	}
	if body := fingerprintHTTP(t, GetFingerprintDetail, 200); !strings.Contains(body, `"closest":"","top_ids":[],"reason":"few_answers"`) {
		t.Fatal(body)
	}
	var n int64
	if err = db.Model(&model.Log{}).Count(&n).Error; err != nil || n != 0 {
		t.Fatal("customer logs", n, err)
	}
}

type fingerprintTestDetector struct{ closeMargin bool }

func (d fingerprintTestDetector) Analyze(outputs []lmfpd.Output, strict bool) (*lmfpd.Analysis, error) {
	if len(outputs) != 3 || !strict {
		return nil, fmt.Errorf("expected three strict outputs")
	}
	if d.closeMargin {
		first, second := .51, .49
		return &lmfpd.Analysis{Decision: "scored", UsedOutputs: 3, Results: []lmfpd.AnalysisResult{
			{Model: "gpt-6-sol", Score: 2, Probability: &first}, {Model: "gpt-5.5", Score: 1.99, Probability: &second},
		}}, nil
	}
	if outputs[0].Text == "" {
		return &lmfpd.Analysis{Decision: "unscorable"}, nil
	}
	return &lmfpd.Analysis{Decision: "scored", UsedOutputs: 3, Results: []lmfpd.AnalysisResult{
		{Model: "gpt-5.5", Score: 5}, {Model: "a", Score: 4}, {Model: "b", Score: 3}, {Model: "c", Score: 2}, {Model: "d", Score: 1}, {Model: "gpt-6-sol", Score: -1},
	}}, nil
}

func TestFingerprintConfirmationAlertAndSkippedBudget(t *testing.T) {
	dir := t.TempDir()
	upstream := fakeObservationUpstream(t, "")
	defer upstream.Close()
	db, cell := setupFingerprintTest(t, dir, upstream.URL)
	b := &fingerprintBank{detector: fingerprintTestDetector{}, ids: map[string]bool{cell.ModelName: true}, built: "test"}
	fingerprintBanks.Store(dir, func() (*fingerprintBank, error) { return b, nil })
	t.Cleanup(func() { fingerprintBanks.Delete(dir) })
	settings := email_setting.GetEmailSetting()
	original := settings.AdminEmail
	settings.AdminEmail = ""
	t.Cleanup(func() { settings.AdminEmail = original })
	var alerts atomic.Int32
	common.RegisterOpsAlertSink(func(a common.OpsAlert) {
		if a.Subject == "[Lazu ops] 模型指纹不一致" && strings.Contains(a.Text, "#70") && strings.Contains(a.Text, "gpt-6-sol") && strings.Contains(a.Text, "gpt-5.5") && strings.Contains(a.Text, "agent") {
			alerts.Add(1)
		}
	})
	price := fingerprintCost(cell)
	result, err := RunFingerprintSweep(context.Background(), time.Now())
	if err != nil || result.Probed != 1 || result.Failures != 1 || math.Abs(result.EstimatedUSD-6*price) > 1e-8 {
		t.Fatal(result, err)
	}
	var out struct{ Data fingerprintDetail }
	if err = json.Unmarshal([]byte(fingerprintHTTP(t, fingerprintPost, 200)), &out); err != nil || len(out.Data.Ranking) != 5 || out.Data.Ranking[4].Rank != 6 || !out.Data.Ranking[4].Claimed || len(out.Data.History) != 2 || alerts.Load() != 1 {
		t.Fatal(out, err, alerts.Load())
	}
	// A locally rejected request releases the entire reservation.
	if err := db.Model(&model.Channel{}).Where("id=?", 70).Update("settings", `{"codex_client_only":true}`).Error; err != nil {
		t.Fatal(err)
	}
	body := fingerprintHTTP(t, fingerprintPost, http.StatusUnprocessableEntity)
	if !strings.Contains(body, `"code":"channel_test_not_sent"`) || !strings.Contains(body, `"lazu":"LZ-7315"`) || !strings.Contains(body, `"details":{"reason":"Codex-only source:`) {
		t.Fatal(body)
	}
	var skipped model.RouteFingerprintCheck
	err = db.Where("channel_id=?", cell.ChannelId).Last(&skipped).Error
	if err != nil || !skipped.Skipped || skipped.CostUSD != 0 {
		t.Fatal(skipped, err)
	}
	var healthRows int64
	if err := db.Model(&model.ChannelProbeBudget{}).Count(&healthRows).Error; err != nil || healthRows != 0 {
		t.Fatal("fingerprint consumed health budget", healthRows, err)
	}
	var budget model.FingerprintBudget
	if err = db.First(&budget).Error; err != nil || math.Abs(budget.ReservedUSD-12*price) > 1e-7 {
		t.Fatal(budget, err)
	}
	if rows, e := model.FingerprintHistory(cell); e != nil || len(rows) != 2 {
		t.Fatal(rows, e)
	}
	if err := db.Model(&model.Channel{}).Where("id=?", 70).Update("settings", "{}").Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHANNEL_PROBE_DAILY_BUDGET_USD", fmt.Sprint(16*price))
	partial, err := runFingerprintCheck(context.Background(), b, cell, time.Time{})
	if !errors.Is(err, errFingerprintBudget) || partial.State != "inconclusive" || partial.Reason != "unconfirmed" || partial.RunnerUpID != "a" || partial.Skipped || math.Abs(partial.CostUSD-3*price) > 1e-8 {
		t.Fatal(partial, err)
	}

	if body := fingerprintHTTP(t, GetFingerprintDetail, 200); !strings.Contains(body, `"closest":"gpt-5.5","top_ids":["gpt-5.5","a"],"reason":"unconfirmed"`) {
		t.Fatal(body)
	}
	// A later skip must leave all three fields on the same evidence row.
	if err := db.Create(&model.RouteFingerprintCheck{ChannelId: cell.ChannelId, Lane: cell.Lane, ModelName: cell.ModelName, CheckedAt: partial.CheckedAt.Add(time.Minute), Skipped: true, State: "inconclusive", Reason: "few_answers"}).Error; err != nil {
		t.Fatal(err)
	}
	if body := fingerprintHTTP(t, GetFingerprints, 200); !strings.Contains(body, `"closest":"gpt-5.5","top_ids":["gpt-5.5","a"],"reason":"unconfirmed"`) {
		t.Fatal(body)
	}

	// A manual run must replace the previously loaded ranking and reason together.
	t.Setenv("CHANNEL_PROBE_DAILY_BUDGET_USD", "0")
	limit := 15.0
	common.AppConfig.SourceChecks.FingerprintDailyBudgetUSD = &limit
	b.detector = fingerprintTestDetector{closeMargin: true}
	for _, handler := range []gin.HandlerFunc{fingerprintPost, GetFingerprints, GetFingerprintDetail} {
		if body := fingerprintHTTP(t, handler, 200); !strings.Contains(body, `"closest":"gpt-6-sol","top_ids":["gpt-6-sol","gpt-5.5"],"reason":"close_margin"`) {
			t.Fatal(body)
		}
	}
}

func TestFingerprintManualRunWithoutLanePrice(t *testing.T) {
	dir := t.TempDir()
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unpriced check reached upstream") }))
	defer upstream.Close()
	db, cell := setupFingerprintTest(t, dir, upstream.URL)
	if err := db.Model(&model.ModelSellPrice{}).Where("model_name=?", cell.ModelName).Update("active", false).Error; err != nil {
		t.Fatal(err)
	}
	model.RefreshPricing()
	b := &fingerprintBank{detector: fingerprintTestDetector{}, ids: map[string]bool{cell.ModelName: true}, built: "2026-12-18T17:45:14.810Z"}
	fingerprintBanks.Store(dir, func() (*fingerprintBank, error) { return b, nil })
	t.Cleanup(func() { fingerprintBanks.Delete(dir) })
	body := fingerprintHTTP(t, fingerprintPost, http.StatusUnprocessableEntity)
	var response struct {
		Success bool
		Error   struct {
			Code    string
			Details struct{ Reason string }
		}
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil || response.Success || response.Error.Code != "channel_test_not_sent" || !strings.Contains(response.Error.Details.Reason, "has no agent price configured") {
		t.Fatal(body, err)
	}
	var row model.RouteFingerprintCheck
	if err := db.Where("channel_id=?", cell.ChannelId).First(&row).Error; err != nil || !row.Skipped || row.CostUSD != 0 {
		t.Fatal(row, err)
	}
	if result, err := RunFingerprintSweep(context.Background(), time.Now()); err != nil || result.Probed != 0 {
		t.Fatal(result, err)
	}
}

func TestFingerprintRoundHistory(t *testing.T) {
	now := time.Date(2026, 12, 21, 13, 45, 0, 0, time.UTC)
	for _, hours := range []int{24, 168} {
		step := time.Duration(hours) * time.Hour
		a, b := now.Add(-step/2), now.Add(-2*step)
		routes := []model.FingerprintRoute{
			{RouteObservationCell: model.RouteObservationCell{ChannelId: 1}, State: "consistent", CheckedAt: &a},
			{RouteObservationCell: model.RouteObservationCell{ChannelId: 2}, State: "consistent", CheckedAt: &b},
		}
		checks := map[string][]*model.RouteFingerprintCheck{
			routes[0].Key(): {
				{CheckedAt: now.Add(-6 * step), State: "inconsistent"},
				{CheckedAt: now.Add(-6 * step), State: "consistent"},
				{CheckedAt: now.Add(-3 * step), State: "consistent"},
			},
			routes[1].Key(): {
				{CheckedAt: now.Add(-6*step + time.Second), State: "consistent"},
			},
		}
		timeline := fingerprintTimeline{now: now, interval: step, checks: checks}
		got := timeline.history(routes, "ref", "consistent")
		if strings.Join(got, " ") != "none pending consistent consistent consistent consistent consistent consistent" {
			t.Fatalf("%dh: %v", hours, got)
		}
		before := now.Add(-12 * step)
		routes[1].CheckedAt = &before
		if got := timeline.history(routes, "ref", "consistent"); strings.Join(got, " ") != "pending consistent consistent consistent consistent consistent consistent consistent" {
			t.Fatalf("%dh stale route: %v", hours, got)
		}
		unchecked := []model.FingerprintRoute{{}}
		if got := timeline.history(unchecked, "ref", "pending"); strings.Join(got, " ") != "none none none none none none none pending" {
			t.Fatalf("%dh unchecked: %v", hours, got)
		}
	}
}

func TestFingerprintOverviewVisibilityAndSnapshot(t *testing.T) {
	dir := t.TempDir()
	db, cell := setupFingerprintTest(t, dir, "")
	bank := &fingerprintBank{ids: map[string]bool{cell.ModelName: true}, built: "2026-12-18T17:45:14Z"}
	fingerprintBanks.Store(dir, func() (*fingerprintBank, error) { return bank, nil })
	t.Cleanup(func() { fingerprintBanks.Delete(dir) })
	common.AppConfig.SourceChecks.FingerprintEveryHours = 168
	for _, name := range []string{cell.ModelName, "other", "image-test"} {
		if err := db.Create(&model.Ability{ChannelId: cell.ChannelId, Group: "stable", Model: name, Enabled: true, Role: model.AbilityRolePrimary}).Error; err != nil {
			t.Fatal(err)
		}
	}
	withPublicCatalog(t,
		publicsite.Model{ID: cell.ModelName, Maker: "openai", Lanes: []publicsite.Lane{{Key: "stable"}, {Key: "agent"}}},
		publicsite.Model{ID: "other", Maker: "openai"},
		publicsite.Model{ID: "absent", Maker: "openai"},
		publicsite.Model{ID: "image-test", Maker: "openai", OutputModalities: []string{"image"}},
	)
	check := model.RouteFingerprintCheck{ChannelId: cell.ChannelId, ModelName: cell.ModelName, Lane: cell.Lane, CheckedAt: time.Now().UTC().Add(-time.Hour).Truncate(time.Second), State: "inconclusive", ReturnedModel: "upstream-secret", CostUSD: 1.234, ClosestID: "private-guess"}
	if err := db.Create(&check).Error; err != nil {
		t.Fatal(err)
	}
	console := func(role int) userFingerprints {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("role", role)
		c.Request = httptest.NewRequest("GET", "/api/user/models/fingerprints", nil)
		GetUserModelFingerprints(c)
		var out struct {
			Success bool
			Data    userFingerprints
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || !out.Success || out.Data.Models == nil || strings.Contains(w.Body.String(), "channel") || strings.Contains(w.Body.String(), "upstream-secret") || strings.Contains(w.Body.String(), "cost") {
			t.Fatal(w.Body.String())
		}
		return out.Data
	}
	engine := gin.New()
	for _, locale := range publicsite.Locales {
		engine.Handle("GET", publicsite.LocalizedPath("/models/:vendor", locale), PublicModelMaker(locale))
		engine.Handle("HEAD", publicsite.LocalizedPath("/models/:vendor", locale), PublicModelMaker(locale))
	}
	pages := func(status int) {
		t.Helper()
		for _, path := range []string{"/models/fingerprint", "/models/fingerprint.json", "/models/fingerprint.md", "/zh/models/fingerprint", "/zh-TW/models/fingerprint", "/ja/models/fingerprint"} {
			for _, method := range []string{"GET", "HEAD"} {
				w := httptest.NewRecorder()
				engine.ServeHTTP(w, httptest.NewRequest(method, path, nil))
				if w.Code != status || status == 404 && !strings.Contains(w.Body.String(), "noindex") {
					t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
				}
				if status != 200 || !strings.HasSuffix(path, ".json") {
					continue
				}
				body := w.Body.String()
				for _, forbidden := range []string{"channel", "fake", "upstream-secret", "returned_model", "cost", "private-guess", "absent", "image-test", "0001-01-01"} {
					if strings.Contains(body, forbidden) {
						t.Fatalf("leaked %s: %s", forbidden, body)
					}
				}
				var doc struct {
					Counts publicsite.FingerprintCounts
					Models []struct {
						ID    string
						Lanes []publicsite.FingerprintLaneView
					}
				}
				if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil || len(doc.Models) != 2 || doc.Models[0].ID != cell.ModelName || len(doc.Models[0].Lanes) != 2 || doc.Counts != (publicsite.FingerprintCounts{Pending: 1, Inconclusive: 1, Uncovered: 1}) {
					t.Fatal(body, err)
				}
			}
		}
	}
	root := console(common.RoleRootUser)
	agent := root.Models[cell.ModelName]["agent"]
	if !root.Enabled || root.Public || root.BankBuiltAt != "2026-12-18" || root.EveryHours != 168 || len(root.Models) != 2 ||
		agent.State != "inconclusive" || agent.Closest != "" || agent.CheckedAt != check.CheckedAt.Format(time.RFC3339) ||
		len(agent.History) != 8 || agent.History[7] != "inconclusive" ||
		root.Models[cell.ModelName]["stable"].State != "pending" || root.Models["other"]["stable"].State != "uncovered" {
		t.Fatalf("root: %+v", root)
	}
	pages(404)
	if out := console(common.RoleCommonUser); out.Enabled || len(out.Models) != 0 {
		t.Fatal(out)
	}
	if catalog, err := publicCatalog(); err != nil || catalog.Models[0].Fingerprint != nil || strings.Contains(publicsite.ModelsSitemap(catalog), "/models/fingerprint") {
		t.Fatal("root snapshot exposed", err)
	}
	// Modify the underlying check. Both public readers must still see the
	// root reader's snapshot until the catalog expires.
	if err := db.Model(&check).Update("state", "consistent").Error; err != nil {
		t.Fatal(err)
	}
	common.AppConfig.SourceChecks.FingerprintPublic = true
	pages(200)
	if out := console(common.RoleCommonUser); !out.Enabled || !out.Public || out.Models[cell.ModelName]["agent"].State != "inconclusive" {
		t.Fatal(out)
	}
	common.AppConfig.SourceChecks.FingerprintBankDir = ""
	pages(404)
	if out := console(common.RoleRootUser); out.Enabled || len(out.Models) != 0 {
		t.Fatal(out)
	}
}
