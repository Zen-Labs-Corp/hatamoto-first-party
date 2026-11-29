package main

import (
	"encoding/json"
	"net/http"

	"hatamoto.dev/sdk"
)

// maxExtraCap is the largest cap per night an extra takes.
const maxExtraCap = 10000

// listExtrasAdminSQL lists every extra, inactive ones too.
const listExtrasAdminSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', e.id, 'code', e.code, 'name', e.name, 'unit', e.unit,
  'price_cents', e.price_cents, 'cap_per_night', e.cap_per_night, 'active', e.active, 'sort', e.sort) ORDER BY e.sort, e.id), '[]'::jsonb)
FROM (SELECT * FROM stay_extras ORDER BY sort, id LIMIT 200) e`

// serveExtrasGet is GET /admin/extras (owner).
func serveExtrasGet(u *sdk.HTTPUser) sdk.HTTPResponse {
	if !ownerOnly(u) {
		return forbidden()
	}
	var out json.RawMessage
	if err := dbJSON(listExtrasAdminSQL, &out); err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "extras": out})
}

type extraRow struct {
	ID          int64  `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Unit        string `json:"unit"`
	PriceCents  int64  `json:"price_cents"`
	CapPerNight *int   `json:"cap_per_night"` // nil: no limit
	Active      bool   `json:"active"`
	Sort        int    `json:"sort"`
}

func extraSave(raw json.RawMessage) saveSQL {
	var r extraRow
	switch {
	case !strictRow(raw, &r):
		return bad("bad request")
	case !codeRe.MatchString(r.Code):
		return bad("the code is lowercase letters, digits, - and _, up to 40")
	case !validText(r.Name, 80):
		return bad("the name is 1 to 80 characters")
	case r.Unit != "stay" && r.Unit != "night" && r.Unit != "guest" && r.Unit != "guest_night":
		return bad("unit is stay, night, guest or guest_night")
	case !validMoney(r.PriceCents):
		return bad("the price is 0 to 99999999")
	case r.CapPerNight != nil && (*r.CapPerNight < 0 || *r.CapPerNight > maxExtraCap):
		return bad("the cap is 0 to 10000 a night, or no limit")
	case r.Sort < -10000 || r.Sort > 10000:
		return bad("the order is -10000 to 10000")
	}
	var capVal any
	if r.CapPerNight != nil {
		capVal = *r.CapPerNight
	}
	vals := []any{r.Code, r.Name, r.Unit, r.PriceCents, capVal, r.Active, r.Sort}
	if r.ID > 0 {
		return saveSQL{sql: `WITH r AS (UPDATE stay_extras SET code = $2, name = $3, unit = $4, price_cents = $5, cap_per_night = $6,
  active = $7, sort = $8 WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`, args: append([]any{r.ID}, vals...)}
	}
	return saveSQL{sql: `WITH r AS (INSERT INTO stay_extras (code, name, unit, price_cents, cap_per_night, active, sort)
  VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`, args: vals}
}

// extraDeleteSQL keeps an extra that a booking still carries: deactivate it.
var extraDeleteSQL = deleteSQL("stay_extras", `NOT EXISTS (SELECT 1 FROM stay_booking_extras WHERE extra_id = $1)`)

// serveExtrasPost is POST /admin/extras (owner): {op: save|delete, row}.
func serveExtrasPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var in struct {
		Op  string          `json:"op"`
		Row json.RawMessage `json:"row"`
	}
	if msg := decodeBody(r, &in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	switch in.Op {
	case "save":
		return runSave(extraSave(in.Row))
	case "delete":
		return runDelete(extraDeleteSQL, in.Row)
	}
	return failReply(http.StatusBadRequest, "unknown action")
}
