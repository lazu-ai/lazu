package channel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/anthropic_messages"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/assembly"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/gemini"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/openai_chat"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/openai_responses"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/relay/helper"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const maxAggregateBytes = 16 << 20
const maxAggregateEvents = 65536

// Reserve before dispatch. Saturation keeps the native JSON plan, and can
// never cause a second POST. Includes partial events and decompressed bytes.
var (
	aggregateSlots    = make(chan struct{}, 24)
	reservedAggregate atomic.Int64
	shadowSlots       = make(chan struct{}, 8)
	// Only used after receiving an unexpected complete JSON response.
	// Shadow observation must never consume this recovery budget.
	fallbackSlots = make(chan struct{}, 8)
)

// Reserve the response wire limit plus two request-sized rewrite buffers.
// This limits admitted bytes, not heap use by codecs or shadow observers.
const aggregateBudget = 400 << 20

func reserveAggregate(size int) (func(), bool) {
	if size < 0 || size > maxAggregateBytes {
		return nil, false
	}
	select {
	case aggregateSlots <- struct{}{}:
	default:
		return nil, false
	}
	n := int64(maxAggregateBytes + 2*size)
	if reservedAggregate.Add(n) > aggregateBudget {
		reservedAggregate.Add(-n)
		<-aggregateSlots
		return nil, false
	}
	return sync.OnceFunc(func() { reservedAggregate.Add(-n); <-aggregateSlots }), true
}

func assembler(info *relaycommon.RelayInfo) assembly.Assembler {
	n := info.ProtocolRequest.Sampling.N.Value
	switch info.ProtocolPlan.UpstreamProtocol.Family {
	case textgen.ProtocolOpenAIChat:
		return &openai_chat.Assembler{WantChoices: n}
	case textgen.ProtocolOpenAIResponses:
		return &openai_responses.Assembler{}
	case textgen.ProtocolAnthropic:
		return &anthropic_messages.Assembler{}
	case textgen.ProtocolGemini:
		return &gemini.Assembler{WantChoices: n}
	}
	return nil
}

// Stateless profiles are scoped by protocol pair and dialect. Only admit
// known features; new feature bits require an explicit compatibility review.
func aggregationFeatures(f textgen.FeatureSet, rule *dto.StreamAggregationRule) bool {
	for id := textgen.FeatureID(0); f != 0; id, f = id+1, f>>1 {
		if f&1 == 0 {
			continue
		}
		if rule.Stateless {
			switch id {
			case textgen.FeatureDeveloperRole, textgen.FeatureInputImage,
				textgen.FeatureFunctionTools, textgen.FeatureParallelTools, textgen.FeatureToolResult,
				textgen.FeatureJSONOutput, textgen.FeatureJSONSchema, textgen.FeatureStrictSchema,
				textgen.FeatureReasoningEffort, textgen.FeatureReasoningSummary, textgen.FeatureReasoningBudget,
				textgen.FeatureTemperature, textgen.FeatureTopP, textgen.FeatureTopK, textgen.FeatureSeed, textgen.FeatureStop:
				continue
			}
		}
		if id > textgen.FeatureEndpointGemini || !slices.Contains(rule.Features, id.String()) {
			return false
		}
	}
	return true
}

func aggregationRule(info *relaycommon.RelayInfo, body io.Reader) *dto.StreamAggregationRule {
	if info == nil || info.ChannelMeta == nil || info.ProtocolPlan == nil || info.ProtocolRequest == nil || info.Execution == nil {
		return nil
	}
	info.AggregationDecision = "unconfigured"
	if len(info.ChannelOtherSettings.StreamAggregation) == 0 {
		return nil
	}
	info.AggregationDecision = "unsafe"
	p := info.ProtocolPlan
	if len(p.Warnings) > 0 || p.ChannelID != 0 && p.ChannelID != info.ChannelId {
		return nil
	}
	// Opaque extensions, server state and hosted tools need native execution.
	f := p.Features
	for _, id := range []textgen.FeatureID{textgen.FeatureUnknownField, textgen.FeatureInputReference, textgen.FeatureHostedToolNativeOnly, textgen.FeatureHostedWebSearch, textgen.FeatureStore, textgen.FeaturePreviousResponse, textgen.FeatureConversation, textgen.FeaturePromptTemplate, textgen.FeatureOpaqueInputItem, textgen.FeatureIncludeUnsupported} {
		if f.Has(id) {
			return nil
		}
	}
	if info.ProtocolRequest.Lifecycle.Store.Value || len(info.ProtocolRequest.Raw.UnknownFields) > 0 {
		return nil
	}
	size, ok := body.(interface{ Len() int })
	if !ok || size.Len() > maxAggregateBytes {
		info.AggregationDecision = "size"
		return nil
	}
	for _, id := range []textgen.FeatureID{textgen.FeatureEndpointChat, textgen.FeatureEndpointResponses, textgen.FeatureEndpointMessages, textgen.FeatureEndpointGemini, textgen.FeatureStream, textgen.FeatureStreamUsage, textgen.FeatureInputText, textgen.FeatureMaxOutput} {
		f &^= 1 << id
	}

	info.AggregationDecision = "scope"
	for i := range info.ChannelOtherSettings.StreamAggregation {
		rule := &info.ChannelOtherSettings.StreamAggregation[i]
		// Planning uses the incoming model before the adaptor maps it.
		// Admit a mapped plan only when the rule pins both names.
		client, model := rule.ClientModel, rule.Model
		if rule.ModelPairs != nil {
			client = info.OriginModelName
			model = rule.ModelPairs[client]
			if client == "" || model == "" || rule.Model != "" || rule.ClientModel != "" {
				continue
			}
		}
		if client != "" && client != info.OriginModelName {
			continue
		}
		if p.UpstreamModel != "" && p.UpstreamModel != info.UpstreamModelName &&
			(!info.IsModelMapped || client != p.UpstreamModel) {
			continue
		}
		if rule.Shadow != info.IsStream || model != info.UpstreamModelName || rule.Dialect != p.UpstreamProtocol.Dialect || rule.Client != string(p.ClientProtocol.Family) || rule.Upstream != string(p.UpstreamProtocol.Family) {
			continue
		}
		if rule.MaxRequestBytes > 0 && size.Len() > rule.MaxRequestBytes {
			info.AggregationDecision = "size"
			continue
		}
		if !aggregationFeatures(f, rule) {
			info.AggregationDecision = "features"
			continue
		}
		if rule.Percent < 0 || rule.Percent > 100 || (rule.RolloutScope != "" && rule.RolloutScope != "request" && rule.RolloutScope != "cohort") {
			info.AggregationDecision = "invalid"
			return nil
		}
		if rule.CanaryProjectID > 0 && info.ProjectID == rule.CanaryProjectID {
			info.AggregationDecision = "canary"
			return rule
		}
		if rule.Percent == 0 {
			info.AggregationDecision = "disabled"
			return nil
		}
		var key string
		if rule.RolloutScope == "request" {
			if info.RequestID == "" {
				info.AggregationDecision = "missing_id"
				return nil
			}
			key = info.RequestID
		} else {
			// Preserve existing cohorts across upgrades.
			key = fmt.Sprintf("%d/%d/%d/%s/%s/%s/%d", info.UserId, info.TokenId, info.ChannelId, model, rule.Client, rule.Upstream, f)
		}
		if common.RolloutBucket(key) >= rule.Percent {
			info.AggregationDecision = "sample_miss"
			return nil
		}
		info.AggregationDecision = "sample_hit"
		return rule
	}
	return nil
}

func planAggregation(info *relaycommon.RelayInfo, body io.Reader) (io.Reader, *dto.StreamAggregationRule, func(), error) {
	info.Aggregating = false
	info.ShadowEvent = nil
	info.AggregationDecision = ""
	defer func() {
		if info.AggregationDecision != "" {
			mode := "sync"
			if info.IsStream {
				mode = "stream"
			}
			common.IncrementOperationalCounter("aggregation." + mode + "." + info.AggregationDecision)
		}
	}()
	rule := aggregationRule(info, body)
	if rule == nil {
		return body, nil, func() {}, nil
	}
	a := assembler(info)
	if a == nil {
		info.AggregationDecision = "unsupported"
		return body, nil, func() {}, nil
	}
	release := func() {}
	if !rule.Shadow {
		// aggregationRule only admits readers with a known, bounded length.
		free, ok := reserveAggregate(body.(interface{ Len() int }).Len())
		if !ok {
			info.AggregationDecision = "aggregate_busy"
			return body, nil, release, nil
		}
		release = free
	} else {
		select {
		case shadowSlots <- struct{}{}:
			release = sync.OnceFunc(func() { <-shadowSlots })
		default:
			info.AggregationDecision = "shadow_busy"
			if !rule.RequestUsage {
				return body, nil, release, nil
			}
			// An opted-in usage request is independent of the observer budget.
			a = nil
		}
	}
	if rule.Shadow && !rule.RequestUsage {
		return observeAggregation(info, body, rule, a, release)
	}
	if !rule.Shadow {
		info.Aggregating = true
	}
	if info.ProtocolPlan.UpstreamProtocol.Family == textgen.ProtocolGemini {
		return body, rule, release, nil
	}
	// The relay already encoded this request. Borrow its unread bytes for
	// validation and use only non-mutating edits: retries reuse the input.
	var raw []byte
	var err error
	switch b := body.(type) {
	case *bytes.Buffer:
		raw = b.Bytes()
	case *bytes.Reader:
		// aggregationRule already bounded the unread length.
		raw = make([]byte, b.Len())
		_, err = io.ReadFull(b, raw)
	default:
		raw, err = io.ReadAll(io.LimitReader(body, maxAggregateBytes+1))
	}
	if err == nil && (len(raw) > maxAggregateBytes || !json.Valid(raw)) {
		err = errors.New("invalid outbound request for aggregation")
	}
	if err == nil {
		raw, err = relaycommon.SetExplicitStream(raw, true)
	}
	if err == nil && (rule.IncludeUsage || rule.RequestUsage) && info.ProtocolPlan.UpstreamProtocol.Family == textgen.ProtocolOpenAIChat {
		raw, err = sjson.SetBytes(raw, "stream_options.include_usage", true)
	}
	if err != nil {
		release()
		return nil, nil, func() {}, err
	}
	if a == nil {
		return bytes.NewReader(raw), nil, release, nil
	}
	if rule.Shadow {
		return observeAggregation(info, bytes.NewReader(raw), rule, a, release)
	}
	return bytes.NewReader(raw), rule, release, nil
}

type prefixedBody struct {
	io.Reader
	io.Closer
}

// Providers may send whitespace while computing a synchronous JSON reply.
// Keep the probe bounded independently of the existing transport deadline.
const maxFormatPrefix = 64 << 10

func responseFormat(resp *http.Response) (string, error) {
	reader := bufio.NewReader(resp.Body)
	prefix := make([]byte, 0, 16)
	for i := 0; i < maxFormatPrefix; i++ {
		first, err := reader.ReadByte()
		if err != nil {
			return "", err
		}
		prefix = append(prefix, first)
		if len(prefix) <= 3 && bytes.HasPrefix([]byte("\xef\xbb\xbf"), prefix) {
			if len(prefix) == 3 {
				// The decoder consumes the BOM. Invalidate representation
				// headers even on a native reply passed on to its adaptor.
				resp.ContentLength = -1
				for _, name := range []string{"Content-Length", "Etag", "Content-MD5", "Digest"} {
					resp.Header.Del(name)
				}
				prefix = prefix[:0]
			}
			continue
		}
		switch first {
		case ' ', '\n', '\r', '\t':
			continue
		}
		// Preserve read-ahead and the original closer. Never wait for a full
		// buffer before passing through the first JSON or event byte.
		resp.Body = &prefixedBody{io.MultiReader(bytes.NewReader(prefix), reader), resp.Body}
		switch first {
		case '{', '[':
			return "json", nil
		case ':', 'd', 'e', 'i', 'r':
			return "sse", nil
		default:
			return "", assembly.ErrInvalid
		}
	}
	return "", assembly.ErrInvalid
}

// A single owner reads and decodes the body. The watchdog only closes the
// transport. In particular it never calls Gin after the handler has returned.
type readWatch struct {
	mu               sync.Mutex
	timer            *time.Timer
	expires          time.Time
	stopped, expired bool
	body             io.Closer
}

func (w *readWatch) arm(delay time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.expired || w.stopped {
		return
	}
	w.expires = time.Now().Add(delay)
	if w.timer == nil {
		w.timer = time.AfterFunc(delay, w.check)
	} else {
		w.timer.Reset(delay)
	}
}
func (w *readWatch) check() {
	w.mu.Lock()
	if w.stopped || w.expired {
		w.mu.Unlock()
		return
	}
	if left := time.Until(w.expires); left > 0 {
		w.timer.Reset(left)
		w.mu.Unlock()
		return
	}
	w.expired = true
	w.mu.Unlock()
	_ = w.body.Close()
}
func (w *readWatch) stop() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopped = true
	if w.timer != nil {
		w.timer.Stop()
	}
	return w.expired
}

func replaceJSONBody(resp *http.Response, result []byte) {
	service.RecycleCompletedResponse(resp)
	resp.Body = io.NopCloser(bytes.NewReader(result))
	resp.ContentLength = int64(len(result))
	resp.TransferEncoding = nil
	resp.Trailer = nil
	for _, name := range []string{"Content-Encoding", "Transfer-Encoding", "Trailer", "ETag", "Digest", "Content-MD5", "Content-Range", "X-Accel-Buffering"} {
		resp.Header.Del(name)
	}
	resp.Header.Set("Content-Length", strconv.Itoa(len(result)))
	resp.Header.Set("Content-Type", "application/json")
}

func firstOutputLimit(info *relaycommon.RelayInfo, rule *dto.StreamAggregationRule) time.Duration {
	if rule != nil && rule.FirstOutputSeconds > 0 {
		return time.Duration(rule.FirstOutputSeconds) * time.Second
	}
	if info.StreamFirstEventWait > 0 {
		return info.StreamFirstEventWait
	}
	if info.ChannelOtherSettings.FirstEventTimeoutSeconds > 0 {
		return time.Duration(info.ChannelOtherSettings.FirstEventTimeoutSeconds) * time.Second
	}
	return relaycommon.DefaultFirstOutputWait
}

// matchTextResponse is called exactly once per HTTP response. There is no
// fallback POST. JSON clients receive no data or headers from this function.
func matchTextResponse(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response, rule *dto.StreamAggregationRule) (err error) {
	if resp.StatusCode != http.StatusOK || info.ProtocolPlan == nil || info.ProtocolRequest == nil {
		return nil
	}
	// A native JSON request can receive mislabeled SSE too. Inspect a small
	// prefix without shortening an existing native request's wait budget.
	watch := &readWatch{body: resp.Body}
	if info.UpstreamStreaming() {
		watch.arm(firstOutputLimit(info, rule))
	}
	var result []byte
	var release func()
	defer func() {
		if watch.stop() {
			err = context.DeadlineExceeded
		}
		if ctxErr := requestContext(c).Err(); ctxErr != nil {
			err = ctxErr
		}
		if err != nil {
			if release != nil {
				release()
			}
			_ = resp.Body.Close()
			var relayErr *types.LazuError
			if errors.As(err, &relayErr) {
				return
			}
			if errors.Is(err, assembly.ErrIncomplete) || errors.Is(err, assembly.ErrInvalid) {
				err = types.NewErrorWithStatusCode(err, types.ErrorCodeBadResponseBody, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
			} else {
				err = service.UpstreamReadError(c, err)
			}
		} else if result != nil {
			replaceJSONBody(resp, result)
			if release != nil {
				resp.Body = &capacityReadCloser{ReadCloser: resp.Body, release: release}
			}
			if info.BufferedUpstream {
				resp.Header.Set("Content-Type", "text/event-stream")
				resp.Header.Del("Content-Length")
			}
		}
	}()
	var start = time.Now()
	format, err := responseFormat(resp)
	if err != nil {
		return err
	}
	d := info.LastDispatch()
	if d != nil {
		d.Format = format
	}
	if format == "json" {
		if !info.UpstreamStreaming() {
			mime := strings.ToLower(strings.TrimSpace(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0]))
			if mime != "application/json" && !strings.HasSuffix(mime, "+json") {
				resp.Header.Set("Content-Type", "application/json")
			}
			return nil
		}
		if info.IsStream {
			select {
			case fallbackSlots <- struct{}{}:
				release = func() { <-fallbackSlots }
				common.IncrementOperationalCounter("aggregation.fallback.json")
			default:
				common.IncrementOperationalCounter("aggregation.fallback.busy")
				return types.NewErrorWithStatusCode(errors.New("reply buffering unavailable"), types.ErrorCodeGatewayOverloaded, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
			}
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAggregateBytes+1))
		if readErr != nil {
			return readErr
		}
		if len(raw) > maxAggregateBytes || !json.Valid(raw) || !gjson.ParseBytes(raw).IsObject() {
			return assembly.ErrInvalid
		}
		helper.ObserveReceipt(c, string(raw))
		if d != nil && (gjson.GetBytes(raw, "usage").Exists() || gjson.GetBytes(raw, "usageMetadata").Exists()) {
			d.HasUsage = true
		}
		if d != nil && (gjson.GetBytes(raw, "choices.0").Exists() || gjson.GetBytes(raw, "content.0").Exists() || gjson.GetBytes(raw, "output.0").Exists() || gjson.GetBytes(raw, "candidates.0").Exists()) {
			d.Generated = true
		}
		if failed := wireFailure(c, string(raw)); failed != nil {
			return failed
		}
		// FrameCompletion performs the same terminal validation for Responses.
		framingResponses := info.IsStream && info.ProtocolPlan.UpstreamProtocol.Family == textgen.ProtocolOpenAIResponses
		if !framingResponses && !nativeJSONShape(info, raw) {
			return assembly.ErrIncomplete
		}
		if d != nil {
			d.Generated = true
		}
		if info.IsStream {
			// This provider ignored stream=true. Frame the completed result
			// once for the caller, without measuring its local delivery as
			// upstream tokens or sending another request.
			result, err = frameCompletedJSON(info.ProtocolPlan.UpstreamProtocol.Family, raw)
			if err != nil {
				return err
			}
			info.BufferedUpstream = true
			return nil
		}
		result = raw
		return nil
	}
	if info.IsStream {
		if info.StreamFirstEventWait > 0 {
			info.StreamFirstEventWait = max(time.Nanosecond, info.StreamFirstEventWait-time.Since(start))
		}
		resp.Header.Set("Content-Type", "text/event-stream")
		return nil
	}
	if !info.Aggregating {
		return assembly.ErrInvalid
	}
	idle := 90 * time.Second
	if rule != nil && rule.IdleSeconds > 0 {
		idle = time.Duration(rule.IdleSeconds) * time.Second
	}
	result, err = readAggregate(c, info, resp.Body, watch, idle)
	return err
}

func frameCompletedJSON(family textgen.ProtocolFamily, raw []byte) ([]byte, error) {
	out := &assembly.Frames{MaxLine: helper.MaxScannerBufferSize, MaxBytes: maxAggregateBytes}
	switch family {
	case textgen.ProtocolOpenAIChat:
		return openai_chat.FrameCompletion(raw, out)
	case textgen.ProtocolOpenAIResponses:
		return openai_responses.FrameCompletion(raw, out)
	case textgen.ProtocolAnthropic:
		return anthropic_messages.FrameCompletion(raw, out)
	case textgen.ProtocolGemini:
		out.Data(json.RawMessage(raw))
		return out.Bytes(false)
	}
	return nil, assembly.ErrInvalid
}

// A provider that ignored stream=true must still supply a *terminal*
// response for every requested candidate. Never turn a queued job, a
// cancelled response or a truncated second choice into a billed success.
func nativeJSONShape(info *relaycommon.RelayInfo, raw []byte) bool {
	obj := gjson.ParseBytes(raw)
	family := info.ProtocolPlan.UpstreamProtocol.Family
	switch family {
	case textgen.ProtocolOpenAIResponses:
		_, _, err := openai_responses.DecodeCompletion(raw)
		return err == nil
	case textgen.ProtocolAnthropic:
		stop := obj.Get("stop_reason")
		return obj.Get("content").IsArray() && stop.Type == gjson.String && stop.Str != ""
	case textgen.ProtocolOpenAIChat, textgen.ProtocolGemini:
		choices := obj.Get("choices")
		if family == textgen.ProtocolGemini {
			choices = obj.Get("candidates")
			if obj.Get("promptFeedback.blockReason").String() != "" && !choices.Get("0").Exists() {
				return true
			}
		}
		if !choices.IsArray() {
			return false
		}
		var seen [128]bool
		count, highest, valid := 0, -1, true
		choices.ForEach(func(_, item gjson.Result) bool {
			i := count
			if index := item.Get("index"); index.Exists() {
				var err error
				i, err = strconv.Atoi(index.Raw)
				if err != nil {
					valid = false
					return false
				}
			}
			if i < 0 || i >= len(seen) || seen[i] {
				valid = false
				return false
			}
			seen[i] = true
			highest = max(highest, i)
			count++
			if family == textgen.ProtocolOpenAIChat {
				stop := item.Get("finish_reason")
				valid = stop.Type == gjson.String && stop.Str != "" && (item.Get("message").IsObject() || stop.Str == "content_filter")
			} else {
				stop := item.Get("finishReason")
				valid = stop.Type == gjson.String && stop.Str != "" && stop.Str != "FINISH_REASON_UNSPECIFIED" && (stop.Str != "STOP" || item.Get("content.parts.0").IsObject())
			}
			return valid
		})
		want := info.ProtocolRequest.Sampling.N.Value
		return valid && count > 0 && highest == count-1 && (want <= 0 || count == want)
	}
	return false
}

func wireFailure(c *gin.Context, data string) *types.LazuError {
	if !strings.Contains(data, "\"error\"") && !strings.Contains(data, "response.failed") {
		return nil
	}
	if !gjson.Valid(data) {
		return nil
	}
	obj := gjson.Parse(data)
	e := obj.Get("error")
	if obj.Get("type").String() == "response.failed" {
		e = obj.Get("response.error")
	}
	if !e.IsObject() && obj.Get("type").String() == "error" {
		e = obj
	}
	if !e.IsObject() {
		return nil
	}
	return FirstEventFailure(c, &types.OpenAIError{Type: e.Get("type").String(), Code: e.Get("code").String(), Message: e.Get("message").String()}, data)
}

func readAggregate(c *gin.Context, info *relaycommon.RelayInfo, r io.Reader, watch *readWatch, idle time.Duration) ([]byte, error) {
	a := assembler(info)
	if a == nil {
		return nil, assembly.ErrInvalid
	}
	limited := &io.LimitedReader{R: r, N: maxAggregateBytes + 1}
	scan := bufio.NewScanner(limited)
	scan.Buffer(make([]byte, helper.InitialScannerBufferSize), helper.MaxScannerBufferSize)
	var lines helper.SSELines
	count := 0
	var cost time.Duration
	if d := info.LastDispatch(); d != nil {
		defer func() { d.AssemblyUS = cost.Microseconds() }()
	}
	for scan.Scan() {
		if err := requestContext(c).Err(); err != nil {
			return nil, err
		}
		if limited.N == 0 {
			return nil, assembly.ErrInvalid
		}
		data, err := lines.Feed(scan.Bytes())
		if err != nil {
			return nil, assembly.ErrInvalid
		}
		if data == "" {
			continue
		}
		count++
		if count > maxAggregateEvents {
			return nil, assembly.ErrInvalid
		}
		start := time.Now()
		if data != "[DONE]" {
			helper.ObserveReceipt(c, data)
			if helper.ObserveStreamProgress(info, data) {
				watch.arm(idle)
			}
			if failure := wireFailure(c, data); failure != nil {
				return nil, failure
			}
		}
		done, err := a.Push([]byte(data))
		cost += time.Since(start)
		if err != nil {
			return nil, err
		}
		if done {
			break
		}
	}
	if err := scan.Err(); err != nil {
		return nil, err
	}
	if limited.N == 0 || lines.Incomplete() {
		return nil, assembly.ErrIncomplete
	}
	start := time.Now()
	result, err := a.Result()
	cost += time.Since(start)
	if len(result) > maxAggregateBytes {
		return nil, assembly.ErrInvalid
	}
	return result, err
}

func observeAggregation(info *relaycommon.RelayInfo, body io.Reader, rule *dto.StreamAggregationRule, a assembly.Assembler, release func()) (io.Reader, *dto.StreamAggregationRule, func(), error) {
	// The client receives its unmodified live stream. The observer sees only
	// decoded events, has no writer and cannot change billing or replay policy.
	size, count := 0, 0
	info.ShadowEvent = func(event string) {
		if a == nil {
			return
		}
		d := info.LastDispatch()
		if d == nil {
			return
		}
		size += len(event)
		count++
		var err error
		done := event == ""
		if size > maxAggregateBytes || count > maxAggregateEvents {
			err = assembly.ErrInvalid
		} else if !done {
			done, err = a.Push([]byte(event))
		}
		if done && err == nil {
			_, err = a.Result()
		}
		if err != nil || done {
			d.Shadow = "ok"
			if err != nil {
				d.Shadow = "invalid"
			}
			a = nil
			release()
		}
	}
	return body, rule, release, nil
}
