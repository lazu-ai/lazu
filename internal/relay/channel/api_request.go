package channel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"time"

	"github.com/lazu-ai/lazu/internal/capture"
	common2 "github.com/lazu-ai/lazu/internal/common"
	appconstant "github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/logger"
	"github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/relay/constant"
	"github.com/lazu-ai/lazu/internal/relay/helper"
	"github.com/lazu-ai/lazu/internal/relay/metrics"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/setting/operation_setting"
	"github.com/lazu-ai/lazu/internal/types"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func SetupApiRequestHeader(info *common.RelayInfo, c *gin.Context, req *http.Header) {
	if info.RelayMode == constant.RelayModeAudioTranscription || info.RelayMode == constant.RelayModeAudioTranslation {
		// multipart/form-data
	} else if info.RelayMode == constant.RelayModeRealtime {
		// websocket
	} else {
		req.Set("Content-Type", c.Request.Header.Get("Content-Type"))
		req.Set("Accept", c.Request.Header.Get("Accept"))
		if info.IsStream && c.Request.Header.Get("Accept") == "" {
			req.Set("Accept", "text/event-stream")
		}
	}

	forwardProtocolPassthroughHeaders(c.Request.Header, req)
	if info.ChannelMeta != nil && info.ChannelOtherSettings.CodexClientOnly && common2.IsCodexResponsesRequest(c.Request) {
		common2.ForwardCodexHeaders(c.Request.Header, *req)
	}
	if info.ChannelMeta != nil && info.ChannelOtherSettings.ClaudeCodeClientOnly && common2.IsClaudeCodeRequest(c.Request) {
		common2.ForwardClaudeCodeHeaders(c.Request.Header, *req)
	}
	if info.ChannelMeta != nil && info.ChannelOtherSettings.ForwardSessionHeader && req.Get(upstreamSessionHeader) == "" {
		if sessionHeader := tenantScopedSessionHeader(info, c); sessionHeader != "" {
			req.Set(upstreamSessionHeader, sessionHeader)
		}
	}
}

const (
	upstreamSessionHeader      = "X-Session-Id"
	sessionSourceTokenFallback = "token"
)

// tenantScopedSessionHeader hashes the authenticated user ID and resolved
// session ID into an opaque upstream X-Session-Id value. Per-Key daily
// fallbacks (source "token") and requests without an explicit session source
// are skipped so unrelated calls on one key are not pinned to a single
// upstream credential and upstream prefix-matching remains effective.
func tenantScopedSessionHeader(info *common.RelayInfo, c *gin.Context) string {
	if info == nil || c == nil {
		return ""
	}
	userID := info.UserId
	if userID <= 0 {
		userID = common2.GetContextKeyInt(c, appconstant.ContextKeyUserId)
	}
	if userID <= 0 {
		return ""
	}
	source := strings.TrimSpace(common2.GetContextKeyString(c, appconstant.ContextKeySessionSource))
	if source == "" || source == sessionSourceTokenFallback {
		return ""
	}
	sessionID := strings.TrimSpace(info.SessionID)
	if sessionID == "" {
		sessionID = strings.TrimSpace(common2.GetContextKeyString(c, appconstant.ContextKeySessionID))
	}
	if sessionID == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("lazu:session:v1:%d\x00%s", userID, sessionID)))
	return "lazu-" + hex.EncodeToString(sum[:16])
}

// clientRestrictionError refuses a request the source's client restriction
// does not admit. The selector already filters these out; this is the last
// line before bytes leave the gateway.
func clientRestrictionError(c *gin.Context, info *common.RelayInfo) error {
	if info.ChannelMeta == nil {
		return nil
	}
	if info.ChannelOtherSettings.CodexClientOnly && (c == nil || !common2.IsCodexResponsesRequest(c.Request)) {
		return errors.New("channel requires an original Codex Responses request")
	}
	if info.ChannelOtherSettings.ClaudeCodeClientOnly && (c == nil || !common2.IsClaudeCodeRequest(c.Request)) {
		return errors.New("channel requires a Claude Code request")
	}
	return nil
}

var passthroughHeaderPrefixes = []string{
	"openai-",
	"anthropic-",
	"x-goog-",
}

// blockedAnthropicBetaFlags 已知会导致第三方上游（经销商、Bedrock、Azure）报错的 beta flag 黑名单
// 发现新的不兼容 flag 时在此处追加
var blockedAnthropicBetaFlags = map[string]struct{}{
	"adaptive-thinking-2025-11-24": {},
}

// FilterAnthropicBeta 过滤 anthropic-beta header 中不兼容的 beta flag
func FilterAnthropicBeta(betaHeader string) string {
	if betaHeader == "" {
		return ""
	}
	var filtered []string
	for _, flag := range strings.Split(betaHeader, ",") {
		flag = strings.TrimSpace(flag)
		if flag == "" {
			continue
		}
		if _, blocked := blockedAnthropicBetaFlags[flag]; blocked {
			continue
		}
		filtered = append(filtered, flag)
	}
	return strings.Join(filtered, ",")
}

var blockedPassthroughHeaders = map[string]struct{}{
	"authorization":       {},
	"proxy-authorization": {},
	"x-api-key":           {},
	"api-key":             {},
	"x-goog-api-key":      {},
	"cookie":              {},
	"x-forwarded-for":     {},
	"x-forwarded-proto":   {},
	"host":                {},
}

// forwardProtocolPassthroughHeaders forwards protocol-level compatibility headers.
// It intentionally blocks credential headers to avoid leaking caller secrets upstream.
func forwardProtocolPassthroughHeaders(src http.Header, dst *http.Header) {
	for key, values := range src {
		if len(values) == 0 {
			continue
		}

		lowerKey := strings.ToLower(key)
		if _, blocked := blockedPassthroughHeaders[lowerKey]; blocked {
			continue
		}

		allowed := false
		for _, prefix := range passthroughHeaderPrefixes {
			if strings.HasPrefix(lowerKey, prefix) {
				allowed = true
				break
			}
		}
		if !allowed {
			continue
		}

		// 对 anthropic-beta header 做黑名单过滤
		if lowerKey == "anthropic-beta" {
			dst.Del(key)
			for _, value := range values {
				filtered := FilterAnthropicBeta(value)
				if filtered != "" {
					dst.Add(key, filtered)
				}
			}
			continue
		}

		dst.Del(key)
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}

// ProcessHeaderOverride resolves the channel headers for inference and file requests.
func ProcessHeaderOverride(info *common.RelayInfo) (map[string]string, error) {
	headerOverride := make(map[string]string)
	for k, v := range info.HeadersOverride {
		str, ok := v.(string)
		if !ok {
			return nil, types.NewError(nil, types.ErrorCodeChannelHeaderOverrideInvalid)
		}

		// 替换支持的变量
		if strings.Contains(str, "{api_key}") {
			str = strings.ReplaceAll(str, "{api_key}", info.ApiKey)
		}

		headerOverride[k] = str
	}
	return headerOverride, nil
}

func DoApiRequest(a BaseAdaptor, c *gin.Context, info *common.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	requestBody, release, err := planAggregation(info, requestBody)
	if err != nil {
		return nil, err
	}
	handedOff := false
	defer func() {
		if !handedOff {
			release()
		}
	}()
	fullRequestURL, err := a.GetRequestURL(info)
	if err != nil {
		return nil, fmt.Errorf("get request url failed: %w", err)
	}
	requestBody, err = capUpstreamEffort(c, info, fullRequestURL, requestBody)
	if err != nil {
		return nil, err
	}
	req, err := newUpstreamRequest(c, c.Request.Method, fullRequestURL, requestBody)
	if err != nil {
		return nil, fmt.Errorf("new request failed: %w", err)
	}
	headers := req.Header
	headerOverride, err := ProcessHeaderOverride(info)
	if err != nil {
		return nil, err
	}
	for key, value := range headerOverride {
		headers.Set(key, value)
	}
	err = a.SetupRequestHeader(c, &headers, info)
	if err != nil {
		return nil, fmt.Errorf("setup request header failed: %w", err)
	}
	// Adapter and channel headers are final now; keep their betas and add the
	// capability required by the final Claude effort payload exactly once.
	if c.GetBool(effortBetaRequiredContext) && !hasBeta(req.Header, claudeEffortBeta) {
		req.Header.Add("anthropic-beta", claudeEffortBeta)
	}
	// Check the final wire request, after every header writer, on both the
	// raw-body and DTO paths. This must run before provider-attempt telemetry.
	if err := applyClaudeSystemBetaCompatibility(c, req, info); err != nil {
		return nil, err
	}
	if err := applyClaudeBedrockCompatibility(c, req, info); err != nil {
		return nil, err
	}
	if info.Aggregating {
		req.Header.Set("Accept", "text/event-stream")
	}
	resp, err := doRequest(c, req, info)
	if err != nil {
		return nil, fmt.Errorf("do request failed: %w", err)
	}
	if err := matchTextResponse(c, info, resp); err != nil {
		return nil, err
	}
	if info.Aggregating {
		resp.Body = &capacityReadCloser{ReadCloser: resp.Body, release: release}
		handedOff = true
	}
	return resp, nil
}

func DoFormRequest(a BaseAdaptor, c *gin.Context, info *common.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	fullRequestURL, err := a.GetRequestURL(info)
	if err != nil {
		return nil, fmt.Errorf("get request url failed: %w", err)
	}
	req, err := newUpstreamRequest(c, c.Request.Method, fullRequestURL, requestBody)
	if err != nil {
		return nil, fmt.Errorf("new request failed: %w", err)
	}
	// set form data
	req.Header.Set("Content-Type", c.Request.Header.Get("Content-Type"))
	headers := req.Header
	headerOverride, err := ProcessHeaderOverride(info)
	if err != nil {
		return nil, err
	}
	for key, value := range headerOverride {
		headers.Set(key, value)
	}
	err = a.SetupRequestHeader(c, &headers, info)
	if err != nil {
		return nil, fmt.Errorf("setup request header failed: %w", err)
	}
	resp, err := doRequest(c, req, info)
	if err != nil {
		return nil, fmt.Errorf("do request failed: %w", err)
	}
	return resp, nil
}

func DoWssRequest(a BaseAdaptor, c *gin.Context, info *common.RelayInfo, requestBody io.Reader) (*websocket.Conn, error) {
	if err := clientRestrictionError(c, info); err != nil {
		return nil, err
	}

	fullRequestURL, err := a.GetRequestURL(info)
	if err != nil {
		return nil, fmt.Errorf("get request url failed: %w", err)
	}
	targetHeader := http.Header{}
	headerOverride, err := ProcessHeaderOverride(info)
	if err != nil {
		return nil, err
	}
	for key, value := range headerOverride {
		targetHeader.Set(key, value)
	}
	err = a.SetupRequestHeader(c, &targetHeader, info)
	if err != nil {
		return nil, fmt.Errorf("setup request header failed: %w", err)
	}
	targetHeader.Set("Content-Type", c.Request.Header.Get("Content-Type"))
	reservation, err := reserveRelayChannel(c, requestContext(c), info)
	if err != nil {
		return nil, err
	}
	common2.SetContextKey(c, appconstant.ContextKeyProviderAttempted, true)
	common2.SetContextKey(c, appconstant.ContextKeyAnyProviderAttempted, true)
	targetConn, response, err := websocket.DefaultDialer.DialContext(requestContext(c), fullRequestURL, targetHeader)
	if response != nil {
		reservation.ObserveUpstreamResponse(response.StatusCode, response.Header)
	}
	if err != nil {
		reservation.Release()
		return nil, fmt.Errorf("dial failed to %s: %w", fullRequestURL, err)
	}

	// send request body
	//all, err := io.ReadAll(requestBody)
	//err = service.WssString(c, targetConn, string(all))
	return targetConn, nil
}

// A ping may commit the client's response. Join the only writer before
// handing the response back to the relay, including on error or cancellation.
func startPingKeepAlive(c *gin.Context, interval time.Duration) func() {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 120*time.Minute)
	done := make(chan struct{})
	if interval <= 0 {
		interval = helper.DefaultPingInterval
	}
	common2.SafeCtxGo(ctx, "sse-ping-keepalive", func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		rc := http.NewResponseController(c.Writer)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if ctx.Err() != nil {
					return
				}
				_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
				err := helper.PingData(c)
				_ = rc.SetWriteDeadline(time.Time{})
				if err != nil {
					return
				}
			}
		}
	})
	return func() { cancel(); <-done }
}

func DoRequest(c *gin.Context, req *http.Request, info *common.RelayInfo) (*http.Response, error) {
	return doRequest(c, req, info)
}

func newUpstreamRequest(c *gin.Context, method string, url string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(requestContext(c), method, url, body)
	if err != nil {
		return nil, err
	}
	if (req.URL.Scheme != "http" && req.URL.Scheme != "https") || req.URL.Hostname() == "" {
		return nil, errors.New("invalid upstream URL: configure the channel base URL with an http:// or https:// scheme and a host")
	}
	return req, nil
}

func requestContext(c *gin.Context) context.Context {
	if c != nil && c.Request != nil {
		return c.Request.Context()
	}
	return context.Background()
}

func reserveRelayChannel(c *gin.Context, ctx context.Context, info *common.RelayInfo) (*service.ChannelReservation, error) {
	defer common2.StartRelayPhase(c, "gateway_channel_admission_ms").Finish()
	reserve := service.ReserveChannelCapacity
	waiting := info.ChannelId > 0 && common2.GetContextKeyInt(c, appconstant.ContextKeyCapacityWaitChannel) == info.ChannelId
	if waiting {
		common2.SetContextKey(c, appconstant.ContextKeyCapacityWaitChannel, 0)
		reserve = service.WaitForChannelCapacity
	}
	if info.UpstreamStreaming() {
		ctx = service.WithFirstOutputWait(ctx, firstOutputLimit(info))
	}
	reservation, err := reserve(service.WithPoolModel(ctx, info.OriginModelName, info.UsingGroup), info.ChannelId, info.ChannelSetting,
		info.ChannelOtherSettings.QuotaPacing, service.ChannelInputTokenEstimate(c))
	if err != nil {
		if waiting && ctx.Err() != nil {
			return nil, service.UpstreamReadError(c, ctx.Err())
		}
		var exhausted *service.ChannelCapacityError
		if waiting && !errors.As(err, &exhausted) {
			err = &service.ChannelCapacityError{Trigger: service.CapacityConcurrency, RetryAfter: time.Second}
		}
		if errors.As(err, &exhausted) {
			seconds := int((exhausted.RetryAfter + time.Second - 1) / time.Second)
			common2.SetContextKey(c, appconstant.ContextKeyUpstreamRetryAfter, seconds)
			if !c.Writer.Written() {
				c.Header("Retry-After", fmt.Sprint(seconds))
			}
			return nil, types.NewError(err, types.ErrorCodeUpstreamCapacity, types.ErrOptionWithSkipRetry())
		}
		return nil, types.NewError(err, types.ErrorCodeInternalError)
	}
	service.SetChannelReservation(c, reservation)
	return reservation, nil
}

func doRequest(c *gin.Context, req *http.Request, info *common.RelayInfo) (*http.Response, error) {
	if err := clientRestrictionError(c, info); err != nil {
		return nil, err
	}

	attemptCtx, disarmStartDeadline, endAttempt := withStreamStartDeadline(requestContext(c), info)
	req = req.WithContext(attemptCtx)

	var client *http.Client
	var err error
	if info.ChannelSetting.Proxy != "" {
		if info.UpstreamStreaming() {
			client, err = service.NewStreamingProxyHttpClient(info.ChannelSetting.Proxy)
		} else {
			client, err = service.NewProxyHttpClient(info.ChannelSetting.Proxy)
		}
		if err != nil {
			return nil, fmt.Errorf("new proxy http client failed: %w", err)
		}
	} else if info.UpstreamStreaming() {
		client = service.GetRelayStreamingHttpClient()
	} else {
		client = service.GetRelayHttpClient()
	}

	// This is the exact boundary between gateway-local request preparation and
	// an upstream provider attempt. Health telemetry must not charge failures
	// before this line to the selected channel.
	capacityStarted := time.Now()
	reservation, capacityErr := reserveRelayChannel(c, req.Context(), info)
	if capacityErr != nil {
		endAttempt()
		if errors.Is(context.Cause(attemptCtx), common.ErrStreamStartDeadline) {
			// A retry may start with little of the budget left and spend it
			// waiting on capacity admission; that is still a timeout.
			return nil, streamStartDeadlineError(c)
		}
		return nil, capacityErr
	}
	if req.Context().Err() != nil {
		reservation.Release()
		endAttempt()
		return nil, service.UpstreamReadError(c, req.Context().Err())
	}
	if info.ParentMediaJobID != "" {
		req.Header.Set("Idempotency-Key", info.ParentMediaJobID)
	}
	if info.MediaSubmissionKey != "" {
		req.Header.Set("Prefer", "respond-async")
		req.Header.Set("Idempotency-Key", info.MediaSubmissionKey)
	}
	dispatch, denied := info.BeginDispatch()
	if denied != nil {
		reservation.Release()
		endAttempt()
		return nil, denied
	}
	if dispatch != nil {
		dispatch.CapacityUS = time.Since(capacityStarted).Microseconds()
		dispatch.KeyIndex = common2.GetContextKeyInt(c, appconstant.ContextKeyChannelMultiKeyIndex)
		if dispatch.Sequence > 1 {
			c.Header("X-Lazu-Retries", fmt.Sprint(dispatch.Sequence-1))
		}
	}
	req, finishTrace := dispatch.Trace(req)
	if info.IsStream {
		helper.SetEventStreamHeaders(c)
		settings := operation_setting.GetGeneralSetting()
		if settings.PingIntervalEnabled && !info.DisablePing {
			stop := startPingKeepAlive(c, time.Duration(settings.PingIntervalSeconds)*time.Second)
			defer stop()
		}
	}
	if info.IsGeneration() {
		// A replayable body plus an Idempotency-Key allows net/http to issue
		// an invisible second send. Route all replays through the common policy.
		req.GetBody = nil
		once := *client
		once.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &once
	}
	common2.SetContextKey(c, appconstant.ContextKeyProviderAttempted, true)
	common2.SetContextKey(c, appconstant.ContextKeyAnyProviderAttempted, true)
	if info.RelayFormat == types.RelayFormatDecisions {
		common2.SetContextKey(c, appconstant.ContextKeyDecisionUpstreamStartedAt, time.Now())
		metrics.Default.OnPreCall(info.ChannelId)
	}
	timing := common2.EnsureRelayTiming(c)
	// Pool/dial/TLS waits are gateway preparation. Start the provider interval
	// only when the request headers have been written onto the transport.
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), common2.UpstreamClientTrace(timing)))
	outbound := req
	if info.UpstreamStreaming() && capture.From(req.Context()) != nil {
		ctx, release := service.WithResponseDrain(req.Context())
		outbound = req.WithContext(ctx)
		end := endAttempt
		endAttempt = func() {
			release()
			end()
		}
	}
	resp, err := capture.Do(client, outbound)
	finishTrace(resp)
	if err == nil && !disarmStartDeadline() {
		// The deadline fired between the headers arriving and the disarm:
		// the attempt context is being cancelled, so the body is unreadable.
		_ = resp.Body.Close()
		resp, err = nil, common.ErrStreamStartDeadline
	}
	if err != nil {
		reservation.Release()
		endAttempt()
		if errors.Is(err, common.ErrStreamStartDeadline) || errors.Is(context.Cause(attemptCtx), common.ErrStreamStartDeadline) {
			if dispatch != nil {
				dispatch.TimeoutPhase = "headers"
			}
			// Checked before the client-cancel branch below: the attempt
			// context was cancelled by the deadline, not by the client, and
			// a slow provider must not be recorded as a client that left.
			return nil, streamStartDeadlineError(c)
		}
		if errors.Is(err, context.Canceled) && errors.Is(req.Context().Err(), context.Canceled) {
			logger.LogWarn(c, "upstream request stopped because the client canceled the request")
			return nil, types.NewError(
				err,
				types.ErrorCodeClientCanceled,
				types.ErrOptionWithSkipRetry(),
				types.ErrOptionWithNoRecordErrorLog(),
				types.ErrOptionWithHideErrMsg("request canceled by client"),
				types.ErrOptionWithDetails(map[string]string{"raw_message": common2.MaskSensitiveInfo(err.Error())}),
			)
		}
		logger.LogError(c, "do request failed: "+err.Error())
		code := types.ErrorCodeUpstreamNetworkError
		hidden := "upstream provider connection error"
		if errors.Is(err, service.ErrRedirectLeftOrigin) {
			// The channel key is not sent past the redirect; the attempt
			// fails like an unreachable upstream and may move on to
			// another channel.
			hidden = "upstream provider redirected to a different origin"
		} else if errors.Is(err, context.DeadlineExceeded) || strings.Contains(strings.ToLower(err.Error()), "timeout") {
			code = types.ErrorCodeUpstreamTimeout
		}
		return nil, types.NewError(
			err,
			code,
			types.ErrOptionWithHideErrMsg(hidden),
			types.ErrOptionWithDetails(map[string]string{"raw_message": common2.MaskSensitiveInfo(err.Error())}),
		)
	}
	if resp == nil {
		reservation.Release()
		endAttempt()
		return nil, errors.New("resp is nil")
	}
	reservation.ObserveUpstreamResponse(resp.StatusCode, resp.Header)
	helper.BeginOpenRouterReceipt(c, req.URL, info)
	resp.Body = ReleaseOnClose(resp.Body, func() {
		reservation.Release()
		endAttempt()
	})

	_ = req.Body.Close()
	_ = c.Request.Body.Close()
	return resp, nil
}

// withStreamStartDeadline bounds how long a streamed attempt waits for its
// upstream's response headers. A provider that queues a request and answers
// with a 429 minutes later would otherwise hold the client for as long as
// RELAY_TIMEOUT allows, while the SSE pings keep both connections alive. The
// deadline cancels the attempt context with ErrStreamStartDeadline; disarm
// stops it once the headers are in, and reports false if it already fired.
// The context lives on for the body and ends with endAttempt.
func withStreamStartDeadline(parent context.Context, info *common.RelayInfo) (ctx context.Context, disarm func() bool, endAttempt func()) {
	if info != nil && info.Aggregating {
		ctx, cancel := context.WithCancelCause(parent)
		timer := time.AfterFunc(90*time.Second, func() { cancel(common.ErrStreamStartDeadline) })
		return ctx, timer.Stop, func() { timer.Stop(); cancel(context.Canceled) }
	}
	if info == nil || !info.IsStream || info.StreamStartDeadline.IsZero() {
		return parent, func() bool { return true }, func() {}
	}
	ctx, cancel := context.WithCancelCause(parent)
	timer := time.AfterFunc(time.Until(info.StreamStartDeadline), func() { cancel(common.ErrStreamStartDeadline) })
	return ctx, timer.Stop, func() {
		timer.Stop()
		cancel(context.Canceled)
	}
}

func streamStartDeadlineError(c *gin.Context) *types.LazuError {
	logger.LogError(c, "upstream sent no response headers before the stream start deadline")
	return types.NewError(
		common.ErrStreamStartDeadline,
		types.ErrorCodeUpstreamTimeout,
		types.ErrOptionWithHideErrMsg("upstream provider did not respond in time"),
	)
}

// ReleaseOnClose runs release once after the response body is closed.
// Keep the lease until then, even after the provider sends its headers.
func ReleaseOnClose(body io.ReadCloser, release func()) io.ReadCloser {
	return &capacityReadCloser{ReadCloser: body, release: release}
}

type capacityReadCloser struct {
	io.ReadCloser
	release func()
	once    sync.Once
}

func (body *capacityReadCloser) Close() error {
	err := body.ReadCloser.Close()
	body.once.Do(body.release)
	return err
}
