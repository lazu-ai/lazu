package channel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"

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
	// Only used after receiving an unexpected complete JSON response.

	fallbackSlots = make(chan struct{}, 8)
)

// Reserve the response wire limit plus two request-sized rewrite buffers.
// This limits admitted bytes, not heap use by codecs.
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

// One request bucket survives channel switches. Zero disables conversion.
var aggregationPercent = common.GetEnvOrDefault("LAZU_STREAM_AGGREGATION_PERCENT", 100)

func aggregationDecision(info *relaycommon.RelayInfo, body io.Reader, percent int) string {
	if info.IsStream {
		return "native_stream"
	}
	settings := &info.ChannelOtherSettings
	if percent <= 0 || percent > 100 || settings.DisableStreamAggregation ||
		slices.Contains(settings.StreamAggregationExcludeModels, info.OriginModelName) ||
		slices.Contains(settings.StreamAggregationExcludeModels, info.UpstreamModelName) {
		return "disabled"
	}
	p := info.ProtocolPlan
	if len(p.Warnings) > 0 || p.ChannelID != 0 && p.ChannelID != info.ChannelId ||
		p.UpstreamModel != "" && p.UpstreamModel != info.UpstreamModelName && (!info.IsModelMapped || p.UpstreamModel != info.OriginModelName) ||
		info.ProtocolRequest.Lifecycle.Store.Value || len(info.ProtocolRequest.Raw.UnknownFields) > 0 {
		return "unsafe"
	}
	if assembler(info) == nil {
		return "unsupported"
	}
	switch p.ClientProtocol.Family {
	case textgen.ProtocolOpenAIChat, textgen.ProtocolOpenAIResponses, textgen.ProtocolAnthropic, textgen.ProtocolGemini:
	default:
		return "unsupported"
	}
	size, ok := body.(interface{ Len() int })
	if !ok || size.Len() < 0 || size.Len() > 4<<20 {
		return "size"
	}
	// Only stateless features with a lossless assembler are portable.
	for id, bits := textgen.FeatureID(0), p.Features; bits != 0; id, bits = id+1, bits>>1 {
		if bits&1 == 0 {
			continue
		}
		switch id {
		case textgen.FeatureEndpointChat, textgen.FeatureEndpointResponses, textgen.FeatureEndpointMessages, textgen.FeatureEndpointGemini,
			textgen.FeatureStream, textgen.FeatureStreamUsage, textgen.FeatureInputText, textgen.FeatureMaxOutput,
			textgen.FeatureDeveloperRole, textgen.FeatureInputImage, textgen.FeatureFunctionTools, textgen.FeatureParallelTools, textgen.FeatureToolResult,
			textgen.FeatureJSONOutput, textgen.FeatureJSONSchema, textgen.FeatureStrictSchema, textgen.FeatureReasoningEffort, textgen.FeatureReasoningSummary,
			textgen.FeatureReasoningBudget, textgen.FeatureTemperature, textgen.FeatureTopP, textgen.FeatureTopK, textgen.FeatureSeed, textgen.FeatureStop:
		case textgen.FeatureN, textgen.FeatureLogProbs:
			if p.UpstreamProtocol.Family != textgen.ProtocolOpenAIChat || p.ClientProtocol.Family != textgen.ProtocolOpenAIChat {
				return "features"
			}
		case textgen.FeatureOpaqueReasoningItem:
			if p.ClientProtocol.Family != textgen.ProtocolOpenAIResponses || p.UpstreamProtocol.Family != textgen.ProtocolOpenAIChat {
				return "unsafe"
			}
		default:
			return "unsafe"
		}
	}
	if percent < 100 && (info.RequestID == "" || common.RolloutBucket(info.RequestID) >= percent) {
		return "sample_miss"
	}
	return "sample_hit"
}

func planAggregation(info *relaycommon.RelayInfo, body io.Reader) (io.Reader, func(), error) {
	noop := func() {}
	info.Aggregating = false
	info.AggregationDecision = ""
	if info.ChannelMeta == nil || info.ProtocolPlan == nil || info.ProtocolRequest == nil || info.Execution == nil {
		return body, noop, nil
	}
	info.AggregationDecision = aggregationDecision(info, body, aggregationPercent)
	defer func() {
		mode := "sync"
		if info.IsStream {
			mode = "stream"
		}
		common.IncrementOperationalCounter("aggregation." + mode + "." + info.AggregationDecision)
	}()
	if info.AggregationDecision != "sample_hit" {
		return body, noop, nil
	}
	release, ok := reserveAggregate(body.(interface{ Len() int }).Len())
	if !ok {
		info.AggregationDecision = "aggregate_busy"
		return body, noop, nil
	}
	info.Aggregating = true
	if info.ProtocolPlan.UpstreamProtocol.Family == textgen.ProtocolGemini {
		return body, release, nil
	}
	// The relay already encoded this request. Borrow its unread bytes for
	// validation and use only non-mutating edits: retries reuse the input.
	var raw []byte
	var err error
	switch b := body.(type) {
	case *bytes.Buffer:
		raw = b.Bytes()
	case *bytes.Reader:
		// aggregationDecision already bounded the unread length.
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
	if err == nil && info.ProtocolPlan.UpstreamProtocol.Family == textgen.ProtocolOpenAIChat {
		raw, err = sjson.SetBytes(raw, "stream_options.include_usage", true)
	}
	if err != nil {
		release()
		info.Aggregating = false
		info.AggregationDecision = "invalid"
		return nil, noop, err
	}
	return bytes.NewReader(raw), release, nil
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
	phase            string
	stopped, expired bool
	body             io.Closer
}

func (w *readWatch) arm(delay time.Duration, phase string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.expired || w.stopped {
		return
	}
	w.phase = phase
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

func firstOutputLimit(info *relaycommon.RelayInfo) time.Duration {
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
func matchTextResponse(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (err error) {
	if resp.StatusCode != http.StatusOK || info.ProtocolPlan == nil || info.ProtocolRequest == nil {
		return nil
	}
	// A native JSON request can receive mislabeled SSE too. Inspect a small
	// prefix without shortening an existing native request's wait budget.
	watch := &readWatch{body: resp.Body}
	if info.UpstreamStreaming() {
		watch.arm(firstOutputLimit(info), "first_output")
	}
	var result []byte
	var release func()
	defer func() {
		if watch.stop() {
			if d := info.LastDispatch(); d != nil {
				d.TimeoutPhase = watch.phase
			}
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
	result, err = readAggregate(c, info, resp.Body, watch, idle)
	if err != nil {
		if reason := openai_chat.AssemblyRejectionReason(err); reason != "" {
			common.IncrementOperationalCounter("aggregation.reject." + reason)
		}
	}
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
				watch.arm(idle, "idle")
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
