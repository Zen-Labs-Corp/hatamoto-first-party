package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const phoneBody = `{"check_in":"2027-05-10","check_out":"2027-05-13","adults":2,"children":0,"room_type_id":"r1","rate_plan_id":1,
"guest_name":"Ito Sato","email":"ito@example.test","phone":"+81 00 0000","arrival_time":"18:00","note":"Late arrival","payment":"paid_desk"}`

// phoneHost is the web flow's fake host with the free-unit and move answers.
type phoneHostT struct {
	*payHostT
	free, moved string
	moveErr     error
}

func newPhoneHost(t *testing.T) *phoneHostT {
	h := &phoneHostT{payHostT: newPayHost(t), free: `[{"id":11,"label":"101"},{"id":12,"label":"102"}]`, moved: `{"moved":true}`}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case c.sql == freeUnitsSQL:
			return h.free, nil
		case c.sql == moveBookingSQL:
			return h.moved, h.moveErr
		case strings.Contains(c.sql, "SELECT COALESCE((SELECT to_jsonb(label) FROM stay_units"):
			return `"102"`, nil
		}
		return inner(c)
	}
	return h
}

func (h *phoneHostT) index(sub string) int {
	for i, c := range h.calls {
		// The confirmation statement carries the balance mail insert of whole homes.
		if sub == "INSERT INTO stay_mail_queue" && strings.HasPrefix(c.sql, "WITH b AS (SELECT id, hold_id") {
			continue
		}
		if strings.Contains(c.sql, sub) {
			return i
		}
	}
	return -1
}

func phonePost(t *testing.T, user *sdk.HTTPUser, body string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/bookings", nil, user, body)
}

func TestPhoneBookingFollowsTheFlowsOrder(t *testing.T) {
	h := newPhoneHost(t)
	status, body := phonePost(t, asEditor, phoneBody)
	if status != http.StatusOK || body["id"] != 9.0 || body["unit_id"] != 12.0 {
		t.Fatalf("%d %v", status, body)
	}
	order := []string{"INSERT INTO stay_holds", "INSERT INTO stay_bookings", "UPDATE stay_bookings SET guest_name",
		"WITH b AS (SELECT id, hold_id, status, pay_now_cents", "INSERT INTO stay_mail_queue", "INSERT INTO stay_notes"}
	last := -1
	for _, sub := range order {
		i := h.index(sub)
		if i <= last {
			t.Fatalf("%q ran at %d, after %d: the order must be hold, booking, guest, confirm, mail, note", sub, i, last)
		}
		last = i
	}
	ins := h.calls[h.index("INSERT INTO stay_bookings")]
	if ins.args[6] != "manual" {
		t.Errorf("source = %v, want manual", ins.args[6])
	}
	// paid_desk: the confirmation carries the whole total as paid; no Stripe.
	conf := h.calls[h.index("WITH b AS (SELECT id, hold_id, status, pay_now_cents")]
	if conf.args[1] != int64(30000) {
		t.Errorf("confirm amount = %v, want 30000", conf.args)
	}
	if k := h.mailKinds(); len(k) != 1 || k[0] != mailConfirm {
		t.Errorf("mails = %v", k)
	}
	for _, c := range h.calls {
		if (strings.Contains(c.sql, "INSERT INTO stay_nights") || strings.Contains(c.sql, "UPDATE stay_nights")) && c.sql != holdUnitSQL && c.sql != confirmSQL {
			t.Errorf("phone booking wrote nights itself: %.60q", c.sql)
		}
	}
	h.noStripe(t)
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
	}
}

func TestPhoneBookingPayAtHotel(t *testing.T) {
	h := newPhoneHost(t)
	status, _ := phonePost(t, asOwner, strings.Replace(phoneBody, "paid_desk", "pay_at_hotel", 1))
	if status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	ins := h.calls[h.index("INSERT INTO stay_bookings")]
	conf := h.calls[h.index("WITH b AS (SELECT id, hold_id, status, pay_now_cents")]
	// args: ... pay mode (14), currency, total, pay now, balance
	if ins.args[14] != "pay_at_hotel" || ins.args[17] != int64(0) || ins.args[18] != int64(30000) || conf.args[1] != int64(0) {
		t.Errorf("insert args = %v, confirm args = %v", ins.args, conf.args)
	}
}

func TestPhoneQuoteOnlyWritesNothing(t *testing.T) {
	h := newPhoneHost(t)
	status, body := phonePost(t, asEditor, strings.Replace(phoneBody, `"guest_name":"Ito Sato"`, `"quote_only":true,"guest_name":""`, 1))
	if status != http.StatusOK || body["available"] != true || body["total_cents"] != 30000.0 || body["currency"] == "" {
		t.Fatalf("%d %v", status, body)
	}
	if units := body["available_units"].([]any); len(units) != 2 || units[0].(map[string]any)["label"] != "101" {
		t.Errorf("units = %v", units)
	}
	for _, c := range h.calls {
		for _, w := range []string{"INSERT", "UPDATE", "DELETE"} {
			if strings.Contains(c.sql, w) {
				t.Errorf("quote_only ran %s: %.60q", w, c.sql)
			}
		}
	}
	if h.index(freeUnitsSQL) == -1 || !strings.Contains(freeUnitsSQL, "expires_at > now()") || !strings.Contains(freeUnitsSQL, "stay_closed_dates") {
		t.Error("the free units use the hold predicate")
	}
	// No free unit: unavailable with the reason, still nothing written.
	h.free = `[]`
	if _, body := phonePost(t, asEditor, strings.Replace(phoneBody, `"guest_name"`, `"quote_only":true,"guest_name"`, 1)); body["available"] != false || body["reason"] != "sold_out" {
		t.Errorf("no free unit: %v", body)
	}
}

func TestPhoneBookingTakenCreatesNothing(t *testing.T) {
	h := newPhoneHost(t)
	h.held = `{"held":false,"hold_id":null,"code":null,"unit_id":null,"expires_at":null}`
	status, body := phonePost(t, asEditor, phoneBody)
	if status != http.StatusConflict || !strings.Contains(fmt.Sprint(body["error"]), "taken") {
		t.Fatalf("%d %v", status, body)
	}
	if h.index("INSERT INTO stay_bookings") != -1 || h.index("INSERT INTO stay_mail_queue") != -1 {
		t.Error("a lost hold left a booking or a mail")
	}
}

func TestPhoneBookingLapsedConfirmFailsTheBooking(t *testing.T) {
	h := newPhoneHost(t)
	h.outcome = `{"outcome":"lapsed"}`
	status, _ := phonePost(t, asEditor, phoneBody)
	if status != http.StatusConflict {
		t.Fatalf("status %d", status)
	}
	failed := false
	for _, c := range h.calls {
		if strings.Contains(c.sql, "UPDATE stay_bookings SET status = $2::text") && c.args[1] == "failed" {
			failed = true
		}
	}
	if !failed || h.index("INSERT INTO stay_mail_queue") != -1 {
		t.Errorf("failed booking: %v, mail queued: %v", failed, h.index("INSERT INTO stay_mail_queue") != -1)
	}
}

func TestPhoneBookingChosenUnitIsAMove(t *testing.T) {
	h := newPhoneHost(t)
	status, body := phonePost(t, asEditor, strings.Replace(phoneBody, `"payment"`, `"unit_id":11,"payment"`, 1))
	if status != http.StatusOK || body["unit_id"] != 11.0 || body["moved"] != nil {
		t.Fatalf("%d %v", status, body)
	}
	mv := h.calls[h.index("moved AS (UPDATE stay_nights")]
	if mv.args[0] != int64(9) || mv.args[1] != int64(11) {
		t.Errorf("move args = %v", mv.args)
	}
	// The move loses a race: the booking stays on the held unit and says so.
	h.moveErr = &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: duplicate key value violates unique constraint "stay_nights_unit_night"`}
	status, body = phonePost(t, asEditor, strings.Replace(phoneBody, `"payment"`, `"unit_id":11,"payment"`, 1))
	if status != http.StatusOK || body["moved"] != false || body["unit"] != "102" || body["unit_id"] != 12.0 || body["message"] == nil {
		t.Errorf("failed move: %d %v", status, body)
	}
	// The unit the hold picked: no move at all.
	n := len(h.calls)
	phonePost(t, asEditor, strings.Replace(phoneBody, `"payment"`, `"unit_id":12,"payment"`, 1))
	for _, c := range h.calls[n:] {
		if c.sql == moveBookingSQL {
			t.Error("moved onto the unit the hold already took")
		}
	}
}

func TestPhoneBookingValidation(t *testing.T) {
	h := newPhoneHost(t)
	for name, mod := range map[string][2]string{
		"payment":     {`"paid_desk"`, `"card"`},
		"no payment":  {`"payment":"paid_desk"`, `"payment":""`},
		"name":        {`"Ito Sato"`, `"  "`},
		"long name":   {`"Ito Sato"`, `"` + strings.Repeat("a", 201) + `"`},
		"email":       {`ito@example.test`, `not an email`},
		"phone":       {`+81 00 0000`, strings.Repeat("1", 41)},
		"arrival":     {`18:00`, strings.Repeat("1", 21)},
		"note":        {`Late arrival`, strings.Repeat("n", 2001)},
		"dates":       {`2027-05-13`, `2027-05-09`},
		"long stay":   {`2027-05-13`, `2027-08-13`},
		"adults":      {`"adults":2`, `"adults":0`},
		"room":        {`"room_type_id":"r1"`, `"room_type_id":"a/b"`},
		"plan":        {`"rate_plan_id":1`, `"rate_plan_id":0`},
		"unknown":     {`"children":0`, `"children":0,"source":"direct"`},
		"inactive":    {`"rate_plan_id":1`, `"rate_plan_id":77`},
		"past":        {`2027-05-10`, `2026-12-20`},
		"web payment": {`"payment":"paid_desk"`, `"payment":"link"`},
	} {
		body := strings.Replace(phoneBody, mod[0], mod[1], 1)
		if body == phoneBody {
			t.Fatalf("%s: modification did not apply", name)
		}
		if status, _ := phonePost(t, asEditor, body); status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, status)
		}
	}
	if h.index("INSERT INTO stay_holds") != -1 || h.index("INSERT INTO stay_bookings") != -1 {
		t.Error("an invalid request reached the hold or the booking")
	}
	if status, _ := phonePost(t, nil, phoneBody); status != http.StatusForbidden {
		t.Errorf("no user: %d", status)
	}
}

// Staff are not held to the web abuse gates.
func TestPhoneBookingSkipsWebGates(t *testing.T) {
	h := newPhoneHost(t)
	h.capFull = `true`
	h.hotelCount = `99`
	if status, _ := phonePost(t, asEditor, phoneBody); status != http.StatusOK {
		t.Errorf("status %d: staff hit a web gate", status)
	}
	for _, sub := range []string{"stay_form_tokens", "pay_mode = 'pay_at_hotel' AND confirmed_at > now()"} {
		if h.index(sub) != -1 {
			t.Errorf("phone booking ran the web gate %q", sub)
		}
	}
}

// phoneRuleHost answers a home whose arrivals are Fridays only; phoneBody
// arrives on a Monday.
func phoneRuleHost(t *testing.T, restriction string) *phoneHostT {
	h := newPhoneHost(t)
	if restriction == "" {
		restriction = `{"room_type_id":"r1","first_night":"2027-05-01","last_night":"2027-05-31","arrival_days":16}`
	}
	h.avail = ruleCell(`"stay_kind":"entire_place"`, restriction)
	return h
}

func withKeys(body, keys string) string {
	return strings.Replace(body, `"guest_name"`, keys+`,"guest_name"`, 1)
}

func TestPhoneOverrideNeedsTheFlag(t *testing.T) {
	h := phoneRuleHost(t, "")
	status, body := phonePost(t, asEditor, phoneBody)
	if status != http.StatusConflict || body["overridable"] != true || !strings.Contains(fmt.Sprint(body["error"]), "takes arrivals on Friday") {
		t.Fatalf("book: %d %v", status, body)
	}
	if h.index("INSERT INTO stay_bookings") != -1 || h.index("INSERT INTO stay_holds") != -1 {
		t.Error("a refused booking wrote rows")
	}
	status, body = phonePost(t, asOwner, withKeys(phoneBody, `"quote_only":true`))
	if status != http.StatusOK || body["available"] != false || body["reason"] != "arrival_day" || body["overridable"] != true {
		t.Errorf("quote: %d %v", status, body)
	}
}

func TestPhoneOverrideBooksWithAWarning(t *testing.T) {
	h := phoneRuleHost(t, "")
	status, body := phonePost(t, asEditor, withKeys(phoneBody, `"quote_only":true,"override":true`))
	if status != http.StatusOK || body["available"] != true || !strings.Contains(fmt.Sprint(body["warning"]), "Booked against a stay rule. This home takes arrivals on Friday.") {
		t.Fatalf("quote: %d %v", status, body)
	}
	status, body = phonePost(t, asEditor, withKeys(phoneBody, `"override":true`))
	if status != http.StatusOK || body["id"] != 9.0 || !strings.Contains(fmt.Sprint(body["warning"]), "Friday") {
		t.Fatalf("book: %d %v", status, body)
	}
	var held bool
	for _, c := range h.calls {
		if c.sql == holdUnitSQL {
			held = true
			if c.args[9] != true {
				t.Errorf("hold override arg = %v", c.args[9])
			}
		}
	}
	if !held {
		t.Error("no hold statement ran")
	}
	// A stay that breaks no rule has no warning, with or without the flag.
	h = phoneRuleHost(t, `{"room_type_id":"r1","first_night":"2027-05-01","last_night":"2027-05-31","arrival_days":1}`)
	if _, body := phonePost(t, asEditor, withKeys(phoneBody, `"override":true`)); body["warning"] != nil || body["id"] != 9.0 {
		t.Errorf("no rule broken: %v", body)
	}
}

func TestPhoneOverrideNeverSkipsOtherRules(t *testing.T) {
	for name, c := range map[string]struct{ cell, body string }{
		"min stay":       {ruleCell(`"stay_kind":"entire_place"`, `{"first_night":"2027-05-01","last_night":"2027-05-31","min_stay":5}`), phoneBody},
		"max stay":       {ruleCell(`"stay_kind":"room"`, `{"first_night":"2027-12-01","last_night":"2027-12-31"}`), strings.Replace(phoneBody, `"check_out":"2027-05-13"`, `"check_out":"2027-06-20"`, 1)},
		"capacity":       {ruleCell(`"stay_kind":"entire_place"`, ``), strings.Replace(phoneBody, `"adults":2`, `"adults":3`, 1)},
		"closed":         {strings.Replace(ruleCell(`"stay_kind":"entire_place"`, ``), `"closed":false`, `"closed":true`, 1), phoneBody},
		"closed arrival": {ruleCell(`"stay_kind":"entire_place"`, `{"first_night":"2027-05-10","last_night":"2027-05-10","closed_arrival":true}`), phoneBody},
	} {
		h := newPhoneHost(t)
		h.avail = c.cell
		status, body := phonePost(t, asOwner, withKeys(c.body, `"override":true`))
		if status != http.StatusConflict || body["overridable"] != nil {
			t.Errorf("%s: %d %v", name, status, body)
		}
		if h.index("INSERT INTO stay_holds") != -1 {
			t.Errorf("%s: a hold was written", name)
		}
	}
}

func TestPhoneHoldRaceRuleIsOverridable(t *testing.T) {
	h := newPhoneHost(t)
	h.held = `{"held":false,"picked":false,"rule":"gap"}`
	status, body := phonePost(t, asEditor, phoneBody)
	if status != http.StatusConflict || body["overridable"] != true {
		t.Errorf("%d %v", status, body)
	}
	h = newPhoneHost(t)
	h.held = `{"held":false}`
	if status, body := phonePost(t, asEditor, phoneBody); status != http.StatusConflict || body["overridable"] != nil {
		t.Errorf("taken: %d %v", status, body)
	}
}
