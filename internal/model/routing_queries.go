package model

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func QueryOutcomesNeedingBackfillContext(ctx context.Context, start time.Time, end time.Time) ([]RoutingOutcome, error) {
	var outcomes []RoutingOutcome
	store := TelemetryDB().WithContext(ctx)
	predicate := "outcome_at BETWEEN ? AND ? AND (user_retried_within_5min IS NULL OR user_switched_model IS NULL)"
	query, err := routingFactQuery(store, &RoutingOutcome{}, predicate, start, end)
	if err != nil {
		return nil, err
	}
	err = query.Find(&outcomes).Error
	return outcomes, err
}

func GetDecisionByRequestID(requestID string) (*RoutingDecision, error) {
	return GetDecisionByRequestIDContext(context.Background(), requestID)
}

func GetDecisionByRequestIDContext(ctx context.Context, requestID string) (*RoutingDecision, error) {
	var decision RoutingDecision
	query, err := routingFactQuery(TelemetryDB().WithContext(ctx), &RoutingDecision{}, "request_id = ? AND is_primary = ?", requestID, true)
	if err != nil {
		return nil, err
	}
	if err := query.First(&decision).Error; err != nil {
		return nil, err
	}
	return &decision, nil
}

func GetOutcomeByRequestID(requestID string) (*RoutingOutcome, error) {
	return GetOutcomeByRequestIDContext(context.Background(), requestID)
}

func GetOutcomeByRequestIDContext(ctx context.Context, requestID string) (*RoutingOutcome, error) {
	var outcome RoutingOutcome
	query, err := routingFactQuery(TelemetryDB().WithContext(ctx), &RoutingOutcome{}, "request_id = ?", requestID)
	if err != nil {
		return nil, err
	}
	if err := query.First(&outcome).Error; err != nil {
		return nil, err
	}
	return &outcome, nil
}

func RecordRoutingDecision(decision *RoutingDecision) int64 {
	if TelemetryDB() == nil || decision == nil || decision.RequestID == "" {
		return 0
	}
	if relayEventWriterRequired() {
		decision.ID = stableRoutingDecisionID(decision.RequestID)
		if err := PublishRelayEvent(RelayEventTypeRoutingDecision, decision); err != nil {
			common.SysLog("failed to publish routing decision telemetry: " + err.Error())
		}
		return decision.ID
	}
	id, err := createRoutingDecisionSync(decision)
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to record routing decision: %v", err))
		return 0
	}
	return id
}

func createRoutingDecisionSync(decision *RoutingDecision) (int64, error) {
	if TelemetryDB() == nil || decision == nil {
		return 0, nil
	}
	if routingFactsAreViews(TelemetryDB()) {
		decision.ID = stableRoutingDecisionID(decision.RequestID)
		return decision.ID, persistRoutingSnapshot(decision.RequestID, decision.DecisionAt, decision, nil)
	}
	if decision.IsPrimary && decision.RequestID != "" {
		key := "primary:" + decision.RequestID
		decision.IdempotencyKey = &key
		result := TelemetryDB().Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "idempotency_key"}},
			DoNothing: true,
		}).Create(decision)
		if result.Error != nil {
			return 0, result.Error
		}
		if result.RowsAffected == 0 {
			var existing RoutingDecision
			if err := TelemetryDB().Select("id").Where("idempotency_key = ?", key).First(&existing).Error; err != nil {
				return 0, err
			}
			decision.ID = existing.ID
		}
		return decision.ID, nil
	}
	if err := TelemetryDB().Create(decision).Error; err != nil {
		return 0, err
	}
	return decision.ID, nil
}

func RecordRoutingOutcome(outcome *RoutingOutcome) error {
	if TelemetryDB() == nil || outcome == nil || outcome.RequestID == "" {
		return nil
	}
	if outcome.DecisionID == 0 {
		return nil
	}
	if relayEventWriterRequired() {
		return PublishRelayEvent(RelayEventTypeRoutingOutcome, outcome)
	}
	if relayEventQueueAvailable() {
		if err := PublishRelayEvent(RelayEventTypeRoutingOutcome, outcome); err == nil {
			return nil
		} else {
			common.SysLog("failed to publish routing outcome event, falling back to sync write: " + err.Error())
		}
	}
	return recordRoutingOutcomeSync(outcome)
}

// RecordRoutingOutcomeSync publishes durably before returning in PostgreSQL;
// embedded development persists directly when it has no event writer.
func RecordRoutingOutcomeSync(outcome *RoutingOutcome) error {
	if relayEventWriterRequired() {
		return PublishRelayEvent(RelayEventTypeRoutingOutcome, outcome)
	}
	return recordRoutingOutcomeSync(outcome)
}

func recordRoutingOutcomeSync(outcome *RoutingOutcome) error {
	if TelemetryDB() == nil || outcome == nil || outcome.RequestID == "" || outcome.DecisionID == 0 {
		return nil
	}
	if routingFactsAreViews(TelemetryDB()) {
		return persistRoutingSnapshot(outcome.RequestID, outcome.OutcomeAt, nil, outcome)
	}
	return TelemetryDB().Clauses(routingOutcomeConflictClause()).Create(outcome).Error
}

func routingOutcomeConflictClause() clause.OnConflict {
	return clause.OnConflict{
		Columns: []clause.Column{{Name: "request_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"outcome_at",
			"decision_id",
			"user_id",
			"project_id",
			"model_name",
			"channel_id",
			"final_group",
			"status_code",
			"error_code",
			"error_type",
			"provider_attempted",
			"health_eligible",
			"health_failed",
			"is_retry",
			"retry_count",
			"actual_input_tokens",
			"cached_input_tokens",
			"cache_write_tokens",
			"cache_write_5m_tokens",
			"cache_write_1h_tokens",
			"cache_miss_tokens",
			"actual_output_tokens",
			"reasoning_tokens",
			"audio_input_tokens",
			"audio_output_tokens",
			"image_input_tokens",
			"image_output_tokens",
			"charged_cost_usd",
			"upstream_cost_usd",
			"gross_margin_usd",
			"total_duration_ms",
			"was_streaming",
			"stream_aborted",
			"max_stall_ms",
			"finish_reason",
		}),
	}
}

func HasUserRetriedContext(ctx context.Context, userID *int, promptHash string, start time.Time, end time.Time) (bool, error) {
	if userID == nil || *userID == 0 || promptHash == "" {
		return false, nil
	}
	return routingDecisionExists(TelemetryDB().WithContext(ctx), "user_id = ? AND prompt_hash = ? AND decision_at > ? AND decision_at <= ?", *userID, promptHash, start, end)
}

func HasUserSwitchedModelContext(ctx context.Context, sessionID string, resolvedModel string, start time.Time, end time.Time) (bool, error) {
	if sessionID == "" || resolvedModel == "" {
		return false, nil
	}
	return routingDecisionExists(TelemetryDB().WithContext(ctx), "session_id = ? AND resolved_model <> ? AND decision_at > ? AND decision_at <= ?", sessionID, resolvedModel, start, end)
}

func UpdateOutcomeQualitySignalsContext(ctx context.Context, requestID string, retried bool, switched bool) error {
	store := TelemetryDB().WithContext(ctx)
	if routingFactsAreViews(store) {
		result := store.Model(&Log{}).Where("request_ts = ? AND request_id = ? AND ro_request_id IS NOT NULL", requestTimestamp(requestID, 0), requestID).
			Updates(map[string]interface{}{
				"routing_outcome_json":        gorm.Expr("(routing_outcome_json::jsonb || jsonb_build_object('user_retried_within_5min', ?::boolean, 'user_switched_model', ?::boolean))::text", retried, switched),
				"ro_user_retried_within_5min": retried,
				"ro_user_switched_model":      switched,
			})
		if result.Error != nil || result.RowsAffected > 0 {
			return result.Error
		}
		return store.Table("routing_outcome_legacy").Where("request_id = ?", requestID).Updates(map[string]interface{}{"user_retried_within_5min": retried, "user_switched_model": switched}).Error
	}
	return store.Model(&RoutingOutcome{}).
		Where("request_id = ?", requestID).
		Updates(map[string]any{
			"user_retried_within_5min": retried,
			"user_switched_model":      switched,
		}).Error
}

// routingFactQuery reads routing facts from the typed log columns and any
// pre-cutover history, filtering each branch before the correlated
// superseded-history lookup. OFFSET 0 keeps that lookup a per-row index probe
// instead of a full retained-history anti-join. request_ts is deliberately not
// a time filter: ingress time and the fact's own timestamp need not fall in
// the same window. Parsing GORM's cached Go schema performs no database probes.
func routingFactQuery(store *gorm.DB, fact interface{}, predicate string, args ...interface{}) (*gorm.DB, error) {
	if !routingFactsAreViews(store) {
		return store.Model(fact).Where(predicate, args...), nil
	}
	statement := &gorm.Statement{DB: store}
	if err := statement.Parse(fact); err != nil {
		return nil, err
	}
	table := statement.Schema.Table
	layout := routingDecisionLayout()
	if table == "routing_outcome" {
		layout = routingOutcomeLayout()
	}
	columns := map[string]string{}
	for _, field := range layout.fields {
		columns[field.dbName] = "snap." + field.column
	}
	for _, field := range layout.excluded {
		columns[field.dbName] = "NULL::" + field.sqlType
	}
	var projected, historical []string
	for _, field := range statement.Schema.Fields {
		if field.DBName == "" {
			continue
		}
		projected = append(projected, columns[field.DBName]+" AS "+field.DBName)
		historical = append(historical, "fact."+field.DBName)
	}
	sql := "SELECT fact.* FROM (SELECT " + strings.Join(projected, ",") + " FROM logs snap WHERE snap." + layout.marker + " IS NOT NULL) fact WHERE " + predicate +
		" UNION ALL SELECT " + strings.Join(historical, ",") + " FROM " + table + "_legacy fact WHERE (" + predicate + ") AND NOT EXISTS (" +
		"SELECT 1 FROM logs newer WHERE newer.request_id = fact.request_id AND newer." + layout.marker + " IS NOT NULL OFFSET 0)"
	values := append(append([]interface{}{}, args...), args...)
	source := store.Raw(sql, values...)
	return store.Table("(?) AS "+table, source), nil
}

func routingDecisionExists(store *gorm.DB, predicate string, args ...interface{}) (bool, error) {
	query, err := routingFactQuery(store, &RoutingDecision{}, predicate, args...)
	if err != nil {
		return false, err
	}
	var found struct{ Present bool }
	err = store.Raw("SELECT EXISTS (?) AS present", query.Select("1").Limit(1)).Scan(&found).Error
	return found.Present, err
}

// BackfillRoutingQuality processes PostgreSQL facts in short, independently
// committed windows. Missing primary decisions stay eligible for a later pass.
// Completed flags are the durable progress marker, even across worker restarts.
func BackfillRoutingQuality(ctx context.Context, start, end time.Time) error {
	db := TelemetryDB().WithContext(ctx)
	// PostgreSQL timestamps have microsecond precision. Visit the newest
	// requests first so recovery of a backlog cannot starve fresh observations.
	start = start.Truncate(time.Microsecond)
	for end = end.Truncate(time.Microsecond); !end.Before(start); {
		from := end.Add(-5*time.Minute + time.Microsecond)
		if from.Before(start) {
			from = start
		}
		if err := fillQualityWindow(db, from, end); err != nil {
			return err
		}
		end = from.Add(-time.Microsecond)
	}
	return ctx.Err()
}

type qualityCandidate struct {
	RequestTS, LogID                     int64
	Legacy                               bool
	RequestID                            string
	OutcomeAt                            time.Time
	UserID                               int
	PromptHash, SessionID, ResolvedModel string
	Retried, Switched                    bool
}

// In a hot window, bind the primary lookup to each candidate, never to all
// retained decisions. As in GetDecisionByRequestIDContext the lowest primary
// id wins. The physical key locates the carrier even for skewed snapshots.
func fillQualityWindow(db *gorm.DB, start, end time.Time) error {
	primary, err := routingFactQuery(db, &RoutingDecision{}, "request_id = c.request_id AND is_primary")
	if err != nil {
		return err
	}
	primary = primary.Select("user_id,prompt_hash,session_id,resolved_model").Order("id").Limit(1)
	var rows []qualityCandidate
	err = db.Raw(`WITH candidates AS (
 SELECT request_ts,id AS log_id,false AS legacy,ro_request_id AS request_id,ro_outcome_at AS outcome_at
 FROM logs WHERE ro_request_id IS NOT NULL AND ro_outcome_at BETWEEN ? AND ?
 AND (ro_user_retried_within_5min IS NULL OR ro_user_switched_model IS NULL)
 UNION ALL
 SELECT 0,0,true,o.request_id,o.outcome_at FROM routing_outcome_legacy o
 WHERE o.outcome_at BETWEEN ? AND ? AND (o.user_retried_within_5min IS NULL OR o.user_switched_model IS NULL)
 AND NOT EXISTS (SELECT 1 FROM logs newer WHERE newer.request_id=o.request_id AND newer.ro_request_id IS NOT NULL OFFSET 0))
 SELECT c.*,d.* FROM candidates c JOIN LATERAL (?) d ON true ORDER BY c.outcome_at`, start, end, start, end, primary).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return err
	}
	future, err := routingFactQuery(db, &RoutingDecision{}, "decision_at > ? AND decision_at <= ?", rows[0].OutcomeAt, rows[len(rows)-1].OutcomeAt.Add(5*time.Minute))
	if err != nil {
		return err
	}
	var events []struct {
		DecisionAt            time.Time
		UserID                int
		PromptHash, SessionID string
		ResolvedModel         *string
	}
	if err := future.Select("decision_at,user_id,prompt_hash,session_id,resolved_model").Order("decision_at").Scan(&events).Error; err != nil {
		return err
	}
	// Sliding (outcome, outcome+5m] interval. For a session only the latest
	// model and the latest timestamp with a different model can affect EXISTS.
	type prompt struct {
		user int
		hash string
	}
	type switchPoint struct {
		model     string
		at, other time.Time
	}
	last := make(map[prompt]time.Time)
	sessions := make(map[string]switchPoint)
	for i := range rows {
		r := &rows[i]
		until := r.OutcomeAt.Add(5 * time.Minute)
		for len(events) > 0 && !events[0].DecisionAt.After(until) {
			e := events[0]
			events = events[1:]
			if e.UserID != 0 && e.PromptHash != "" {
				last[prompt{e.UserID, e.PromptHash}] = e.DecisionAt
			}
			// SQL <> never matches NULL, but does match an empty model.
			if e.SessionID != "" && e.ResolvedModel != nil {
				p := sessions[e.SessionID]
				if p.model != *e.ResolvedModel {
					p.other = p.at
				}
				p.model, p.at = *e.ResolvedModel, e.DecisionAt
				sessions[e.SessionID] = p
			}
		}
		r.Retried = last[prompt{r.UserID, r.PromptHash}].After(r.OutcomeAt)
		if p, ok := sessions[r.SessionID]; ok && r.ResolvedModel != "" {
			r.Switched = p.other.After(r.OutcomeAt) || (p.model != r.ResolvedModel && p.at.After(r.OutcomeAt))
		}
	}
	for len(rows) > 0 {
		n := min(256, len(rows))
		if err := writeQualityBatch(db, rows[:n]); err != nil {
			return err
		}
		rows = rows[n:]
		// Yield between commits when catching up, never sleep holding row locks.
		if len(rows) > 0 {
			select {
			case <-db.Statement.Context.Done():
				return db.Statement.Context.Err()
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	return nil
}

// Guard against a concurrent verdict replacement or another worker having
// completed the flags. Keep the typed projection and its JSON in one write.
func writeQualityBatch(db *gorm.DB, rows []qualityCandidate) error {
	for _, legacy := range []bool{false, true} {
		var parts []string
		var args []any
		var lo, hi int64
		for _, r := range rows {
			if r.Legacy != legacy {
				continue
			}
			if len(parts) == 0 {
				lo, hi = r.RequestTS, r.RequestTS
			}
			lo, hi = min(lo, r.RequestTS), max(hi, r.RequestTS)
			parts = append(parts, "(?::bigint,?::bigint,?::text,?::timestamptz,?::boolean,?::boolean)")
			args = append(args, r.RequestTS, r.LogID, r.RequestID, r.OutcomeAt, r.Retried, r.Switched)
		}
		if len(parts) == 0 {
			continue
		}
		src := " FROM (VALUES " + strings.Join(parts, ",") + ") v(ts,id,rid,at_time,retried,switched) "
		sql := `UPDATE logs l SET ro_user_retried_within_5min=v.retried,ro_user_switched_model=v.switched,
   routing_outcome_json=(l.routing_outcome_json::jsonb || jsonb_build_object('user_retried_within_5min',v.retried,'user_switched_model',v.switched))::text` + src + `
   WHERE l.request_ts=v.ts AND l.id=v.id AND l.ro_request_id=v.rid AND l.ro_outcome_at=v.at_time
   AND (l.ro_user_retried_within_5min IS NULL OR l.ro_user_switched_model IS NULL) AND l.request_ts BETWEEN ? AND ?`
		if legacy {
			sql = `UPDATE routing_outcome_legacy o SET user_retried_within_5min=v.retried,user_switched_model=v.switched` + src + `
      WHERE o.request_id=v.rid AND o.outcome_at=v.at_time AND (o.user_retried_within_5min IS NULL OR o.user_switched_model IS NULL)
      AND NOT EXISTS (SELECT 1 FROM logs newer WHERE newer.request_id=o.request_id AND newer.ro_request_id IS NOT NULL OFFSET 0)`
		} else {
			args = append(args, lo, hi)
		}
		// A contended diagnostic write must not consume the entire tick.
		ctx, cancel := context.WithTimeout(db.Statement.Context, 2*time.Second)
		err := db.WithContext(ctx).Exec(sql, args...).Error
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}
