package controller

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	textgenruntime "github.com/lazu-ai/lazu/internal/protocol/textgen/runtime"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"
	"github.com/lazu-ai/lazu/internal/usage"
)

func TestClassifyRelayRetryDecision(t *testing.T) {
	tests := []struct {
		name      string
		err       *types.LazuError
		wantRetry bool
		wantClass relayRetryClass
	}{
		{
			name:      "nil error",
			err:       nil,
			wantRetry: false,
			wantClass: retryClassNone,
		},
		{
			name:      "channel error",
			err:       types.NewErrorWithStatusCode(errors.New("channel key invalid"), types.ErrorCodeChannelInvalidKey, http.StatusUnauthorized),
			wantRetry: true,
			wantClass: retryClassChannelError,
		},
		{
			name:      "skip retry",
			err:       types.NewErrorWithStatusCode(errors.New("no retry"), types.ErrorCodeInvalidRequest, http.StatusInternalServerError, types.ErrOptionWithSkipRetry()),
			wantRetry: false,
			wantClass: retryClassSkipRetry,
		},
		{
			name:      "429 retry",
			err:       types.NewErrorWithStatusCode(errors.New("too many"), types.ErrorCodeUpstreamError, http.StatusTooManyRequests),
			wantRetry: true,
			wantClass: retryClassRateLimited429,
		},
		{
			name:      "307 retry",
			err:       types.NewErrorWithStatusCode(errors.New("temporary"), types.ErrorCodeUpstreamError, http.StatusTemporaryRedirect),
			wantRetry: true,
			wantClass: retryClassTemporary307,
		},
		{
			name:      "timeout 408 no retry",
			err:       types.NewErrorWithStatusCode(errors.New("timeout"), types.ErrorCodeUpstreamError, http.StatusRequestTimeout),
			wantRetry: false,
			wantClass: retryClassTimeout,
		},
		{
			name:      "timeout 504 no retry",
			err:       types.NewErrorWithStatusCode(errors.New("gateway timeout"), types.ErrorCodeUpstreamError, http.StatusGatewayTimeout),
			wantRetry: false,
			wantClass: retryClassTimeout,
		},
		{
			name:      "server 500 retry",
			err:       types.NewErrorWithStatusCode(errors.New("server"), types.ErrorCodeUpstreamError, http.StatusInternalServerError),
			wantRetry: true,
			wantClass: retryClassServer5xx,
		},
		{
			name:      "400 no retry",
			err:       types.NewErrorWithStatusCode(errors.New("bad request"), types.ErrorCodeInvalidRequest, http.StatusBadRequest),
			wantRetry: false,
			wantClass: retryClassBadRequest400,
		},
		{
			name:      "401 fallback retry",
			err:       types.NewErrorWithStatusCode(errors.New("unauthorized"), types.ErrorCodeUpstreamError, http.StatusUnauthorized),
			wantRetry: true,
			wantClass: retryClassClient4xxFallback,
		},
		{
			name:      "2xx no retry",
			err:       types.NewErrorWithStatusCode(errors.New("ok"), types.ErrorCodeUpstreamError, http.StatusOK),
			wantRetry: false,
			wantClass: retryClassSuccess2xx,
		},
		{
			name:      "unknown fallback retry",
			err:       types.NewErrorWithStatusCode(errors.New("unknown"), types.ErrorCodeUpstreamError, 0),
			wantRetry: true,
			wantClass: retryClassCatalog,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := classifyRelayRetryDecision(tc.err)
			if got.AllowRetry != tc.wantRetry {
				t.Fatalf("AllowRetry mismatch: got=%v want=%v (class=%s)", got.AllowRetry, tc.wantRetry, got.Class)
			}
			if got.Class != tc.wantClass {
				t.Fatalf("Class mismatch: got=%s want=%s", got.Class, tc.wantClass)
			}
		})
	}
}

func TestShouldRetry_RespectsContextGuards(t *testing.T) {
	gin.SetMode(gin.TestMode)

	baseErr := types.NewErrorWithStatusCode(errors.New("server error"), types.ErrorCodeUpstreamError, http.StatusInternalServerError)

	t.Run("retry_times_exhausted", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		if shouldRetry(c, baseErr, 0) {
			t.Fatal("expected false when retry times is 0")
		}
	})

	t.Run("specific_channel_no_retry", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Set("specific_channel_id", 123)
		if shouldRetry(c, baseErr, 2) {
			t.Fatal("expected false for specific channel request")
		}
	})

	t.Run("response_already_started_no_retry", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		info := &relaycommon.RelayInfo{
			StartTime:         time.Now(),
			FirstResponseTime: time.Now().Add(10 * time.Millisecond),
		}
		common.SetContextKey(c, constant.ContextKeyRelayInfo, info)
		if shouldRetry(c, baseErr, 2) {
			t.Fatal("expected false when response already started")
		}
	})

	t.Run("normal_retry_true", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		if !shouldRetry(c, baseErr, 2) {
			t.Fatal("expected retry for retryable 500 error")
		}
	})
}

func TestRelayErrorAfterRetrySelectionFailurePreservesUpstreamError(t *testing.T) {
	upstream := types.NewErrorWithStatusCode(errors.New("upstream overloaded"), types.ErrorCodeUpstreamError, http.StatusTooManyRequests)
	selection := types.NewErrorWithStatusCode(errors.New("no retry channel"), types.ErrorCodeGetChannelFailed, http.StatusInternalServerError)

	if got := relayErrorAfterRetrySelectionFailure(upstream, selection, 1); got != upstream {
		t.Fatalf("retry selection failure replaced the upstream error: got=%v want=%v", got, upstream)
	}
	if got := relayErrorAfterRetrySelectionFailure(nil, selection, 1); got != selection {
		t.Fatalf("selection error should be returned without a previous attempt: got=%v want=%v", got, selection)
	}
	if got := relayErrorAfterRetrySelectionFailure(upstream, selection, 0); got != selection {
		t.Fatalf("initial selection failure should be returned directly: got=%v want=%v", got, selection)
	}
}

func TestShouldReturnPreConsumedQuota(t *testing.T) {
	err := types.NewErrorWithStatusCode(errors.New("boom"), types.ErrorCodeUpstreamError, http.StatusInternalServerError)
	now := time.Now()

	tests := []struct {
		name string
		info *relaycommon.RelayInfo
		err  *types.LazuError
		want bool
	}{
		{
			name: "nil error",
			info: &relaycommon.RelayInfo{
				FinalPreConsumedQuota: 100,
				StartTime:             now,
			},
			err:  nil,
			want: false,
		},
		{
			name: "zero pre consumed quota",
			info: &relaycommon.RelayInfo{
				FinalPreConsumedQuota: 0,
				StartTime:             now,
			},
			err:  err,
			want: false,
		},
		{
			name: "response already started",
			info: &relaycommon.RelayInfo{
				FinalPreConsumedQuota: 100,
				StartTime:             now,
				FirstResponseTime:     now.Add(50 * time.Millisecond),
			},
			err:  err,
			want: false,
		},
		{
			name: "metadata arrived but no billable usage observed",
			info: &relaycommon.RelayInfo{FinalPreConsumedQuota: 100, StartTime: now, FirstResponseTime: now.Add(time.Millisecond), StreamFailedWithoutUsage: true},
			err:  err,
			want: true,
		},
		{
			name: "client canceled after response started",
			info: &relaycommon.RelayInfo{
				FinalPreConsumedQuota: 100,
				StartTime:             now,
				FirstResponseTime:     now.Add(50 * time.Millisecond),
			},
			err: types.NewError(
				context.Canceled,
				types.ErrorCodeClientCanceled,
				types.ErrOptionWithSkipRetry(),
			),
			want: true,
		},
		{
			name: "failed before response started",
			info: &relaycommon.RelayInfo{
				FinalPreConsumedQuota: 100,
				StartTime:             now,
				FirstResponseTime:     now.Add(-time.Second),
			},
			err:  err,
			want: true,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			got := shouldReturnPreConsumedQuota(tc.info, tc.err)
			if got != tc.want {
				t.Fatalf("got=%v want=%v", got, tc.want)
			}
		})
	}
}

func TestShouldRetryStopsCanceledRequest(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil).WithContext(ctx)
	err := types.NewError(io.ErrUnexpectedEOF, types.ErrorCodeReadResponseBodyFailed)
	if shouldRetry(c, err, 3) {
		t.Fatal("canceled request must not retry even if the read error is retryable")
	}
}

func TestRetryBackoffStopsWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timer := time.AfterFunc(10*time.Millisecond, cancel)
	defer timer.Stop()
	start := time.Now()
	err := waitRelayRetry(ctx, time.Hour)
	if !errors.Is(err, context.Canceled) || time.Since(start) > time.Second {
		t.Fatalf("backoff ignored cancellation: %v", err)
	}
}

// An unparsed Agent request has no proof of portable history.
func TestAgentLaneRetriesWithoutSwitchingChannels(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusServiceUnavailable, http.StatusUnauthorized} {
		for _, lane := range []string{"agent", "stable"} {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
			common.SetContextKey(c, constant.ContextKeyUsingGroup, lane)
			err := types.NewErrorWithStatusCode(errors.New("upstream failed"), types.ErrorCodeUpstreamError, status)
			if !shouldRetry(c, err, 3) {
				t.Fatalf("lane=%s status=%d refused a retry", lane, status)
			}
			plan := planRelayRetry(c, err, 0, 0, 0)
			if !plan.Retry {
				t.Fatalf("lane=%s status=%d planned no retry", lane, status)
			}
			if wantSame := lane == "agent"; (plan.Pick == pickSameChannel) != wantSame {
				t.Fatalf("lane=%s status=%d pick=%v", lane, status, plan.Pick)
			}
		}
	}
}

// A channel-level failure on the agent lane has nowhere to go: the same channel
// would reject the retry identically and no other channel may serve the lane.
func TestAgentLaneStopsOnChannelError(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "agent")
	err := types.NewErrorWithStatusCode(errors.New("bad key"), types.ErrorCodeChannelInvalidKey, http.StatusUnauthorized)
	if plan := planRelayRetry(c, err, 0, 0, 0); plan.Retry {
		t.Fatalf("agent lane retried a channel-level failure: %+v", plan)
	}
}

// Once the switch budget is spent, a stable-lane request keeps retrying in
// place rather than giving up while attempts remain.
func TestStableLaneFallsBackToSameChannelAfterSwitch(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "stable")
	err := types.NewErrorWithStatusCode(errors.New("upstream failed"), types.ErrorCodeUpstreamError, http.StatusServiceUnavailable)
	plan := planRelayRetry(c, err, 1, 0, relayMaxChannelSwitches)
	if !plan.Retry || plan.Pick != pickSameChannel {
		t.Fatalf("exhausted switch budget ended the request: %+v", plan)
	}
}

// The budget, not the attempt count, is what bounds a slow-failing upstream.
func TestRetryStopsWhenFirstByteBudgetIsSpent(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "stable")
	err := types.NewErrorWithStatusCode(errors.New("overloaded"), types.ErrorCodeUpstreamOverloaded, http.StatusServiceUnavailable)
	if plan := planRelayRetry(c, err, 1, relayFirstByteBudget, 0); plan.Retry {
		t.Fatalf("retried past the first-byte budget: %+v", plan)
	}
	if plan := planRelayRetry(c, err, 1, 0, 0); !plan.Retry {
		t.Fatal("refused a retry well inside the budget")
	}
}

// The budget between attempts and the cut-off inside a streamed attempt are
// the same clock; a non-streamed request is not cut off.
func TestStreamStartDeadlineIsTheFirstByteBudget(t *testing.T) {
	started := time.Now()
	if got := relayStreamStartDeadline(true, started); !got.Equal(started.Add(relayFirstByteBudget)) {
		t.Fatalf("stream deadline=%s want started+%s", got.Sub(started), relayFirstByteBudget)
	}
	if got := relayStreamStartDeadline(false, started); !got.IsZero() {
		t.Fatalf("non-streamed request got a deadline %s after start", got.Sub(started))
	}
}

func TestRetryAfterIsScopedToFailedUpstream(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "stable")
	common.SetContextKey(c, constant.ContextKeyUpstreamRetryAfter, 336)
	err := types.NewErrorWithStatusCode(errors.New("busy"), types.ErrorCodeUpstreamOverloaded, http.StatusBadGateway)
	check := func(elapsed time.Duration, switches int, want bool) {
		t.Helper()
		plan := planRelayRetry(c, err, 0, elapsed, switches)
		if plan.Retry != want || want && (!plan.Independent || plan.Delay != 0 || plan.Pick != pickDifferentChannelOnly) {
			t.Fatalf("unexpected plan %+v", plan)
		}
	}
	check(0, 0, true)
	check(0, 1, false)
	common.SetContextKey(c, constant.ContextKeyIsStream, true)
	check(120*time.Second, 0, false)
	common.SetContextKey(c, constant.ContextKeyIsStream, false)
	check(120*time.Second, 0, true)
	check(time.Duration(common.NormalizeRelayTimeoutSeconds(common.RelayTimeout))*time.Second, 0, false)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "agent")
	check(0, 0, false)
	common.SetContextKey(c, constant.ContextKeyUpstreamRetryAfter, 3)
	if plan := planRelayRetry(c, err, 0, 0, 0); !plan.Retry || plan.Delay != 3*time.Second || plan.Pick != pickSameChannel {
		t.Fatalf("agent did not honor delay %+v", plan)
	}
}

func TestIndependentUpstream(t *testing.T) {
	a, b := "https://one.example/api", "https://two.example/api"
	x, y := &model.Channel{Id: 1, BaseURL: &a}, &model.Channel{Id: 2, BaseURL: &b}
	if !independentUpstream(x, y) {
		t.Fatal("distinct origins refused")
	}
	group := `{"shared_limit_group":"shared"}`
	x.Setting, y.Setting = &group, &group
	if independentUpstream(x, y) {
		t.Fatal("same pool allowed")
	}
	y.Setting = nil
	b = "https://ONE.example/v1"
	if independentUpstream(x, y) {
		t.Fatal("same origin allowed")
	}
}

// 1s / 2s / 4s, jittered by ±20%, and never beyond the cap.
func TestRetryBackoffSchedule(t *testing.T) {
	for attempt, base := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 4 * time.Second} {
		if got := relayRetryBackoff(attempt); got != base {
			t.Fatalf("attempt %d backoff = %s, want %s", attempt, got, base)
		}
		for i := 0; i < 50; i++ {
			jittered := applyRelayRetryJitter(base)
			if jittered < time.Duration(float64(base)*0.8) || jittered > time.Duration(float64(base)*1.2) {
				t.Fatalf("attempt %d jitter %s outside ±20%% of %s", attempt, jittered, base)
			}
		}
	}
}

// The pre-flight failures (unusable channel type, unsupported relay format)
// have no same-channel option by construction, so they ask for a switch. That
// request still has to go through the lane rule and the switch budget: deciding
// locally is how an agent-lane request ends up on a channel whose price the
// customer never agreed to.
func TestPreflightSwitchObeysLaneAndBudget(t *testing.T) {
	newCtx := func(lane string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, lane)
		return c
	}
	err := types.NewErrorWithStatusCode(errors.New("invalid channel type"), types.ErrorCodeInvalidApiType, http.StatusServiceUnavailable)

	// Agent lane: no channel it could legitimately move to.
	used, pick := 0, pickSameChannel
	if planSwitchOnly(newCtx(model.ChannelLaneAgent), err, 0, 0, &used, &pick) {
		t.Fatal("agent lane was allowed to switch channels on a pre-flight failure")
	}
	if used != 0 || pick != pickSameChannel {
		t.Fatalf("refused switch still mutated state: used=%d pick=%v", used, pick)
	}

	// Stable lane: one switch, debited, and not a second.
	used, pick = 0, pickSameChannel
	if !planSwitchOnly(newCtx(model.ChannelLaneStable), err, 0, 0, &used, &pick) {
		t.Fatal("stable lane refused its first switch")
	}
	if used != 1 || pick != pickDifferentChannelOnly {
		t.Fatalf("switch not accounted: used=%d pick=%v", used, pick)
	}
	if planSwitchOnly(newCtx(model.ChannelLaneStable), err, 1, 0, &used, &pick) {
		t.Fatal("switch budget exceeded")
	}

	// And the first-byte budget still applies.
	used, pick = 0, pickSameChannel
	if planSwitchOnly(newCtx(model.ChannelLaneStable), err, 0, relayFirstByteBudget, &used, &pick) {
		t.Fatal("pre-flight switch ignored the first-byte budget")
	}
}

func TestRelayStreamFirstEventWait(t *testing.T) {
	for _, tc := range []struct {
		stream  bool
		channel int
		want    time.Duration
	}{
		{true, 0, 1200 * time.Second},
		{true, 20, 20 * time.Second},
		{true, 900, 900 * time.Second},
		{false, 0, 0},
		{false, 300, 0},
	} {
		if got := relayStreamFirstEventWait(tc.stream, tc.channel); got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
	}
}

// The post-header wait is read from the channel the attempt was set up for.
func TestAttemptFirstEventTimeoutSecondsReadsTheChannelSettings(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	if got := attemptFirstEventTimeoutSeconds(c); got != 0 {
		t.Fatalf("no channel settings: got %d", got)
	}
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{FirstEventTimeoutSeconds: 240})
	if got := attemptFirstEventTimeoutSeconds(c); got != 240 {
		t.Fatalf("got %d want 240", got)
	}
}

// A decision whose channel account is refused moves to another channel once;
// a request the client got wrong does not move at all.
func TestDecisionRetrySwitchesOnChannelAccountFailures(t *testing.T) {
	newContext := func(lane string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/decisions", nil)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, lane)
		return c
	}
	for _, tc := range []struct {
		code   types.ErrorCode
		status int
	}{
		{types.ErrorCodeUpstreamBillingFailed, http.StatusPaymentRequired},
		{types.ErrorCodeUpstreamAuthFailed, http.StatusUnauthorized},
		{types.ErrorCodeChannelInvalidKey, http.StatusUnauthorized},
		{types.ErrorCodeUpstreamCapacity, http.StatusTooManyRequests},
		{types.ErrorCodeUpstreamError, http.StatusBadGateway},
	} {
		err := types.NewErrorWithStatusCode(errors.New("upstream refused"), tc.code, tc.status)
		if plan := planRelayRetry(newContext("stable"), err, 0, 0, 0); !plan.Retry || plan.Pick != pickDifferentChannelOnly {
			t.Fatalf("%s: plan = %+v, want a switch to another channel", tc.code, plan)
		}
		if plan := planRelayRetry(newContext("stable"), err, 1, 0, 1); plan.Retry {
			t.Fatalf("%s: retried a second time: %+v", tc.code, plan)
		}
		if plan := planRelayRetry(newContext(model.ChannelLaneAgent), err, 0, 0, 0); plan.Retry {
			t.Fatalf("%s: agent lane switched channels: %+v", tc.code, plan)
		}
	}
	// The error the decision handler really returns for a provider 402.
	upstream := &http.Response{StatusCode: http.StatusPaymentRequired, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"payment required"}}`))}
	real402 := service.RelayErrorHandler(newContext("stable"), upstream, false)
	if real402.GetErrorCode() != types.ErrorCodeUpstreamBillingFailed || types.IsSkipRetryError(real402) {
		t.Fatalf("provider 402 mapped to %s (skip retry %v)", real402.GetErrorCode(), types.IsSkipRetryError(real402))
	}
	if plan := planRelayRetry(newContext("stable"), real402, 0, 0, 0); !plan.Retry || plan.Pick != pickDifferentChannelOnly {
		t.Fatalf("provider 402: plan = %+v, want a switch to another channel", plan)
	}
	bad := types.NewErrorWithStatusCode(errors.New("bad body"), types.ErrorCodeInvalidRequest, http.StatusBadRequest)
	if plan := planRelayRetry(newContext("stable"), bad, 0, 0, 0); plan.Retry {
		t.Fatalf("client error was retried: %+v", plan)
	}
}

func TestOverloadSelectsIndependentBackup(t *testing.T) {
	defer setupModelCatalogTestDB(t)()
	previous := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	defer func() { common.MemoryCacheEnabled = previous }()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "stable")
	common.SetContextKey(c, constant.ContextKeyUpstreamRetryAfter, 336)
	err := types.NewErrorWithStatusCode(errors.New("overload"), types.ErrorCodeUpstreamRateLimited, 429)
	if plan := planRelayRetry(c, err, 0, 0, 0); !plan.Independent || plan.Delay != 0 {
		t.Fatalf("plan %+v", plan)
	}
	db := model.CoreDB()
	var failed *model.Channel
	for i, host := range []string{"https://one.example", "https://one.example/v1", "https://two.example"} {
		ch := &model.Channel{Id: i + 1, Name: host, BaseURL: &host, Status: common.ChannelStatusEnabled, Type: constant.ChannelTypeOpenAI}
		if err := db.Create(ch).Error; err != nil {
			t.Fatal(err)
		}
		role := model.AbilityRolePrimary
		if i == 2 {
			role = model.AbilityRoleBackup
		}
		if err := db.Create(&model.Ability{Group: "stable", Model: "test-model", ChannelId: ch.Id, Enabled: true, Weight: 1, Role: role}).Error; err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			failed = ch
		}
		if i == 1 && independentRetryChannel(c, "stable", "test-model", failed) != nil {
			t.Fatal("selected same upstream")
		}
	}
	if alt := independentRetryChannel(c, "stable", "test-model", failed); alt == nil || alt.Id != 3 {
		t.Fatal("independent backup not selected")
	}
	c.Writer.WriteHeaderNow()
	if planRelayRetry(c, err, 0, 0, 0).Retry {
		t.Fatal("retried after committing response")
	}
}

func TestAgentBackupRequiresPortableTurn(t *testing.T) {
	for _, tc := range []struct {
		name   string
		family textgen.ProtocolFamily
		body   string
		want   bool
	}{
		{"chat", textgen.ProtocolOpenAIChat, `{"model":"m","messages":[{"role":"user","content":"hi"}]}`, true},
		{"chat tools", textgen.ProtocolOpenAIChat, `{"model":"m","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}]}`, false},
		{"chat history", textgen.ProtocolOpenAIChat, `{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"assistant","tool_calls":[{"type":"function","id":"call_a","function":{"name":"lookup","arguments":"{}"}}]},{"role":"tool","tool_call_id":"call_a","content":"42"}]}`, true},
		{"responses tools", textgen.ProtocolOpenAIResponses, `{"model":"m","input":"hi","store":false,"tools":[{"type":"function","name":"lookup","parameters":{"type":"object"}}]}`, true},
		{"inline", textgen.ProtocolOpenAIResponses, `{"model":"m","input":"hi","store":false}`, true},
		{"stored", textgen.ProtocolOpenAIResponses, `{"model":"m","input":"hi","store":true}`, false},
		{"default", textgen.ProtocolOpenAIResponses, `{"model":"m","input":"hi"}`, false},
		{"previous", textgen.ProtocolOpenAIResponses, `{"model":"m","input":"hi","previous_response_id":"resp_1","store":false}`, false},
		{"conversation", textgen.ProtocolOpenAIResponses, `{"model":"m","input":"hi","conversation":"conv_1","store":false}`, false},
		{"hosted", textgen.ProtocolOpenAIResponses, `{"model":"m","input":"hi","tools":[{"type":"web_search"}],"store":false}`, false},
		{"orphan", textgen.ProtocolOpenAIResponses, `{"model":"m","input":[{"type":"function_call_output","call_id":"call_a","output":"42"}],"store":false}`, false},
		{"reference", textgen.ProtocolOpenAIResponses, `{"model":"m","input":[{"type":"item_reference","id":"msg_1"}],"store":false}`, false},
		{"reasoning", textgen.ProtocolOpenAIResponses, `{"model":"m","input":[{"type":"reasoning","encrypted_content":"sealed","summary":[]}],"store":false}`, false},
		{"messages", textgen.ProtocolAnthropic, `{"model":"m","messages":[{"role":"user","content":"hi"}],"max_tokens":10}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parsed, e := textgenruntime.Parse(tc.family, []byte(tc.body))
			if e != nil {
				t.Fatal(e)
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
			common.SetContextKey(c, constant.ContextKeyTextgenParsed, parsed)
			common.SetContextKey(c, constant.ContextKeyUsingGroup, model.ChannelLaneAgent)
			common.SetContextKey(c, constant.ContextKeyUpstreamRetryAfter, 327)
			common.SetContextKey(c, constant.ContextKeyIsStream, false)
			busy := types.NewErrorWithStatusCode(errors.New("busy"), types.ErrorCodeUpstreamOverloaded, 502)
			plan := planRelayRetry(c, busy, 0, 120*time.Second, 0)
			if plan.Retry != tc.want || plan.Independent != tc.want {
				t.Fatalf("unexpected plan %+v", plan)
			}
			if planRelayRetry(c, busy, 0, 0, 1).Retry {
				t.Fatal("switched twice")
			}
			unknown := types.NewErrorWithStatusCode(errors.New("unknown"), types.ErrorCodeBadResponseBody, 503)
			if planRelayRetry(c, unknown, 0, 0, 0).Independent {
				t.Fatal("replayed ambiguous error")
			}
			common.SetContextKey(c, constant.ContextKeyProtocolStreamSettle, true)
			if planRelayRetry(c, busy, 0, 0, 0).Retry {
				t.Fatal("replayed settled turn")
			}
			common.SetContextKey(c, constant.ContextKeyProtocolStreamSettle, false)
			c.Writer.WriteHeaderNow()
			if planRelayRetry(c, busy, 0, 0, 0).Retry {
				t.Fatal("replayed committed turn")
			}
		})
	}
}

func TestOpenRouterProviderSwitch(t *testing.T) {
	for _, status := range []int{429, 404} {
		t.Run(http.StatusText(status), func(t *testing.T) { testOpenRouterProviderSwitch(t, status, true) })
	}
}

func TestOpenRouterUnavailableNonportable(t *testing.T) {
	testOpenRouterProviderSwitch(t, http.StatusNotFound, false)
}

func testOpenRouterProviderSwitch(t *testing.T, status int, portable bool) {
	defer setupModelCatalogTestDB(t)()
	old := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	defer func() { common.MemoryCacheEnabled = old }()
	host := "https://openrouter.ai/api"
	makeChannel := func(id int, pin string) *model.Channel {
		override := `{"provider":{"order":["` + pin + `"],"only":["` + pin + `"],"allow_fallbacks":false}}`
		mapping := `{"example":"lab/text"}`
		return &model.Channel{Id: id, Name: pin, BaseURL: &host, ModelMapping: &mapping, ParamOverride: &override, Status: common.ChannelStatusEnabled, Type: constant.ChannelTypeOpenAI}
	}
	a, b := makeChannel(1, "alpha/fp8"), makeChannel(2, "beta/fp8")
	db := model.CoreDB()
	if err := db.Create(b).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Ability{Group: "stable", Model: "example", ChannelId: b.Id, Enabled: true, Weight: 1, Role: model.AbilityRoleBackup}).Error; err != nil {
		t.Fatal(err)
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "stable")
	common.SetContextKey(c, constant.ContextKeyChannelType, a.Type)
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, a.GetParamOverride())
	capture := usage.NewOpenRouterCapture(a.Id, 0)
	common.SetContextKey(c, constant.ContextKeyOpenRouterReceipt, capture)
	info := &relaycommon.RelayInfo{Execution: &relaycommon.Execution{}, ProtocolPlan: &textgen.RelayPlan{UpstreamProtocol: textgen.Protocol{Family: textgen.ProtocolOpenAIChat, Dialect: "openrouter"}}}
	if status == http.StatusNotFound {
		info.ProtocolRequest = &textgen.Request{Tools: []textgen.ToolDefinition{{Type: "function", Name: "lookup"}}}
		if !portable {
			c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
			info.ProtocolPlan.UpstreamProtocol.Family = textgen.ProtocolOpenAIResponses
			info.ProtocolRequest.Tools[0].Type = "custom"
		}
	}
	common.SetContextKey(c, constant.ContextKeyRelayInfo, info)
	d, err := info.BeginDispatch()
	if err != nil {
		t.Fatal(err)
	}
	d.ChannelID, d.Model = a.Id, "lab/text"
	resp := &http.Response{StatusCode: 429, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"Rate limit exceeded","code":429,"metadata":{"error_type":"rate_limit_exceeded","provider_name":"Alpha","is_byok":false}}}`))}
	if d.ReplaySafe != portable {
		t.Fatal("unexpected request portability")
	}
	if status == http.StatusNotFound {
		resp.StatusCode = status
		resp.Body = io.NopCloser(strings.NewReader(`{"error":{"message":"No allowed providers are available for the selected model.","code":404,"metadata":{"requested_providers":["alpha/fp8"],"available_providers":["beta"],"failed_routing_step":"Filter by Allowed Providers","routing_funnel":[{"step":"Initial Endpoints","endpoint_count":1}]}}}`))
	}
	d.ReceivedHeaders(resp)
	failure := service.RelayErrorHandler(c, resp, false)
	capture.FailureEvidence((*dto.Dispatch)(d))
	info.FinishDispatch(failure)
	if status == http.StatusNotFound {
		eligible, failed := types.ChannelHealthVerdict(failure.StatusCode, failure.GetErrorCode(), true)
		if !eligible || !failed || types.RenderWire(failure.GetErrorCode(), nil, failure.StatusCode).Status != http.StatusServiceUnavailable || d.HTTPStatus != http.StatusNotFound {
			t.Fatalf("health: %+v %+v", failure, d)
		}
	}
	plan := planRelayRetry(c, failure, 0, 0, 0)
	if !portable {
		if plan.Retry || d.Rejected || info.CanSendAgain() {
			t.Fatal("nonportable dispatch authorized")
		}
		return
	}
	if !plan.Independent || !plan.Retry || d.CostState != "rejected" || d.DebitUSD != nil {
		t.Fatalf("plan=%+v dispatch=%+v", plan, d)
	}
	if alt := independentRetryChannel(c, "stable", "example", a); alt == nil || alt.Id != b.Id {
		t.Fatal("missing alternative")
	}
	for _, ch := range []*model.Channel{makeChannel(3, "alpha/other"), makeChannel(4, "beta/fp8")} {
		if ch.Id == 4 {
			ch.ModelMapping = nil
		}
		if distinctOpenRouterProvider(d, a, ch, "example") {
			t.Fatal("same provider or changed model")
		}
	}
	pool := `{"shared_limit_group":"both"}`
	a.Setting, b.Setting = &pool, &pool
	if distinctOpenRouterProvider(d, a, b, "example") {
		t.Fatal("same limit pool")
	}
	a.Setting, b.Setting = nil, nil
	for _, change := range []func(*relaycommon.Dispatch){
		func(d *relaycommon.Dispatch) { d.Generated = true }, func(d *relaycommon.Dispatch) { d.HasUsage = true }, func(d *relaycommon.Dispatch) { d.Delivery = "written" }, func(d *relaycommon.Dispatch) { d.Canceled = true }, func(d *relaycommon.Dispatch) { d.ReplaySafe = false },
	} {
		saved := *d
		change(d)
		if planRelayRetry(c, failure, 0, 0, 0).Retry {
			t.Fatal("unsafe replay")
		}
		*d = saved
	}
	common.SetContextKey(c, constant.ContextKeyProtocolStreamSettle, true)
	if planRelayRetry(c, failure, 0, 0, 0).Retry {
		t.Fatal("settled replay")
	}
	common.SetContextKey(c, constant.ContextKeyProtocolStreamSettle, false)
	second, err := info.BeginDispatch()
	if err != nil {
		t.Fatal(err)
	}
	second.ChannelID = b.Id
	second.Rejected = true
	if _, err := info.BeginDispatch(); err == nil {
		t.Fatal("third send")
	}
	second.Rejected = false
	second.HTTPStatus = http.StatusOK
	info.FinishDispatch(nil)
	price := 0.01
	info.StampPurchase(&price, true, map[string]any{})
	sends := info.Dispatches()
	if len(sends) != 2 || sends[0].CostUSD != nil || sends[0].CostState != "rejected" || sends[1].CostUSD == nil || *sends[1].CostUSD != price || sends[1].CostState != "reported" {
		t.Fatalf("purchase attribution %+v", sends)
	}
}

func TestIntermediateProviderRefusal(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, model.ChannelLaneStable)
	host := "https://openrouter.ai/api"
	channel := func(id int, pin string) *model.Channel {
		override := `{"provider":{"order":["` + pin + `"],"only":["` + pin + `"],"allow_fallbacks":false}}`
		return &model.Channel{Id: id, BaseURL: &host, ParamOverride: &override}
	}
	a, b := channel(2, "alpha"), channel(3, "beta-cloud/global")
	info := &relaycommon.RelayInfo{UsingGroup: model.ChannelLaneStable, Execution: &relaycommon.Execution{RetryDeadline: time.Now().Add(time.Minute)}, ProtocolPlan: &textgen.RelayPlan{UpstreamProtocol: textgen.Protocol{Family: textgen.ProtocolOpenAIResponses, Dialect: "openrouter"}}, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 1, UpstreamModelName: "lab/text"}}
	common.SetContextKey(c, constant.ContextKeyRelayInfo, info)
	first, err := info.BeginDispatch()
	if err != nil {
		t.Fatal(err)
	}
	first.HTTPStatus, first.Rejected, first.CostState = 503, true, "rejected"
	for i, ch := range []*model.Channel{a, b} {
		info.ChannelId = ch.Id
		info.ChannelOtherSettings.ContinueFailover = true
		common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
		common.SetContextKey(c, constant.ContextKeyChannelParamOverride, ch.GetParamOverride())
		capture := usage.NewOpenRouterCapture(ch.Id, 0)
		common.SetContextKey(c, constant.ContextKeyOpenRouterReceipt, capture)
		d, err := info.BeginDispatch()
		if err != nil {
			t.Fatal(err)
		}
		name := []string{"Alpha", "Beta Cloud"}[i]
		raw := `{"error":{"message":"busy","code":429,"metadata":{"limit_source":"upstream_provider_shared_pool","provider_error_code":"rate_limit_exceeded","remedy_hint":"wait","raw":"lab/text is temporarily rate-limited upstream. Please retry shortly, or add your own provider key to use your own limits: https://openrouter.ai/workspaces/default/byok","provider_name":"` + name + `"}}}`
		resp := &http.Response{StatusCode: 429, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(raw))}
		d.ReceivedHeaders(resp)
		failure := service.RelayErrorHandler(c, resp, false)
		capture.FailureEvidence((*dto.Dispatch)(d))
		info.FinishDispatch(failure)
		plan := planRelayRetry(c, failure, i+1, time.Second, i+1)
		if !plan.Retry || !plan.Independent || plan.Pick != pickDifferentChannelOnly || !providerLimit(d, ch) {
			t.Fatalf("retry %+v dispatch %+v", plan, d)
		}
		if i == 0 && !distinctOpenRouterProvider(d, a, b, "lab/text") {
			t.Fatal("distinct provider refused")
		}
		if planRelayRetry(c, failure, i+1, 90*time.Second, i+1).Retry {
			t.Fatal("extended deadline")
		}
		info.ChannelId = 1
		if _, err = info.BeginDispatch(); err == nil {
			t.Fatal("repeated source")
		}
	}
	info.ChannelId = 4
	info.Execution.Sends[1].DebitUSD = new(float64)
	if _, err := info.BeginDispatch(); err == nil {
		t.Fatal("prior debit")
	}
	info.Execution.Sends[1].DebitUSD = nil
	if _, err := info.BeginDispatch(); err != nil {
		t.Fatal(err)
	}
}

func TestGroupCapacityRefusalWithFunctionDefinitions(t *testing.T) {
	const raw = `{"type":"api_limit","error":{"type":"system_error","message":"当前分组上游负载已饱和，请稍后再试 (request id: abc123)"}}`
	const nested = `{"error":{"code":"api_limit","type":"system_error","message":"当前分组上游负载已饱和，请稍后再试 (request id: abc123)"}}`
	for _, tc := range []struct {
		tool   string
		status int
		body   string
		want   bool
	}{
		{"function", 429, raw, true},
		{"function", 429, nested, true},
		{"function", 429, strings.Replace(nested, "api_limit", "other", 1), false},
		{"function", 429, strings.Replace(nested, "system_error", "other", 1), false},
		{"function", 429, strings.Replace(nested, "上游", "其他", 1), false},
		{"function", 429, strings.Replace(nested, `"code"`, `"code":"api_limit","code"`, 1), false},
		{"function", 429, strings.Replace(nested, "{", `{"error":{},`, 1), false},
		{"function", 429, strings.Replace(nested, "{", `{"output":[],`, 1), false},
		{"function", 429, strings.Replace(nested, `"code"`, `"usage":{},"code"`, 1), false},
		{"function", 429, strings.Replace(nested, "{", `{"type":"api_limit",`, 1), false},
		{"function", 200, nested, false},
		{"function", 503, nested, false},
		{"web_search", 429, nested, false},
		{"function", 429, strings.Replace(raw, "api_limit", "other", 1), false},
		{"function", 429, strings.Replace(raw, "{", `{"type":"api_limit",`, 1), false},
		{"function", 429, strings.Replace(raw, "system_error", "rate_limit_error", 1), false}, {"web_search", 429, raw, false}, {"function", 503, raw, false},
		{"function", 429, strings.Replace(raw, "abc123", "abc 123", 1), false},
		{"function", 429, strings.Replace(raw, "当前分组", "other", 1), false},
		{"function", 429, strings.Replace(raw, "system_error", "other", 1), false},
		{"function", 429, strings.Replace(raw, "{", `{"usage":{},`, 1), false},
		{"function", 429, strings.Replace(raw, "{", `{"error":{},`, 1), false},
		{"function", 429, strings.Replace(raw, "{", `{"output":[],`, 1), false},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "stable")
		info := &relaycommon.RelayInfo{Execution: &relaycommon.Execution{}, ProtocolRequest: &textgen.Request{Tools: []textgen.ToolDefinition{{Type: tc.tool, Name: "lookup"}}}, ProtocolPlan: &textgen.RelayPlan{UpstreamProtocol: textgen.Protocol{Family: textgen.ProtocolAnthropic}}}
		common.SetContextKey(c, constant.ContextKeyRelayInfo, info)
		d, err := info.BeginDispatch()
		if err != nil {
			t.Fatal(err)
		}
		resp := &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(tc.body))}
		d.ReceivedHeaders(resp)
		failure := service.RelayErrorHandler(c, resp, false)
		info.FinishDispatch(failure)
		plan := planRelayRetry(c, failure, 0, 0, 0)
		if plan.Retry != tc.want || (tc.want && (!plan.Independent || d.CostState != "rejected")) {
			t.Errorf("case %+v plan %+v dispatch %+v", tc, plan, d)
		}
		d.HasUsage = true
		if info.CanSendAgain() {
			t.Fatal("replayed billed attempt")
		}
	}
}

func TestRetryDisposition(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)
	info := &relaycommon.RelayInfo{Execution: &relaycommon.Execution{Sends: []relaycommon.Dispatch{{ReplaySafe: true}}}}
	for _, tc := range []struct {
		plan relayRetryPlan
		want string
	}{
		{relayRetryPlan{}, "unconfirmed_rejection"},
		{relayRetryPlan{Retry: true, Independent: true}, "independent_retry"},
		{relayRetryPlan{Reason: "no independent upstream"}, "no independent upstream"},
	} {
		if got := retryDisposition(c, info, tc.plan); got != tc.want {
			t.Error(got)
		}
	}
	info.LastDispatch().HasUsage = true
	if retryDisposition(c, info, relayRetryPlan{}) != "purchase_evidence" {
		t.Fatal("missing usage guard")
	}
}
