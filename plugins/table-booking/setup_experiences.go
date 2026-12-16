package main

import (
	"regexp"
	"slices"
	"strings"

	"hatamoto.dev/sdk"
)

// An experience row says WHEN and WHERE it can be booked. What it sells (price,
// price options, guest bounds) is read from the published entry with the same
// code, so no price is stored here.
func init() {
	setupKindRoute("experiences", setupKind{
		table: "tb_experiences",
		limit: 100,
		list: `SELECT COALESCE(jsonb_agg(to_jsonb(s) ORDER BY s.name, s.id), '[]'::jsonb)
FROM (SELECT id, code, name, service_id, area_id, weekdays, times, online
 FROM tb_experiences ORDER BY name, id LIMIT $1) s`,
		save: saveExperience,
		errs: []errRule{
			{"tb_experiences_code_key", 409, "that code is already used"},
			{"tb_experiences_service_fk", 400, "unknown service"},
			{"tb_experiences_area_fk", 400, "unknown area"},
		},
	})
}

var experienceCodeRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

type experienceRow struct {
	ID        int64    `json:"id"` // 0 = new
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	ServiceID int64    `json:"service_id"`
	AreaID    *int64   `json:"area_id"`
	Weekdays  []int    `json:"weekdays"`
	Times     []string `json:"times"`
	Online    bool     `json:"online"`
}

const (
	experienceInsertSQL = `WITH r AS (INSERT INTO tb_experiences (code, name, service_id, area_id, weekdays, times, online)
 VALUES ($1, $2, $3, $4, ARRAY(SELECT d::smallint FROM jsonb_array_elements_text($5::jsonb) AS w(d)), ARRAY(SELECT t FROM jsonb_array_elements_text($6::jsonb) WITH ORDINALITY AS x(t, n) ORDER BY n), $7) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
	experienceUpdateSQL = `WITH r AS (UPDATE tb_experiences SET code = $2, name = $3, service_id = $4, area_id = $5,
 weekdays = ARRAY(SELECT d::smallint FROM jsonb_array_elements_text($6::jsonb) AS w(d)),
 times = ARRAY(SELECT t FROM jsonb_array_elements_text($7::jsonb) WITH ORDINALITY AS x(t, n) ORDER BY n), online = $8, updated_at = now() WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
)

func saveExperience(r sdk.HTTPRequest) (string, []any, string) {
	var in experienceRow
	if !decodeBody(r, &in) || in.ID < 0 || in.ID > maxID {
		return "", nil, "bad request"
	}
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case !experienceCodeRe.MatchString(in.Code):
		return "", nil, "the code is 1 to 40 characters: lower case letters, digits and dashes"
	case !validText(in.Name, 60):
		return "", nil, "the name is 1 to 60 characters"
	case !validID(in.ServiceID):
		return "", nil, "pick a service"
	case in.AreaID != nil && !validID(*in.AreaID):
		return "", nil, "unknown area"
	case len(in.Weekdays) == 0 || len(in.Weekdays) > 7:
		return "", nil, "pick at least one weekday"
	case len(in.Times) == 0 || len(in.Times) > 24:
		return "", nil, "give 1 to 24 start times"
	}
	for _, tm := range in.Times {
		if !validClock(tm) {
			return "", nil, "times are HH:MM"
		}
	}
	times := slices.Clone(in.Times)
	slices.Sort(times)
	if len(slices.Compact(slices.Clone(times))) != len(times) {
		return "", nil, "a start time is listed twice"
	}
	days := slices.Clone(in.Weekdays)
	slices.Sort(days)
	days = slices.Compact(days)
	if days[0] < 1 || days[len(days)-1] > 7 {
		return "", nil, "pick at least one weekday"
	}
	args := []any{in.Code, in.Name, in.ServiceID, in.AreaID, jsonText(days), jsonText(times), in.Online}
	if in.ID > 0 {
		return experienceUpdateSQL, append([]any{in.ID}, args...), ""
	}
	return experienceInsertSQL, args, ""
}
