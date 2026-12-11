package main

import (
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

func init() {
	setupKindRoute("areas", setupKind{
		table: "tb_areas",
		limit: 100,
		list: `SELECT COALESCE(jsonb_agg(to_jsonb(a) ORDER BY a.name, a.id), '[]'::jsonb)
FROM (SELECT id, name, code, online FROM tb_areas ORDER BY name, id LIMIT $1) a`,
		save: saveArea,
		errs: []errRule{
			{"tb_areas_name_key", 409, "that area name is already used"},
			{"tb_areas_code_key", 409, "that area code is already used"},
		},
	})
}

type areaRow struct {
	ID     int64  `json:"id"` // 0 = new
	Name   string `json:"name"`
	Code   string `json:"code"`
	Online *bool  `json:"online"` // absent = true
}

var areaCodeRe = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

const (
	areaInsertSQL = `WITH r AS (INSERT INTO tb_areas (name, code, online) VALUES ($1, $2, $3) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
	areaUpdateSQL = `WITH r AS (UPDATE tb_areas SET name = $2, code = $3, online = $4, updated_at = now() WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
)

func saveArea(r sdk.HTTPRequest) (string, []any, string) {
	var in areaRow
	if !decodeBody(r, &in) || in.ID < 0 || in.ID > maxID {
		return "", nil, "bad request"
	}
	in.Name = strings.TrimSpace(in.Name)
	if !validText(in.Name, 60) {
		return "", nil, "the name is 1 to 60 characters"
	}
	if !areaCodeRe.MatchString(in.Code) {
		return "", nil, "the code is 1 to 40 lowercase letters, digits or dashes"
	}
	args := []any{in.Name, in.Code, in.Online == nil || *in.Online}
	if in.ID > 0 {
		return areaUpdateSQL, append([]any{in.ID}, args...), ""
	}
	return areaInsertSQL, args, ""
}
