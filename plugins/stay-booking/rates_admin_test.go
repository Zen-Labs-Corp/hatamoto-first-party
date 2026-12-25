package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// ratesHost answers saves with id 5 and deletes with the given cell.
func ratesHost(t *testing.T) (*fakeHost, *string) {
	h := newFakeHost(t)
	del := `{"deleted":true,"exists":true}`
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH d AS (DELETE"):
			return del, nil
		case strings.Contains(c.sql, "'room_types', COALESCE"):
			return `{"room_types":[{"id":"r1","name":"Double","active":true}],"units":[],"rate_plans":[],"seasons":[],"prices":[],"restrictions":[],"fees":[]}`, nil
		}
		return `{"id":5}`, nil
	}
	return h, &del
}

func postRates(t *testing.T, body string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/rates", nil, asOwner, body)
}

func TestRatesSaveEachKind(t *testing.T) {
	h, _ := ratesHost(t)
	for _, c := range []struct {
		name, body, sqlHas string
		args               []any
	}{
		{"unit insert", `{"kind":"unit","op":"save","row":{"room_type_id":"r1","label":"101","active":true}}`,
			"INSERT INTO stay_units", []any{"r1", "101", true}},
		{"unit update", `{"kind":"unit","op":"save","row":{"id":3,"room_type_id":"r1","label":"102","active":false}}`,
			"UPDATE stay_units SET label = $3, active = $4 WHERE id = $1 AND room_type_id = $2", []any{int64(3), "r1", "102", false}},
		{"plan insert", `{"kind":"rate_plan","op":"save","row":{"code":"flex","name":"Flexible","payment_mode":"deposit","deposit_percent":30,"child_supplement_cents":500,"extra_adult_cents":2000,"cancellation_key":"","active":true,"cancel_days_before":7}}`,
			"INSERT INTO stay_rate_plans", []any{"flex", "Flexible", "deposit", 30, int64(500), int64(2000), "", true, 7, 0, 0}},
		{"plan non-refundable", `{"kind":"rate_plan","op":"save","row":{"id":2,"code":"saver","name":"Saver","payment_mode":"full","deposit_percent":0,"child_supplement_cents":0,"extra_adult_cents":0,"cancellation_key":"","active":true,"cancel_days_before":null}}`,
			"UPDATE stay_rate_plans SET code = $2", []any{int64(2), "saver", "Saver", "full", 0, int64(0), int64(0), "", true, nil, 0, 0}},
		{"deposit 100", `{"kind":"rate_plan","op":"save","row":{"code":"pre","name":"Prepaid","payment_mode":"deposit","deposit_percent":100,"child_supplement_cents":0,"extra_adult_cents":0,"cancellation_key":"","active":true,"cancel_days_before":0}}`,
			"INSERT INTO stay_rate_plans", []any{"pre", "Prepaid", "deposit", 100, int64(0), int64(0), "", true, 0, 0, 0}},
		{"plan discounts", `{"kind":"rate_plan","op":"save","row":{"id":2,"code":"long","name":"Long","payment_mode":"full","deposit_percent":0,"child_supplement_cents":0,"extra_adult_cents":0,"cancellation_key":"","active":true,"cancel_days_before":null,"weekly_discount_percent":10,"monthly_discount_percent":20}}`,
			"weekly_discount_percent = $11, monthly_discount_percent = $12", []any{int64(2), "long", "Long", "full", 0, int64(0), int64(0), "", true, nil, 10, 20}},
		{"room type turnover", `{"kind":"room_type","op":"save","row":{"id":"casa","turnover_nights":2}}`,
			"UPDATE stay_room_types SET turnover_nights = $2 WHERE id = $1", []any{"casa", 2}},
		{"season insert", `{"kind":"season","op":"save","row":{"rate_plan_id":null,"name":"Summer","first_night":"2027-07-01","last_night":"2027-08-31","priority":10}}`,
			"INSERT INTO stay_seasons", []any{nil, "Summer", "2027-07-01", "2027-08-31", 10}},
		{"season update", `{"kind":"season","op":"save","row":{"id":4,"rate_plan_id":1,"name":"Summer","first_night":"2027-07-01","last_night":"2027-07-01","priority":-5}}`,
			"UPDATE stay_seasons", []any{int64(4), int64(1), "Summer", "2027-07-01", "2027-07-01", -5}},
		{"base price", `{"kind":"price","op":"save","row":{"rate_plan_id":1,"room_type_id":"r1","season_id":null,"adults":2,"cents":12000}}`,
			"ON CONFLICT (rate_plan_id, room_type_id, adults) WHERE season_id IS NULL DO UPDATE", []any{int64(1), "r1", 2, int64(12000)}},
		{"season price", `{"kind":"price","op":"save","row":{"rate_plan_id":1,"room_type_id":"r1","season_id":4,"adults":1,"cents":0}}`,
			"ON CONFLICT (rate_plan_id, room_type_id, season_id, adults) WHERE season_id IS NOT NULL DO UPDATE", []any{int64(1), "r1", int64(4), 1, int64(0)}},
		{"restriction", `{"kind":"restriction","op":"save","row":{"rate_plan_id":null,"room_type_id":"r1","first_night":"2027-12-24","last_night":"2027-12-26","min_stay":3,"closed_arrival":true,"closed_departure":false}}`,
			"INSERT INTO stay_restrictions", []any{nil, "r1", "2027-12-24", "2027-12-26", 3, true, false, nil, nil}},
		{"restriction no min", `{"kind":"restriction","op":"save","row":{"id":9,"rate_plan_id":2,"room_type_id":null,"first_night":"2027-12-24","last_night":"2027-12-26","min_stay":null,"closed_arrival":false,"closed_departure":true}}`,
			"UPDATE stay_restrictions", []any{int64(9), int64(2), nil, "2027-12-24", "2027-12-26", nil, false, true, nil, nil}},
		{"restriction days", `{"kind":"restriction","op":"save","row":{"room_type_id":"r1","first_night":"2027-12-24","last_night":"2027-12-26","min_stay":60,"closed_arrival":false,"closed_departure":false,"arrival_days":17,"departure_days":127}}`,
			"INSERT INTO stay_restrictions", []any{nil, "r1", "2027-12-24", "2027-12-26", 60, false, false, 17, 127}},
		{"fee", `{"kind":"fee","op":"save","row":{"name":"Cleaning","kind":"per_stay","cents":3000,"taxable":true,"active":true}}`,
			"INSERT INTO stay_fees", []any{"Cleaning", "per_stay", int64(3000), true, true}},
		{"fee update", `{"kind":"fee","op":"save","row":{"id":1,"name":"Linen","kind":"per_person_night","cents":100,"taxable":false,"active":false}}`,
			"UPDATE stay_fees", []any{int64(1), "Linen", "per_person_night", int64(100), false, false}},
	} {
		h.calls = nil
		status, body := postRates(t, c.body)
		if status != http.StatusOK || body["id"] != 5.0 || len(h.calls) != 1 {
			t.Errorf("%s: %d %v (%d calls)", c.name, status, body, len(h.calls))
			continue
		}
		call := h.calls[0]
		if !strings.Contains(call.sql, c.sqlHas) {
			t.Errorf("%s: SQL lacks %q:\n%s", c.name, c.sqlHas, call.sql)
		}
		if fmt.Sprint(call.args) != fmt.Sprint(c.args) {
			t.Errorf("%s: args %v, want %v", c.name, call.args, c.args)
		}
		assertGuardWords(t, call.sql)
	}
}

func TestRatesValidation(t *testing.T) {
	h, _ := ratesHost(t)
	plan := func(mod string) string {
		return `{"kind":"rate_plan","op":"save","row":{"code":"flex","name":"Flex","payment_mode":"full","deposit_percent":0,"child_supplement_cents":0,"extra_adult_cents":0,"cancellation_key":"","active":true,"cancel_days_before":7` + mod + `}}`
	}
	for name, body := range map[string]string{
		"bad kind":          `{"kind":"stay_prices","op":"save","row":{}}`,
		"no kind":           `{"op":"save","row":{}}`,
		"bad op":            `{"kind":"fee","op":"upsert","row":{}}`,
		"no row":            `{"kind":"fee","op":"save"}`,
		"unknown key":       `{"kind":"fee","op":"save","row":{"name":"x","kind":"per_stay","cents":1,"taxable":false,"active":true,"table":"stay_units"}}`,
		"money":             `{"kind":"price","op":"save","row":{"rate_plan_id":1,"room_type_id":"r1","adults":2,"cents":100000000}}`,
		"negative money":    `{"kind":"fee","op":"save","row":{"name":"x","kind":"per_stay","cents":-1,"taxable":false,"active":true}}`,
		"fractional money":  `{"kind":"fee","op":"save","row":{"name":"x","kind":"per_stay","cents":1.5,"taxable":false,"active":true}}`,
		"adults 0":          `{"kind":"price","op":"save","row":{"rate_plan_id":1,"room_type_id":"r1","adults":0,"cents":1}}`,
		"adults 21":         `{"kind":"price","op":"save","row":{"rate_plan_id":1,"room_type_id":"r1","adults":21,"cents":1}}`,
		"deposit 0":         `{"kind":"rate_plan","op":"save","row":{"code":"d","name":"D","payment_mode":"deposit","deposit_percent":0,"child_supplement_cents":0,"extra_adult_cents":0,"cancellation_key":"","active":true,"cancel_days_before":null}}`,
		"deposit 101":       `{"kind":"rate_plan","op":"save","row":{"code":"d","name":"D","payment_mode":"deposit","deposit_percent":101,"child_supplement_cents":0,"extra_adult_cents":0,"cancellation_key":"","active":true,"cancel_days_before":null}}`,
		"percent on full":   plan(``)[:0] + strings.Replace(plan(``), `"deposit_percent":0`, `"deposit_percent":30`, 1),
		"payment mode":      strings.Replace(plan(``), `"full"`, `"card"`, 1),
		"plan code":         strings.Replace(plan(``), `"flex"`, `"Flex Plan"`, 1),
		"plan name":         strings.Replace(plan(``), `"Flex"`, `""`, 1),
		"cancel days 366":   strings.Replace(plan(``), `"cancel_days_before":7`, `"cancel_days_before":366`, 1),
		"cancel days -1":    strings.Replace(plan(``), `"cancel_days_before":7`, `"cancel_days_before":-1`, 1),
		"cancel key long":   strings.Replace(plan(``), `"cancellation_key":""`, `"cancellation_key":"`+strings.Repeat("k", 41)+`"`, 1),
		"season dates":      `{"kind":"season","op":"save","row":{"name":"S","first_night":"2027-08-31","last_night":"2027-07-01","priority":0}}`,
		"season priority":   `{"kind":"season","op":"save","row":{"name":"S","first_night":"2027-07-01","last_night":"2027-08-01","priority":1001}}`,
		"season format":     `{"kind":"season","op":"save","row":{"name":"S","first_night":"1 July","last_night":"2027-08-01","priority":0}}`,
		"discount 91":       strings.Replace(plan(``), `"cancel_days_before":7`, `"cancel_days_before":7,"weekly_discount_percent":91`, 1),
		"discount -1":       strings.Replace(plan(``), `"cancel_days_before":7`, `"cancel_days_before":7,"monthly_discount_percent":-1`, 1),
		"turnover 4":        `{"kind":"room_type","op":"save","row":{"id":"casa","turnover_nights":4}}`,
		"turnover -1":       `{"kind":"room_type","op":"save","row":{"id":"casa","turnover_nights":-1}}`,
		"room type id":      `{"kind":"room_type","op":"save","row":{"id":"a/b","turnover_nights":1}}`,
		"room type extra":   `{"kind":"room_type","op":"save","row":{"id":"casa","turnover_nights":1,"name":"x"}}`,
		"min stay 0":        `{"kind":"restriction","op":"save","row":{"first_night":"2027-07-01","last_night":"2027-08-01","min_stay":0,"closed_arrival":false,"closed_departure":false}}`,
		"min stay 91":       `{"kind":"restriction","op":"save","row":{"first_night":"2027-07-01","last_night":"2027-08-01","min_stay":91,"closed_arrival":false,"closed_departure":false}}`,
		"arrival days 0":    `{"kind":"restriction","op":"save","row":{"first_night":"2027-07-01","last_night":"2027-08-01","arrival_days":0,"closed_arrival":false,"closed_departure":false}}`,
		"arrival days 128":  `{"kind":"restriction","op":"save","row":{"first_night":"2027-07-01","last_night":"2027-08-01","arrival_days":128,"closed_arrival":false,"closed_departure":false}}`,
		"departure days 0":  `{"kind":"restriction","op":"save","row":{"first_night":"2027-07-01","last_night":"2027-08-01","departure_days":0,"closed_arrival":false,"closed_departure":false}}`,
		"restriction extra": `{"kind":"restriction","op":"save","row":{"first_night":"2027-07-01","last_night":"2027-08-01","weekdays":3,"closed_arrival":false,"closed_departure":false}}`,
		"restriction room":  `{"kind":"restriction","op":"save","row":{"room_type_id":"a/b","first_night":"2027-07-01","last_night":"2027-08-01","closed_arrival":false,"closed_departure":false}}`,
		"fee kind":          `{"kind":"fee","op":"save","row":{"name":"x","kind":"per_pet","cents":1,"taxable":false,"active":true}}`,
		"unit label long":   `{"kind":"unit","op":"save","row":{"room_type_id":"r1","label":"` + strings.Repeat("1", 21) + `","active":true}}`,
		"unit label empty":  `{"kind":"unit","op":"save","row":{"room_type_id":"r1","label":"","active":true}}`,
		"unit room":         `{"kind":"unit","op":"save","row":{"room_type_id":"","label":"1","active":true}}`,
		"delete no id":      `{"kind":"fee","op":"delete","row":{}}`,
		"delete bad row":    `{"kind":"fee","op":"delete","row":"x"}`,
		"price room":        `{"kind":"price","op":"save","row":{"rate_plan_id":1,"room_type_id":"a b","adults":1,"cents":1}}`,
		"price no plan":     `{"kind":"price","op":"save","row":{"room_type_id":"r1","adults":1,"cents":1}}`,
		"control in name":   `{"kind":"fee","op":"save","row":{"name":"a\nb","kind":"per_stay","cents":1,"taxable":false,"active":true}}`,
		"body not an JSON ": `[]`,
	} {
		if status, _ := postRates(t, body); status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a refused request reached the database: %.80q", h.calls[0].sql)
	}
}

func TestRatesRefusals(t *testing.T) {
	h := newFakeHost(t)
	var answer string
	var err error
	h.answer = func(call) (string, error) { return answer, err }
	dbErr := func(msg string) error {
		return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: " + msg}
	}
	unit := `{"kind":"unit","op":"save","row":{"room_type_id":"r1","label":"101","active":true}}`

	err = dbErr(`duplicate key value violates unique constraint "stay_units_label_key"`)
	if status, body := postRates(t, unit); status != http.StatusConflict || body["error"] != "that room number is already used" {
		t.Errorf("duplicate label: %d %v", status, body)
	}
	err = dbErr(`duplicate key value violates unique constraint "stay_rate_plans_code_key"`)
	if status, _ := postRates(t, `{"kind":"rate_plan","op":"save","row":{"code":"flex","name":"F","payment_mode":"full","deposit_percent":0,"child_supplement_cents":0,"extra_adult_cents":0,"cancellation_key":"","active":true,"cancel_days_before":null}}`); status != http.StatusConflict {
		t.Errorf("duplicate code: %d", status)
	}
	err = dbErr(`insert or update on table "stay_units" violates foreign key constraint "stay_units_room_type_id_fkey"`)
	if status, _ := postRates(t, unit); status != http.StatusBadRequest {
		t.Errorf("unknown room type: %d", status)
	}
	err = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	if status, _ := postRates(t, unit); status != http.StatusServiceUnavailable {
		t.Errorf("host down: %d", status)
	}

	// Deletes: a host foreign key error, a guarded row, a missing row, a done one.
	del := `{"kind":"unit","op":"delete","row":{"id":3}}`
	err = dbErr(`update or delete on table "stay_units" violates foreign key constraint "stay_nights_unit_id_fkey" on table "stay_nights"`)
	if status, _ := postRates(t, del); status != http.StatusConflict {
		t.Errorf("unit with nights (host FK error): %d, want 409", status)
	}
	err = nil
	for _, c := range []struct {
		cell string
		want int
	}{{`{"deleted":false,"exists":true}`, 409}, {`{"deleted":false,"exists":false}`, 404}, {`{"deleted":true,"exists":true}`, 200}} {
		answer = c.cell
		if status, _ := postRates(t, del); status != c.want {
			t.Errorf("delete answered %s: %d, want %d", c.cell, status, c.want)
		}
	}
	answer = `{"id":null}`
	if status, _ := postRates(t, `{"kind":"unit","op":"save","row":{"id":99,"room_type_id":"r1","label":"1","active":true}}`); status != http.StatusNotFound {
		t.Errorf("update of a missing row: %d", status)
	}
	// Deleting is guarded by SQL, with constant table names.
	for kind, k := range rateKinds {
		if kind == "room_type" {
			if k.del != "" {
				t.Error("a room type has no delete statement")
			}
			continue
		}
		if !strings.HasPrefix(k.del, "WITH d AS (DELETE FROM stay_") {
			t.Errorf("%s delete = %.60q", kind, k.del)
		}
	}
	if !strings.Contains(rateKinds["unit"].del, "stay_nights") || !strings.Contains(rateKinds["rate_plan"].del, "stay_bookings") {
		t.Error("unit and rate plan deletes must be guarded by the nights and bookings that use them")
	}
}

func TestRatesGet(t *testing.T) {
	h, _ := ratesHost(t)
	h.settings = `{"child_free_under_age":4}`
	status, body := adminGet(t, "/admin/rates", asOwner, nil)
	if status != http.StatusOK || body["child_free_under_age"] != 4.0 {
		t.Fatalf("%d %v", status, body)
	}
	for _, k := range []string{"room_types", "units", "rate_plans", "seasons", "prices", "restrictions", "fees"} {
		if _, ok := body[k].([]any); !ok {
			t.Errorf("%s = %v, want a list", k, body[k])
		}
	}
	if rts := body["room_types"].([]any); len(rts) != 1 {
		t.Errorf("room_types = %v", rts)
	}
	assertGuardWords(t, ratesSQL)
}

func TestRatesAndExtrasAreOwnerOnly(t *testing.T) {
	h, _ := ratesHost(t)
	row := `{"kind":"fee","op":"save","row":{"name":"x","kind":"per_stay","cents":1,"taxable":false,"active":true}}`
	for _, u := range []*sdk.HTTPUser{asEditor, nil} {
		for _, p := range []string{"/admin/rates", "/admin/extras"} {
			if status, body := adminGet(t, p, u, nil); status != http.StatusForbidden {
				t.Errorf("GET %s as %v: %d %v", p, u, status, body)
			}
			if status, _ := adminPost(t, p, nil, u, row); status != http.StatusForbidden {
				t.Errorf("POST %s as %v: %d", p, u, status)
			}
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("an editor reached the database: %.80q", h.calls[0].sql)
	}
}

// --- real Postgres ---

func TestRatesAdminPG(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 2) // plan "std" with prices 10000 for 1 and 2 adults
	save := func(body string) (int, map[string]any) { return adminPost(t, "/admin/rates", nil, asOwner, body) }
	row := func(kind, op, row string) string { return fmt.Sprintf(`{"kind":%q,"op":%q,"row":%s}`, kind, op, row) }

	// The page loads with every list.
	status, body := adminGet(t, "/admin/rates", asOwner, nil)
	if status != 200 || len(body["units"].([]any)) != 2 || len(body["prices"].([]any)) != 2 || len(body["rate_plans"].([]any)) != 1 || len(body["room_types"].([]any)) != 1 {
		t.Fatalf("rates page: %d %v", status, body)
	}

	// A base price is an upsert on its partial index: one row after two saves.
	for _, cents := range []int{12000, 13000} {
		if status, body := save(row("price", "save", fmt.Sprintf(`{"rate_plan_id":%d,"room_type_id":%q,"season_id":null,"adults":2,"cents":%d}`, plan, rt, cents))); status != 200 {
			t.Fatalf("base price: %d %v", status, body)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM stay_prices WHERE season_id IS NULL AND adults = 2 AND cents = 13000`); n != 1 {
		t.Errorf("%d base prices at 13000, want 1", n)
	}
	// A season, then its price, upserted twice.
	status, body = save(row("season", "save", fmt.Sprintf(`{"rate_plan_id":%d,"name":"Summer","first_night":"2027-07-01","last_night":"2027-08-31","priority":5}`, plan)))
	if status != 200 {
		t.Fatalf("season: %d %v", status, body)
	}
	season := int64(body["id"].(float64))
	for _, cents := range []int{15000, 16000} {
		if status, body := save(row("price", "save", fmt.Sprintf(`{"rate_plan_id":%d,"room_type_id":%q,"season_id":%d,"adults":2,"cents":%d}`, plan, rt, season, cents))); status != 200 {
			t.Fatalf("season price: %d %v", status, body)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM stay_prices WHERE season_id = $1 AND cents = 16000`, season); n != 1 {
		t.Errorf("%d season prices, want 1", n)
	}
	// The price a guest is quoted follows the editor: 2 nights in the season.
	q, err := quoteStay(stayQuery{CheckIn: "2027-07-10", CheckOut: "2027-07-12", Adults: 2}, rt, plan)
	if err != nil || !q.OK || q.Total != 32000 {
		t.Errorf("quote in season = %+v %v, want 32000", q, err)
	}

	// Plans, restrictions, fees.
	if status, body := save(row("rate_plan", "save", `{"code":"dep","name":"Deposit","payment_mode":"deposit","deposit_percent":100,"child_supplement_cents":0,"extra_adult_cents":0,"cancellation_key":"","active":true,"cancel_days_before":14}`)); status != 200 {
		t.Fatalf("deposit 100 plan: %d %v", status, body)
	}
	if status, _ := save(row("rate_plan", "save", `{"code":"dep","name":"Again","payment_mode":"full","deposit_percent":0,"child_supplement_cents":0,"extra_adult_cents":0,"cancellation_key":"","active":true,"cancel_days_before":null}`)); status != http.StatusConflict {
		t.Errorf("duplicate plan code: %d, want 409", status)
	}
	if status, body := save(row("restriction", "save", fmt.Sprintf(`{"rate_plan_id":null,"room_type_id":%q,"first_night":"2027-12-24","last_night":"2027-12-26","min_stay":3,"closed_arrival":true,"closed_departure":false}`, rt))); status != 200 {
		t.Fatalf("restriction: %d %v", status, body)
	}
	if status, body := save(row("fee", "save", `{"name":"Cleaning","kind":"per_stay","cents":3000,"taxable":true,"active":true}`)); status != 200 {
		t.Fatalf("fee: %d %v", status, body)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_fees WHERE name = 'Cleaning' AND kind = 'per_stay'`); n != 1 {
		t.Error("fee not stored")
	}
	if status, _ := save(row("price", "save", `{"rate_plan_id":999,"room_type_id":"rt-1","adults":2,"cents":1}`)); status != http.StatusBadRequest {
		t.Errorf("price of an unknown plan: %d, want 400", status)
	}

	// Units: add, duplicate number, rename, delete rules.
	if status, body := save(row("unit", "save", fmt.Sprintf(`{"room_type_id":%q,"label":"103","active":true}`, rt))); status != 200 {
		t.Fatalf("new unit: %d %v", status, body)
	}
	if status, body := save(row("unit", "save", fmt.Sprintf(`{"room_type_id":%q,"label":"103","active":true}`, rt))); status != http.StatusConflict || body["error"] != "that room number is already used" {
		t.Errorf("duplicate label: %d %v", status, body)
	}
	u101 := count(t, e, `SELECT id FROM stay_units WHERE label = '101'`)
	u103 := count(t, e, `SELECT id FROM stay_units WHERE label = '103'`)
	if status, _ := save(row("unit", "save", fmt.Sprintf(`{"id":%d,"room_type_id":%q,"label":"104","active":false}`, u103, rt))); status != 200 {
		t.Errorf("rename: %d", status)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_units WHERE id = $1 AND label = '104' AND NOT active`, u103); n != 1 {
		t.Error("unit not renamed and deactivated")
	}
	seedBookingNights(t, e, "RATE0001", "confirmed", "101", "Ito", "2027-03-14", "2027-03-16")
	if status, _ := save(row("unit", "delete", fmt.Sprintf(`{"id":%d}`, u101))); status != http.StatusConflict {
		t.Errorf("unit with nights: %d, want 409", status)
	}
	if status, _ := save(row("unit", "delete", fmt.Sprintf(`{"id":%d}`, u103))); status != 200 {
		t.Errorf("unit without nights: %d, want 200", status)
	}
	if status, _ := save(row("unit", "delete", `{"id":99999}`)); status != http.StatusNotFound {
		t.Errorf("unknown unit: %d, want 404", status)
	}

	// A plan with a future booking is kept; once it ends the plan can go.
	seed(t, e, `UPDATE stay_bookings SET rate_plan_id = $1 WHERE code = 'RATE0001'`, plan)
	if status, _ := save(row("rate_plan", "delete", fmt.Sprintf(`{"id":%d}`, plan))); status != http.StatusConflict {
		t.Errorf("plan with a booking: %d, want 409", status)
	}
	seed(t, e, `UPDATE stay_bookings SET status = 'cancelled' WHERE code = 'RATE0001'`)
	if status, _ := save(row("rate_plan", "delete", fmt.Sprintf(`{"id":%d}`, plan))); status != 200 {
		t.Errorf("plan without a live booking: %d, want 200", status)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_prices WHERE rate_plan_id = $1`, plan); n != 0 {
		t.Error("the plan's prices stay after it is deleted")
	}
	for _, kind := range []string{"season", "restriction", "fee"} {
		id := count(t, e, `SELECT id FROM stay_`+map[string]string{"season": "seasons", "restriction": "restrictions", "fee": "fees"}[kind]+` ORDER BY id LIMIT 1`)
		if id == 0 {
			continue
		}
		if status, _ := save(row(kind, "delete", fmt.Sprintf(`{"id":%d}`, id))); status != 200 && status != 404 {
			t.Errorf("delete %s: %d", kind, status)
		}
	}
}

func TestRatesAdminPGWeekdayMasks(t *testing.T) {
	e := openPG(t)
	rt, _ := pgFixture(t, e, 1)
	body := fmt.Sprintf(`{"kind":"restriction","op":"save","row":{"room_type_id":%q,"first_night":"2027-07-01","last_night":"2027-08-31","min_stay":60,"closed_arrival":false,"closed_departure":false,"arrival_days":17,"departure_days":null}}`, rt)
	if status, out := adminPost(t, "/admin/rates", nil, asOwner, body); status != 200 {
		t.Fatalf("save: %d %v", status, out)
	}
	status, out := adminGet(t, "/admin/rates", asOwner, nil)
	rows, _ := out["restrictions"].([]any)
	if status != 200 || len(rows) != 1 {
		t.Fatalf("page: %d %v", status, out)
	}
	r := rows[0].(map[string]any)
	if r["arrival_days"] != float64(17) || r["departure_days"] != nil || r["min_stay"] != float64(60) {
		t.Errorf("row %v", r)
	}
}

func TestRatesRoomTypeHasNoInsertOrDelete(t *testing.T) {
	h, _ := ratesHost(t)
	status, _ := postRates(t, `{"kind":"room_type","op":"delete","row":{"id":1}}`)
	if status != http.StatusConflict {
		t.Errorf("delete: %d, want 409", status)
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "DELETE") || strings.Contains(c.sql, "INSERT") {
			t.Errorf("room type statement writes: %s", c.sql)
		}
	}
}

func TestRatesAdminPGTurnoverAndDiscounts(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 1)
	if status, out := adminPost(t, "/admin/rates", nil, asOwner, fmt.Sprintf(`{"kind":"room_type","op":"save","row":{"id":%q,"turnover_nights":2}}`, rt)); status != 200 || out["id"] != rt {
		t.Fatalf("turnover: %d %v", status, out)
	}
	if status, _ := adminPost(t, "/admin/rates", nil, asOwner, `{"kind":"room_type","op":"save","row":{"id":"nope","turnover_nights":2}}`); status != http.StatusNotFound {
		t.Errorf("unknown room type: %d, want 404", status)
	}
	body := fmt.Sprintf(`{"kind":"rate_plan","op":"save","row":{"id":%d,"code":"std","name":"Standard","payment_mode":"full","deposit_percent":0,"child_supplement_cents":0,"extra_adult_cents":0,"cancellation_key":"","active":true,"cancel_days_before":null,"weekly_discount_percent":10,"monthly_discount_percent":20}}`, plan)
	if status, out := adminPost(t, "/admin/rates", nil, asOwner, body); status != 200 {
		t.Fatalf("plan: %d %v", status, out)
	}
	_, out := adminGet(t, "/admin/rates", asOwner, nil)
	r := out["room_types"].([]any)[0].(map[string]any)
	p := out["rate_plans"].([]any)[0].(map[string]any)
	if r["turnover_nights"] != float64(2) || r["stay_kind"] != "room" || p["weekly_discount_percent"] != float64(10) || p["monthly_discount_percent"] != float64(20) {
		t.Errorf("room type %v plan %v", r, p)
	}
}
