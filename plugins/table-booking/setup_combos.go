package main

import (
	"slices"

	"hatamoto.dev/sdk"
)

func init() {
	setupKindRoute("combos", setupKind{
		table: "tb_combos",
		limit: 500,
		list: `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', c.id, 'table_ids', c.table_ids, 'min_seats', c.min_seats, 'max_seats', c.max_seats) ORDER BY c.id), '[]'::jsonb)
FROM (SELECT c.id, c.min_seats, c.max_seats,
  (SELECT COALESCE(jsonb_agg(ct.table_id ORDER BY ct.table_id), '[]'::jsonb) FROM tb_combo_tables ct WHERE ct.combo_id = c.id) AS table_ids
 FROM tb_combos c ORDER BY c.id LIMIT $1) c`,
		save: saveCombo,
		errs: []errRule{{"tb_combo_tables_table_fk", 400, "unknown table"}},
	})
}

type comboRow struct {
	ID       int64   `json:"id"` // 0 = new
	TableIDs []int64 `json:"table_ids"`
	MinSeats int     `json:"min_seats"`
	MaxSeats int     `json:"max_seats"`
}

// The table ids travel as JSON text read with $n::jsonb; one statement saves
// the combination and its table set.
const (
	comboInsertSQL = `WITH c AS (INSERT INTO tb_combos (min_seats, max_seats) VALUES ($1, $2) RETURNING id),
 i AS (INSERT INTO tb_combo_tables (combo_id, table_id) SELECT c.id, j.t::bigint FROM c, jsonb_array_elements_text($3::jsonb) AS j(t))
SELECT jsonb_build_object('id', (SELECT id FROM c))`
	comboUpdateSQL = `WITH c AS (UPDATE tb_combos SET min_seats = $2, max_seats = $3, updated_at = now() WHERE id = $1 RETURNING id),
 d AS (DELETE FROM tb_combo_tables WHERE combo_id IN (SELECT id FROM c) AND NOT (table_id = ANY (ARRAY(SELECT t::bigint FROM jsonb_array_elements_text($4::jsonb) AS j(t))))),
 i AS (INSERT INTO tb_combo_tables (combo_id, table_id) SELECT c.id, j.t::bigint FROM c, jsonb_array_elements_text($4::jsonb) AS j(t)
   WHERE NOT EXISTS (SELECT 1 FROM tb_combo_tables x WHERE x.combo_id = c.id AND x.table_id = j.t::bigint))
SELECT jsonb_build_object('id', (SELECT id FROM c))`
)

func saveCombo(r sdk.HTTPRequest) (string, []any, string) {
	var in comboRow
	if !decodeBody(r, &in) || in.ID < 0 || in.ID > maxID {
		return "", nil, "bad request"
	}
	ids := slices.Clone(in.TableIDs)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) != len(in.TableIDs) || len(ids) < 2 || len(ids) > 8 || !validID(ids[0]) || !validID(ids[len(ids)-1]) {
		return "", nil, "a combination has 2 to 8 different tables"
	}
	if in.MinSeats < 1 || in.MaxSeats > 99 || in.MinSeats > in.MaxSeats {
		return "", nil, "seats are 1 to 99, min not above max"
	}
	if in.ID > 0 {
		return comboUpdateSQL, []any{in.ID, in.MinSeats, in.MaxSeats, jsonText(ids)}, ""
	}
	return comboInsertSQL, []any{in.MinSeats, in.MaxSeats, jsonText(ids)}, ""
}
