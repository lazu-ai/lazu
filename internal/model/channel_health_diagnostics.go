package model

import (
	"context"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/types"
)

func channelHealthCallerFaultSQLCodes() string {
	codes := types.ChannelHealthCallerFaultCodes()
	values := make([]string, 0, len(codes))
	for _, code := range codes {
		values = append(values, "'"+strings.ReplaceAll(string(code), "'", "''")+"'")
	}
	return strings.Join(values, ",")
}

func channelHealthProbeEvidenceExpr(alias string) string {
	message := "LOWER(COALESCE(" + alias + ".error_message, ''))"
	var matches []string
	escape := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_", "'", "''")
	for _, prefix := range types.ChannelHealthCallerFaultProbePrefixes() {
		matches = append(matches, message+" LIKE '"+escape.Replace(prefix)+"%' ESCAPE '!'")
	}
	for _, phrase := range types.ChannelHealthCallerFaultProbePhrases() {
		matches = append(matches, message+" LIKE '%"+escape.Replace(phrase)+"%' ESCAPE '!'")
	}
	return "(" + alias + ".success OR NOT (" + strings.Join(matches, " OR ") + "))"
}

type ChannelHealthRejectedRow struct {
	ModelName string
	Lane      string
	ChannelID int
	ErrorCode string
	Count     int64
}

// QueryChannelHealthRejectedContext is admin-only diagnostic evidence. It reads
// typed outcome columns in an indexed time window, and never feeds availability.
// Error details have no typed historical column, so no feature is inferred.
func QueryChannelHealthRejectedContext(ctx context.Context, from, to time.Time) ([]ChannelHealthRejectedRow, error) {
	db := channelHealthDB()
	if db == nil {
		return nil, ctx.Err()
	}
	db = db.WithContext(ctx)
	if !channelHealthHasTable(db, &RoutingOutcome{}) || !channelHealthHasTable(db, &RoutingDecision{}) {
		return nil, ctx.Err()
	}
	population := "COALESCE(o.error_code, '') IN (" + channelHealthCallerFaultSQLCodes() + ")"
	source := "routing_outcome AS o"
	join := "LEFT JOIN routing_decision d ON d.id = o.decision_id"
	modelExpr := "COALESCE(NULLIF(d.resolved_model, ''), NULLIF(d.requested_model, ''), 'unknown')"
	var args []any
	if routingFactsAreViews(db) {
		windowed, sourceArgs := channelHealthWindowSourcePostgres(from, to, false, population)
		source, join = "("+windowed+") AS o", ""
		modelExpr = "COALESCE(NULLIF(o.decision_resolved_model, ''), NULLIF(o.decision_requested_model, ''), 'unknown')"
		args = append(args, sourceArgs...)
	}
	query := "SELECT " + modelExpr + " AS model_name, " + channelHealthLaneExpr() + " AS lane, o.channel_id, o.error_code, COUNT(*) AS count FROM " + source + " " + join + " WHERE o.outcome_at >= ? AND o.outcome_at < ? AND " + population + " AND COALESCE(o.final_group, '') <> '' AND o.channel_id > 0 GROUP BY 1,2,3,4"
	args = append(args, from, to)
	var rows []ChannelHealthRejectedRow
	if err := channelHealthScan(db, channelHealthQueryTables(db, query), &rows, args...); err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].Lane = NormalizeChannelLane(rows[i].Lane)
	}
	return rows, nil
}

type ChannelHealthProbeStreak struct {
	ModelName           string
	Lane                string
	ChannelID           int
	ConsecutiveFailures int
	LastError           string
}

// QueryChannelHealthProbeStreaksContext reads only valid channel evidence. A
// caller rejection neither breaks a failure streak nor creates a new failure.
func QueryChannelHealthProbeStreaksContext(ctx context.Context, since time.Time) ([]ChannelHealthProbeStreak, error) {
	db := channelHealthDB()
	if db == nil {
		return nil, ctx.Err()
	}
	db = db.WithContext(ctx)
	if !channelHealthHasTable(db, &ChannelProbeResult{}) {
		return nil, ctx.Err()
	}
	// Old builtin lane names and their current names share one probe sequence.
	lane := "LOWER(TRIM(COALESCE(p.lane, '')))"
	normalized := "CASE"
	for _, current := range []string{ChannelLaneStable, ChannelLaneAgent} {
		aliases := historicalLaneSlugs(current)
		for i := range aliases {
			aliases[i] = "'" + strings.ReplaceAll(aliases[i], "'", "''") + "'"
		}
		normalized += " WHEN " + lane + " IN (" + strings.Join(aliases, ",") + ") THEN '" + current + "'"
	}
	normalized += " ELSE COALESCE(NULLIF(" + lane + ", ''), '" + ChannelLaneStable + "') END"
	query := `WITH probes AS (
 SELECT p.*, ` + normalized + ` AS health_lane
 FROM channel_probe_result p WHERE p.probed_at >= ? AND NOT p.skipped AND COALESCE(p.modality, '') <> ? AND ` + channelHealthProbeEvidenceExpr("p") + `
 ), ranked AS (
 SELECT p.model_name, p.health_lane AS lane, p.channel_id, p.success, p.error_message,
 ROW_NUMBER() OVER (PARTITION BY p.model_name,p.health_lane,p.channel_id ORDER BY p.probed_at DESC,p.id DESC) AS evidence_rank
 FROM probes p
 ), first_success AS (
 SELECT model_name,lane,channel_id,MIN(CASE WHEN success THEN evidence_rank END) AS first_success FROM ranked GROUP BY 1,2,3
 ) SELECT r.model_name,r.lane,r.channel_id,
 SUM(CASE WHEN r.evidence_rank < COALESCE(s.first_success,2147483647) THEN 1 ELSE 0 END) AS consecutive_failures,
 MAX(CASE WHEN r.evidence_rank=1 THEN COALESCE(r.error_message,'') ELSE '' END) AS last_error
 FROM ranked r JOIN first_success s ON s.model_name=r.model_name AND s.lane=r.lane AND s.channel_id=r.channel_id GROUP BY 1,2,3`
	var rows []ChannelHealthProbeStreak
	if err := channelHealthScan(db, channelHealthQueryTables(db, query), &rows, since, ChannelProbeModalityVideoLiveness); err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].Lane = NormalizeChannelLane(rows[i].Lane)
	}
	return rows, nil
}
