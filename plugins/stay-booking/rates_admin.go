package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// Owner editor of rooms (the numbered units), rate plans, seasons, prices,
// stay restrictions and fees. Room types themselves are the room entries: only
// their turnover nights are edited here. Every save is one statement; table names are in the SQL
// below, never built from input.

const maxMoney = 99999999

var codeRe = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)

// ratesSQL is the whole editor page in one jsonb cell. Each list is capped.
const ratesSQL = `SELECT jsonb_build_object(
 'room_types', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', r.id, 'name', r.name, 'active', r.active,
      'stay_kind', r.stay_kind, 'turnover_nights', r.turnover_nights) ORDER BY r.name, r.id)
    FROM (SELECT * FROM stay_room_types ORDER BY name, id LIMIT 100) r), '[]'::jsonb),
 'units', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', u.id, 'room_type_id', u.room_type_id, 'label', u.label, 'active', u.active) ORDER BY u.room_type_id, u.label)
    FROM (SELECT * FROM stay_units ORDER BY room_type_id, label LIMIT 500) u), '[]'::jsonb),
 'rate_plans', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', p.id, 'code', p.code, 'name', p.name, 'payment_mode', p.payment_mode,
      'deposit_percent', p.deposit_percent, 'child_supplement_cents', p.child_supplement_cents, 'extra_adult_cents', p.extra_adult_cents,
      'cancellation_key', p.cancellation_key, 'active', p.active, 'cancel_days_before', p.cancel_days_before,
      'weekly_discount_percent', p.weekly_discount_percent, 'monthly_discount_percent', p.monthly_discount_percent) ORDER BY p.id)
    FROM (SELECT * FROM stay_rate_plans ORDER BY id LIMIT 100) p), '[]'::jsonb),
 'seasons', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', s.id, 'rate_plan_id', s.rate_plan_id, 'name', s.name,
      'first_night', s.first_night, 'last_night', s.last_night, 'priority', s.priority) ORDER BY s.first_night, s.id)
    FROM (SELECT * FROM stay_seasons ORDER BY first_night, id LIMIT 200) s), '[]'::jsonb),
 'prices', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', x.id, 'rate_plan_id', x.rate_plan_id, 'room_type_id', x.room_type_id,
      'season_id', x.season_id, 'adults', x.adults, 'cents', x.cents) ORDER BY x.rate_plan_id, x.room_type_id, x.season_id NULLS FIRST, x.adults)
    FROM (SELECT * FROM stay_prices ORDER BY id LIMIT 2000) x), '[]'::jsonb),
 'restrictions', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', z.id, 'rate_plan_id', z.rate_plan_id, 'room_type_id', z.room_type_id,
      'first_night', z.first_night, 'last_night', z.last_night, 'min_stay', z.min_stay,
      'closed_arrival', z.closed_arrival, 'closed_departure', z.closed_departure,
      'arrival_days', z.arrival_days, 'departure_days', z.departure_days) ORDER BY z.first_night, z.id)
    FROM (SELECT * FROM stay_restrictions ORDER BY first_night, id LIMIT 300) z), '[]'::jsonb),
 'fees', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', f.id, 'name', f.name, 'kind', f.kind, 'cents', f.cents,
      'taxable', f.taxable, 'active', f.active) ORDER BY f.id)
    FROM (SELECT * FROM stay_fees ORDER BY id LIMIT 100) f), '[]'::jsonb))`

// serveRatesGet is GET /admin/rates (owner).
func serveRatesGet(u *sdk.HTTPUser) sdk.HTTPResponse {
	if !ownerOnly(u) {
		return forbidden()
	}
	var out map[string]json.RawMessage
	if err := dbJSON(ratesSQL, &out); err != nil {
		return unavailable()
	}
	s, err := loadSettings()
	if err != nil {
		return unavailable()
	}
	reply := map[string]any{"ok": true, "child_free_under_age": s.ChildFreeUnderAge}
	for _, k := range []string{"room_types", "units", "rate_plans", "seasons", "prices", "restrictions", "fees"} {
		if v, ok := out[k]; ok {
			reply[k] = v
		} else {
			reply[k] = json.RawMessage("[]")
		}
	}
	return jsonReply(http.StatusOK, reply)
}

// strictRow decodes a row, refusing unknown keys and trailing data.
func strictRow(raw json.RawMessage, v any) bool {
	if len(raw) == 0 {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil && !dec.More()
}

func validText(s string, max int) bool {
	n := utf8.RuneCountInString(s)
	return n >= 1 && n <= max && utf8.ValidString(s) && !hasControl(s)
}

func validMoney(c int64) bool { return c >= 0 && c <= maxMoney }

func validDay(d string) (time.Time, bool) {
	t, err := time.Parse(dateLayout, d)
	return t, err == nil && t.Year() >= 2000 && t.Year() <= 2100
}

func validRange(first, last string) bool {
	a, ok1 := validDay(first)
	b, ok2 := validDay(last)
	return ok1 && ok2 && !b.Before(a)
}

// A save is one statement that returns {"id": n}; id null means no such row.
// ins builds the INSERT form, upd the UPDATE form ($1 is the id).
type saveSQL struct {
	args []any
	sql  string
	msg  string // the validation error; empty when fine
}

func bad(msg string) saveSQL { return saveSQL{msg: msg} }

type unitRow struct {
	ID         int64  `json:"id"`
	RoomTypeID string `json:"room_type_id"`
	Label      string `json:"label"`
	Active     bool   `json:"active"`
}

func unitSave(raw json.RawMessage) saveSQL {
	var r unitRow
	switch {
	case !strictRow(raw, &r):
		return bad("bad request")
	case !roomTypeIDRe.MatchString(r.RoomTypeID):
		return bad("pick a room type")
	case !validText(r.Label, 20):
		return bad("the room number is 1 to 20 characters")
	}
	if r.ID > 0 {
		return saveSQL{sql: `WITH k AS (SELECT $4::boolean AND NOT COALESCE((SELECT active FROM stay_units WHERE id = $1), false)
      AND EXISTS (SELECT 1 FROM stay_room_types t WHERE t.id = $2 AND t.stay_kind = 'entire_place')
      AND EXISTS (SELECT 1 FROM stay_units x WHERE x.room_type_id = $2 AND x.active AND x.id <> $1) AS refused),
r AS (UPDATE stay_units SET label = $3, active = $4 WHERE id = $1 AND room_type_id = $2 AND NOT (SELECT refused FROM k) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r), 'refused', (SELECT refused FROM k))`, args: []any{r.ID, r.RoomTypeID, r.Label, r.Active}}
	}
	return saveSQL{sql: `WITH k AS (SELECT $3::boolean
      AND EXISTS (SELECT 1 FROM stay_room_types t WHERE t.id = $1 AND t.stay_kind = 'entire_place')
      AND EXISTS (SELECT 1 FROM stay_units x WHERE x.room_type_id = $1 AND x.active) AS refused),
r AS (INSERT INTO stay_units (room_type_id, label, active) SELECT $1, $2, $3 WHERE NOT (SELECT refused FROM k) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r), 'refused', (SELECT refused FROM k))`, args: []any{r.RoomTypeID, r.Label, r.Active}}
}

type roomTypeRow struct {
	ID             string `json:"id"`
	TurnoverNights int    `json:"turnover_nights"`
}

// roomTypeSave updates the turnover nights of a room type. Room types come
// from the room entries, so there is no insert and no delete.
func roomTypeSave(raw json.RawMessage) saveSQL {
	var r roomTypeRow
	switch {
	case !strictRow(raw, &r) || !roomTypeIDRe.MatchString(r.ID):
		return bad("bad request")
	case r.TurnoverNights < 0 || r.TurnoverNights > 3:
		return bad("turnover is 0 to 3 nights")
	}
	return saveSQL{sql: `WITH r AS (UPDATE stay_room_types SET turnover_nights = $2 WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`, args: []any{r.ID, r.TurnoverNights}}
}

type planRow struct {
	ID                   int64  `json:"id"`
	Code                 string `json:"code"`
	Name                 string `json:"name"`
	PaymentMode          string `json:"payment_mode"`
	DepositPercent       int    `json:"deposit_percent"`
	ChildSupplementCents int64  `json:"child_supplement_cents"`
	ExtraAdultCents      int64  `json:"extra_adult_cents"`
	CancellationKey      string `json:"cancellation_key"`
	Active               bool   `json:"active"`
	CancelDaysBefore     *int   `json:"cancel_days_before"` // nil: non-refundable
	// Long-stay discounts in percent: weekly from 7 nights, monthly from 28.
	WeeklyDiscountPercent  int `json:"weekly_discount_percent"`
	MonthlyDiscountPercent int `json:"monthly_discount_percent"`
}

func planSave(raw json.RawMessage) saveSQL {
	var r planRow
	switch {
	case !strictRow(raw, &r):
		return bad("bad request")
	case !codeRe.MatchString(r.Code):
		return bad("the code is lowercase letters, digits, - and _, up to 40")
	case !validText(r.Name, 80):
		return bad("the name is 1 to 80 characters")
	case r.PaymentMode != "full" && r.PaymentMode != "deposit" && r.PaymentMode != "pay_at_hotel":
		return bad("payment is full, deposit or pay_at_hotel")
	case r.PaymentMode == "deposit" && (r.DepositPercent < 1 || r.DepositPercent > 100):
		return bad("a deposit is 1 to 100 percent")
	case r.PaymentMode != "deposit" && r.DepositPercent != 0:
		return bad("only a deposit plan has a deposit percent")
	case !validMoney(r.ChildSupplementCents) || !validMoney(r.ExtraAdultCents):
		return bad("amounts are 0 to 99999999")
	case utf8.RuneCountInString(r.CancellationKey) > 40 || hasControl(r.CancellationKey):
		return bad("the cancellation key is up to 40 characters")
	case r.CancelDaysBefore != nil && (*r.CancelDaysBefore < 0 || *r.CancelDaysBefore > 365):
		return bad("free cancellation is 0 to 365 days before arrival")
	case r.WeeklyDiscountPercent < 0 || r.WeeklyDiscountPercent > 90 || r.MonthlyDiscountPercent < 0 || r.MonthlyDiscountPercent > 90:
		return bad("discounts are 0 to 90 %")
	}
	var days any
	if r.CancelDaysBefore != nil {
		days = *r.CancelDaysBefore
	}
	vals := []any{r.Code, r.Name, r.PaymentMode, r.DepositPercent, r.ChildSupplementCents, r.ExtraAdultCents, r.CancellationKey, r.Active, days,
		r.WeeklyDiscountPercent, r.MonthlyDiscountPercent}
	if r.ID > 0 {
		return saveSQL{sql: `WITH r AS (UPDATE stay_rate_plans SET code = $2, name = $3, payment_mode = $4, deposit_percent = $5,
  child_supplement_cents = $6, extra_adult_cents = $7, cancellation_key = $8, active = $9, cancel_days_before = $10,
  weekly_discount_percent = $11, monthly_discount_percent = $12
  WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`, args: append([]any{r.ID}, vals...)}
	}
	return saveSQL{sql: `WITH r AS (INSERT INTO stay_rate_plans (code, name, payment_mode, deposit_percent, child_supplement_cents,
  extra_adult_cents, cancellation_key, active, cancel_days_before, weekly_discount_percent, monthly_discount_percent)
  VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`, args: vals}
}

type seasonRow struct {
	ID         int64  `json:"id"`
	RatePlanID *int64 `json:"rate_plan_id"` // nil: every plan
	Name       string `json:"name"`
	FirstNight string `json:"first_night"`
	LastNight  string `json:"last_night"`
	Priority   int    `json:"priority"`
}

// nullInt is NULL for nil, the value otherwise.
func nullInt(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func seasonSave(raw json.RawMessage) saveSQL {
	var r seasonRow
	switch {
	case !strictRow(raw, &r):
		return bad("bad request")
	case r.RatePlanID != nil && *r.RatePlanID < 1:
		return bad("pick a rate plan")
	case !validText(r.Name, 80):
		return bad("the name is 1 to 80 characters")
	case !validRange(r.FirstNight, r.LastNight):
		return bad("dates are YYYY-MM-DD and the last night is not before the first")
	case r.Priority < -1000 || r.Priority > 1000:
		return bad("priority is -1000 to 1000")
	}
	vals := []any{nullInt(r.RatePlanID), r.Name, r.FirstNight, r.LastNight, r.Priority}
	if r.ID > 0 {
		return saveSQL{sql: `WITH r AS (UPDATE stay_seasons SET rate_plan_id = $2, name = $3, first_night = $4, last_night = $5, priority = $6
  WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`, args: append([]any{r.ID}, vals...)}
	}
	return saveSQL{sql: `WITH r AS (INSERT INTO stay_seasons (rate_plan_id, name, first_night, last_night, priority)
  VALUES ($1, $2, $3, $4, $5) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`, args: vals}
}

type priceInput struct {
	RatePlanID int64  `json:"rate_plan_id"`
	RoomTypeID string `json:"room_type_id"`
	SeasonID   *int64 `json:"season_id"` // nil: the base price
	Adults     int    `json:"adults"`
	Cents      int64  `json:"cents"`
}

// The price keys are two partial unique indexes: an upsert repeats the
// index's predicate.
const (
	priceBaseSQL = `WITH r AS (INSERT INTO stay_prices (rate_plan_id, room_type_id, season_id, adults, cents) VALUES ($1, $2, NULL, $3, $4)
  ON CONFLICT (rate_plan_id, room_type_id, adults) WHERE season_id IS NULL DO UPDATE SET cents = EXCLUDED.cents RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
	priceSeasonSQL = `WITH r AS (INSERT INTO stay_prices (rate_plan_id, room_type_id, season_id, adults, cents) VALUES ($1, $2, $3, $4, $5)
  ON CONFLICT (rate_plan_id, room_type_id, season_id, adults) WHERE season_id IS NOT NULL DO UPDATE SET cents = EXCLUDED.cents RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
)

func priceSave(raw json.RawMessage) saveSQL {
	var r priceInput
	switch {
	case !strictRow(raw, &r):
		return bad("bad request")
	case r.RatePlanID < 1 || !roomTypeIDRe.MatchString(r.RoomTypeID) || (r.SeasonID != nil && *r.SeasonID < 1):
		return bad("pick a rate plan and a room type")
	case r.Adults < 1 || r.Adults > 20:
		return bad("adults is 1 to 20")
	case !validMoney(r.Cents):
		return bad("the price is 0 to 99999999")
	}
	if r.SeasonID != nil {
		return saveSQL{sql: priceSeasonSQL, args: []any{r.RatePlanID, r.RoomTypeID, *r.SeasonID, r.Adults, r.Cents}}
	}
	return saveSQL{sql: priceBaseSQL, args: []any{r.RatePlanID, r.RoomTypeID, r.Adults, r.Cents}}
}

type restrictionRow struct {
	ID              int64   `json:"id"`
	RatePlanID      *int64  `json:"rate_plan_id"`
	RoomTypeID      *string `json:"room_type_id"`
	FirstNight      string  `json:"first_night"`
	LastNight       string  `json:"last_night"`
	MinStay         *int    `json:"min_stay"`
	ClosedArrival   bool    `json:"closed_arrival"`
	ClosedDeparture bool    `json:"closed_departure"`
	// ArrivalDays and DepartureDays are weekday masks (Mon=1 ... Sun=64); nil is every day.
	ArrivalDays   *int `json:"arrival_days"`
	DepartureDays *int `json:"departure_days"`
}

// validDays reports whether a weekday mask is nil (every day) or 1 to 127.
func validDays(m *int) bool { return m == nil || (*m >= 1 && *m <= 127) }

func restrictionSave(raw json.RawMessage) saveSQL {
	var r restrictionRow
	switch {
	case !strictRow(raw, &r):
		return bad("bad request")
	case r.RatePlanID != nil && *r.RatePlanID < 1:
		return bad("pick a rate plan")
	case r.RoomTypeID != nil && !roomTypeIDRe.MatchString(*r.RoomTypeID):
		return bad("pick a room type")
	case !validRange(r.FirstNight, r.LastNight):
		return bad("dates are YYYY-MM-DD and the last night is not before the first")
	case r.MinStay != nil && (*r.MinStay < 1 || *r.MinStay > maxNightsCap):
		return bad("the minimum stay is 1 to 90 nights")
	case !validDays(r.ArrivalDays) || !validDays(r.DepartureDays):
		return bad("choose at least one weekday")
	}
	var rt, min, arrive, depart any
	if r.RoomTypeID != nil {
		rt = *r.RoomTypeID
	}
	if r.MinStay != nil {
		min = *r.MinStay
	}
	if r.ArrivalDays != nil {
		arrive = *r.ArrivalDays
	}
	if r.DepartureDays != nil {
		depart = *r.DepartureDays
	}
	vals := []any{nullInt(r.RatePlanID), rt, r.FirstNight, r.LastNight, min, r.ClosedArrival, r.ClosedDeparture, arrive, depart}
	if r.ID > 0 {
		return saveSQL{sql: `WITH r AS (UPDATE stay_restrictions SET rate_plan_id = $2, room_type_id = $3, first_night = $4, last_night = $5,
  min_stay = $6, closed_arrival = $7, closed_departure = $8, arrival_days = $9, departure_days = $10 WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`, args: append([]any{r.ID}, vals...)}
	}
	return saveSQL{sql: `WITH r AS (INSERT INTO stay_restrictions (rate_plan_id, room_type_id, first_night, last_night, min_stay, closed_arrival, closed_departure,
  arrival_days, departure_days) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`, args: vals}
}

type feeRow struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Cents   int64  `json:"cents"`
	Taxable bool   `json:"taxable"`
	Active  bool   `json:"active"`
}

func feeSave(raw json.RawMessage) saveSQL {
	var r feeRow
	switch {
	case !strictRow(raw, &r):
		return bad("bad request")
	case !validText(r.Name, 80):
		return bad("the name is 1 to 80 characters")
	case r.Kind != "per_stay" && r.Kind != "per_night" && r.Kind != "per_person_night":
		return bad("a fee is per_stay, per_night or per_person_night")
	case !validMoney(r.Cents):
		return bad("the amount is 0 to 99999999")
	}
	vals := []any{r.Name, r.Kind, r.Cents, r.Taxable, r.Active}
	if r.ID > 0 {
		return saveSQL{sql: `WITH r AS (UPDATE stay_fees SET name = $2, kind = $3, cents = $4, taxable = $5, active = $6 WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`, args: append([]any{r.ID}, vals...)}
	}
	return saveSQL{sql: `WITH r AS (INSERT INTO stay_fees (name, kind, cents, taxable, active) VALUES ($1, $2, $3, $4, $5) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`, args: vals}
}

// rateKinds maps the kind of a request to its save builder and its delete
// statement. A delete answers {deleted, exists}: guarded kinds keep a row that
// bookings or nights still reference (deactivate it instead).
var rateKinds = map[string]struct {
	save func(json.RawMessage) saveSQL
	del  string
}{
	"room_type": {save: roomTypeSave}, // no delete: room types are the room entries
	"unit":      {unitSave, deleteSQL("stay_units", `NOT EXISTS (SELECT 1 FROM stay_nights WHERE unit_id = $1)`)},
	"rate_plan": {planSave, deleteSQL("stay_rate_plans", `NOT EXISTS (SELECT 1 FROM stay_holds WHERE rate_plan_id = $1)
    AND NOT EXISTS (SELECT 1 FROM stay_bookings WHERE rate_plan_id = $1 AND status IN ('held', 'confirmed', 'arrived') AND check_out >= current_date)`)},
	"season":      {seasonSave, deleteSQL("stay_seasons", `true`)},
	"price":       {priceSave, deleteSQL("stay_prices", `true`)},
	"restriction": {restrictionSave, deleteSQL("stay_restrictions", `true`)},
	"fee":         {feeSave, deleteSQL("stay_fees", `true`)},
}

// deleteSQL deletes row $1 of a table when guard holds. table and guard are
// constants of this file.
func deleteSQL(table, guard string) string {
	return `WITH d AS (DELETE FROM ` + table + ` WHERE id = $1 AND ` + guard + ` RETURNING 1)
SELECT jsonb_build_object('deleted', EXISTS (SELECT 1 FROM d), 'exists', EXISTS (SELECT 1 FROM ` + table + ` WHERE id = $1))`
}

// writeError maps a database refusal of a save to an answer: a taken number or
// code is 409, a missing room type or plan or a broken check is 400.
func writeError(err error) sdk.HTTPResponse {
	var he *sdk.HostError
	if errors.As(err, &he) && he.Code == sdk.ErrInvalidArgument {
		switch msg := he.Message; {
		case strings.Contains(msg, "stay_units_label_key"):
			return failReply(http.StatusConflict, "that room number is already used")
		case strings.Contains(msg, "stay_rate_plans_code_key") || strings.Contains(msg, "stay_extras_code_key"):
			return failReply(http.StatusConflict, "that code is already used")
		case strings.Contains(msg, "foreign key"):
			return failReply(http.StatusBadRequest, "unknown room type, rate plan or season")
		case strings.Contains(msg, "check constraint"):
			return failReply(http.StatusBadRequest, "check the values")
		}
	}
	return unavailable()
}

// serveRatesPost is POST /admin/rates (owner): {kind, op: save|delete, row}.
func serveRatesPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var in struct {
		Kind string          `json:"kind"`
		Op   string          `json:"op"`
		Row  json.RawMessage `json:"row"`
	}
	if msg := decodeBody(r, &in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	kind, ok := rateKinds[in.Kind]
	if !ok {
		return failReply(http.StatusBadRequest, "unknown kind")
	}
	switch in.Op {
	case "save":
		return runSave(kind.save(in.Row))
	case "delete":
		if kind.del == "" {
			return failReply(http.StatusConflict, "it comes from the room entries: edit or remove it in Content > Rooms")
		}
		return runDelete(kind.del, in.Row)
	}
	return failReply(http.StatusBadRequest, "unknown action")
}

func runSave(s saveSQL) sdk.HTTPResponse {
	if s.msg != "" {
		return failReply(http.StatusBadRequest, s.msg)
	}
	var out struct {
		ID      json.RawMessage `json:"id"` // a number, or a text for a room type
		Refused bool            `json:"refused"`
	}
	if err := dbJSON(s.sql, &out, s.args...); err != nil {
		return writeError(err)
	}
	if out.Refused {
		return failReply(http.StatusConflict, "a whole home has one unit: it is one place to sell, so keep a single active unit")
	}
	if len(out.ID) == 0 || string(out.ID) == "null" {
		return failReply(http.StatusNotFound, "not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": out.ID})
}

// runDelete reads the id of a row (other keys are ignored) and runs a delete
// statement of deleteSQL.
func runDelete(sql string, row json.RawMessage) sdk.HTTPResponse {
	var key struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal(row, &key) != nil || key.ID < 1 {
		return failReply(http.StatusBadRequest, "bad request")
	}
	var out struct {
		Deleted bool `json:"deleted"`
		Exists  bool `json:"exists"`
	}
	if err := dbJSON(sql, &out, key.ID); err != nil {
		return writeDeleteError(err)
	}
	switch {
	case out.Deleted:
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	case out.Exists:
		return failReply(http.StatusConflict, "it is in use: deactivate it instead")
	}
	return failReply(http.StatusNotFound, "not found")
}

// writeDeleteError: a foreign key that still points at the row is 409.
func writeDeleteError(err error) sdk.HTTPResponse {
	var he *sdk.HostError
	if errors.As(err, &he) && he.Code == sdk.ErrInvalidArgument && strings.Contains(he.Message, "foreign key") {
		return failReply(http.StatusConflict, "it is in use: deactivate it instead")
	}
	return unavailable()
}
