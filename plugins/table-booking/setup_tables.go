package main

import (
	"strings"

	"hatamoto.dev/sdk"
)

func init() {
	setupKindRoute("tables", setupKind{
		table: "tb_tables",
		limit: 500,
		list: `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY t.area_id, t.label, t.id), '[]'::jsonb)
FROM (SELECT id, label, area_id, min_seats, max_seats, online FROM tb_tables ORDER BY area_id, label, id LIMIT $1) t`,
		save: saveTable,
		errs: []errRule{
			{"tb_tables_label_key", 409, "that table label is already used"},
			{"tb_tables_area_fk", 400, "unknown area"},
		},
	})
}

type tableRow struct {
	ID       int64  `json:"id"` // 0 = new
	Label    string `json:"label"`
	AreaID   int64  `json:"area_id"`
	MinSeats int    `json:"min_seats"`
	MaxSeats int    `json:"max_seats"`
	Online   *bool  `json:"online"` // absent = true
}

const (
	tableInsertSQL = `WITH r AS (INSERT INTO tb_tables (label, area_id, min_seats, max_seats, online) VALUES ($1, $2, $3, $4, $5) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
	tableUpdateSQL = `WITH r AS (UPDATE tb_tables SET label = $2, area_id = $3, min_seats = $4, max_seats = $5, online = $6, updated_at = now() WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
)

func saveTable(r sdk.HTTPRequest) (string, []any, string) {
	var in tableRow
	if !decodeBody(r, &in) || in.ID < 0 || in.ID > maxID {
		return "", nil, "bad request"
	}
	in.Label = strings.TrimSpace(in.Label)
	switch {
	case !validText(in.Label, 20):
		return "", nil, "the label is 1 to 20 characters"
	case !validID(in.AreaID):
		return "", nil, "pick an area"
	case in.MinSeats < 1 || in.MaxSeats > 50 || in.MinSeats > in.MaxSeats:
		return "", nil, "seats are 1 to 50, min not above max"
	}
	args := []any{in.Label, in.AreaID, in.MinSeats, in.MaxSeats, in.Online == nil || *in.Online}
	if in.ID > 0 {
		return tableUpdateSQL, append([]any{in.ID}, args...), ""
	}
	return tableInsertSQL, args, ""
}
