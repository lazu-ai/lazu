package common

import (
	"errors"
	"math"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	relayconstant "github.com/lazu-ai/lazu/internal/relay/constant"
	"github.com/lazu-ai/lazu/internal/setting"
	"github.com/lazu-ai/lazu/internal/types"
)

type Dispatch dto.Dispatch

// The first dispatch and up to three independent capacity failovers.
const MaxTextDispatches = 4

// Execution lives on one request. Only the relay goroutine mutates it.
// Async consumers receive value snapshots, never this slice's backing array.
type Execution struct {
	Sends         []Dispatch
	RetryDeadline time.Time
	RouteTime     time.Duration
}

func (info *RelayInfo) UpstreamStreaming() bool { return info.IsStream || info.Aggregating }
func (info *RelayInfo) IsGeneration() bool {
	if info == nil {
		return false
	}
	switch info.RelayMode {
	case relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeImagesEdits, relayconstant.RelayModeEdits,
		relayconstant.RelayModeAudioSpeech, relayconstant.RelayModeAudioTranslation, relayconstant.RelayModeAudioTranscription:
		return true
	}
	return info.ProtocolPlan != nil || info.RelayMode == relayconstant.RelayModeChatCompletions || info.RelayMode == relayconstant.RelayModeResponses || info.RelayMode == relayconstant.RelayModeCompletions
}

func (info *RelayInfo) replayableText() bool {
	if info.ProtocolRequest != nil {
		// Definitions run on the client. Server-side tools and state remain nonportable.
		for _, tool := range info.ProtocolRequest.Tools {
			if tool.Type != "function" || tool.Name == "" {
				return false
			}
		}
	}
	if info.ProtocolPlan == nil || info.ProtocolPlan.Features.Has(textgen.FeaturePromptTemplate) {
		return false
	}
	f := info.ProtocolPlan.Features
	for _, unsafe := range []textgen.FeatureID{textgen.FeatureHostedWebSearch, textgen.FeatureHostedToolNativeOnly, textgen.FeaturePreviousResponse, textgen.FeatureConversation, textgen.FeatureStore, textgen.FeatureUnknownField, textgen.FeatureOpaqueInputItem, textgen.FeatureInputReference} {
		if f.Has(unsafe) {
			return false
		}
	}
	return true
}

func (info *RelayInfo) LastDispatch() *Dispatch {
	if info == nil || info.Execution == nil || len(info.Execution.Sends) == 0 {
		return nil
	}
	return &info.Execution.Sends[len(info.Execution.Sends)-1]
}

// Only the adaptor holding the staged file can request this second send.
// It does not make the request replayable by the channel picker.
const VideoReadRetry = "video_read_422"

func (info *RelayInfo) BeginDispatch() (*Dispatch, error) {
	if info.Execution == nil {
		return nil, nil
	} // diagnostic probes own their budgets
	if info.IsGeneration() && (!info.CanSendAgain() || !info.freshFailoverTarget()) {
		last := info.LastDispatch()
		if len(info.Execution.Sends) != 1 || last.HTTPStatus != http.StatusUnprocessableEntity ||
			last.RetryReason != VideoReadRetry || info.ChannelMeta == nil || last.ChannelID != info.ChannelId ||
			info.ProtocolPlan == nil || !info.ProtocolPlan.Native || !info.ProtocolPlan.Features.Has(textgen.FeatureInputVideo) {
			return nil, types.NewError(errors.New("generation replay denied"), types.ErrorCodeBadResponse, types.ErrOptionWithSkipRetry())
		}
	}
	record := Dispatch{Sequence: len(info.Execution.Sends) + 1, PlannedStream: info.UpstreamStreaming(), Started: time.Now(), CostState: "unknown", ReplaySafe: info.replayableText(), RouteUS: info.Execution.RouteTime.Microseconds()}
	if info.ChannelMeta != nil {
		record.ContinueFailover = info.UsingGroup == setting.LaneSlugStable && info.ChannelOtherSettings.ContinueFailover
		record.Model = info.UpstreamModelName
		record.ChannelID = info.ChannelId
	}
	if p := info.ProtocolPlan; p != nil {
		record.Aggregation = info.AggregationDecision
		record.Protocol = string(p.UpstreamProtocol.Family)
		record.Dialect = p.UpstreamProtocol.Dialect
	}
	info.Execution.RouteTime = 0
	info.Execution.Sends = append(info.Execution.Sends, record)
	return info.LastDispatch(), nil
}

func (d Dispatch) Sent() bool { return dto.Dispatch(d).Sent() }

func (info *RelayInfo) ConfirmedSends() int {
	if info == nil || info.Execution == nil {
		return 0
	}
	n := 0
	for _, send := range info.Execution.Sends {
		if send.Sent() {
			n++
		}
	}
	return n
}

func (info *RelayInfo) CanSendAgain() bool {
	last := info.LastDispatch()
	if last == nil || !info.IsGeneration() {
		return true
	}
	if until := info.Execution.RetryDeadline; !until.IsZero() && !time.Now().Before(until) {
		return false
	}
	if !info.FirstOutputTime.IsZero() || !info.replayableText() || len(info.Execution.Sends) >= MaxTextDispatches {
		return false
	}
	for i := range info.Execution.Sends {
		d := &info.Execution.Sends[i]
		if info.ProtocolRequest != nil && len(info.ProtocolRequest.Tools) > 0 && (!d.capacityRefusal() || d.CostState != "rejected") {
			return false
		}
		if d.Sequence != i+1 || !d.ReplaySafe || d.Canceled || d.Delivery != "" || !d.Rejected || d.HasUsage || d.Generated || d.Complete {
			return false
		}
		if d.CostUSD != nil || d.DebitUSD != nil || d.GenerationID != "" || d.ReceiptConfirmed {
			return false
		}
		if len(info.Execution.Sends) == 1 {
			return true
		}
		if d.ChannelID <= 0 || d.CostState != "rejected" {
			return false
		}
		if i > 0 && (!d.ContinueFailover || !d.capacityRefusal()) {
			return false
		}
	}
	return true
}

func (d *Dispatch) capacityRefusal() bool {
	switch d.HTTPStatus {
	case http.StatusNotFound:
		return d.Rejected && d.Dialect == "openrouter" && d.ErrorCode == types.ErrorCodeUpstreamOverloaded
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable:
		return true
	}
	return false
}

// Enforce the same limit at dispatch, including compatibility rewrites
// that bypass the controller's channel picker.
func (info *RelayInfo) freshFailoverTarget() bool {
	sends := info.Execution.Sends
	if len(sends) < 2 {
		return true
	}
	if info.ChannelMeta == nil || info.ChannelId <= 0 || info.UsingGroup != setting.LaneSlugStable {
		return false
	}
	for i := range sends {
		d := &sends[i]
		if d.ChannelID == info.ChannelId {
			return false
		}
		for j := range sends[:i] {
			if sends[j].ChannelID == d.ChannelID {
				return false
			}
		}
	}
	return true
}

// Trace snapshots transport callbacks at the return of Do. The transport
// may call hooks from other goroutines even after a network error.
func (dispatch *Dispatch) Trace(req *http.Request) (*http.Request, func(*http.Response)) {
	if dispatch == nil {
		return req, func(*http.Response) {}
	}
	var sent, wroteBody, reused atomic.Bool
	var connUS, byteUS, writeNS atomic.Int64
	start := dispatch.Started
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotConn: func(i httptrace.GotConnInfo) {
			reused.Store(i.Reused)
			connUS.Store(max(1, time.Since(start).Microseconds()))
		},
		WroteHeaders: func() { sent.Store(true); writeNS.Store(time.Since(start).Nanoseconds()) },
		WroteRequest: func(w httptrace.WroteRequestInfo) { wroteBody.Store(w.Err == nil) },
		GotFirstResponseByte: func() {
			if n := writeNS.Load(); n > 0 {
				byteUS.Store(max(1, (time.Since(start).Nanoseconds()-n)/1000))
			}
		},
	}))
	return req, func(resp *http.Response) {
		dispatch.ConnectUS = connUS.Load()
		if dispatch.ConnectUS > 0 {
			v := reused.Load()
			dispatch.Reused = &v
		}
		dispatch.FirstByteUS = byteUS.Load()
		dispatch.HeadersWritten = sent.Load()
		dispatch.SentBody = wroteBody.Load()
		dispatch.ReceivedHeaders(resp)
	}
}

// MediaEvidence freezes one generation POST. Polling and artifact reads
// never count as new submissions, even when the receipt is lost.
func (info *RelayInfo) MediaEvidence(protocol string) *dto.Dispatch {
	d := info.LastDispatch()
	if d == nil {
		return nil
	}
	out := dto.Dispatch(*d)
	out.Protocol = protocol
	out.CompleteMS = max(1, time.Since(out.Started).Milliseconds())
	if out.Sent() {
		out.CostState = "pending"
	}
	return &out
}

func (d *Dispatch) ReceivedHeaders(resp *http.Response) {
	if d == nil || resp == nil {
		return
	}
	d.HeadersMS = time.Since(d.Started).Milliseconds()
	d.HTTPStatus = resp.StatusCode
	d.Received = strings.ToLower(strings.TrimSpace(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0]))
	d.HeadersWritten = true
}

func (info *RelayInfo) Dispatches() []Dispatch {
	if info.LastDispatch() == nil {
		return nil
	}
	out := append([]Dispatch(nil), info.Execution.Sends...)
	if out[len(out)-1].CompleteMS == 0 {
		info.snapshotProgress(&out[len(out)-1])
	}
	return out
}

func (info *RelayInfo) snapshotProgress(d *Dispatch) {
	offset := func(t time.Time) *int64 {
		if t.IsZero() || t.Before(d.Started) {
			return nil
		}
		n := t.Sub(d.Started).Milliseconds()
		return &n
	}
	d.FirstOutputMS = offset(info.FirstOutputTime)
	d.FirstAnswerMS = offset(info.FirstAnswerTime)
	d.FirstReasoningMS = offset(info.FirstReasoningTime)
	d.ReasoningKind = info.ReasoningKind
	d.LastAnswerMS = offset(info.LastAnswerTime)
	d.LastOutputMS = offset(info.lastChunkAt)
	d.Generated = d.Generated || d.FirstOutputMS != nil
	d.MaxStallMS = int64(info.MaxStallMs)
}

func (info *RelayInfo) FinishDispatch(err *types.LazuError) {
	d := info.LastDispatch()
	if d == nil {
		return
	}
	info.snapshotProgress(d)
	d.CompleteMS = max(1, time.Since(d.Started).Milliseconds())
	if err != nil {
		d.ErrorCode = err.GetErrorCode()
		if d.Generated || d.HasUsage {
			d.Rejected = false
		}
		if d.Rejected && d.CostState == "unknown" {
			d.CostState = "rejected"
		}
		if d.ErrorCode == types.ErrorCodeClientCanceled {
			d.Canceled = true
		}
		if d.HeadersWritten && !d.Rejected && d.CostState == "unknown" {
			d.CostState = "pending"
		}
	} else {
		d.Complete = d.Delivery != "interrupted" && d.Delivery != "write_failed"
	}
}

func RequestInfo(c *gin.Context) *RelayInfo {
	if c == nil {
		return nil
	}
	info, _ := common.GetContextKeyType[*RelayInfo](c, constant.ContextKeyRelayInfo)
	return info
}

func (info *RelayInfo) RecordDelivery(c *gin.Context, usage *dto.Usage, err *types.LazuError) {
	d := info.LastDispatch()
	if d == nil {
		return
	}
	if usage != nil {
		source := usage.Measurement()
		d.UsageSource = &source
		d.Input, d.Output = usage.PromptTokens, usage.CompletionTokens
		info.ReasoningKind = info.ReasoningKind.WithTokens(usage.ReportedReasoningTokens())
		d.HasUsage = d.HasUsage || source.Input == dto.UsageSourceProvider || source.Output == dto.UsageSourceProvider
	}
	if c != nil && c.Request != nil && c.Request.Context().Err() != nil {
		d.Canceled = true
	}
	if c != nil && c.Writer != nil && c.Writer.Written() {
		d.ClientStatus = c.Writer.Status()
		d.Delivery = "written"
		if t := common.RelayTimingFromContext(c); t != nil {
			elapsed, failed := t.Delivery()
			d.WriteUS = common.GetPointer(elapsed.Microseconds())
			if failed {
				d.Delivery = "write_failed"
				d.ErrorCode = types.ErrorCodeDownstreamWriteFailed
			}
		}
		if code := common.GetContextKeyString(c, constant.ContextKeyRequestErrorCode); code != "" {
			d.ErrorCode = types.ErrorCode(code)
			if d.ErrorCode == types.ErrorCodeDownstreamWriteFailed {
				d.Delivery = "write_failed"
			} else {
				d.Delivery = "interrupted"
			}
		} else if err != nil && d.Delivery != "write_failed" {
			d.Delivery = "interrupted"
		}
	}
	info.FinishDispatch(err)
}

// StampPurchase adds evidence from the quote or receipt already obtained
// for the final send. Earlier attempts remain independent and unpriced.
func (info *RelayInfo) StampPurchase(cost *float64, receipt bool, other map[string]any) {
	d := info.LastDispatch()
	if d == nil {
		return
	}
	if cost != nil {
		n := *cost
		d.CostUSD = &n
		d.CostState = "estimated"
		if receipt {
			d.CostState = "reported"
		}
	}
	// Keep the original HTTP status and metered charge. Neither implies
	// that a streaming response reached its normal terminal event.
	if d.ClientStatus > 0 {
		other["client_status"] = d.ClientStatus
	}
	if d.Delivery == "written" {
		other["delivery_status"] = "written"
	}
	if d.Delivery == "write_failed" || d.Delivery == "interrupted" {
		other["client_action"] = "check_result"
		other["delivery_status"] = "interrupted"
	}
	if admin, ok := other["admin_info"].(map[string]any); ok {
		admin["dispatches"] = info.Dispatches()
	}
}

// RecordTextOutcome counts one final outcome and one purchase observation
// per send. Names contain no request identifiers, models, errors or channels.
// A written response is evidence of a gateway write, never a client read.
func (info *RelayInfo) RecordTextOutcome() {
	last := info.LastDispatch()
	if last == nil || info.ProtocolPlan == nil {
		return
	}
	mode := "sync"
	switch {
	case info.IsStream:
		mode = "stream"
	case last.PlannedStream:
		mode = "aggregate"
	}
	prefix := "delivery." + mode + "."
	count := func(name string) { common.IncrementOperationalCounter(prefix + name) }
	count("requests")
	actual, firstChannel := 0, 0
	switched := false
	for _, send := range info.Execution.Sends {
		if !send.Sent() {
			count("no_confirmed_send")
			continue
		}
		actual++
		if firstChannel == 0 {
			firstChannel = send.ChannelID
		} else if send.ChannelID > 0 && firstChannel != send.ChannelID {
			switched = true
		}
		count("sends")
		if send.CostUSD != nil && *send.CostUSD >= 0 && *send.CostUSD < 1e9 {
			common.AddOperationalCounter(prefix+"observed_cost_nano_usd", uint64(math.Round(*send.CostUSD*1e9)))
			if send.CostState == "estimated" {
				count("cost_estimates")
			}
		} else if send.CostState != "rejected" {
			count("cost_unknown")
		}
	}
	if switched {
		count("switched")
	}
	if actual > 1 {
		count("replayed")
	}
	if last.Canceled {
		count("canceled")
	}
	if last.Delivery == "interrupted" || last.Delivery == "write_failed" || !last.Complete && last.Generated {
		count("interrupted")
	}
	if last.Delivery == "written" && last.Complete && last.ClientStatus >= 200 && last.ClientStatus < 300 {
		count("delivered")
		if switched {
			count("switch_delivered")
		}
		if !info.IsStream && last.CompleteMS >= 30000 {
			count("slow_sync")
		}
		if actual == 1 {
			count("first_success")
		}
		if !last.HasUsage {
			count("missing_usage")
		}
	}
}
