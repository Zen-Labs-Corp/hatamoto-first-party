package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func listRows(n int) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"id":%d,"code":"C%d","guest_name":"Ito","unit_label":"201","check_in":"2027-03-14","check_out":"2027-03-16","status":"confirmed","paid_cents":0,"balance_cents":600,"currency":"EUR","source":"direct"}`, 100-i, i)
	}
	return "[" + strings.Join(rows, ",") + "]"
}

func TestBookingsListFilterAndCursor(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return listRows(51), nil }
	query := map[string][]string{"q": {"50%_off\\"}, "status": {"confirmed"}, "source": {"manual"}, "from": {"2027-03-01"}, "to": {"2027-03-31"}, "cursor": {"900"}}
	status, body := adminGet(t, "/admin/bookings", asEditor, query)
	if status != http.StatusOK {
		t.Fatalf("%d %v", status, body)
	}
	if rows := body["rows"].([]any); len(rows) != 50 || body["next_cursor"] != 51.0 {
		t.Errorf("%d rows, next_cursor %v; want 50 rows and the last id (51)", len(rows), body["next_cursor"])
	}
	c := h.calls[0]
	want := []any{`%50\%\_off\\%`, "confirmed", "manual", "2027-03-01", "2027-03-31", int64(900)}
	for i, w := range want {
		if c.args[i] != w {
			t.Errorf("arg %d = %#v, want %#v", i+1, c.args[i], w)
		}
	}
	if !strings.Contains(c.sql, "NOT IN ('held', 'expired', 'failed')") || !strings.Contains(c.sql, `ESCAPE '\'`) {
		t.Error("list must leave abandoned holds out and escape the search")
	}
	for _, bad := range []string{"guest_phone", "secret", "pay_code", "session_id"} {
		if strings.Contains(c.sql, bad) {
			t.Errorf("the list selects %s", bad)
		}
	}
	assertGuardWords(t, c.sql)

	if c.args[6] != "" {
		t.Errorf("without balance the 7th argument = %#v, want an empty string", c.args[6])
	}
	// The balance filter is the 7th argument.
	if _, _ = adminGet(t, "/admin/bookings", asEditor, map[string][]string{"balance": {"due"}}); h.calls[len(h.calls)-1].args[6] != "due" {
		t.Errorf("balance=due args = %v", h.calls[len(h.calls)-1].args)
	}
	if status, _ := adminGet(t, "/admin/bookings", asEditor, map[string][]string{"balance": {"x"}}); status != http.StatusBadRequest {
		t.Errorf("balance=x: %d, want 400", status)
	}

	// Fewer than a page: no cursor.
	h.answer = func(call) (string, error) { return listRows(3), nil }
	if _, body := adminGet(t, "/admin/bookings", asOwner, nil); body["next_cursor"] != nil || len(body["rows"].([]any)) != 3 {
		t.Errorf("short page: %v", body)
	}
	for name, q := range map[string]map[string][]string{
		"status": {"status": {"pending"}}, "source": {"source": {"phone"}}, "date": {"from": {"14/03/2027"}},
		"cursor": {"cursor": {"-1"}}, "long q": {"q": {strings.Repeat("a", 101)}},
	} {
		if status, _ := adminGet(t, "/admin/bookings", asEditor, q); status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, status)
		}
	}
	if status, _ := adminGet(t, "/admin/bookings", nil, nil); status != http.StatusForbidden {
		t.Errorf("no user: %d", status)
	}
}

const detailCell = `{"id":7,"code":"ABCD1234","guest_name":"Ito","guest_email":"ito@example.test","guest_phone":"+810000","arrival_time":"15:00",
"unit":{"id":3,"label":"201"},"room_type":"Balcony","check_in":"2027-03-14","check_out":"2027-03-16","nights":2,"adults":2,"children":0,
"rate_plan_name":"Flex","quote":{"ok":true,"lines":[]},"total_cents":20000,"paid_cents":20000,"balance_cents":0,"refunded_cents":0,"city_tax_cents":0,
"currency":"EUR","status":"confirmed","source":"direct","pay_mode":"full","cancel_deadline":"2027-03-01",
"notes":[{"body":"Late arrival","author_id":"u-editor","created_at":"2027-01-01T10:00:00Z"}],
"secret":"BOOKINGSECRETVALUE","pay_code":"PAYCODEVALUE","session_id":"cs_test_x","payment_intent":"pi_test_x","refund_id":"re_test_x"}`

func TestBookingDetail(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return detailCell, nil }
	for _, c := range []struct {
		user *sdk.HTTPUser
		want bool
	}{{asEditor, false}, {asOwner, true}} {
		res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/bookings/{id}", PathValues: map[string]string{"id": "7"}, User: c.user})
		if res.Status != http.StatusOK {
			t.Fatalf("%s: %d %s", c.user.Role, res.Status, res.Body)
		}
		for _, leak := range []string{"BOOKINGSECRETVALUE", "PAYCODEVALUE", "cs_test_x", "pi_test_x", "re_test_x", "site_origin"} {
			if strings.Contains(res.Body, leak) {
				t.Errorf("detail leaks %q", leak)
			}
		}
		if got := strings.Contains(res.Body, `"can_refund":true`); got != c.want {
			t.Errorf("%s: can_refund = %v, want %v", c.user.Role, got, c.want)
		}
		if !strings.Contains(res.Body, `"guest_email":"ito@example.test"`) || !strings.Contains(res.Body, "Late arrival") {
			t.Errorf("detail lacks guest or notes: %s", res.Body)
		}
	}
	if !strings.Contains(h.calls[0].sql, "LIMIT 50") || strings.Contains(h.calls[0].sql, "payment_intent") {
		t.Error("notes are capped at 50 and Stripe ids are not selected")
	}
	h.answer = func(call) (string, error) { return "null", nil }
	if res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/bookings/{id}", PathValues: map[string]string{"id": "7"}, User: asEditor}); res.Status != http.StatusNotFound {
		t.Errorf("unknown booking: %d", res.Status)
	}
	if res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/bookings/{id}", PathValues: map[string]string{"id": "x"}, User: asEditor}); res.Status != http.StatusNotFound {
		t.Errorf("bad id: %d", res.Status)
	}
}

func TestBookingDetailCheckin(t *testing.T) {
	h := newFakeHost(t)
	var fail bool
	status := `[{"id":7,"status":"done"}]`
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM stay_checkin WHERE booking_id") {
			if fail {
				return "", errors.New("db down")
			}
			return status, nil
		}
		return detailCell, nil
	}
	get := func() (int, string) {
		res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/bookings/{id}", PathValues: map[string]string{"id": "7"}, User: asEditor})
		return res.Status, res.Body
	}
	if st, body := get(); st != http.StatusOK || !strings.Contains(body, `"checkin":"done"`) {
		t.Errorf("done: %d %s", st, body)
	}
	status = `[{"id":7,"status":"partial"}]`
	if _, body := get(); !strings.Contains(body, `"checkin":"half_done"`) {
		t.Errorf("half done: %s", body)
	}
	fail = true
	if st, body := get(); st != http.StatusOK || strings.Contains(body, `"checkin"`) {
		t.Errorf("lookup error must leave the field unset: %d %s", st, body)
	}
}

func TestBookingNote(t *testing.T) {
	h := newFakeHost(t)
	id := map[string]string{"id": "7"}
	for name, body := range map[string]string{
		"empty": `{"body":""}`, "blank": `{"body":"   "}`, "long": `{"body":"` + strings.Repeat("a", 2001) + `"}`, "extra key": `{"body":"x","y":1}`,
	} {
		if status, _ := adminPost(t, "/admin/bookings/{id}/notes", id, asEditor, body); status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a bad note reached the database: %v", h.calls)
	}
	if status, _ := adminPost(t, "/admin/bookings/{id}/notes", id, asEditor, `{"body":"`+strings.Repeat("é", 2000)+`"}`); status != http.StatusOK {
		t.Errorf("2000 characters: %d", status)
	}
	status, _ := adminPost(t, "/admin/bookings/{id}/notes", id, asEditor, `{"body":" Late arrival "}`)
	c := h.calls[len(h.calls)-1]
	if status != http.StatusOK || !strings.Contains(c.sql, "INSERT INTO stay_notes") || c.args[0] != int64(7) || c.args[1] != "Late arrival" || c.args[2] != "u-editor" {
		t.Errorf("note insert: %d %.60q %v", status, c.sql, c.args)
	}
	// No row inserted: the booking does not exist.
	callHost = func(fn string, args, out any) error { return jsonInto(`{"rows_affected":0}`, out) }
	if status, _ := adminPost(t, "/admin/bookings/{id}/notes", id, asEditor, `{"body":"x"}`); status != http.StatusNotFound {
		t.Errorf("unknown booking: %d", status)
	}
	if status, _ := adminPost(t, "/admin/bookings/{id}/notes", id, nil, `{"body":"x"}`); status != http.StatusForbidden {
		t.Errorf("no user: %d", status)
	}
}

func TestBookingRefundOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	for _, body := range []string{`{"refund":true}`, `{"refund":false}`} {
		if status, _ := adminPost(t, "/admin/bookings/{id}/refund", map[string]string{"id": "7"}, asEditor, body); status != http.StatusForbidden {
			t.Errorf("editor %s: %d, want 403", body, status)
		}
	}
	if len(h.calls) != 0 {
		t.Error("an editor reached the database")
	}
	for name, body := range map[string]string{"missing": `{}`, "string": `{"refund":"yes"}`, "extra": `{"refund":true,"amount":5}`} {
		if status, _ := adminPost(t, "/admin/bookings/{id}/refund", map[string]string{"id": "7"}, asOwner, body); status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, status)
		}
	}
}

func refundHost(t *testing.T, mods ...string) *cancelHostT {
	h := newCancelHost(t, mods...)
	h.settings = keysSettings
	return h
}

func TestBookingRefundTrueByRule(t *testing.T) {
	// Paid in full before the deadline: the flow's rule refunds what was paid.
	h := refundHost(t)
	status, body := adminPost(t, "/admin/bookings/{id}/refund", map[string]string{"id": "4"}, asOwner, `{"refund":true}`)
	if status != http.StatusOK || body["refunded_cents"] != 51600.0 || len(h.refunds()) != 1 {
		t.Fatalf("%d %v refunds=%d", status, body, len(h.refunds()))
	}
	// A pay-at-hotel booking (nothing paid) cancels without any Stripe call.
	h = refundHost(t, `"paid_cents":51600`, `"paid_cents":0`, `"balance_cents":0`, `"balance_cents":51600`)
	if status, body := adminPost(t, "/admin/bookings/{id}/refund", map[string]string{"id": "4"}, asOwner, `{"refund":true}`); status != http.StatusOK || body["refunded_cents"] != 0.0 {
		t.Fatalf("pay at hotel: %d %v", status, body)
	}
	h.noStripe(t)
	if len(h.statements(cancelledSQLHas)) != 1 {
		t.Error("the booking was not cancelled")
	}
}

func TestBookingRefundPaidAtDeskIsRefusedFirst(t *testing.T) {
	h := refundHost(t)
	h.paid = "null" // paid_cents > 0 but no Stripe payment: money taken at the desk
	status, body := adminPost(t, "/admin/bookings/{id}/refund", map[string]string{"id": "4"}, asOwner, `{"refund":true}`)
	if status != http.StatusConflict || !strings.Contains(fmt.Sprint(body["error"]), "paid at the desk") {
		t.Fatalf("%d %v", status, body)
	}
	if len(h.statements("cancel_claimed_at")) != 0 || len(h.statements("INSERT INTO stay_mail_queue")) != 0 {
		t.Error("cancelBooking ran: it would claim the booking and mail an owner alert")
	}
	h.noStripe(t)
}

func TestBookingRefundOutsideRuleAndStates(t *testing.T) {
	h := refundHost(t)
	atDay(t, 2027, 6, 6) // after the cancel deadline of 2027-06-05
	status, body := adminPost(t, "/admin/bookings/{id}/refund", map[string]string{"id": "4"}, asOwner, `{"refund":true}`)
	if status != http.StatusConflict || !strings.Contains(fmt.Sprint(body["error"]), "outside the free cancellation period") {
		t.Fatalf("%d %v", status, body)
	}
	h.noStripe(t)
	if len(h.statements(cancelledSQLHas)) != 0 {
		t.Error("a refused refund cancelled the booking")
	}
	// Cancel without refund is allowed there.
	if status, _ := adminPost(t, "/admin/bookings/{id}/refund", map[string]string{"id": "4"}, asOwner, `{"refund":false}`); status != http.StatusOK {
		t.Errorf("no refund after the deadline: %d", status)
	}
	// Not confirmed: 409. Unknown: 404.
	h.booking = strings.Replace(h.booking, `"status":"confirmed"`, `"status":"cancelled"`, 1)
	if status, _ := adminPost(t, "/admin/bookings/{id}/refund", map[string]string{"id": "4"}, asOwner, `{"refund":true}`); status != http.StatusConflict {
		t.Errorf("cancelled booking: %d", status)
	}
	h.booking = "null"
	if status, _ := adminPost(t, "/admin/bookings/{id}/refund", map[string]string{"id": "4"}, asOwner, `{"refund":true}`); status != http.StatusNotFound {
		t.Errorf("unknown booking: %d", status)
	}
}

func TestBookingRefundFalseMovesNoMoney(t *testing.T) {
	h := refundHost(t)
	status, body := adminPost(t, "/admin/bookings/{id}/refund", map[string]string{"id": "4"}, asOwner, `{"refund":false}`)
	if status != http.StatusOK || body["refunded_cents"] != 0.0 {
		t.Fatalf("%d %v", status, body)
	}
	h.noStripe(t)
	done := h.statements(cancelledSQLHas)
	if len(done) != 1 || done[0].args[1] != int64(0) || done[0].args[2] != "[]" {
		t.Errorf("cancelledSQL args = %+v", done)
	}
	if len(h.statements("cancel_claimed_at = now()")) != 1 {
		t.Error("the cancellation was not claimed first")
	}
	if k := h.mailKinds(); len(k) != 1 || k[0] != mailCancel {
		t.Errorf("mails = %v, want the guest's cancel mail", k)
	}
}

func TestBookingMove(t *testing.T) {
	var moved, status string
	var moveErr error
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "moved AS (UPDATE stay_nights") {
			return moved, moveErr
		}
		return status, nil
	}
	post := func(body string) int {
		s, _ := adminPost(t, "/admin/bookings/{id}/move", map[string]string{"id": "7"}, asEditor, body)
		return s
	}
	moved = `{"moved":true}`
	if s := post(`{"unit_id":4}`); s != http.StatusOK {
		t.Errorf("move: %d", s)
	}
	if c := h.calls[0]; c.args[0] != int64(7) || c.args[1] != int64(4) || !strings.Contains(c.sql, "FOR UPDATE") {
		t.Errorf("move call = %v", c.args)
	}
	moveErr = &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: duplicate key value violates unique constraint "stay_nights_unit_night"`}
	if s := post(`{"unit_id":4}`); s != http.StatusConflict {
		t.Errorf("taken room: %d, want 409", s)
	}
	moveErr, moved, status = nil, `{"moved":false}`, `"confirmed"`
	if s := post(`{"unit_id":4}`); s != http.StatusBadRequest {
		t.Errorf("wrong room type: %d, want 400", s)
	}
	status = `"cancelled"`
	if s := post(`{"unit_id":4}`); s != http.StatusConflict {
		t.Errorf("cancelled booking: %d, want 409", s)
	}
	status = `null`
	if s := post(`{"unit_id":4}`); s != http.StatusNotFound {
		t.Errorf("unknown booking: %d, want 404", s)
	}
	for _, body := range []string{`{}`, `{"unit_id":0}`, `{"unit_id":"a"}`} {
		if s := post(body); s != http.StatusBadRequest {
			t.Errorf("%s: %d", body, s)
		}
	}
}

// moveBookingSQL is the only write path the booking page has on nights: it
// touches nights by booking id only.
func TestMoveSQLShape(t *testing.T) {
	assertGuardWords(t, moveBookingSQL)
	if !strings.Contains(moveBookingSQL, "WHERE booking_id = (SELECT id FROM b)") {
		t.Error("the move must filter nights by the booking")
	}
}

func TestBookingMovePG(t *testing.T) {
	e := openPG(t)
	pgFixture(t, e, 3) // units 101, 102, 103
	mover := seedBookingNights(t, e, "MOVER001", "confirmed", "101", "Ito", "2027-03-14", "2027-03-17")
	seedBookingNights(t, e, "BLOCKER1", "confirmed", "102", "Mara", "2027-03-16", "2027-03-18") // overlaps the last night
	seed(t, e, `INSERT INTO stay_room_types (id, slug, name, max_adults) VALUES ('rt-2', 'other', 'Other', 2)`)
	seed(t, e, `INSERT INTO stay_units (room_type_id, label) VALUES ('rt-2', '901')`)
	unit := func(label string) string {
		return fmt.Sprint(count(t, e, `SELECT id FROM stay_units WHERE label = $1`, label))
	}
	post := func(label string) (int, map[string]any) {
		return adminPost(t, "/admin/bookings/{id}/move", map[string]string{"id": fmt.Sprint(mover)}, asEditor, `{"unit_id":`+unit(label)+`}`)
	}
	onUnit := func(label string) int64 {
		return count(t, e, `SELECT count(*) FROM stay_nights n JOIN stay_units u ON u.id = n.unit_id WHERE n.booking_id = $1 AND u.label = $2`, mover, label)
	}

	// Taken on one night of the stay: 409 and nothing moved (all or nothing).
	if status, body := post("102"); status != http.StatusConflict {
		t.Fatalf("taken room: %d %v", status, body)
	}
	if onUnit("101") != 3 || count(t, e, `SELECT count(*) FROM stay_bookings b JOIN stay_units u ON u.id = b.unit_id WHERE b.id = $1 AND u.label = '101'`, mover) != 1 {
		t.Error("a refused move changed the nights or the booking")
	}
	// Another room type: 400.
	if status, _ := post("901"); status != http.StatusBadRequest {
		t.Errorf("other room type: %d, want 400", status)
	}
	// A free unit: every night and the booking move.
	if status, body := post("103"); status != http.StatusOK {
		t.Fatalf("free room: %d %v", status, body)
	}
	if onUnit("103") != 3 || count(t, e, `SELECT count(*) FROM stay_bookings b JOIN stay_units u ON u.id = b.unit_id WHERE b.id = $1 AND u.label = '103'`, mover) != 1 {
		t.Error("the move did not reach every night and the booking")
	}
	// An inactive unit is refused.
	seed(t, e, `UPDATE stay_units SET active = false WHERE label = '101'`)
	if status, _ := post("101"); status != http.StatusBadRequest {
		t.Errorf("inactive unit: %d, want 400", status)
	}
}

// The list, detail, note, CSV and cancel statements run against real tables.
func TestBookingsAdminPG(t *testing.T) {
	e := openPG(t)
	pgFixture(t, e, 2)
	a := seedBookingNights(t, e, "ADMIN001", "confirmed", "101", "Ito 50%", "2027-03-14", "2027-03-16")
	seedBookingNights(t, e, "ADMIN002", "confirmed", "102", "Mara", "2027-03-20", "2027-03-22")
	seedBookingNights(t, e, "ADMIN003", "held", "101", "Webguest", "2027-04-01", "2027-04-02")
	seed(t, e, `UPDATE stay_bookings SET source = 'manual' WHERE code = 'ADMIN002'`)

	_, body := adminGet(t, "/admin/bookings", asEditor, nil)
	if rows := body["rows"].([]any); len(rows) != 2 || rows[0].(map[string]any)["code"] != "ADMIN002" || rows[0].(map[string]any)["unit_label"] != "102" {
		t.Errorf("list (newest first, no held): %v", body["rows"])
	}
	_, body = adminGet(t, "/admin/bookings", asEditor, map[string][]string{"status": {"held"}})
	if len(body["rows"].([]any)) != 1 {
		t.Errorf("held on request: %v", body["rows"])
	}
	_, body = adminGet(t, "/admin/bookings", asEditor, map[string][]string{"q": {"50%"}})
	if rows := body["rows"].([]any); len(rows) != 1 || rows[0].(map[string]any)["code"] != "ADMIN001" {
		t.Errorf("a literal %% search: %v", body["rows"])
	}
	_, body = adminGet(t, "/admin/bookings", asEditor, map[string][]string{"q": {"%"}, "source": {"manual"}})
	if len(body["rows"].([]any)) != 0 {
		t.Errorf("source filter with a lone %%: %v", body["rows"])
	}
	_, body = adminGet(t, "/admin/bookings", asEditor, map[string][]string{"from": {"2027-03-15"}})
	if len(body["rows"].([]any)) != 1 {
		t.Errorf("from filter: %v", body["rows"])
	}

	path := map[string]string{"id": fmt.Sprint(a)}
	if status, _ := adminPost(t, "/admin/bookings/{id}/notes", path, asEditor, `{"body":"Late arrival"}`); status != http.StatusOK {
		t.Fatalf("note: %d", status)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_notes WHERE booking_id = $1 AND author_id = 'u-editor'`, a); n != 1 {
		t.Error("note not stored with the author")
	}
	if status, _ := adminPost(t, "/admin/bookings/{id}/notes", map[string]string{"id": "99999"}, asEditor, `{"body":"x"}`); status != http.StatusNotFound {
		t.Errorf("note on unknown booking: %d", status)
	}
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/bookings/{id}", PathValues: path, User: asOwner})
	for _, want := range []string{`"guest_email":"guest@example.test"`, `"Late arrival"`, `"can_refund":true`, `"label":"101"`, `"nights":2`} {
		if res.Status != 200 || !strings.Contains(res.Body, want) {
			t.Errorf("detail lacks %s: %d %s", want, res.Status, res.Body)
		}
	}
	for _, leak := range []string{`"secret"`, `"pay_code"`, "session_id"} {
		if strings.Contains(res.Body, leak) {
			t.Errorf("detail holds %s", leak)
		}
	}

	csv, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/exports/bookings.csv", User: asOwner})
	if csv.Status != 200 || !strings.HasPrefix(csv.Body, "\xEF\xBB\xBFcode,") || !strings.Contains(csv.Body, "ADMIN001,confirmed,Ito 50%,guest@example.test,,101 Casa Albero double,2027-03-14,2027-03-16,2,2,0,EUR,200.00,0.00,6.00,direct,") {
		t.Errorf("csv: %d %q", csv.Status, csv.Body)
	}
	if strings.Contains(csv.Body, "ADMIN003") {
		t.Error("the csv holds an abandoned hold")
	}

	// Cancel without refund frees the nights and queues the guest's mail.
	if status, body := adminPost(t, "/admin/bookings/{id}/refund", path, asOwner, `{"refund":false}`); status != http.StatusOK {
		t.Fatalf("cancel: %d %v", status, body)
	}
	if count(t, e, `SELECT count(*) FROM stay_bookings WHERE id = $1 AND status = 'cancelled' AND refunded_cents = 0`, a) != 1 ||
		count(t, e, `SELECT count(*) FROM stay_nights WHERE booking_id = $1`, a) != 0 ||
		count(t, e, `SELECT count(*) FROM stay_mail_queue WHERE kind = $1 AND ref_id = $2`, mailCancel, a) != 1 {
		t.Error("cancel without refund did not cancel, free the nights and queue the mail")
	}
	if status, _ := adminPost(t, "/admin/bookings/{id}/refund", path, asOwner, `{"refund":false}`); status != http.StatusConflict {
		t.Errorf("second cancel: %d, want 409", status)
	}
}

// detailLinkHost answers the detail query and the signing inputs of booking 7.
func detailLinkHost(t *testing.T, settings, cell, secretStatus string) *fakeHost {
	h := newFakeHost(t)
	h.settings = settings
	h.entities = func(string, map[string]any) (string, error) { return `{"url":"https://hotel.example/book"}`, nil }
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM stay_meta"):
			return `"` + testKeyHex + `"`, nil
		case strings.Contains(c.sql, "jsonb_object_agg(id::text"):
			return `{"7":{"secret":"` + deskSecret1 + `","site_origin":"","status":"` + secretStatus + `","check_out":"2027-03-16"}}`, nil
		}
		return cell, nil
	}
	return h
}

func getDetail(t *testing.T) string {
	t.Helper()
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/bookings/{id}", PathValues: map[string]string{"id": "7"}, User: asEditor})
	if res.Status != http.StatusOK {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	return res.Body
}

func TestBookingDetailCheckinURL(t *testing.T) {
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2027, 3, 14, 8, 0, 0, 0, time.UTC) }
	want := `"checkin_url":"https://hotel.example/check-in?t=` + signCode(testKeyBytes(), kindCheckin, deskSecret1) + `"`
	preset := `{"checkin_preset":"basic"}`
	detailLinkHost(t, preset, detailCell, "confirmed")
	if body := getDetail(t); !strings.Contains(body, want) {
		t.Errorf("confirmed: no %s in %s", want, body)
	}
	detailLinkHost(t, preset, strings.Replace(detailCell, `"status":"confirmed"`, `"status":"cancelled"`, 1), "cancelled")
	if body := getDetail(t); strings.Contains(body, "checkin_url") {
		t.Errorf("cancelled: %s", body)
	}
	detailLinkHost(t, preset, strings.Replace(detailCell, `"source":"direct"`, `"source":"ical"`, 1), "confirmed")
	if body := getDetail(t); strings.Contains(body, "checkin_url") {
		t.Errorf("imported: %s", body)
	}
	h := detailLinkHost(t, `{}`, detailCell, "confirmed")
	if body := getDetail(t); strings.Contains(body, "checkin_url") {
		t.Errorf("preset off: %s", body)
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "jsonb_object_agg(id::text") {
			t.Error("preset off read the booking secret")
		}
	}
	// Fail open: the secrets lookup fails and the detail is still served.
	h = detailLinkHost(t, preset, detailCell, "confirmed")
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "jsonb_object_agg(id::text") {
			return "", errors.New("db down")
		}
		return inner(c)
	}
	if body := getDetail(t); strings.Contains(body, "checkin_url") || !strings.Contains(body, `"code":"ABCD1234"`) {
		t.Errorf("lookup error: %s", body)
	}
}

func TestBookingDetailNoSecretInJSON(t *testing.T) {
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2027, 3, 14, 8, 0, 0, 0, time.UTC) }
	detailLinkHost(t, `{"checkin_preset":"basic"}`, detailCell, "confirmed")
	body := getDetail(t)
	// The finished link carries its booking's secret by design (a link token
	// is the secret and its signature); nothing else may.
	bare := checkinURLValue.ReplaceAllString(body, "")
	for _, secret := range []string{deskSecret1, testKeyHex, "BOOKINGSECRETVALUE", `"secret"`} {
		if strings.Contains(bare, secret) {
			t.Errorf("the detail holds %q", secret)
		}
	}
	if !strings.Contains(body, "checkin_url") {
		t.Errorf("no link: %s", body)
	}
}
