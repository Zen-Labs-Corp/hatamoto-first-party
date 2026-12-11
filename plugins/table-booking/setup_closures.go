package main

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func init() {
	setupKindRoute("closures", setupKind{
		table: "tb_closures",
		limit: 1000,
		list: `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', c.id, 'first_day', to_char(c.first_day, 'YYYY-MM-DD'), 'last_day', to_char(c.last_day, 'YYYY-MM-DD'),
  'service_id', c.service_id, 'reason', c.reason) ORDER BY c.last_day DESC, c.first_day DESC, c.id DESC), '[]'::jsonb)
FROM (SELECT id, first_day, last_day, service_id, reason FROM tb_closures ORDER BY last_day DESC, first_day DESC, id DESC LIMIT $1) c`,
		save: saveClosure,
		errs: []errRule{{"tb_closures_service_fk", 400, "unknown service"}},
	})
}

type closureRow struct {
	ID        int64  `json:"id"` // 0 = new
	FirstDay  string `json:"first_day"`
	LastDay   string `json:"last_day"`
	ServiceID *int64 `json:"service_id"` // null = the whole day
	Reason    string `json:"reason"`
}

const (
	closureInsertSQL = `WITH r AS (INSERT INTO tb_closures (first_day, last_day, service_id, reason) VALUES ($1::date, $2::date, $3, $4) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
	closureUpdateSQL = `WITH r AS (UPDATE tb_closures SET first_day = $2::date, last_day = $3::date, service_id = $4, reason = $5, updated_at = now() WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
)

func saveClosure(r sdk.HTTPRequest) (string, []any, string) {
	var in closureRow
	if !decodeBody(r, &in) || in.ID < 0 || in.ID > maxID {
		return "", nil, "bad request"
	}
	in.Reason = strings.TrimSpace(in.Reason)
	first, ok1 := validDay(in.FirstDay)
	last, ok2 := validDay(in.LastDay)
	switch {
	case !ok1 || !ok2:
		return "", nil, "dates are YYYY-MM-DD"
	case last.Before(first):
		return "", nil, "the last day is before the first"
	case last.Sub(first).Hours()/24 > 366:
		return "", nil, "a closure is at most 366 days"
	case in.ServiceID != nil && !validID(*in.ServiceID):
		return "", nil, "unknown service"
	case utf8.RuneCountInString(in.Reason) > 200 || !utf8.ValidString(in.Reason) || hasControl(in.Reason):
		return "", nil, "the reason is at most 200 characters"
	}
	args := []any{in.FirstDay, in.LastDay, in.ServiceID, in.Reason}
	if in.ID > 0 {
		return closureUpdateSQL, append([]any{in.ID}, args...), ""
	}
	return closureInsertSQL, args, ""
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}
