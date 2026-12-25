package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"hatamoto.dev/sdk"
)

func pgPhoneBody(rt string, plan int64, in, out, payment, extra string) string {
	return fmt.Sprintf(`{"check_in":%q,"check_out":%q,"adults":2,"room_type_id":%q,"rate_plan_id":%d,"guest_name":"Ito Sato","email":"ito@example.test",
"payment":%q%s}`, in, out, rt, plan, payment, extra)
}

// Fifty staff bookings of the same dates for one unit: one wins, the rest are
// told it is taken, and nothing half-made is left.
func TestPhonePGRace(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 1)
	body := pgPhoneBody(rt, plan, "2027-03-14", "2027-03-16", "paid_desk", "")
	const n = 50
	statuses := make([]int, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res, err := serve(sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/admin/bookings", User: asEditor, Body: body})
			if err != nil {
				t.Error(err)
				return
			}
			statuses[i] = res.Status
		}()
	}
	close(start)
	wg.Wait()
	ok, taken := 0, 0
	for _, s := range statuses {
		switch s {
		case http.StatusOK:
			ok++
		case http.StatusConflict:
			taken++
		default:
			t.Errorf("unexpected status %d", s)
		}
	}
	if ok != 1 || taken != n-1 {
		t.Fatalf("%d booked, %d taken; want 1 and %d", ok, taken, n-1)
	}
	if c := count(t, e, `SELECT count(*) FROM stay_bookings`); c != 1 {
		t.Errorf("%d booking rows, want 1 (a lost hold creates nothing)", c)
	}
	if c := count(t, e, `SELECT count(*) FROM stay_bookings WHERE status = 'confirmed' AND source = 'manual'`); c != 1 {
		t.Error("the booking is not confirmed with source manual")
	}
	if c := count(t, e, `SELECT count(*) FROM stay_nights WHERE booking_id IS NOT NULL`); c != 2 {
		t.Errorf("%d nights, want 2", c)
	}
	if c := count(t, e, `SELECT count(*) FROM stay_nights`); c != 2 {
		t.Errorf("%d night rows, want 2 (no stray hold nights)", c)
	}
	if c := count(t, e, `SELECT count(*) FROM stay_holds`); c != 0 {
		t.Errorf("%d holds left", c)
	}
	if c := count(t, e, `SELECT count(*) FROM stay_mail_queue WHERE kind = $1`, mailConfirm); c != 1 {
		t.Errorf("%d confirmation mails, want 1", c)
	}
}

func TestPhonePGPaymentAndUnitChoice(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 3) // units 101, 102, 103
	book := func(in, out, payment, extra string) (int, map[string]any) {
		return adminPost(t, "/admin/bookings", nil, asEditor, pgPhoneBody(rt, plan, in, out, payment, extra))
	}
	if status, body := book("2027-04-01", "2027-04-03", "paid_desk", ""); status != 200 {
		t.Fatalf("paid_desk: %d %v", status, body)
	}
	if c := count(t, e, `SELECT count(*) FROM stay_bookings WHERE paid_cents = total_cents AND total_cents = 20000 AND balance_cents = 0`); c != 1 {
		t.Error("paid_desk: paid_cents must equal total_cents")
	}
	if status, body := book("2027-04-10", "2027-04-12", "pay_at_hotel", ""); status != 200 {
		t.Fatalf("pay_at_hotel: %d %v", status, body)
	}
	if c := count(t, e, `SELECT count(*) FROM stay_bookings WHERE check_in = '2027-04-10' AND paid_cents = 0 AND balance_cents = total_cents AND total_cents = 20000 AND pay_mode = 'pay_at_hotel'`); c != 1 {
		t.Error("pay_at_hotel: nothing paid, the balance is the total")
	}

	// A chosen unit is applied by a move after the confirmation.
	id103 := count(t, e, `SELECT id FROM stay_units WHERE label = '103'`)
	status, body := book("2027-05-01", "2027-05-03", "paid_desk", fmt.Sprintf(`,"unit_id":%d,"note":"Quiet room"`, id103))
	if status != 200 || body["unit_id"] != float64(id103) || body["moved"] != nil {
		t.Fatalf("unit choice: %d %v", status, body)
	}
	if c := count(t, e, `SELECT count(*) FROM stay_nights n JOIN stay_units u ON u.id = n.unit_id WHERE u.label = '103' AND n.night >= '2027-05-01' AND n.night < '2027-05-03'`); c != 2 {
		t.Errorf("%d nights on 103, want 2", c)
	}
	if c := count(t, e, `SELECT count(*) FROM stay_notes WHERE body = 'Quiet room' AND author_id = 'u-editor'`); c != 1 {
		t.Error("the note was not stored")
	}
	// The chosen unit is taken on those nights: the booking stays on the held one and says so.
	status, body = book("2027-05-01", "2027-05-03", "paid_desk", fmt.Sprintf(`,"unit_id":%d`, id103))
	if status != 200 || body["moved"] != false || body["unit"] != "101" {
		t.Errorf("failed move: %d %v", status, body)
	}
}

func TestPhonePGBlocks(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 2)
	if status, body := adminPost(t, "/admin/bookings", nil, asEditor, pgPhoneBody(rt, plan, "2027-06-10", "2027-06-12", "paid_desk", "")); status != 200 {
		t.Fatalf("booking: %d %v", status, body)
	}
	seed(t, e, `INSERT INTO stay_ical_feeds (room_type_id, channel, url, url_host, url_tail) VALUES ($1, 'booking', 'https://admin.booking.com/x.ics', 'admin.booking.com', '.ics')`, rt)
	seed(t, e, `INSERT INTO stay_ical_events (feed_id, uid, check_in, check_out) SELECT id, 'u1', '2027-06-20', '2027-06-22' FROM stay_ical_feeds`)
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, ical_event_id, source, expires_at)
SELECT u.id, d::date, ev.id, 'ical', 'infinity' FROM (SELECT id FROM stay_units ORDER BY id LIMIT 1) u, stay_ical_events ev, generate_series('2027-06-20'::date, '2027-06-21', interval '1 day') d`)
	block := func(body string) (int, map[string]any) { return adminPost(t, "/admin/blocks", nil, asEditor, body) }

	// A booking is in the way: refused with who and where, nothing written.
	status, body := block(`{"scope":"hotel","first_night":"2027-06-11","last_night":"2027-06-13"}`)
	if msg, _ := body["error"].(string); status != http.StatusConflict || !strings.Contains(msg, "Ito Sato, 101: 11 Jun") {
		t.Fatalf("overlap: %d %v", status, body)
	}
	if c := count(t, e, `SELECT count(*) FROM stay_closed_dates`); c != 0 {
		t.Error("a refused block was written")
	}
	// An imported night does not refuse a block.
	if status, body := block(`{"scope":"room_type","room_type_id":"` + rt + `","first_night":"2027-06-20","last_night":"2027-06-21","note":"Pipes"}`); status != 200 {
		t.Fatalf("over an imported night: %d %v", status, body)
	}
	// Whole hotel on free dates: both ids NULL; then a quote on them is closed.
	status, body = block(`{"scope":"hotel","first_night":"2027-07-01","last_night":"2027-07-05","note":"Closed for works"}`)
	if status != 200 {
		t.Fatalf("hotel block: %d %v", status, body)
	}
	if c := count(t, e, `SELECT count(*) FROM stay_closed_dates WHERE unit_id IS NULL AND room_type_id IS NULL AND note = 'Closed for works'`); c != 1 {
		t.Error("hotel scope must write both ids NULL and the note")
	}
	_, q := adminPost(t, "/admin/bookings", nil, asEditor, pgPhoneBody(rt, plan, "2027-07-02", "2027-07-04", "paid_desk", `,"quote_only":true`))
	if q["available"] != false {
		t.Errorf("quote over a block: %v", q)
	}
	// Unit scope.
	uid := count(t, e, `SELECT id FROM stay_units WHERE label = '102'`)
	if status, body := block(fmt.Sprintf(`{"scope":"unit","unit_id":%d,"first_night":"2027-08-01","last_night":"2027-08-01"}`, uid)); status != 200 {
		t.Fatalf("unit block: %d %v", status, body)
	}
	if status, _ := block(`{"scope":"unit","unit_id":999999,"first_night":"2027-08-01","last_night":"2027-08-01"}`); status != http.StatusNotFound {
		t.Errorf("unknown unit: %d", status)
	}
	// Delete.
	id := count(t, e, `SELECT id FROM stay_closed_dates WHERE note = 'Closed for works'`)
	if status, _ := adminPost(t, "/admin/blocks/{id}/delete", map[string]string{"id": fmt.Sprint(id)}, asEditor, ""); status != 200 {
		t.Errorf("delete: %d", status)
	}
	if status, _ := adminPost(t, "/admin/blocks/{id}/delete", map[string]string{"id": fmt.Sprint(id)}, asEditor, ""); status != http.StatusNotFound {
		t.Errorf("delete twice: %d, want 404", status)
	}
	_, q = adminPost(t, "/admin/bookings", nil, asEditor, pgPhoneBody(rt, plan, "2027-07-02", "2027-07-04", "paid_desk", `,"quote_only":true`))
	if q["available"] != true {
		t.Errorf("quote after the block is gone: %v", q)
	}
}

// A home whose arrivals are Fridays and Mondays: a Wednesday phone booking
// needs the override, and the overlap check still stands.
func TestPhonePGOverride(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 1)
	seed(t, e, `UPDATE stay_room_types SET stay_kind = 'entire_place' WHERE id = $1`, rt)
	seed(t, e, `INSERT INTO stay_restrictions (first_night, last_night, arrival_days) VALUES ('2027-03-01', '2027-03-31', 17)`)
	body := func(extra string) string {
		return pgPhoneBody(rt, plan, "2027-03-10", "2027-03-13", "paid_desk", extra)
	} // a Wednesday
	status, out := adminPost(t, "/admin/bookings", nil, asEditor, body(""))
	if status != http.StatusConflict || out["overridable"] != true {
		t.Fatalf("without override: %d %v", status, out)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_bookings`); n != 0 {
		t.Fatalf("%d bookings after a refusal", n)
	}
	status, out = adminPost(t, "/admin/bookings", nil, asEditor, body(`,"override":true`))
	if status != http.StatusOK || !strings.Contains(fmt.Sprint(out["warning"]), "takes arrivals on Monday and Friday") {
		t.Fatalf("with override: %d %v", status, out)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_bookings WHERE status = 'confirmed'`); n != 1 {
		t.Errorf("%d confirmed bookings", n)
	}
	// Overlapping nights are never overridable.
	status, out = adminPost(t, "/admin/bookings", nil, asEditor, pgPhoneBody(rt, plan, "2027-03-12", "2027-03-15", "paid_desk", `,"override":true`))
	if status != http.StatusConflict || out["overridable"] == true {
		t.Errorf("overlap: %d %v", status, out)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_nights`); n != 3 {
		t.Errorf("%d night rows, want 3", n)
	}
}
