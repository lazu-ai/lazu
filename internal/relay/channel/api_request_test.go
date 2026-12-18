package channel

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/capture"
	common2 "github.com/lazu-ai/lazu/internal/common"
	appconstant "github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	relayconstant "github.com/lazu-ai/lazu/internal/relay/constant"
	"github.com/lazu-ai/lazu/internal/relay/metrics"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"
)

func TestDecisionHTTPAttemptStartsChannelHealthAccounting(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const channelID = 9876501
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"answers":{}}`))
	}))
	defer server.Close()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/decisions", strings.NewReader(`{}`))
	req, err := http.NewRequest(http.MethodPost, server.URL, strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatDecisions, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channelID}}
	resp, err := DoRequest(c, req, info)
	// DecisionHelper owns completion; this test calls only the HTTP boundary.
	defer metrics.Default.OnPostCall(channelID, 0, 0, metrics.CategoryOK)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if got := metrics.Default.Snapshot(channelID).InFlight; got != 1 {
		t.Fatalf("HTTP decision attempt missing from channel health: in-flight=%d", got)
	}
	started := common2.GetContextKeyTime(c, appconstant.ContextKeyDecisionUpstreamStartedAt)
	if started.IsZero() || time.Since(started) < 0 {
		t.Fatal("HTTP provider send time was not captured")
	}
}

type failingWSSAdaptor struct{}

func (failingWSSAdaptor) Init(*relaycommon.RelayInfo) {}
func (failingWSSAdaptor) GetRequestURL(*relaycommon.RelayInfo) (string, error) {
	return "://invalid-websocket-url", nil
}
func (failingWSSAdaptor) SetupRequestHeader(*gin.Context, *http.Header, *relaycommon.RelayInfo) error {
	return nil
}
func (failingWSSAdaptor) DoRequest(*gin.Context, *relaycommon.RelayInfo, io.Reader) (*http.Response, error) {
	return nil, nil
}
func (failingWSSAdaptor) DoResponse(*gin.Context, *http.Response, *relaycommon.RelayInfo) (*dto.Usage, *types.LazuError) {
	return nil, nil
}
func (failingWSSAdaptor) GetModelList() []string { return nil }
func (failingWSSAdaptor) GetChannelName() string { return "test" }

func TestDoWssRequestMarksProviderAttemptAtDialBoundary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/realtime", nil)

	_, err := DoWssRequest(failingWSSAdaptor{}, c, &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{},
	}, nil)
	if err == nil {
		t.Fatal("expected invalid WebSocket target to fail")
	}
	if !common2.GetContextKeyBool(c, appconstant.ContextKeyProviderAttempted) {
		t.Fatal("expected WebSocket dial attempt to be marked as provider evidence")
	}
}

func TestSetupApiRequestHeader_ForwardsProtocolHeadersAndBlocksCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	req, _ := http.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("OpenAI-Beta", "assistants=v2")
	req.Header.Set("Anthropic-Beta", "tools-2024-04-04")
	req.Header.Set("X-Goog-Api-Client", "gl-go/1.22")
	req.Header.Set("Authorization", "Bearer local-token")
	req.Header.Set("X-API-Key", "local-token")
	req.Header.Set("X-Goog-Api-Key", "local-token")
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("Host", "internal.service.local")
	c.Request = req

	out := http.Header{}
	info := &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeChatCompletions,
		IsStream:  true,
	}

	SetupApiRequestHeader(info, c, &out)

	if got := out.Get("Content-Type"); got != "application/json" {
		t.Fatalf("expected content-type to be forwarded, got %q", got)
	}
	if got := out.Get("Accept"); got != "text/event-stream" {
		t.Fatalf("expected stream accept fallback, got %q", got)
	}
	if got := out.Get("OpenAI-Beta"); got != "assistants=v2" {
		t.Fatalf("expected OpenAI-Beta header forwarded, got %q", got)
	}
	if got := out.Get("Anthropic-Beta"); got != "tools-2024-04-04" {
		t.Fatalf("expected Anthropic-Beta header forwarded, got %q", got)
	}
	if got := out.Get("X-Goog-Api-Client"); got != "gl-go/1.22" {
		t.Fatalf("expected X-Goog-Api-Client header forwarded, got %q", got)
	}
	if got := out.Get("Authorization"); got != "" {
		t.Fatalf("expected Authorization not to be forwarded, got %q", got)
	}
	if got := out.Get("X-API-Key"); got != "" {
		t.Fatalf("expected X-API-Key not to be forwarded, got %q", got)
	}
	if got := out.Get("X-Goog-Api-Key"); got != "" {
		t.Fatalf("expected X-Goog-Api-Key not to be forwarded, got %q", got)
	}
	if got := out.Get("X-Forwarded-For"); got != "" {
		t.Fatalf("expected X-Forwarded-For not to be forwarded, got %q", got)
	}
	if got := out.Get("X-Forwarded-Proto"); got != "" {
		t.Fatalf("expected X-Forwarded-Proto not to be forwarded, got %q", got)
	}
	if got := out.Get("Host"); got != "" {
		t.Fatalf("expected Host not to be forwarded, got %q", got)
	}
}

func TestForwardProtocolPassthroughHeaders_ForwardsFuturePrefixedHeaders(t *testing.T) {
	src := http.Header{}
	src.Add("OpenAI-Experimental-Feature", "a")
	src.Add("OpenAI-Experimental-Feature", "b")
	src.Set("Anthropic-New-Feature", "enabled")
	src.Set("X-Goog-New-Feature", "enabled")
	src.Set("X-Custom-Feature", "ignored")

	dst := http.Header{}
	forwardProtocolPassthroughHeaders(src, &dst)

	values := dst.Values("OpenAI-Experimental-Feature")
	if len(values) != 2 || values[0] != "a" || values[1] != "b" {
		t.Fatalf("expected OpenAI experimental header values to be preserved, got %#v", values)
	}
	if got := dst.Get("Anthropic-New-Feature"); got != "enabled" {
		t.Fatalf("expected Anthropic prefix header forwarded, got %q", got)
	}
	if got := dst.Get("X-Goog-New-Feature"); got != "enabled" {
		t.Fatalf("expected X-Goog prefix header forwarded, got %q", got)
	}
	if got := dst.Get("X-Custom-Feature"); got != "" {
		t.Fatalf("expected non-allowlisted header to stay filtered, got %q", got)
	}
}

func TestNewUpstreamRequestUsesInboundRequestContext(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	parentCtx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil).WithContext(parentCtx)
	c.Request = req

	upstream, err := newUpstreamRequest(c, http.MethodPost, "https://upstream.example/v1/chat/completions", nil)
	if err != nil {
		t.Fatalf("new upstream request: %v", err)
	}
	cancel()

	select {
	case <-upstream.Context().Done():
	default:
		t.Fatal("expected upstream request context to be cancelled with inbound request context")
	}
}

func TestDoRequestClassifiesInboundCancellation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	parentCtx, cancel := context.WithCancel(context.Background())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil).WithContext(parentCtx)

	upstream, err := http.NewRequestWithContext(parentCtx, http.MethodPost, "https://upstream.example/v1/images/generations", nil)
	if err != nil {
		t.Fatalf("new upstream request: %v", err)
	}
	cancel()

	_, err = doRequest(c, upstream, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
	if err == nil {
		t.Fatal("expected canceled request to fail")
	}
	var lazuErr *types.LazuError
	if !errors.As(err, &lazuErr) {
		t.Fatalf("expected LazuError, got %T: %v", err, err)
	}
	if got := lazuErr.GetErrorCode(); got != types.ErrorCodeClientCanceled {
		t.Fatalf("error code=%q want %q", got, types.ErrorCodeClientCanceled)
	}
	if lazuErr.StatusCode != types.StatusClientClosedRequest {
		t.Fatalf("status=%d want %d", lazuErr.StatusCode, types.StatusClientClosedRequest)
	}
	if !types.IsSkipRetryError(lazuErr) {
		t.Fatal("expected client cancellation to skip retry")
	}
	if types.IsRecordErrorLog(lazuErr) {
		t.Fatal("expected client cancellation not to create an upstream error log")
	}
}

func TestNewUpstreamRequestRejectsIncompleteURL(t *testing.T) {
	for _, target := range []string{"", "/v1/embeddings", "//example.com/v1/embeddings", "https:///v1/embeddings", "ftp://example.com/v1/embeddings"} {
		t.Run(target, func(t *testing.T) {
			req, err := newUpstreamRequest(nil, http.MethodPost, target, nil)
			if err == nil || !strings.Contains(err.Error(), "configure the channel base URL") || req != nil {
				t.Fatalf("expected actionable configuration error, got request=%v error=%v", req, err)
			}
		})
	}
}

func TestNewUpstreamRequestSendsEmbeddings(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/embeddings" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	req, err := newUpstreamRequest(nil, http.MethodPost, server.URL+"/v1/embeddings", strings.NewReader(`{"input":"hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestCodexHeaderPassthroughIsOptIn(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	c.Request.Header.Set("User-Agent", "Codex Desktop/0.147.0")
	c.Request.Header.Set("originator", "Codex Desktop")
	c.Request.Header.Set("session-id", "synthetic")
	for _, enabled := range []bool{false, true} {
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelOtherSettings: dto.ChannelOtherSettings{CodexClientOnly: enabled}}}
		dst := http.Header{}
		SetupApiRequestHeader(info, c, &dst)
		if (dst.Get("session-id") == "synthetic") != enabled {
			t.Fatal("passthrough ignored opt-in")
		}
	}
}

func TestSharedTransportRejectsRestrictedClientBeforeNetwork(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelOtherSettings: dto.ChannelOtherSettings{CodexClientOnly: true}}}
	req := httptest.NewRequest("POST", "https://must-not-contact.invalid/v1/responses", nil)
	_, err := DoRequest(c, req, info)
	if err == nil || !strings.Contains(err.Error(), "original Codex") {
		t.Fatalf("missing transport restriction: %v", err)
	}
	if common2.GetContextKeyBool(c, appconstant.ContextKeyProviderAttempted) {
		t.Fatal("rejection marked as upstream attempt")
	}
}

func TestClaudeCodeHeaderPassthroughIsOptIn(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	c.Request.Header.Set("User-Agent", "claude-cli/2.1.276 (external, cli)")
	c.Request.Header.Set("X-Claude-Code-Session-Id", "synthetic")
	c.Request.Header.Set("Authorization", "Bearer customer-key")
	for _, enabled := range []bool{false, true} {
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelOtherSettings: dto.ChannelOtherSettings{ClaudeCodeClientOnly: enabled}}}
		dst := http.Header{}
		SetupApiRequestHeader(info, c, &dst)
		if (dst.Get("X-Claude-Code-Session-Id") == "synthetic") != enabled {
			t.Fatal("passthrough ignored opt-in")
		}
		if (dst.Get("User-Agent") == "claude-cli/2.1.276 (external, cli)") != enabled {
			t.Fatal("User-Agent passthrough ignored opt-in")
		}
		if dst.Get("Authorization") != "" {
			t.Fatal("customer credential forwarded")
		}
	}
}

func TestSharedTransportRejectsNonClaudeCodeClientBeforeNetwork(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	c.Request.Header.Set("User-Agent", "Anthropic/Python 0.40.0")
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelOtherSettings: dto.ChannelOtherSettings{ClaudeCodeClientOnly: true}}}
	req := httptest.NewRequest("POST", "https://must-not-contact.invalid/v1/messages", nil)
	_, err := DoRequest(c, req, info)
	if err == nil || !strings.Contains(err.Error(), "Claude Code") {
		t.Fatalf("missing transport restriction: %v", err)
	}
	if common2.GetContextKeyBool(c, appconstant.ContextKeyProviderAttempted) {
		t.Fatal("rejection marked as upstream attempt")
	}
}

func TestForwardSessionHeaderIsOptInAndTenantScoped(t *testing.T) {
	gin.SetMode(gin.TestMode)

	makeContext := func(userID int, sessionID, source string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		c.Request.Header.Set("X-Session-Id", sessionID)
		if userID > 0 {
			common2.SetContextKey(c, appconstant.ContextKeyUserId, userID)
		}
		if sessionID != "" {
			common2.SetContextKey(c, appconstant.ContextKeySessionID, sessionID)
		}
		if source != "" {
			common2.SetContextKey(c, appconstant.ContextKeySessionSource, source)
		}
		return c
	}

	makeInfo := func(enabled bool, userID int, sessionID string) *relaycommon.RelayInfo {
		return &relaycommon.RelayInfo{
			UserId:    userID,
			SessionID: sessionID,
			ChannelMeta: &relaycommon.ChannelMeta{
				ChannelOtherSettings: dto.ChannelOtherSettings{ForwardSessionHeader: enabled},
			},
		}
	}

	// Disabled by default: never leaks or synthesizes X-Session-Id.
	cOff := makeContext(42, "ses_shared", "x-session-id")
	dstOff := http.Header{}
	SetupApiRequestHeader(makeInfo(false, 42, "ses_shared"), cOff, &dstOff)
	if got := dstOff.Get("X-Session-Id"); got != "" {
		t.Fatalf("expected empty X-Session-Id when opt-in disabled, got %q", got)
	}

	// Enabled with a real session: deterministic, opaque, and never raw.
	c1a := makeContext(42, "ses_shared", "x-session-id")
	dst1a := http.Header{}
	SetupApiRequestHeader(makeInfo(true, 42, "ses_shared"), c1a, &dst1a)
	got1a := dst1a.Get("X-Session-Id")
	if !strings.HasPrefix(got1a, "lazu-") || len(got1a) != len("lazu-")+32 {
		t.Fatalf("unexpected scoped X-Session-Id format: %q", got1a)
	}
	if strings.Contains(got1a, "ses_shared") {
		t.Fatalf("X-Session-Id must not expose raw session id: %q", got1a)
	}

	// Same user + same session across turns (even via different session sources
	// such as prompt_cache_key) produces the exact same header.
	c1b := makeContext(42, "ses_shared", "prompt_cache_key")
	dst1b := http.Header{}
	SetupApiRequestHeader(makeInfo(true, 0, ""), c1b, &dst1b) // also verifies gin context fallback
	if got1b := dst1b.Get("X-Session-Id"); got1b != got1a {
		t.Fatalf("expected stable X-Session-Id across turns, got %q want %q", got1b, got1a)
	}

	// Different tenant with identical raw session ID must not collide.
	c2 := makeContext(99, "ses_shared", "x-session-id")
	dst2 := http.Header{}
	SetupApiRequestHeader(makeInfo(true, 99, "ses_shared"), c2, &dst2)
	if got2 := dst2.Get("X-Session-Id"); got2 == "" || got2 == got1a {
		t.Fatalf("expected distinct tenant-scoped X-Session-Id, got %q (same as %q)", got2, got1a)
	}

	// Per-Key daily fallback, empty source, missing user, or empty session must be skipped.
	skipCases := []struct {
		name      string
		userID    int
		sessionID string
		source    string
	}{
		{"per-key fallback", 42, "token-7-20261210", "token"},
		{"missing source", 42, "ses_shared", ""},
		{"missing user", 0, "ses_shared", "x-session-id"},
		{"empty session", 42, "", "x-session-id"},
	}
	for _, tc := range skipCases {
		c := makeContext(tc.userID, tc.sessionID, tc.source)
		dst := http.Header{}
		SetupApiRequestHeader(makeInfo(true, tc.userID, tc.sessionID), c, &dst)
		if got := dst.Get("X-Session-Id"); got != "" {
			t.Fatalf("%s: expected X-Session-Id to be omitted, got %q", tc.name, got)
		}
	}

	// Explicit header_override pre-populated on dst must not be overwritten.
	cOverride := makeContext(42, "ses_shared", "x-session-id")
	dstOverride := http.Header{"X-Session-Id": []string{"explicit-override"}}
	SetupApiRequestHeader(makeInfo(true, 42, "ses_shared"), cOverride, &dstOverride)
	if got := dstOverride.Get("X-Session-Id"); got != "explicit-override" {
		t.Fatalf("expected explicit header override to win, got %q", got)
	}
}

func TestDoApiRequestForwardsTenantScopedSessionHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("X-Session-Id"))
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	adaptor := compatHTTPAdaptor{url: server.URL + "/v1/responses"}
	send := func(userID int, sessionID string) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{}`))
		c.Request.Header.Set("Content-Type", "application/json")
		common2.SetContextKey(c, appconstant.ContextKeyUserId, userID)
		common2.SetContextKey(c, appconstant.ContextKeySessionID, sessionID)
		common2.SetContextKey(c, appconstant.ContextKeySessionSource, "opencode")
		info := &relaycommon.RelayInfo{
			UserId:    userID,
			SessionID: sessionID,
			ChannelMeta: &relaycommon.ChannelMeta{
				ChannelOtherSettings: dto.ChannelOtherSettings{ForwardSessionHeader: true},
			},
		}
		resp, err := DoApiRequest(adaptor, c, info, strings.NewReader(`{}`))
		if err != nil {
			t.Fatalf("DoApiRequest failed: %v", err)
		}
		resp.Body.Close()
	}

	send(10, "ses_conv_1")
	send(10, "ses_conv_1")
	send(20, "ses_conv_1")

	if len(seen) != 3 {
		t.Fatalf("expected 3 upstream requests, got %d", len(seen))
	}
	if seen[0] == "" || seen[0] != seen[1] {
		t.Fatalf("expected matching non-empty X-Session-Id for same tenant session: %v", seen)
	}
	if seen[2] == "" || seen[2] == seen[0] {
		t.Fatalf("expected distinct X-Session-Id for second tenant: %v", seen)
	}
}

// A provider that queues a streamed request and only answers minutes later
// (often with a 429) is abandoned at the stream start deadline, and the
// failure is the provider's timeout, not a client that went away.
func TestDoRequestAbandonsStreamWhoseHeadersMissTheStartDeadline(t *testing.T) {
	gin.SetMode(gin.TestMode)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	defer close(release)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{}`))
	req, err := newUpstreamRequest(c, http.MethodPost, server.URL, strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	info := &relaycommon.RelayInfo{Execution: &relaycommon.Execution{}, IsStream: true, StreamStartDeadline: time.Now().Add(100 * time.Millisecond), ChannelMeta: &relaycommon.ChannelMeta{}}

	started := time.Now()
	_, err = doRequest(c, req, info)
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("waited %s for headers past the deadline", elapsed)
	}
	if d := info.LastDispatch(); d == nil || d.TimeoutPhase != "headers" {
		t.Fatal("missing header timeout")
	}
	var lazuErr *types.LazuError
	if !errors.As(err, &lazuErr) {
		t.Fatalf("expected LazuError, got %T: %v", err, err)
	}
	if got := lazuErr.GetErrorCode(); got != types.ErrorCodeUpstreamTimeout {
		t.Fatalf("error code=%q want %q", got, types.ErrorCodeUpstreamTimeout)
	}
	// 504 is what keeps the relay loop from starting another attempt on a
	// spent budget (classifyRelayRetryDecision: retryClassTimeout).
	if lazuErr.StatusCode != http.StatusGatewayTimeout {
		t.Fatalf("status=%d want %d", lazuErr.StatusCode, http.StatusGatewayTimeout)
	}
	if c.Request.Context().Err() != nil {
		t.Fatal("the deadline must end the attempt, not the client request")
	}
}

// The deadline covers the wait for headers only: a body that keeps arriving
// after it has passed is still read to the end.
func TestDoRequestKeepsReadingAStreamThatStartedBeforeTheDeadline(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"n\":1}\n\n")
		w.(http.Flusher).Flush()
		time.Sleep(300 * time.Millisecond)
		_, _ = io.WriteString(w, "data: {\"n\":2}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{}`))
	req, err := newUpstreamRequest(c, http.MethodPost, server.URL, strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	info := &relaycommon.RelayInfo{IsStream: true, StreamStartDeadline: time.Now().Add(100 * time.Millisecond), ChannelMeta: &relaycommon.ChannelMeta{}}

	resp, err := doRequest(c, req, info)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("body read failed after the deadline passed: %v", err)
	}
	if !strings.Contains(string(body), "[DONE]") {
		t.Fatalf("body was cut short: %q", body)
	}
}

// A non-streamed request carries its whole answer in the response, so its
// headers are not held to the deadline.
func TestDoRequestIgnoresStartDeadlineForNonStreamedRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{}`))
	req, err := newUpstreamRequest(c, http.MethodPost, server.URL, strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	info := &relaycommon.RelayInfo{StreamStartDeadline: time.Now().Add(50 * time.Millisecond), ChannelMeta: &relaycommon.ChannelMeta{}}

	resp, err := doRequest(c, req, info)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
}

// An upstream that redirects a keyed call to another origin fails the attempt
// as an upstream network error (502, retryable on another channel, and the
// reservation is refunded because nothing was sent to the client); the
// redirect target never sees the request.
func TestDoRequestRefusesARedirectToAnotherOrigin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var secondHits atomic.Int32
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondHits.Add(1)
	}))
	defer second.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, second.URL+"/v1/messages", http.StatusTemporaryRedirect)
	}))
	defer first.Close()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{}`))
	req, err := newUpstreamRequest(c, http.MethodPost, first.URL+"/v1/messages", strings.NewReader(`{"prompt":"synthetic"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("x-api-key", "synthetic-key")

	resp, err := doRequest(c, req, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
	if resp != nil {
		_ = resp.Body.Close()
		t.Fatalf("expected no response, got status %d", resp.StatusCode)
	}
	var lazuErr *types.LazuError
	if !errors.As(err, &lazuErr) {
		t.Fatalf("expected LazuError, got %T: %v", err, err)
	}
	if got := lazuErr.GetErrorCode(); got != types.ErrorCodeUpstreamNetworkError {
		t.Fatalf("error code=%q want %q", got, types.ErrorCodeUpstreamNetworkError)
	}
	if lazuErr.StatusCode != http.StatusBadGateway {
		t.Fatalf("status=%d want %d", lazuErr.StatusCode, http.StatusBadGateway)
	}
	if got := secondHits.Load(); got != 0 {
		t.Fatalf("redirect target received %d request(s)", got)
	}
}

func TestChannelCapacityDispatchGuardAndUsageReconciliation(t *testing.T) {
	const channelID = 9876560
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("X-Quota-Used-Percent", "65")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	cfg := &dto.QuotaPacingConfig{Enabled: true, Source: dto.QuotaSourceResponseHeader}
	setting := dto.ChannelSettings{MaxInFlight: 1, MaxRPM: 10, MaxTPM: 50}
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{
		ChannelId: channelID, ChannelSetting: setting, ChannelOtherSettings: dto.ChannelOtherSettings{QuotaPacing: cfg},
	}}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("1234567890123456"))
	ctx := c.Request.Context()
	if share, err := service.CheckChannelCapacity(ctx, channelID, setting, cfg, service.ChannelInputTokenEstimate(c)); share != 100 || err != nil {
		t.Fatalf("initial peek: share=%d, err=%v", share, err)
	}
	racer, err := service.ReserveChannelCapacity(ctx, channelID, setting, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer racer.Release()
	request := func() *http.Request {
		return httptest.NewRequest(http.MethodPost, server.URL, strings.NewReader("fixture"))
	}
	_, err = DoRequest(c, request(), info)
	var relayErr *types.LazuError
	var capacityErr *service.ChannelCapacityError
	if !errors.As(err, &relayErr) || !errors.As(relayErr.Err, &capacityErr) || capacityErr.Trigger != service.CapacityConcurrency {
		t.Fatalf("expected dispatch rejection, got %v", err)
	}
	if calls.Load() != 0 || common2.GetContextKeyBool(c, appconstant.ContextKeyProviderAttempted) {
		t.Fatal("capacity rejection dispatched or charged provider health")
	}
	common2.SetContextKey(c, appconstant.ContextKeyCapacityWaitChannel, channelID)
	time.AfterFunc(75*time.Millisecond, racer.Release)
	outbound, _ := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("fixture"))
	resp, err := DoRequest(c, outbound, info)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	service.ReconcileChannelUsage(c, &dto.Usage{InputTokens: 5, OutputTokens: 15})
	ch := &model.Channel{Id: channelID}
	ch.SetSetting(setting)
	ch.SetOtherSettings(info.ChannelOtherSettings)
	monitor, err := service.ChannelQuotaMonitor(ctx, ch, "1h")
	if err != nil || monitor.Wait.Admitted != 1 || monitor.Wait.SuccessPct != 100 || monitor.Wait.AverageMS < 50 || c.Writer.Written() || common2.GetContextKeyInt(c, appconstant.ContextKeyCapacityWaitChannel) != 0 {
		t.Fatalf("wait was not silent and single-use: %+v, %v", monitor.Wait, err)
	}
	runtime := service.ChannelQuotaRuntime(ctx, ch)
	if calls.Load() != 1 || runtime == nil || runtime.CurrentTPM != 21 || runtime.InFlight != 0 || runtime.PacingState != service.QuotaPaced {
		t.Fatalf("dispatch telemetry %+v, calls=%d", runtime, calls.Load())
	}
}

func TestCapacityWaitCanceledStreamStaysSilent(t *testing.T) {
	id := 20000000 + common2.GetRandomInt(1000000)
	setting := dto.ChannelSettings{MaxInFlight: 1}
	held, err := service.ReserveChannelCapacity(context.Background(), id, setting, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil).WithContext(ctx)
	common2.SetContextKey(c, appconstant.ContextKeyCapacityWaitChannel, id)
	info := &relaycommon.RelayInfo{IsStream: true, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: id, ChannelSetting: setting}}
	req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1/", nil)
	time.AfterFunc(50*time.Millisecond, cancel)
	_, err = DoRequest(c, req, info)
	var le *types.LazuError
	if !errors.As(err, &le) || le.GetErrorCode() != types.ErrorCodeClientCanceled || c.Writer.Written() || c.Writer.Header().Get("Content-Type") != "" || common2.GetContextKeyBool(c, appconstant.ContextKeyAnyProviderAttempted) {
		t.Fatalf("canceled wait wrote to the client or reached a provider: %v, %v", err, c.Writer.Header())
	}
	held.Release()
	r, err := service.ReserveChannelCapacity(context.Background(), id, setting, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	r.Release()
}

func TestCapturedStreamTail(t *testing.T) {
	const done = "data: [DONE]\n\n"
	const tail = ": trailer\n\n"
	for _, name := range []string{"completed", "aggregate", "disconnect", "truncated"} {
		t.Run(name, func(t *testing.T) {
			j, err := capture.New(capture.Config{Dir: t.TempDir() + "/capture", Key: make([]byte, 32), KeepDays: 7})
			if err != nil {
				t.Fatal(err)
			}
			ref := capture.Ref{ID: common2.GenerateRequestID(), Actor: 1, Project: 1, Started: time.Now().Unix()}
			s, err := j.Start(ref)
			if err != nil {
				t.Fatal(err)
			}
			prefix := done
			if name == "disconnect" {
				prefix = "data: partial\n\n"
			}
			gate := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, prefix)
				w.(http.Flusher).Flush()
				select {
				case <-gate:
					if name == "truncated" {
						panic(http.ErrAbortHandler)
					}
					_, _ = io.WriteString(w, tail)
				case <-r.Context().Done():
				}
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(capture.WithSession(t.Context(), s), 3*time.Second)
			defer cancel()
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
			req, err := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			info := &relaycommon.RelayInfo{IsStream: name != "aggregate", Aggregating: name == "aggregate", ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 9876591}}
			resp, err := DoRequest(c, req, info)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = io.ReadFull(resp.Body, make([]byte, len(prefix))); err != nil {
				t.Fatal(err)
			}
			if name != "disconnect" {
				if name == "aggregate" {
					replaceJSONBody(resp, []byte("{}"))
					_ = resp.Body.Close()
				} else {
					service.RecycleCompletedResponse(resp)
				}
				// The HTTP handler exits before the provider finishes the transfer.
				cancel()
				s.End()
				if name == "completed" {
					time.Sleep(100 * time.Millisecond)
				}
				close(gate)
			} else {
				cancel()
				if _, err = resp.Body.Read(make([]byte, 1)); !errors.Is(err, context.Canceled) {
					t.Fatalf("disconnect lost: %v", err)
				}
				_ = resp.Body.Close()
				s.End()
			}
			wait, stop := context.WithTimeout(t.Context(), 2*time.Second)
			defer stop()
			if err = j.Drain(wait); err != nil {
				t.Fatal(err)
			}
			m, err := j.Inspect(wait, ref)
			if err != nil || len(m.Bodies) != 2 {
				t.Fatalf("manifest %v %+v", err, m)
			}
			for _, b := range m.Bodies {
				if b.Side == capture.UpstreamResponse {
					complete := name == "completed" || name == "aggregate"
					if b.Complete != complete || complete && b.Bytes != int64(len(done+tail)) || !complete && b.Reason == "" {
						t.Fatalf("unexpected upstream capture: %+v", b)
					}
					return
				}
			}
			t.Fatal("no captured response")
		})
	}
}
