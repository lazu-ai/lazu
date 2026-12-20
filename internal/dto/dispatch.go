package dto

import (
	"time"

	"github.com/lazu-ai/lazu/internal/types"
)

// ReasoningKind describes the upstream stream before any protocol conversion.
// The zero value means no classifier ran. Only a classified stream can be none.
type ReasoningKind string

const (
	ReasoningNone    ReasoningKind = "none"
	ReasoningHidden  ReasoningKind = "hidden"
	ReasoningUnknown ReasoningKind = "unknown"
	ReasoningFull    ReasoningKind = "full"
	ReasoningSummary ReasoningKind = "summary"
)

// A summary anywhere wins. Explicit text resolves ambiguous deltas, which
// in turn carry more evidence than a signature or an empty block opener.
func (k ReasoningKind) Merge(other ReasoningKind) ReasoningKind {
	switch {
	case k == ReasoningSummary || other == ReasoningSummary:
		return ReasoningSummary
	case k == ReasoningFull || other == ReasoningFull:
		return ReasoningFull
	case k == ReasoningUnknown || other == ReasoningUnknown:
		return ReasoningUnknown
	case k == ReasoningHidden || other == ReasoningHidden:
		return ReasoningHidden
	default:
		return ReasoningNone
	}
}

// WithTokens resolves reasoning that only the final usage exposed.
func (k ReasoningKind) WithTokens(tokens int) ReasoningKind {
	if k == ReasoningNone && tokens > 0 {
		return ReasoningHidden
	}
	return k
}

// Dispatch is operator evidence for a single HTTP send. It deliberately
// contains neither request headers nor message bodies. A received HTTP status,
// a generation outcome and the status rendered to the client are distinct.
type Dispatch struct {
	ContinueFailover bool `json:"-"`
	// Operator-only evidence from the response, never inferred from route order.
	ReportedProvider  string `json:"reported_provider,omitempty"`
	UpstreamRequestID string `json:"upstream_request_id,omitempty"`
	GenerationID      string `json:"generation_id,omitempty"`
	FailureScope      string `json:"failure_scope,omitempty"`
	UpstreamCode      int    `json:"upstream_code,omitempty"`

	ReceiptConfirmed bool              `json:"receipt_confirmed,omitempty"`
	ReplaySafe       bool              `json:"replay_safe"`
	RouteUS          int64             `json:"route_us"`
	CapacityUS       int64             `json:"capacity_us,omitempty"`
	ConnectUS        int64             `json:"connect_us,omitempty"`
	Reused           *bool             `json:"reused,omitempty"`
	FirstByteUS      int64             `json:"first_byte_us,omitempty"`
	Canceled         bool              `json:"canceled,omitempty"`
	RetryReason      string            `json:"retry_reason,omitempty"`
	Protocol         string            `json:"protocol,omitempty"`
	Dialect          string            `json:"dialect,omitempty"`
	KeyIndex         int               `json:"key_index,omitempty"`
	SentBody         bool              `json:"body_written"`
	CompleteMS       int64             `json:"complete_ms,omitempty"`
	ClientStatus     int               `json:"client_status,omitempty"`
	Delivery         string            `json:"delivery,omitempty"`
	WriteUS          *int64            `json:"write_us,omitempty"`
	Input            int               `json:"input_tokens,omitempty"`
	Output           int               `json:"output_tokens,omitempty"`
	UsageSource      *UsageMeasurement `json:"usage_source,omitempty"`
	DebitUSD         *float64          `json:"debit_usd,omitempty"`
	RefundUSD        *float64          `json:"refund_usd,omitempty"`
	CostUSD          *float64          `json:"cost_usd,omitempty"`
	Aggregation      string            `json:"aggregation,omitempty"`
	Format           string            `json:"format,omitempty"`
	Sequence         int               `json:"sequence"`
	ChannelID        int               `json:"channel_id"`
	Model            string            `json:"model"`
	PlannedStream    bool              `json:"planned_stream"`
	Received         string            `json:"received,omitempty"`
	HeadersWritten   bool              `json:"headers_written"`
	HTTPStatus       int               `json:"http_status,omitempty"`
	ErrorCode        types.ErrorCode   `json:"error_code,omitempty"`
	Rejected         bool              `json:"rejected_before_execution,omitempty"`
	HasUsage         bool              `json:"has_usage,omitempty"`
	Generated        bool              `json:"generated,omitempty"`
	Complete         bool              `json:"complete,omitempty"`
	Started          time.Time         `json:"started"`
	HeadersMS        int64             `json:"headers_ms"`
	TimeoutPhase     string            `json:"timeout_phase,omitempty"`
	FirstOutputMS    *int64            `json:"first_output_ms,omitempty"`
	FirstAnswerMS    *int64            `json:"first_answer_ms,omitempty"`
	ReasoningKind    ReasoningKind     `json:"reasoning_kind,omitempty"`
	FirstReasoningMS *int64            `json:"first_reasoning_ms,omitempty"`
	LastAnswerMS     *int64            `json:"last_answer_ms,omitempty"`
	LastOutputMS     *int64            `json:"last_output_ms,omitempty"`
	MaxStallMS       int64             `json:"max_stall_ms,omitempty"`
	AssemblyUS       int64             `json:"assembly_us,omitempty"`
	CostState        string            `json:"cost_state"`
}

// Sent distinguishes observed writes or confirmed receipts from local failures (dial, credentials,
// cancellation). Missing evidence doesn't grant permission to submit again.
func (d Dispatch) Sent() bool {
	return d.HeadersWritten || d.SentBody || d.HTTPStatus != 0 || d.ReceiptConfirmed
}
