package model

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"gorm.io/gorm"
)

// The usage log's search box narrows the list by what a reader can type: a
// prefix, a word inside the name, or the initials ("cs" for
// claude-sonnet-5-5). A pattern is resolved against the names that could
// appear in the log, and the list is then filtered by the matched ids with
// IN. A pattern that matches nothing yields no rows, never the whole list.

// LogMatch holds the typed patterns of one log query. Any matches a row when
// its user, model, Key or channel matches; the others narrow one dimension.
type LogMatch struct {
	Any, User, Model, Key, Channel string
}

func (m LogMatch) Empty() bool {
	return strings.TrimSpace(m.Any+m.User+m.Model+m.Key+m.Channel) == ""
}

// Match tiers, best first. A multi-word query must match every word.
const (
	logMatchExact      = 100
	logMatchPrefix     = 90
	logMatchWordPrefix = 80
	logMatchContains   = 70
	logMatchInitials   = 60
)

func logMatchKeep(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || unicode.Is(unicode.Han, r)
}

func logMatchNormalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if logMatchKeep(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func logMatchWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !logMatchKeep(r) })
}

func logMatchOne(query, candidate string) int {
	nc := logMatchNormalize(candidate)
	if nc == query {
		return logMatchExact
	}
	if strings.HasPrefix(nc, query) {
		return logMatchPrefix
	}
	words := logMatchWords(candidate)
	for _, w := range words {
		if strings.HasPrefix(w, query) {
			return logMatchWordPrefix
		}
	}
	if strings.Contains(nc, query) {
		return logMatchContains
	}
	if len([]rune(query)) < 2 {
		return 0
	}
	var initials, alpha strings.Builder
	for _, w := range words {
		first := []rune(w)[0]
		initials.WriteRune(first)
		if first >= 'a' && first <= 'z' {
			alpha.WriteRune(first)
		}
	}
	if strings.Contains(initials.String(), query) || strings.Contains(alpha.String(), query) {
		return logMatchInitials
	}
	return 0
}

// LogMatchScore ranks candidate against query; 0 means no match.
func LogMatchScore(query, candidate string) int {
	parts := make([]string, 0, 2)
	for _, p := range strings.Fields(query) {
		if n := logMatchNormalize(p); n != "" {
			parts = append(parts, n)
		}
	}
	if len(parts) == 0 {
		return 0
	}
	total := 0
	for _, p := range parts {
		v := logMatchOne(p, candidate)
		if v == 0 {
			return 0
		}
		total += v
	}
	return total / len(parts)
}

// LogFacet is one name the log could be filtered by, with its requests in
// the window.
type LogFacet struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

// LogFacets lists what the search box suggests. Users and channels are only
// filled for the platform view.
type LogFacets struct {
	Clients  []LogFacet `json:"clients"`
	Users    []LogFacet `json:"users"`
	Models   []LogFacet `json:"models"`
	Keys     []LogFacet `json:"keys"`
	Channels []LogFacet `json:"channels"`
}

const logFacetLimit = 500

// Facets ranks after combining partial hours and slices. Limiting each
// branch first would drop names that are popular across both sources.
func (r LogReport) Facets(ctx context.Context) (LogFacets, error) {
	return r.facets(ctx, nil)
}

// Pattern resolution needs only names for the dimensions being searched.
func (r LogReport) facets(ctx context.Context, pattern *LogMatch) (LogFacets, error) {
	var out LogFacets
	parts, err := r.parts(ctx, r.filter.Start, r.filter.End)
	if err != nil {
		return out, err
	}
	read := func(dim string, dst *[]LogFacet) error {
		if pattern != nil {
			requested := map[string]string{"model": pattern.Model, "key": pattern.Key, "user": pattern.User, "channel": pattern.Channel}
			if dim == "client" || pattern.Any == "" && requested[dim] == "" {
				return nil
			}
		}
		var branches []interface{}
		for _, p := range parts {
			id, name, count := "", "", "COUNT(*)"
			if p.hourly {
				count = "SUM(request_count)"
			}
			switch dim {
			case "user":
				id, name = "user_id", "MAX(username)"
			case "key":
				id, name = "token_id", "MAX(token_name)"
			case "channel":
				id, name = "channel_id", "CAST(channel_id AS VARCHAR(32))"
			case "model":
				id, name = "model_name", "model_name"
			case "client":
				id = "COALESCE(client_framework,'')"
				if p.hourly {
					id = "client"
				}
				name = id
			}
			branches = append(branches, p.query.Session(&gorm.Session{}).Select(id+" AS facet_id, "+name+" AS label, "+count+" AS hits").Group(id))
		}
		tx := TelemetryDB().WithContext(ctx).Table("(?"+strings.Repeat(" UNION ALL ?", len(branches)-1)+") AS facets", branches...).
			Select("CAST(facet_id AS VARCHAR(191)) AS id, MAX(label) AS name, SUM(hits) AS count").Group("facet_id").Order("count DESC, facet_id").Limit(logFacetLimit)
		if dim != "client" {
			tx = tx.Where("label <> '' AND CAST(facet_id AS VARCHAR(191)) <> '0'")
		}
		*dst = []LogFacet{}
		if err := tx.Scan(dst).Error; err != nil {
			return err
		}
		if dim == "client" {
			for i, v := range *dst {
				if v.Name == "" {
					(*dst)[i].ID = "__none__"
				}
			}
		}
		return nil
	}
	if err = read("client", &out.Clients); err != nil {
		return out, err
	}
	if err = read("model", &out.Models); err != nil {
		return out, err
	}
	if err = read("key", &out.Keys); err != nil || r.access != nil {
		return out, err
	}
	if err = read("user", &out.Users); err != nil {
		return out, err
	}
	if err = read("channel", &out.Channels); err != nil {
		return out, err
	}
	return out, resolveLogFacetChannelNames(ctx, out.Channels)
}

func groupLogFacets(tx *gorm.DB, idExpr, nameExpr, groupExpr string) ([]LogFacet, error) {
	var rows []LogFacet
	err := tx.Session(&gorm.Session{}).
		Select(idExpr + " AS id, " + nameExpr + " AS name, COUNT(*) AS count").
		Where(groupExpr + " IS NOT NULL").
		Group(groupExpr).
		Order("count DESC").
		Limit(logFacetLimit).
		Scan(&rows).Error
	out := rows[:0]
	for _, row := range rows {
		if row.ID == "" || row.ID == "0" || row.Name == "" {
			continue
		}
		out = append(out, row)
	}
	return out, err
}

func resolveLogFacetChannelNames(ctx context.Context, channels []LogFacet) error {
	if len(channels) == 0 {
		return nil
	}
	ids := make([]int, 0, len(channels))
	for _, c := range channels {
		if id, err := strconv.Atoi(c.ID); err == nil {
			ids = append(ids, id)
		}
	}
	var rows []struct {
		Id   int
		Name string
	}
	if err := CoreDB().WithContext(ctx).Model(&Channel{}).Select("id, name").Where("id IN ?", ids).Scan(&rows).Error; err != nil {
		return err
	}
	names := make(map[string]string, len(rows))
	for _, row := range rows {
		names[strconv.Itoa(row.Id)] = row.Name
	}
	for i := range channels {
		if name := names[channels[i].ID]; name != "" {
			channels[i].Name = name
		}
	}
	return nil
}

// ResolvedLogMatch is a LogMatch turned into ids. A dimension that was asked
// for and matched nothing is set and empty, which filters every row out.
type ResolvedLogMatch struct {
	active   bool
	any      bool
	users    *[]int
	models   *[]string
	keys     *[]int
	channels *[]int
	// For Any: what each dimension matched.
	anyUsers    []int
	anyModels   []string
	anyKeys     []int
	anyChannels []int
}

func (r ResolvedLogMatch) Active() bool { return r.active }

type logMatchCandidates struct {
	users, models, keys, channels []LogFacet
}

// ResolveAdminLogMatchContext resolves patterns for the platform view against
// the names with traffic in the window and the users, channels, models and
// Keys tables.
func ResolveAdminLogMatchContext(ctx context.Context, m LogMatch, start, end int64) (ResolvedLogMatch, error) {
	if m.Empty() {
		return ResolvedLogMatch{}, nil
	}
	facets, err := AdminLogReport(AdminLogFilter{Start: start, End: end}).facets(ctx, &m)
	if err != nil {
		return ResolvedLogMatch{}, err
	}
	candidates := logMatchCandidates{users: facets.Users, models: facets.Models, keys: facets.Keys, channels: facets.Channels}
	if m.User != "" || m.Any != "" {
		var users []struct {
			Id                    int
			Username, DisplayName string
		}
		if err := CoreDB().WithContext(ctx).Model(&User{}).Select("id, username, display_name").Scan(&users).Error; err != nil {
			return ResolvedLogMatch{}, err
		}
		for _, u := range users {
			id := strconv.Itoa(u.Id)
			candidates.users = append(candidates.users, LogFacet{ID: id, Name: u.Username}, LogFacet{ID: id, Name: u.DisplayName})
		}
	}
	if m.Channel != "" || m.Any != "" {
		var channels []struct {
			Id   int
			Name string
		}
		if err := CoreDB().WithContext(ctx).Model(&Channel{}).Select("id, name").Scan(&channels).Error; err != nil {
			return ResolvedLogMatch{}, err
		}
		for _, ch := range channels {
			candidates.channels = append(candidates.channels, LogFacet{ID: strconv.Itoa(ch.Id), Name: ch.Name})
		}
	}
	// Media jobs and decision refunds write their rows outside the batch that
	// feeds the rollup, so models and Keys also come from their own tables.
	if m.Model != "" || m.Any != "" {
		var models []string
		if err := CoreDB().WithContext(ctx).Model(&Ability{}).Distinct("model").Pluck("model", &models).Error; err != nil {
			return ResolvedLogMatch{}, err
		}
		for _, name := range models {
			candidates.models = append(candidates.models, LogFacet{ID: name, Name: name})
		}
	}
	if m.Key != "" || m.Any != "" {
		var keys []struct {
			Id   int
			Name string
		}
		if err := CoreDB().WithContext(ctx).Unscoped().Model(&Token{}).Select("id, name").Scan(&keys).Error; err != nil {
			return ResolvedLogMatch{}, err
		}
		for _, k := range keys {
			candidates.keys = append(candidates.keys, LogFacet{ID: strconv.Itoa(k.Id), Name: k.Name})
		}
	}
	return resolveLogMatch(m, candidates), nil
}

// ResolveProjectLogMatchContext resolves patterns for a viewer's own log:
// models and Keys only.
func ResolveProjectLogMatchContext(ctx context.Context, access ProjectLogAccess, filter ProjectLogFilter, m LogMatch) (ResolvedLogMatch, error) {
	m.User, m.Channel = "", ""
	if m.Empty() {
		return ResolvedLogMatch{}, nil
	}
	facets, err := ProjectLogReport(access, filter).facets(ctx, &m)
	if err != nil {
		return ResolvedLogMatch{}, err
	}
	return resolveLogMatch(m, logMatchCandidates{models: facets.Models, keys: facets.Keys}), nil
}

func matchLogFacets(query string, facets []LogFacet) []string {
	seen := map[string]struct{}{}
	out := []string{}
	for _, f := range facets {
		if f.ID == "" {
			continue
		}
		if _, ok := seen[f.ID]; ok {
			continue
		}
		if LogMatchScore(query, f.Name) > 0 {
			seen[f.ID] = struct{}{}
			out = append(out, f.ID)
		}
	}
	sort.Strings(out)
	return out
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func logMatchInts(ids []string) []int {
	out := make([]int, 0, len(ids))
	seen := map[int]struct{}{}
	for _, id := range ids {
		if n, err := strconv.Atoi(id); err == nil && n > 0 {
			if _, dup := seen[n]; !dup {
				seen[n] = struct{}{}
				out = append(out, n)
			}
		}
	}
	return out
}

func resolveLogMatch(m LogMatch, c logMatchCandidates) ResolvedLogMatch {
	r := ResolvedLogMatch{active: true}
	// A channel is also found by its number: "#47" or "47".
	channelQuery := func(q string) []string {
		ids := matchLogFacets(q, c.channels)
		if n := strings.TrimPrefix(strings.TrimSpace(q), "#"); isDigits(n) {
			for _, f := range c.channels {
				if f.ID == n {
					ids = append(ids, n)
				}
			}
		}
		return ids
	}
	if q := strings.TrimSpace(m.User); q != "" {
		ids := logMatchInts(matchLogFacets(q, c.users))
		r.users = &ids
	}
	if q := strings.TrimSpace(m.Model); q != "" {
		names := matchLogFacets(q, c.models)
		r.models = &names
	}
	if q := strings.TrimSpace(m.Key); q != "" {
		ids := logMatchInts(matchLogFacets(q, c.keys))
		r.keys = &ids
	}
	if q := strings.TrimSpace(m.Channel); q != "" {
		ids := logMatchInts(channelQuery(q))
		r.channels = &ids
	}
	if q := strings.TrimSpace(m.Any); q != "" {
		r.any = true
		r.anyUsers = logMatchInts(matchLogFacets(q, c.users))
		r.anyModels = matchLogFacets(q, c.models)
		r.anyKeys = logMatchInts(matchLogFacets(q, c.keys))
		r.anyChannels = logMatchInts(channelQuery(q))
	}
	return r
}

// ApplyLogMatch narrows a logs query by a resolved match.
func ApplyLogMatch(tx *gorm.DB, r ResolvedLogMatch) *gorm.DB {
	if !r.active {
		return tx
	}
	if r.users != nil {
		tx = whereLogIn(tx, "logs.user_id", *r.users)
	}
	if r.models != nil {
		tx = whereLogIn(tx, "logs.model_name", *r.models)
	}
	if r.keys != nil {
		tx = whereLogIn(tx, "logs.token_id", *r.keys)
	}
	if r.channels != nil {
		tx = whereLogIn(tx, "logs.channel_id", *r.channels)
	}
	if r.any {
		clauses := []string{}
		args := []any{}
		if len(r.anyUsers) > 0 {
			clauses = append(clauses, "logs.user_id IN ?")
			args = append(args, r.anyUsers)
		}
		if len(r.anyModels) > 0 {
			clauses = append(clauses, "logs.model_name IN ?")
			args = append(args, r.anyModels)
		}
		if len(r.anyKeys) > 0 {
			clauses = append(clauses, "logs.token_id IN ?")
			args = append(args, r.anyKeys)
		}
		if len(r.anyChannels) > 0 {
			clauses = append(clauses, "logs.channel_id IN ?")
			args = append(args, r.anyChannels)
		}
		if len(clauses) == 0 {
			return tx.Where("1 = 0")
		}
		tx = tx.Where("("+strings.Join(clauses, " OR ")+")", args...)
	}
	return tx
}

func whereLogIn[T int | string](tx *gorm.DB, column string, values []T) *gorm.DB {
	if len(values) == 0 {
		return tx.Where("1 = 0")
	}
	return tx.Where(column+" IN ?", values)
}

// logTypeCondition is the type predicate of a request log query. 失败 also
// covers refund rows: a refund returns the charge of a request that failed.
func logTypeCondition(tx *gorm.DB, logType int) *gorm.DB {
	switch logType {
	case LogTypeUnknown:
		return tx.Where("logs.type IN ?", usageRequestLogTypes)
	case LogTypeError, LogTypeRefund:
		return tx.Where("logs.type IN ?", []int{LogTypeError, LogTypeRefund})
	default:
		return tx.Where("logs.type = ?", logType)
	}
}
