package main

import (
	"slices"
	"strings"

	"hatamoto.dev/sdk"
)

func init() {
	setupKindRoute("services", setupKind{
		table: "tb_services",
		limit: 100,
		list: `SELECT COALESCE(jsonb_agg(to_jsonb(s) ORDER BY s.first_seating, s.name, s.id), '[]'::jsonb)
FROM (SELECT id, name, weekdays, first_seating, last_seating, turn_1_2, turn_3_4, turn_5_6, turn_7_plus, pacing_covers, mode, covers_cap, walkin_pct, confirm_text
 FROM tb_services ORDER BY first_seating, name, id LIMIT $1) s`,
		save: saveService,
		errs: []errRule{{"tb_services_name_key", 409, "that service name is already used"}},
	})
}

type serviceRow struct {
	ID           int64  `json:"id"` // 0 = new
	Name         string `json:"name"`
	Weekdays     []int  `json:"weekdays"`
	FirstSeating string `json:"first_seating"`
	LastSeating  string `json:"last_seating"`
	Turn12       int    `json:"turn_1_2"`
	Turn34       int    `json:"turn_3_4"`
	Turn56       int    `json:"turn_5_6"`
	Turn7        int    `json:"turn_7_plus"`
	PacingCovers int    `json:"pacing_covers"`
	Mode         string `json:"mode"`
	CoversCap    *int   `json:"covers_cap"`
	WalkinPct    *int   `json:"walkin_pct"`   // null or absent = the walkin_default_pct setting
	ConfirmText  string `json:"confirm_text"` // a line the guest must tick on the details step, empty = none
}

const (
	serviceInsertSQL = `WITH r AS (INSERT INTO tb_services (name, weekdays, first_seating, last_seating, turn_1_2, turn_3_4, turn_5_6, turn_7_plus, pacing_covers, mode, covers_cap, walkin_pct, confirm_text)
 VALUES ($1, ARRAY(SELECT d::smallint FROM jsonb_array_elements_text($2::jsonb) AS w(d)), $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
	serviceUpdateSQL = `WITH r AS (UPDATE tb_services SET name = $2, weekdays = ARRAY(SELECT d::smallint FROM jsonb_array_elements_text($3::jsonb) AS w(d)),
 first_seating = $4, last_seating = $5, turn_1_2 = $6, turn_3_4 = $7, turn_5_6 = $8, turn_7_plus = $9, pacing_covers = $10, mode = $11, covers_cap = $12,
 walkin_pct = $13, confirm_text = $14, updated_at = now() WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
)

func validTurn(n int) bool { return n >= 15 && n <= 480 }

func saveService(r sdk.HTTPRequest) (string, []any, string) {
	var in serviceRow
	if !decodeBody(r, &in) || in.ID < 0 || in.ID > maxID {
		return "", nil, "bad request"
	}
	in.Name = strings.TrimSpace(in.Name)
	in.ConfirmText = strings.TrimSpace(in.ConfirmText)
	switch {
	case !validText(in.Name, 60):
		return "", nil, "the name is 1 to 60 characters"
	case len(in.Weekdays) == 0 || len(in.Weekdays) > 7:
		return "", nil, "pick at least one weekday"
	case !validClock(in.FirstSeating) || !validClock(in.LastSeating):
		return "", nil, "times are HH:MM"
	case in.LastSeating < in.FirstSeating:
		return "", nil, "the last seating is before the first"
	case !validTurn(in.Turn12) || !validTurn(in.Turn34) || !validTurn(in.Turn56) || !validTurn(in.Turn7):
		return "", nil, "turn times are 15 to 480 minutes"
	case in.PacingCovers < 0 || in.PacingCovers > 500:
		return "", nil, "pacing is 0 to 500 covers per 15 minutes"
	case in.Mode != "tables" && in.Mode != "covers":
		return "", nil, "mode is tables or covers"
	case in.Mode == "covers" && (in.CoversCap == nil || *in.CoversCap < 1 || *in.CoversCap > 500):
		return "", nil, "covers mode needs a cap of 1 to 500 covers per 15 minutes"
	case in.Mode == "tables" && in.CoversCap != nil:
		return "", nil, "tables mode has no covers cap"
	case in.WalkinPct != nil && (*in.WalkinPct < 0 || *in.WalkinPct > 100):
		return "", nil, "walk-in share is 0 to 100 percent"
	case in.ConfirmText != "" && !validText(in.ConfirmText, 300):
		return "", nil, "the guest tick text is at most 300 characters"
	}
	days := slices.Clone(in.Weekdays)
	slices.Sort(days)
	days = slices.Compact(days)
	if days[0] < 1 || days[len(days)-1] > 7 {
		return "", nil, "pick at least one weekday"
	}
	args := []any{in.Name, jsonText(days), in.FirstSeating, in.LastSeating, in.Turn12, in.Turn34, in.Turn56, in.Turn7,
		in.PacingCovers, in.Mode, in.CoversCap, in.WalkinPct, in.ConfirmText}
	if in.ID > 0 {
		return serviceUpdateSQL, append([]any{in.ID}, args...), ""
	}
	return serviceInsertSQL, args, ""
}
