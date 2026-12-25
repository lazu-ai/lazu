package model

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lazu-ai/lazu/internal/common"
	usagepkg "github.com/lazu-ai/lazu/internal/usage"
	"github.com/lazu-ai/lazu/pkg/billing"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AgentSession is one task an agent ran through the gateway: every request
// that carried the same session id for the same user. It is folded from the
// consume log as each request settles and is never purged, so a task stays
// visible after its request logs age out.
type AgentSession struct {
	ID        uint   `json:"-" gorm:"primaryKey"`
	PublicID  string `json:"id" gorm:"size:32;uniqueIndex"`
	UserID    int    `json:"-" gorm:"not null;uniqueIndex:idx_agent_session_key,priority:1;index:idx_agent_session_user_last,priority:1"`
	SessionID string `json:"session_id" gorm:"size:64;not null;uniqueIndex:idx_agent_session_key,priority:2"`
	ProjectID int    `json:"-" gorm:"not null;default:0;index"`
	TokenID   int    `json:"-" gorm:"not null;default:0"`
	TokenName string `json:"token_name" gorm:"size:64;default:''"`
	// Source is where SessionID came from ("claude-code", "codex", …, or
	// "token" for requests grouped by Key and day because the client sent
	// no id). Client / ClientVersion come from the User-Agent.
	Source        string `json:"source" gorm:"size:32;default:''"`
	Client        string `json:"client" gorm:"size:32;default:'';index"`
	ClientVersion string `json:"client_version" gorm:"size:32;default:''"`

	StartedAt int64 `json:"started_at" gorm:"not null;index"`
	LastAt    int64 `json:"last_at" gorm:"not null;index:idx_agent_session_user_last,priority:2"`

	RequestCount     int64 `json:"request_count" gorm:"not null;default:0"`
	ErrorCount       int64 `json:"error_count" gorm:"not null;default:0"`
	SubagentRequests int64 `json:"subagent_requests" gorm:"not null;default:0"`
	ThreadCount      int64 `json:"subagent_count" gorm:"not null;default:0"`
	CompactCount     int64 `json:"compact_count" gorm:"not null;default:0"`
	ReviewCount      int64 `json:"review_count" gorm:"not null;default:0"`

	PromptTokens     int64 `json:"prompt_tokens" gorm:"not null;default:0"`
	CompletionTokens int64 `json:"completion_tokens" gorm:"not null;default:0"`
	CachedTokens     int64 `json:"cached_tokens" gorm:"not null;default:0"`
	AmountMicrousd   int64 `json:"amount_microusd" gorm:"not null;default:0"`
	// OfficialMicrousd is what the requests that carry a usable vendor list
	// price would have cost at it; ComparedMicrousd is what those same
	// requests were charged. The saving is their difference, so requests
	// without a list price never dilute it.
	OfficialMicrousd int64 `json:"official_microusd" gorm:"not null;default:0"`
	ComparedMicrousd int64 `json:"compared_microusd" gorm:"not null;default:0"`
	// LastErrorAt is when the session's latest failed request was logged; a
	// session whose last request failed has LastErrorAt >= LastAt.
	LastErrorAt int64 `json:"last_error_at" gorm:"not null;default:0"`
	// StatsVersion marks rows whose official / lane / last-error figures
	// were folded in as requests settled (1), not left for the backfill (0).
	StatsVersion int `json:"-" gorm:"not null;default:0"`
	// Operator-only: never serialised to the customer.
	UpstreamCostMicrousd int64 `json:"-" gorm:"not null;default:0"`

	// FirstMessagePreview is the opening of the first message, for list
	// titles; the full text lives in agent_session_messages.
	FirstMessagePreview string `json:"title" gorm:"size:400;default:''"`
}

func (AgentSession) TableName() string { return "agent_sessions" }

func (s *AgentSession) BeforeCreate(tx *gorm.DB) error {
	if s.PublicID == "" {
		s.PublicID = common.GeneratePublicID("ses")
	}
	return nil
}

// AgentSessionThread is the main conversation or one sub-agent of a session.
// ThreadID is empty for the main thread.
type AgentSessionThread struct {
	ID               uint   `json:"-" gorm:"primaryKey"`
	SessionPK        uint   `json:"-" gorm:"not null;uniqueIndex:idx_agent_session_thread,priority:1"`
	ThreadID         string `json:"thread_id" gorm:"size:64;not null;default:'';uniqueIndex:idx_agent_session_thread,priority:2"`
	ParentThreadID   string `json:"parent_thread_id" gorm:"size:64;default:''"`
	Kind             string `json:"kind" gorm:"size:16;default:''"`
	RequestCount     int64  `json:"request_count" gorm:"not null;default:0"`
	ErrorCount       int64  `json:"error_count" gorm:"not null;default:0"`
	CompactCount     int64  `json:"compact_count" gorm:"not null;default:0"`
	PromptTokens     int64  `json:"prompt_tokens" gorm:"not null;default:0"`
	CompletionTokens int64  `json:"completion_tokens" gorm:"not null;default:0"`
	AmountMicrousd   int64  `json:"amount_microusd" gorm:"not null;default:0"`
	StartedAt        int64  `json:"started_at" gorm:"not null"`
	LastAt           int64  `json:"last_at" gorm:"not null"`
}

func (AgentSessionThread) TableName() string { return "agent_session_threads" }

// AgentSessionModel is a session's use of one model, with how many of its
// requests ran on each lane.
type AgentSessionModel struct {
	ID               uint   `json:"-" gorm:"primaryKey"`
	SessionPK        uint   `json:"-" gorm:"not null;uniqueIndex:idx_agent_session_model,priority:1"`
	ModelName        string `json:"model_name" gorm:"size:128;not null;uniqueIndex:idx_agent_session_model,priority:2"`
	RequestCount     int64  `json:"request_count" gorm:"not null;default:0"`
	Tokens           int64  `json:"tokens" gorm:"not null;default:0"`
	AmountMicrousd   int64  `json:"amount_microusd" gorm:"not null;default:0"`
	OfficialMicrousd int64  `json:"official_microusd" gorm:"not null;default:0"`
	ComparedMicrousd int64  `json:"compared_microusd" gorm:"not null;default:0"`
	StableRequests   int64  `json:"stable_requests" gorm:"not null;default:0"`
	AgentRequests    int64  `json:"agent_requests" gorm:"not null;default:0"`
	FallbackRequests int64  `json:"fallback_requests" gorm:"not null;default:0"`
}

func (AgentSessionModel) TableName() string { return "agent_session_models" }

// AgentSessionMessage is the full first message a person typed in a
// session. Visible only to that person and platform admins.
type AgentSessionMessage struct {
	SessionPK uint      `json:"-" gorm:"primaryKey;autoIncrement:false"`
	Content   string    `json:"content" gorm:"type:text"`
	CreatedAt time.Time `json:"created_at"`
}

func (AgentSessionMessage) TableName() string { return "agent_session_messages" }

const sessionPreviewRunes = 120

func sessionPreview(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= sessionPreviewRunes {
		return text
	}
	runes := []rune(text)
	return string(runes[:sessionPreviewRunes]) + "…"
}

// Lanes a request ran on, as the 请求 table names them.
const (
	sessionLaneStable   = "stable"
	sessionLaneAgent    = "agent"
	sessionLaneFallback = "fallback"
)

// sessionLogLane reads the lane a settled request ran on: the agent lane's
// group is projected as agent; the stable group is a fallback when the
// Key had asked for another lane. Anything else ran on no customer lane.
func sessionLogLane(log *Log) string {
	if strings.TrimSpace(log.Group) == "" {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(log.Group)) {
	case ChannelLaneAgent:
		return sessionLaneAgent
	case ChannelLaneStable:
		var other struct {
			LaneRequested string `json:"lane_requested"`
		}
		if log.Other != "" {
			_ = json.Unmarshal([]byte(log.Other), &other)
		}
		if requested := strings.TrimSpace(other.LaneRequested); requested != "" && NormalizeChannelLane(requested) != ChannelLaneStable {
			return sessionLaneFallback
		}
		return sessionLaneStable
	}
	return ""
}

// sessionOfficialPrice is the vendor list price recorded on a request's
// receipt, when it is a fair comparison: the same gate the 请求 receipt uses
// before it prints 官方价 (no minimum charge, both sides positive, and not
// more than 20× the charge, which is a catalogue price in the wrong unit).
func sessionOfficialPrice(lineItems string, charged int64) (int64, bool) {
	if lineItems == "" || charged <= 0 {
		return 0, false
	}
	var quote billing.QuoteResult
	if err := json.Unmarshal([]byte(lineItems), &quote); err != nil || quote.Official == nil {
		return 0, false
	}
	for _, item := range quote.LineItems {
		if item.Dimension == "minimum_charge" {
			return 0, false
		}
	}
	official := quote.Official.TotalMicrousd.Int64()
	if official <= 0 || (charged <= math.MaxInt64/20 && official > charged*20) {
		return 0, false
	}
	return official, true
}

func greaterExpr(table string, column string, value int64) clause.Expr {
	return gorm.Expr("CASE WHEN "+table+"."+column+" > ? THEN "+table+"."+column+" ELSE ? END", value, value)
}

// AgentSessionQuery filters the session list. UserID 0 lists every user
// (admins only); a positive UserID lists one account.
type AgentSessionQuery struct {
	// On self reads UserID is an ownership boundary, never a removable filter.
	Self       bool
	UserID     int
	Start      int64
	End        int64
	Client     string
	TokenName  string
	OnlyFailed bool
	// Result narrows to sessions with ("failed") or without ("ok") any
	// failed request.
	Result   string
	Keyword  string
	StartIdx int
	Num      int
}

type AgentSessionListItem struct {
	AgentSession
	// UserID and Username are filled for operator reads only.
	UserID   int                 `json:"user_id,omitempty"`
	Username string              `json:"username,omitempty"`
	Models   []AgentSessionModel `json:"models"`
	Tokens   int64               `json:"tokens"`
	// Segments come from request logs, split at gaps over two minutes.
	// An empty array means only the session span is known.
	Segments []AgentSessionSegment `json:"segments"`
}

type AgentSessionSegment struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

// AgentSessionListSummary is the strip above the list: every agent session
// the filter matches. Requests that carried no session id are not agent
// sessions and live only in the request log.
type AgentSessionListSummary struct {
	Tokens           int64  `json:"tokens"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	CachedTokens     int64  `json:"cached_tokens"`
	RequestCount     int64  `json:"request_count"`
	AmountMicrousd   int64  `json:"amount_microusd"`
	OfficialMicrousd int64  `json:"official_microusd"`
	ComparedMicrousd int64  `json:"compared_microusd"`
	Sessions         int64  `json:"sessions"`
	Subagents        int64  `json:"subagents"`
	FailedSessions   int64  `json:"failed_sessions"`
	MedianAmount     *int64 `json:"median_amount_microusd"`
	MedianDuration   *int64 `json:"median_duration_seconds"`
	MedianRequests   *int64 `json:"median_requests"`
}

const (
	AgentSessionClientNone = "none"
	sessionFailedSQL       = "agent_sessions.error_count > 0"
	sessionLastFailedSQL   = sessionFailedSQL + " AND agent_sessions.last_error_at >= agent_sessions.last_at"
	sessionOKSQL           = "agent_sessions.error_count = 0"
)

func (q AgentSessionQuery) resultPredicate() string {
	var predicates []string
	if q.OnlyFailed {
		predicates = append(predicates, sessionLastFailedSQL)
	}
	switch q.Result {
	case "ok":
		predicates = append(predicates, sessionOKSQL)
	case "failed":
		predicates = append(predicates, sessionFailedSQL)
	}
	return strings.Join(predicates, " AND ")
}

func agentSessionBaseQuery(ctx context.Context, q AgentSessionQuery) *gorm.DB {
	tx := TelemetryDB().WithContext(ctx).Model(&AgentSession{}).Where("agent_sessions.source <> ?", "token")
	if q.Self || q.UserID > 0 {
		tx = tx.Where("agent_sessions.user_id = ?", q.UserID)
	}
	if q.Start > 0 {
		tx = tx.Where("agent_sessions.last_at >= ?", q.Start)
	}
	if q.End > 0 {
		tx = tx.Where("agent_sessions.started_at < ?", q.End)
	}
	if client := strings.TrimSpace(q.Client); client != "" {
		if client == AgentSessionClientNone {
			client = ""
		}
		tx = tx.Where("agent_sessions.client = ?", client)
	}
	if token := strings.TrimSpace(q.TokenName); token != "" {
		tx = tx.Where("agent_sessions.token_name = ?", token)
	}
	if predicate := q.resultPredicate(); predicate != "" {
		tx = tx.Where(predicate)
	}
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + strings.ReplaceAll(strings.ReplaceAll(keyword, "%", "\\%"), "_", "\\_") + "%"
		tx = tx.Where("(agent_sessions.first_message_preview LIKE ? OR agent_sessions.session_id LIKE ? OR agent_sessions.public_id = ?)", like, like, keyword)
	}
	return tx
}

// ListAgentSessions returns one page of sessions, newest activity first,
// plus the summary of everything matching the filter.
func ListAgentSessions(ctx context.Context, q AgentSessionQuery) ([]AgentSessionListItem, int64, AgentSessionListSummary, error) {
	var summary AgentSessionListSummary
	var total int64
	if err := agentSessionBaseQuery(ctx, q).Count(&total).Error; err != nil {
		return nil, 0, summary, err
	}
	var rows []AgentSession
	if err := agentSessionBaseQuery(ctx, q).Order("agent_sessions.last_at DESC").
		Offset(q.StartIdx).Limit(q.Num).Find(&rows).Error; err != nil {
		return nil, 0, summary, err
	}

	// Aggregate in the database; never materialize every matching session.
	columns := []string{"prompt_tokens", "completion_tokens", "cached_tokens", "request_count", "amount_microusd", "official_microusd", "compared_microusd"}
	sums := []string{"COUNT(*) AS sessions", "COALESCE(SUM(thread_count),0) AS subagents", "COUNT(*) FILTER (WHERE " + sessionLastFailedSQL + ") AS failed_sessions"}
	for _, column := range columns {
		sums = append(sums, "COALESCE(SUM("+column+"),0) AS "+column)
	}
	if err := agentSessionBaseQuery(ctx, q).Select(strings.Join(sums, ", ")).Scan(&summary).Error; err != nil {
		return nil, 0, summary, err
	}
	summary.Tokens = summary.PromptTokens + summary.CompletionTokens
	if total > 0 {
		targets := []**int64{&summary.MedianAmount, &summary.MedianDuration, &summary.MedianRequests}
		for i, expression := range []string{"amount_microusd", "last_at - started_at", "request_count"} {
			var values []struct{ Value int64 }
			if err := agentSessionBaseQuery(ctx, q).Select(expression + " AS value").Order(expression + " ASC").Offset(int((total - 1) / 2)).Limit(int(2 - total%2)).Scan(&values).Error; err != nil {
				return nil, 0, summary, err
			}
			numbers := make([]int64, len(values))
			for j, v := range values {
				numbers[j] = v.Value
			}
			if len(numbers) > 0 {
				value := median(numbers)
				*targets[i] = &value
			}
		}
	}

	items := make([]AgentSessionListItem, len(rows))
	ids := make([]uint, len(rows))
	userIDs := make([]int, 0, len(rows))
	for i, row := range rows {
		items[i] = AgentSessionListItem{AgentSession: row, Tokens: row.PromptTokens + row.CompletionTokens, Models: []AgentSessionModel{}}
		ids[i] = row.ID
		userIDs = append(userIDs, row.UserID)
	}
	if len(ids) > 0 {
		var models []AgentSessionModel
		if err := TelemetryDB().WithContext(ctx).Where("session_pk IN ?", ids).Order("request_count DESC").Find(&models).Error; err != nil {
			return nil, 0, summary, err
		}
		byPK := map[uint][]AgentSessionModel{}
		for _, m := range models {
			byPK[m.SessionPK] = append(byPK[m.SessionPK], m)
		}
		for i := range items {
			items[i].Models = append(items[i].Models, byPK[items[i].ID]...)
		}
		if err := attachAgentSessionSegments(ctx, items); err != nil {
			return nil, 0, summary, err
		}
		if !q.Self {
			if names, err := agentSessionUsernames(ctx, userIDs); err == nil {
				for i := range items {
					items[i].UserID = items[i].AgentSession.UserID
					items[i].Username = names[items[i].AgentSession.UserID]
				}
			}
		}
	}
	return items, total, summary, nil
}

// agentSessionSegmentGap is the longest stop that still counts as one
// stretch of work; the session page splits on the same two minutes.
const agentSessionSegmentGap = 120

// Each segment scan reads at most this many log rows plus one lookahead.
const agentSessionSegmentScan = 20000

// attachAgentSessionSegments reads the page in one scan and retries at most
// once if a busy session crowds out others. Never turn a span into work time.
func attachAgentSessionSegments(ctx context.Context, items []AgentSessionListItem) error {
	type key struct {
		user    int
		session string
	}
	pending := make(map[key]*AgentSessionListItem, len(items))
	for i := range items {
		item := &items[i]
		item.Segments = []AgentSessionSegment{}
		pending[key{item.AgentSession.UserID, item.SessionID}] = item
	}
	if len(pending) == 0 || TelemetryDB() == nil {
		return nil
	}
	var busiest key
	for range 2 {
		userIDs, sessionIDs := make([]int, 0, len(pending)), make([]string, 0, len(pending))
		var from, to int64
		for k, item := range pending {
			if len(userIDs) == 0 || item.StartedAt < from {
				from = item.StartedAt
			}
			to = max(to, item.LastAt)
			userIDs, sessionIDs = append(userIDs, k.user), append(sessionIDs, k.session)
		}
		var rows []struct {
			UserID    int
			SessionID string
			CreatedAt int64
			UseTime   int64
		}
		// Two lists use one index scan each; pairs would scan once per pair.
		// They also match a listed id under another listed account.
		tx := TelemetryDB().WithContext(ctx).Model(&Log{}).Select("user_id, session_id, created_at, use_time").
			Where("user_id IN ? AND session_id IN ? AND type IN ? AND created_at >= ? AND created_at <= ?", userIDs, sessionIDs, []int{LogTypeConsume, LogTypeError}, from, to)
		if busiest != (key{}) {
			tx = tx.Where("NOT (user_id = ? AND session_id = ?)", busiest.user, busiest.session)
		}
		if err := tx.Order("created_at ASC").Limit(agentSessionSegmentScan + 1).Scan(&rows).Error; err != nil {
			return err
		}

		// Rows interleave across sessions. A session ending in the first
		// unread second might have more rows tied at that timestamp.
		overflow := len(rows) > agentSessionSegmentScan
		var cutoff int64
		var counts map[key]int
		if overflow {
			cutoff = rows[agentSessionSegmentScan].CreatedAt
			rows = rows[:agentSessionSegmentScan]
			counts = make(map[key]int, len(pending))
		}
		for _, row := range rows {
			k := key{row.UserID, row.SessionID}
			if overflow {
				counts[k]++
				if counts[k] > counts[busiest] {
					busiest = k
				}
			}
			item := pending[k]
			if item == nil || overflow && item.LastAt >= cutoff {
				continue
			}
			// Log timestamps mark completion, so subtract the request duration.
			start, end := row.CreatedAt-max(0, row.UseTime), row.CreatedAt
			list := item.Segments
			if n := len(list); n > 0 && start-list[n-1].End <= agentSessionSegmentGap {
				list[n-1].End = max(list[n-1].End, end)
				list[n-1].Start = min(list[n-1].Start, start)
			} else {
				item.Segments = append(list, AgentSessionSegment{Start: start, End: end})
			}
		}
		if !overflow {
			break
		}
		// Retry uncertain sessions from scratch, excluding the pair that
		// used the most rows. A second overflow leaves uncertain rows empty.
		for k, item := range pending {
			if item.LastAt < cutoff || k == busiest {
				delete(pending, k)
			}
		}
		if len(pending) == 0 {
			break
		}
	}
	return nil
}

type AgentSessionRequest struct {
	RequestID string `json:"request_id"`
	CreatedAt int64  `json:"created_at"`
	ThreadID  string `json:"thread_id"`
	Kind      string `json:"kind"`
	ModelName string `json:"model_name"`
	// Lane is stable / agent / fallback, or empty when the request never
	// reached a lane. OfficialMicrousd is its fair list-price comparison, 0
	// when there is none.
	Lane             string `json:"lane,omitempty"`
	OfficialMicrousd int64  `json:"official_microusd,omitempty"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	CachedTokens     int    `json:"cached_tokens"`
	AmountMicrousd   int64  `json:"amount_microusd"`
	DurationSeconds  int    `json:"duration_seconds"`
	Failed           bool   `json:"failed"`
	Error            string `json:"error,omitempty"`
}

type AgentSessionDetail struct {
	Session      AgentSession         `json:"session"`
	Username     string               `json:"username,omitempty"`
	FirstMessage string               `json:"first_message"`
	Threads      []AgentSessionThread `json:"threads"`
	Models       []AgentSessionModel  `json:"models"`
	// Requests are the session's request log rows, oldest first. They are
	// absent once the log has aged out; the totals above remain.
	Requests          []AgentSessionRequest `json:"requests"`
	RequestsRetained  bool                  `json:"requests_retained"`
	RequestsAvailable int64                 `json:"requests_available"`
	RequestsComplete  bool                  `json:"requests_complete"`
	NextRequestCursor string                `json:"next_request_cursor,omitempty"`
}

const agentSessionRequestLimit = 2000

// The cursor orders by completion time and log ID; equal timestamps never skip
// rows. Every page repeats the ownership check before accessing the log TelemetryDB().
func GetAgentSessionDetailPage(userID int, publicID string, afterTime int64, afterID int) (*AgentSessionDetail, error) {
	var session AgentSession
	tx := TelemetryDB().Where("public_id = ?", strings.TrimSpace(publicID))
	if userID > 0 {
		tx = tx.Where("user_id = ?", userID)
	}
	if err := tx.First(&session).Error; err != nil {
		return nil, err
	}
	detail := &AgentSessionDetail{Session: session, Threads: []AgentSessionThread{}, Models: []AgentSessionModel{}, Requests: []AgentSessionRequest{}}
	if userID == 0 {
		var owner User
		if err := CoreDB().Unscoped().Select("username").Where("id = ?", session.UserID).First(&owner).Error; err == nil {
			detail.Username = owner.Username
		}
	}
	var message AgentSessionMessage
	if err := TelemetryDB().Where("session_pk = ?", session.ID).Limit(1).Find(&message).Error; err != nil {
		return nil, err
	}
	detail.FirstMessage = message.Content
	if err := TelemetryDB().Where("session_pk = ?", session.ID).Order("started_at ASC").Find(&detail.Threads).Error; err != nil {
		return nil, err
	}
	if err := TelemetryDB().Where("session_pk = ?", session.ID).Order("amount_microusd DESC").Find(&detail.Models).Error; err != nil {
		return nil, err
	}
	if TelemetryDB() != nil {
		var logs []Log
		base := TelemetryDB().Model(&Log{}).Where("user_id = ? AND session_id = ? AND type IN ?", session.UserID, session.SessionID,
			[]int{LogTypeConsume, LogTypeError}).Where("created_at >= ? AND created_at <= ?", session.StartedAt, session.LastAt)
		if err := base.Count(&detail.RequestsAvailable).Error; err != nil {
			return nil, err
		}
		detail.RequestsRetained = detail.RequestsAvailable > 0

		if afterID > 0 {
			base = base.Where("(created_at > ? OR (created_at = ? AND id > ?))", afterTime, afterTime, afterID)
		}
		if err := base.Order("created_at ASC, id ASC").Limit(agentSessionRequestLimit + 1).Find(&logs).Error; err != nil {
			return nil, err
		}
		if len(logs) > agentSessionRequestLimit {
			logs = logs[:agentSessionRequestLimit]
			last := logs[len(logs)-1]
			detail.NextRequestCursor = fmt.Sprintf("%d:%d", last.CreatedAt, last.Id)
		}
		for _, log := range logs {
			request := AgentSessionRequest{
				RequestID: log.RequestID, CreatedAt: log.CreatedAt, ThreadID: log.ThreadID, Kind: log.RequestKind,
				ModelName: log.ModelName, PromptTokens: log.PromptTokens, CompletionTokens: log.CompletionTokens,
				AmountMicrousd: log.AmountMicrousd.Int64(), DurationSeconds: log.UseTime,
				Failed: log.Type == LogTypeError,
			}
			if request.Kind == "" {
				request.Kind = "main"
			}
			if fact, ok := usagepkg.ParseFact(log.UsageFact); ok {
				request.PromptTokens += int(fact.CacheInclusivePromptTokens()) - fact.PromptTokens
				request.CachedTokens = dimensionQuantity(fact, usagepkg.DimensionCacheRead)
			}
			if request.Failed {
				request.Error = sessionErrorLabel(log.Content)
			} else {
				request.Lane = sessionLogLane(&log)
				if official, ok := sessionOfficialPrice(log.LineItems, request.AmountMicrousd); ok {
					request.OfficialMicrousd = official
				}
			}
			detail.Requests = append(detail.Requests, request)
		}
		detail.RequestsComplete = afterID == 0 && detail.NextRequestCursor == "" && int64(len(detail.Requests)) == session.RequestCount
	}
	return detail, nil
}

// sessionErrorLabel keeps the first line of an error log's content, which is
// the readable reason; the rest is diagnostic detail.
func sessionErrorLabel(content string) string {
	line := strings.TrimSpace(strings.SplitN(content, "\n", 2)[0])
	if utf8.RuneCountInString(line) > 120 {
		line = string([]rune(line)[:120]) + "…"
	}
	return line
}
