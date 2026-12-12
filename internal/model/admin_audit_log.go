package model

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"gorm.io/gorm"
)

const (
	AuditCategoryAdmin    = "admin"
	AuditCategorySystem   = "system"
	AuditCategorySecurity = "security"

	AuditStatusOK        = "ok"
	AuditStatusSensitive = "sensitive"
	AuditStatusWarning   = "warning"
	AuditStatusBlocked   = "blocked"
)

type AdminAuditLog struct {
	ID            uint      `json:"id" gorm:"primaryKey"`
	PublicID      string    `json:"public_id" gorm:"type:varchar(64);uniqueIndex"`
	ActorID       int       `json:"actor_id" gorm:"index"`
	ActorUsername string    `json:"actor_username" gorm:"size:128;index"`
	ActorRole     int       `json:"actor_role"`
	Action        string    `json:"action" gorm:"size:96;index"`
	TargetType    string    `json:"target_type" gorm:"size:64;index"`
	TargetID      string    `json:"target_id" gorm:"size:128;index"`
	TargetName    string    `json:"target_name" gorm:"size:191"`
	DiffSummary   string    `json:"diff_summary" gorm:"type:json"`
	SourceIP      string    `json:"source_ip" gorm:"size:64"`
	UserAgent     string    `json:"user_agent" gorm:"type:text"`
	CreatedAt     time.Time `json:"created_at" gorm:"index"`
}

func (AdminAuditLog) TableName() string {
	return "admin_audit_logs"
}

func (log *AdminAuditLog) BeforeCreate(tx *gorm.DB) error {
	if log.PublicID == "" {
		log.PublicID = common.GeneratePublicID(common.PublicAuditIDPrefix)
	}
	return nil
}

type AuditDiffField struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
	Masked bool   `json:"masked,omitempty"`
}

type AuditLogItem struct {
	AuditID       string           `json:"audit_id"`
	Category      string           `json:"category"`
	Status        string           `json:"status"`
	CreatedAt     int64            `json:"created_at"`
	ActorID       int              `json:"actor_id"`
	ActorUsername string           `json:"actor_username"`
	ActorRole     int              `json:"actor_role"`
	Action        string           `json:"action"`
	TargetType    string           `json:"target_type"`
	RawTargetType string           `json:"raw_target_type"`
	TargetID      string           `json:"target_id"`
	TargetName    string           `json:"target_name"`
	SourceIP      string           `json:"source_ip"`
	UserAgent     string           `json:"user_agent"`
	Route         string           `json:"route"`
	Diffs         []AuditDiffField `json:"diffs"`
}

type AuditLogCounts struct {
	All      int64 `json:"all"`
	Admin    int64 `json:"admin"`
	System   int64 `json:"system"`
	Security int64 `json:"security"`
}

type AuditLogFacets struct {
	Actors      []string `json:"actors"`
	TargetTypes []string `json:"target_types"`
}

type AuditLogListQuery struct {
	Category       string
	TargetType     string
	Actor          string
	Status         string
	Keyword        string
	StartTimestamp int64
	EndTimestamp   int64
	Page           int
	PageSize       int
}

type AuditLogListResult struct {
	Items    []AuditLogItem `json:"items"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
	Counts   AuditLogCounts `json:"counts"`
	Facets   AuditLogFacets `json:"facets"`
}

func WriteAdminAuditLog(c *gin.Context, action string, targetType string, targetID string, targetName string, before any, after any) error {
	err := WriteAdminAuditLogTx(CoreDB(), c, action, targetType, targetID, targetName, before, after)
	if err != nil {
		common.SysLog("failed to write admin audit log: " + err.Error())
	}
	return err
}

func WriteAdminAuditLogTx(tx *gorm.DB, c *gin.Context, action string, targetType string, targetID string, targetName string, before any, after any) error {
	if tx == nil {
		return fmt.Errorf("core database unavailable for admin audit log")
	}
	entry := &AdminAuditLog{
		Action:      strings.TrimSpace(action),
		TargetType:  strings.TrimSpace(targetType),
		TargetID:    strings.TrimSpace(targetID),
		TargetName:  strings.TrimSpace(targetName),
		DiffSummary: AdminAuditDiffJSON(before, after),
	}
	if c != nil {
		entry.ActorID = c.GetInt("id")
		entry.ActorUsername = c.GetString("username")
		entry.ActorRole = c.GetInt("role")
		entry.SourceIP = common.GetRealClientIP(c)
		if c.Request != nil {
			entry.UserAgent = c.Request.UserAgent()
		}
	}
	return tx.Create(entry).Error
}

// WriteSystemAuditLogTx records automated mutations in the transaction that applies them.
func WriteSystemAuditLogTx(tx *gorm.DB, action string, targetType string, targetID string, targetName string, before any, after any) error {
	if tx == nil {
		return fmt.Errorf("core database unavailable for system audit log")
	}
	ua := "lazu-worker"
	if common.Version != "" {
		ua = "lazu-worker/" + common.Version
	}
	entry := &AdminAuditLog{
		ActorID:       0,
		ActorUsername: "system",
		ActorRole:     0,
		Action:        strings.TrimSpace(action),
		TargetType:    strings.TrimSpace(targetType),
		TargetID:      strings.TrimSpace(targetID),
		TargetName:    strings.TrimSpace(targetName),
		DiffSummary:   AdminAuditDiffJSON(before, after),
		SourceIP:      "127.0.0.1",
		UserAgent:     ua,
	}
	return tx.Create(entry).Error
}

// WriteSecurityAuditLog records security-sensitive access and account lifecycle
// events (channel secret reveals, failed logins, account deletion/restoration).
func WriteSecurityAuditLog(c *gin.Context, action string, targetType string, targetID string, targetName string, actorID int, actorUsername string, actorRole int, before any, after any) error {
	err := WriteSecurityAuditLogTx(CoreDB(), c, action, targetType, targetID, targetName, actorID, actorUsername, actorRole, before, after)
	if err != nil {
		common.SysLog("failed to write security audit log: " + err.Error())
	}
	return err
}

func WriteSecurityAuditLogTx(tx *gorm.DB, c *gin.Context, action string, targetType string, targetID string, targetName string, actorID int, actorUsername string, actorRole int, before any, after any) error {
	if tx == nil {
		return fmt.Errorf("core database unavailable for security audit log")
	}
	entry := &AdminAuditLog{
		ActorID:       actorID,
		ActorUsername: strings.TrimSpace(actorUsername),
		ActorRole:     actorRole,
		Action:        strings.TrimSpace(action),
		TargetType:    strings.TrimSpace(targetType),
		TargetID:      strings.TrimSpace(targetID),
		TargetName:    strings.TrimSpace(targetName),
		DiffSummary:   AdminAuditDiffJSON(before, after),
	}
	if c != nil {
		if entry.ActorID == 0 {
			entry.ActorID = c.GetInt("id")
		}
		if entry.ActorUsername == "" {
			entry.ActorUsername = c.GetString("username")
		}
		if entry.ActorRole == 0 {
			entry.ActorRole = c.GetInt("role")
		}
		entry.SourceIP = common.GetRealClientIP(c)
		if c.Request != nil {
			entry.UserAgent = c.Request.UserAgent()
		}
	}
	if entry.ActorUsername == "" {
		entry.ActorUsername = "unknown"
	}
	return tx.Create(entry).Error
}

func AdminAuditDiffJSON(before any, after any) string {
	beforeMap := auditStateMap(before)
	afterMap := auditStateMap(after)
	diff := map[string]any{}
	keys := map[string]struct{}{}
	for key := range beforeMap {
		keys[key] = struct{}{}
	}
	for key := range afterMap {
		keys[key] = struct{}{}
	}
	sortedKeys := make([]string, 0, len(keys))
	for key := range keys {
		sortedKeys = append(sortedKeys, key)
	}
	sort.Strings(sortedKeys)
	for _, key := range sortedKeys {
		beforeValue, beforeOK := beforeMap[key]
		afterValue, afterOK := afterMap[key]
		if beforeOK && afterOK && reflect.DeepEqual(beforeValue, afterValue) {
			continue
		}
		diff[key] = map[string]any{
			"before": maskAuditValue(key, beforeValue),
			"after":  maskAuditValue(key, afterValue),
		}
	}
	raw, err := json.Marshal(diff)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func auditStateMap(value any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return map[string]any{"value": fmt.Sprintf("%v", value)}
	}
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		return map[string]any{"value": string(raw)}
	}
	return result
}

func maskAuditValue(key string, value any) any {
	if key == "settings" {
		if raw, ok := value.(string); ok {
			return RedactChannelQuotaSettings(raw)
		}
	}
	if key == "quota_pacing" {
		if fields, ok := value.(map[string]any); ok {
			configured := fields["status_token"] != nil && fields["status_token"] != ""
			masked := make(map[string]any, len(fields))
			for k, v := range fields {
				if k != "status_token" && k != "clear_status_token" && k != "status_token_configured" {
					masked[k] = maskAuditValue(k, v)
				}
			}
			masked["status_token_configured"] = configured || fields["status_token_configured"] == true
			return masked
		}
	}

	if isSensitiveAuditKey(key) {
		if isEmptyAuditValue(value) {
			return value
		}
		return "***changed***"
	}
	switch typed := value.(type) {
	case map[string]any:
		masked := make(map[string]any, len(typed))
		for nestedKey, nestedValue := range typed {
			masked[nestedKey] = maskAuditValue(nestedKey, nestedValue)
		}
		return masked
	case []any:
		masked := make([]any, 0, len(typed))
		for _, item := range typed {
			if nested, ok := item.(map[string]any); ok {
				masked = append(masked, maskAuditValue("", nested))
			} else {
				masked = append(masked, item)
			}
		}
		return masked
	default:
		return value
	}
}

func isSensitiveAuditKey(key string) bool {
	lower := strings.ToLower(key)
	return lower == "key" ||
		lower == "access_token" ||
		strings.Contains(lower, "secret") ||
		strings.Contains(lower, "password") ||
		strings.Contains(lower, "token") ||
		strings.HasSuffix(lower, "_key")
}

func isEmptyAuditValue(value any) bool {
	if value == nil {
		return true
	}
	if text, ok := value.(string); ok {
		return text == ""
	}
	return false
}

func classifyAuditCategory(action string, fromTokenTable bool) string {
	if fromTokenTable {
		return AuditCategorySecurity
	}
	lower := strings.ToLower(strings.TrimSpace(action))
	if strings.HasPrefix(lower, "system.") {
		return AuditCategorySystem
	}
	if strings.HasPrefix(lower, "auth.") ||
		strings.HasPrefix(lower, "account.") ||
		strings.HasPrefix(lower, "token.") ||
		lower == "channel.key.reveal" ||
		lower == "session.view" {
		return AuditCategorySecurity
	}
	return AuditCategoryAdmin
}

func classifyAuditStatus(action string) string {
	lower := strings.ToLower(strings.TrimSpace(action))
	switch {
	case strings.HasPrefix(lower, "auth.login.failed"),
		strings.HasPrefix(lower, "auth.login.locked"),
		strings.HasSuffix(lower, ".blocked"),
		strings.HasSuffix(lower, ".failed"):
		return AuditStatusBlocked
	case lower == "channel.key.reveal",
		lower == "token.reveal",
		lower == "session.view":
		return AuditStatusSensitive
	case lower == "system.channel.auto_bypass":
		return AuditStatusWarning
	default:
		return AuditStatusOK
	}
}

func normalizeAuditTargetType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "user":
		return "user"
	case "channel", "channel_lane":
		return "channel"
	case "pricing_sell_price", "price_plan", "model":
		return "pricing"
	case "ability":
		return "route"
	case "token":
		return "token"
	case "option":
		return "setting"
	case "top_up":
		return "payment"
	case "agent_session":
		return "session"
	case "account":
		return "account"
	default:
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return "other"
		}
		return trimmed
	}
}

func inferAuditRoute(action string, targetID string) string {
	id := strings.TrimSpace(targetID)
	if id == "" {
		id = ":id"
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "user.quota.adjust":
		return fmt.Sprintf("POST /api/user/%s/quota/adjust", id)
	case "user.create":
		return "POST /api/user/"
	case "user.delete":
		return fmt.Sprintf("DELETE /api/user/%s", id)
	case "user.price_plan.update":
		return fmt.Sprintf("PUT /api/price-plans/members/%s", id)
	case "pricing.sell_price.upsert":
		return "PUT /api/pricing/sell-price"
	case "pricing.sell_price.delete":
		return "DELETE /api/pricing/sell-price"
	case "price_plan.create":
		return "POST /api/price-plans"
	case "price_plan.update":
		return fmt.Sprintf("PUT /api/price-plans/%s", id)
	case "price_plan.delete":
		return fmt.Sprintf("DELETE /api/price-plans/%s", id)
	case "channel.create":
		return "POST /api/channel/"
	case "channel.update":
		return "PUT /api/channel/"
	case "channel.delete":
		return fmt.Sprintf("DELETE /api/channel/%s", id)
	case "channel.status.update":
		return fmt.Sprintf("PUT /api/channel/%s/status", id)
	case "channel.key.reveal":
		return fmt.Sprintf("POST /api/channel/%s/key", id)
	case "channel_health.route_role.update":
		return "PUT /api/channel_health/route_role"
	case "channel_health.route_retreat.clear":
		return "POST /api/channel_health/route_retreat/clear"
	case "model_ops.tier_config.save":
		return "PUT /api/model_ops/tier_config"
	case "model_ops.source.go_live":
		return fmt.Sprintf("POST /api/model_ops/sources/%s/go-live", id)
	case "model_ops.source.remove_watched_models":
		return fmt.Sprintf("DELETE /api/model_ops/sources/%s/watched", id)
	case "model_ops.lane.save", "model_ops.lane.reprice", "model_ops.lane.delete":
		return fmt.Sprintf("PUT /api/model_ops/lanes/%s", id)
	case "settings.update":
		return "PUT /api/option/"
	case "access_address.update", "access_address.grant":
		return "PUT /api/option/access-addresses"
	case "payment.dispute.resolve":
		return fmt.Sprintf("POST /api/user/payment-disputes/%s/resolve", id)
	case "session.view":
		return fmt.Sprintf("GET /api/log/sessions/%s", id)
	case "system.channel.auto_bypass":
		return "WORKER probe/circuit-breaker"
	case "system.channel.auto_enable":
		return "WORKER probe/recovery"
	case "auth.login.failed", "auth.login.locked":
		return "POST /api/user/login"
	case "account.delete":
		return "DELETE /api/user/self"
	case "account.restore":
		return "POST /api/user/restore"
	case "token.create":
		return "POST /api/token/"
	case "token.update":
		return "PUT /api/token/"
	case "token.delete":
		return fmt.Sprintf("DELETE /api/token/%s", id)
	case "token.reveal":
		return fmt.Sprintf("POST /api/token/%s/reveal", id)
	case "token.rotate":
		return fmt.Sprintf("POST /api/token/%s/rotate", id)
	default:
		if strings.HasPrefix(action, "user.manage.") {
			return "POST /api/user/manage"
		}
		if strings.HasPrefix(action, "user.") {
			return "PUT /api/user/"
		}
		return "CONTROL_PLANE"
	}
}

func formatAuditScalar(value any) string {
	if value == nil {
		return "—"
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return "—"
		}
		if len(typed) > 160 {
			return typed[:157] + "..."
		}
		return typed
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case float64:
		if typed == float64(int64(typed)) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		raw, err := json.Marshal(typed)
		if err != nil {
			return fmt.Sprintf("%v", typed)
		}
		text := string(raw)
		if len(text) > 160 {
			return text[:157] + "..."
		}
		return text
	}
}

func parseAuditDiffFields(diffJSON string) []AuditDiffField {
	if strings.TrimSpace(diffJSON) == "" || diffJSON == "{}" {
		return []AuditDiffField{}
	}
	var parsed map[string]map[string]any
	if err := json.Unmarshal([]byte(diffJSON), &parsed); err != nil {
		return []AuditDiffField{}
	}
	keys := make([]string, 0, len(parsed))
	for key := range parsed {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]AuditDiffField, 0, len(keys))
	for _, key := range keys {
		pair := parsed[key]
		beforeStr := formatAuditScalar(pair["before"])
		afterStr := formatAuditScalar(pair["after"])
		masked := strings.Contains(afterStr, "***") || strings.Contains(beforeStr, "***")
		out = append(out, AuditDiffField{
			Field:  key,
			Before: beforeStr,
			After:  afterStr,
			Masked: masked,
		})
	}
	return out
}

func normalizeTokenAuditAction(action string) string {
	trimmed := strings.TrimSpace(action)
	switch trimmed {
	case TokenAuditActionCreate:
		return "token.create"
	case TokenAuditActionUpdate:
		return "token.update"
	case TokenAuditActionDelete:
		return "token.delete"
	default:
		if strings.HasPrefix(trimmed, "token.") {
			return trimmed
		}
		return "token." + trimmed
	}
}

func extractTokenAuditName(beforeJSON string, afterJSON string, fallbackID string) string {
	for _, raw := range []string{afterJSON, beforeJSON} {
		if strings.TrimSpace(raw) == "" || raw == "{}" {
			continue
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(raw), &doc); err == nil {
			if name, ok := doc["name"].(string); ok && strings.TrimSpace(name) != "" {
				return strings.TrimSpace(name)
			}
		}
	}
	return fallbackID
}

func decodeJSONMap(raw string) any {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil
	}
	return out
}

type auditLogRow struct {
	AuditID       string
	TokenEvent    bool
	CreatedAt     time.Time
	ActorID       int
	ActorUsername string
	ActorRole     int
	Action        string
	TargetType    string
	TargetID      string
	TargetName    string
	SourceIP      string
	UserAgent     string
	DiffSummary   string
	BeforeState   string
	AfterState    string
}

func (r auditLogRow) item() AuditLogItem {
	action := r.Action
	targetName := strings.TrimSpace(r.TargetName)
	actorRole := r.ActorRole
	actor := strings.TrimSpace(r.ActorUsername)
	if r.TokenEvent {
		action = normalizeTokenAuditAction(r.Action)
		targetName = extractTokenAuditName(r.BeforeState, r.AfterState, r.TargetID)
		actorRole = common.RoleCommonUser
		if actor == "" {
			actor = fmt.Sprintf("user#%d", r.ActorID)
		}
	}
	if actor == "" {
		actor = "unknown"
		if r.ActorID == 0 && strings.HasPrefix(strings.ToLower(action), "system.") {
			actor = "system"
		}
	}
	if targetName == "" {
		targetName = strings.TrimSpace(r.TargetID)
	}
	return AuditLogItem{
		AuditID: r.AuditID, Category: classifyAuditCategory(action, r.TokenEvent), Status: classifyAuditStatus(action),
		CreatedAt: r.CreatedAt.Unix(), ActorID: r.ActorID, ActorUsername: actor, ActorRole: actorRole, Action: action,
		TargetType: normalizeAuditTargetType(r.TargetType), RawTargetType: r.TargetType, TargetID: r.TargetID,
		TargetName: targetName, SourceIP: r.SourceIP, UserAgent: r.UserAgent, Route: inferAuditRoute(action, r.TargetID),
	}
}

func (r auditLogRow) diffs(action string) []AuditDiffField {
	if !r.TokenEvent {
		return parseAuditDiffFields(r.DiffSummary)
	}
	diffs := parseAuditDiffFields(AdminAuditDiffJSON(decodeJSONMap(r.BeforeState), decodeJSONMap(r.AfterState)))
	if len(diffs) > 0 {
		return diffs
	}
	switch action {
	case "token.reveal":
		return []AuditDiffField{{Field: "token.secret", Before: "sk-••••", After: "***viewed***", Masked: true}}
	case "token.rotate":
		return []AuditDiffField{{Field: "token.secret", Before: "***previous***", After: "***rotated***", Masked: true}}
	}
	return diffs
}

// walkAuditRows pages by applying filters to a single ordered stream. A database
// cursor bounds application memory even when an exact total or facet needs the
// entire time window. Diff decoding is reserved for rows actually returned.
func walkAuditRows(ctx context.Context, query AuditLogListQuery, visit func(auditLogRow) bool) error {
	if CoreDB() == nil {
		return nil
	}
	db := CoreDB().WithContext(ctx)
	var sources []string
	if db.Migrator().HasTable(&AdminAuditLog{}) {
		sources = append(sources, `SELECT
			COALESCE(NULLIF(public_id, ''), 'aud_' || CAST(id AS TEXT)) AS audit_id,
			FALSE AS token_event, created_at, actor_id, actor_username, actor_role, action,
			target_type, target_id, target_name, source_ip, user_agent,
			CAST(diff_summary AS TEXT) AS diff_summary, '' AS before_state, '' AS after_state
			FROM admin_audit_logs`)
	}
	if db.Migrator().HasTable(&TokenAuditLog{}) {
		sources = append(sources, `SELECT 'taud_' || CAST(id AS TEXT) AS audit_id,
			TRUE AS token_event, created_at, user_id AS actor_id, username AS actor_username, 0 AS actor_role, action,
			'token' AS target_type, COALESCE(NULLIF(TRIM(token_public_id), ''), CASE WHEN token_id > 0 THEN CAST(token_id AS TEXT) ELSE '' END) AS target_id,
			'' AS target_name, '' AS source_ip, '' AS user_agent,
			'' AS diff_summary, CAST(before_state AS TEXT) AS before_state, CAST(after_state AS TEXT) AS after_state
			FROM token_audit_logs`)
	}
	if err := ctx.Err(); err != nil || len(sources) == 0 {
		return err
	}
	read := db.Table("(?) AS audit_events", db.Raw(strings.Join(sources, " UNION ALL ")))
	if query.StartTimestamp > 0 {
		read = read.Where("created_at >= ?", time.Unix(query.StartTimestamp, 0).UTC())
	}
	if query.EndTimestamp > 0 {
		read = read.Where("created_at <= ?", time.Unix(query.EndTimestamp, 0).UTC())
	}
	rows, err := read.Order("created_at DESC, audit_id DESC").Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var row auditLogRow
		if err := db.ScanRows(rows, &row); err != nil {
			return err
		}
		if !visit(row) {
			return nil
		}
	}
	return rows.Err()
}

func matchesAuditStatusFilter(itemStatus string, filterStatus string) bool {
	switch strings.ToLower(strings.TrimSpace(filterStatus)) {
	case "", "all":
		return true
	case "ok":
		return itemStatus == AuditStatusOK || itemStatus == AuditStatusSensitive || itemStatus == AuditStatusWarning
	case "warn", "warning", "sensitive":
		return itemStatus == AuditStatusWarning || itemStatus == AuditStatusSensitive
	case "blocked", "danger", "failed":
		return itemStatus == AuditStatusBlocked
	default:
		return itemStatus == filterStatus
	}
}

func matchesAuditKeyword(item AuditLogItem, keyword string) bool {
	if keyword == "" {
		return true
	}
	needle := strings.ToLower(keyword)
	fields := []string{
		item.AuditID,
		item.ActorUsername,
		item.Action,
		item.TargetType,
		item.RawTargetType,
		item.TargetID,
		item.TargetName,
		item.SourceIP,
		item.Route,
	}
	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), needle) {
			return true
		}
	}
	return false
}

type auditFilters struct {
	target   string
	actor    string
	category string
	status   string
	keyword  string
}

func newAuditFilters(query AuditLogListQuery) auditFilters {
	return auditFilters{
		target: strings.ToLower(strings.TrimSpace(query.TargetType)), actor: strings.ToLower(strings.TrimSpace(query.Actor)),
		category: strings.ToLower(strings.TrimSpace(query.Category)), status: query.Status, keyword: strings.TrimSpace(query.Keyword),
	}
}

func (f auditFilters) matches(item AuditLogItem) bool {
	return (f.target == "" || f.target == "all" || item.TargetType == f.target) &&
		(f.actor == "" || f.actor == "all" || strings.ToLower(item.ActorUsername) == f.actor) &&
		matchesAuditStatusFilter(item.Status, f.status) && matchesAuditKeyword(item, f.keyword)
}

func (f auditFilters) matchesCategory(item AuditLogItem) bool {
	return f.category == "" || f.category == "all" || item.Category == f.category
}

func ListAuditLogs(ctx context.Context, query AuditLogListQuery) (AuditLogListResult, error) {
	page := max(1, query.Page)
	pageSize := query.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	pageSize = min(pageSize, 100)

	result := AuditLogListResult{Items: make([]AuditLogItem, 0, pageSize), Page: page, PageSize: pageSize}
	actorSet, targetSet := map[string]struct{}{}, map[string]struct{}{}
	filters := newAuditFilters(query)
	err := walkAuditRows(ctx, query, func(row auditLogRow) bool {
		item := row.item()
		// Facets reflect the entire time window and stay stable as filters change.
		if item.ActorUsername != "" {
			actorSet[item.ActorUsername] = struct{}{}
		}
		if item.TargetType != "" {
			targetSet[item.TargetType] = struct{}{}
		}
		if !filters.matches(item) {
			return true
		}
		result.Counts.All++
		switch item.Category {
		case AuditCategoryAdmin:
			result.Counts.Admin++
		case AuditCategorySystem:
			result.Counts.System++
		case AuditCategorySecurity:
			result.Counts.Security++
		}
		if filters.matchesCategory(item) {
			if result.Total/int64(pageSize) == int64(page-1) {
				item.Diffs = row.diffs(item.Action)
				result.Items = append(result.Items, item)
			}
			result.Total++
		}
		return true
	})
	if err != nil {
		return AuditLogListResult{}, err
	}
	result.Facets.Actors = make([]string, 0, len(actorSet))
	for actor := range actorSet {
		result.Facets.Actors = append(result.Facets.Actors, actor)
	}
	sort.Strings(result.Facets.Actors)
	result.Facets.TargetTypes = make([]string, 0, len(targetSet))
	for target := range targetSet {
		result.Facets.TargetTypes = append(result.Facets.TargetTypes, target)
	}
	sort.Strings(result.Facets.TargetTypes)
	return result, nil
}

func ExportAuditLogs(ctx context.Context, query AuditLogListQuery, limit int) ([]AuditLogItem, bool, error) {
	if limit <= 0 || limit > 10000 {
		limit = 10000
	}
	var items []AuditLogItem
	var truncated bool
	filters := newAuditFilters(query)
	err := walkAuditRows(ctx, query, func(row auditLogRow) bool {
		item := row.item()
		if !filters.matchesCategory(item) || !filters.matches(item) {
			return true
		}
		if len(items) == limit {
			truncated = true
			return false
		}
		item.Diffs = row.diffs(item.Action)
		items = append(items, item)
		return true
	})
	return items, truncated, err
}

func sanitizeAuditCSVCell(value string) string {
	if value == "" {
		return ""
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	default:
		return value
	}
}

func BuildAuditLogsCSV(items []AuditLogItem) ([]byte, error) {
	buf := bytes.NewBuffer([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(buf)
	if err := writer.Write([]string{
		"audit_id", "created_at", "category", "status", "actor", "actor_role",
		"action", "target_type", "target_id", "target_name", "source_ip", "route", "diffs",
	}); err != nil {
		return nil, err
	}
	for _, item := range items {
		diffSummary, _ := json.Marshal(item.Diffs)
		if err := writer.Write([]string{
			sanitizeAuditCSVCell(item.AuditID),
			time.Unix(item.CreatedAt, 0).UTC().Format(time.RFC3339),
			sanitizeAuditCSVCell(item.Category),
			sanitizeAuditCSVCell(item.Status),
			sanitizeAuditCSVCell(item.ActorUsername),
			strconv.Itoa(item.ActorRole),
			sanitizeAuditCSVCell(item.Action),
			sanitizeAuditCSVCell(item.TargetType),
			sanitizeAuditCSVCell(item.TargetID),
			sanitizeAuditCSVCell(item.TargetName),
			sanitizeAuditCSVCell(item.SourceIP),
			sanitizeAuditCSVCell(item.Route),
			sanitizeAuditCSVCell(string(diffSummary)),
		}); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
