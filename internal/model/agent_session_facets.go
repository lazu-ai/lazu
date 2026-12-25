package model

import "context"

type AgentSessionFacetItem struct {
	ID    int    `json:"id,omitempty"`
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

type AgentSessionFacetGroup struct {
	Total int64                   `json:"total"`
	Items []AgentSessionFacetItem `json:"items"`
}

type AgentSessionResults struct {
	Total      int64 `json:"total"`
	LastFailed int64 `json:"last_failed"`
	Failed     int64 `json:"failed"`
	OK         int64 `json:"ok"`
}

type AgentSessionFacets struct {
	Users   AgentSessionFacetGroup `json:"users"`
	Clients AgentSessionFacetGroup `json:"clients"`
	Keys    AgentSessionFacetGroup `json:"keys"`
	Results AgentSessionResults    `json:"results"`
}

// Facets counts each menu with its own selection removed. Self reads keep
// the authenticated account on every query and never resolve account names.
func (q AgentSessionQuery) Facets(ctx context.Context) (AgentSessionFacets, error) {
	var out AgentSessionFacets
	if !q.Self {
		if err := q.facetGroup(ctx, "user_id", &out.Users); err != nil {
			return out, err
		}
		ids := make([]int, len(out.Users.Items))
		for i, user := range out.Users.Items {
			ids[i] = user.ID
		}
		names, err := agentSessionUsernames(ctx, ids)
		if err != nil {
			return out, err
		}
		for i, user := range out.Users.Items {
			out.Users.Items[i].Name = names[user.ID]
		}
	}
	if err := q.facetGroup(ctx, "client", &out.Clients); err != nil {
		return out, err
	}
	if err := q.facetGroup(ctx, "token_name", &out.Keys); err != nil {
		return out, err
	}

	columns := `COUNT(*) AS total,
		COUNT(*) FILTER (WHERE ` + sessionLastFailedSQL + `) AS last_failed,
		COUNT(*) FILTER (WHERE ` + sessionFailedSQL + `) AS failed,
		COUNT(*) FILTER (WHERE ` + sessionOKSQL + `) AS ok`
	// Self has no account menu. Count the fully filtered sessions in this
	// same scan, since only the result selection is missing here.
	selected := q.resultPredicate()
	if q.Self && selected != "" {
		columns += ", COUNT(*) FILTER (WHERE " + selected + ") AS selected"
	}
	q.OnlyFailed, q.Result = false, ""
	var counts struct {
		AgentSessionResults
		Selected int64
	}
	if err := agentSessionBaseQuery(ctx, q).Select(columns).Scan(&counts).Error; err != nil {
		return out, err
	}
	out.Results = counts.AgentSessionResults
	if q.Self {
		out.Users = AgentSessionFacetGroup{Total: counts.Total, Items: []AgentSessionFacetItem{}}
		if selected != "" {
			out.Users.Total = counts.Selected
		}
	}
	return out, nil
}

// The window runs over all groups before LIMIT. Sort unnamed Keys last so
// they contribute to the total without displacing a selectable Key.
func (q AgentSessionQuery) facetGroup(ctx context.Context, column string, out *AgentSessionFacetGroup) error {
	expr, alias, order := column, "name", "count DESC, name ASC"
	switch column {
	case "user_id":
		q.UserID = 0
		alias, order = "id", "count DESC, user_id ASC"
	case "client":
		q.Client = ""
	case "token_name":
		q.TokenName = ""
		expr = "COALESCE(token_name, '')"
		order = "CASE WHEN " + expr + " = '' THEN 1 ELSE 0 END, " + order
	}
	var rows []struct {
		AgentSessionFacetItem
		Total int64
	}
	if err := agentSessionBaseQuery(ctx, q).
		Select(expr + " AS " + alias + ", COUNT(*) AS count, SUM(COUNT(*)) OVER () AS total").
		Group(expr).Order(order).Limit(logFacetLimit).Scan(&rows).Error; err != nil {
		return err
	}
	out.Items = make([]AgentSessionFacetItem, 0, len(rows))
	for _, row := range rows {
		out.Total = row.Total
		if column == "token_name" && row.Name == "" {
			continue
		}
		out.Items = append(out.Items, row.AgentSessionFacetItem)
	}
	return nil
}

func agentSessionUsernames(ctx context.Context, ids []int) (map[int]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var users []User
	if err := CoreDB().WithContext(ctx).Unscoped().Select("id", "username").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return nil, err
	}
	names := make(map[int]string, len(users))
	for _, user := range users {
		names[user.Id] = user.Username
	}
	return names, nil
}
