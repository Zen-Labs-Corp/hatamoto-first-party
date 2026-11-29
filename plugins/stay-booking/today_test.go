package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// Hand-worked fixture for the Today figures:
//
//	occupancy: 3 of 4 units -> 75; 7 of 9 -> 77.78 -> 78 (half up); 1 of 8 -> 12.5 -> 13; 0 active -> 0.
//	in house: an arrived booking inside its stay, or a confirmed booking that
//	started before today and was never marked arrived; a booking that arrives
//	today and is not marked yet is "arriving", not in house.
func TestTodayOccupancyPct(t *testing.T) {
	for _, c := range []struct{ occ, active, want int }{{3, 4, 75}, {7, 9, 78}, {1, 8, 13}, {0, 5, 0}, {5, 0, 0}, {4, 4, 100}} {
		if got := occupancyPct(c.occ, c.active); got != c.want {
			t.Errorf("occupancyPct(%d, %d) = %d, want %d", c.occ, c.active, got, c.want)
		}
	}
}

func TestTodayCheckinState(t *testing.T) {
	for _, c := range []struct {
		started, done bool
		want          string
	}{{false, false, "not_started"}, {true, false, "half_done"}, {true, true, "done"}, {false, true, "done"}} {
		if got := checkinState(c.started, c.done); got != c.want {
			t.Errorf("checkinState(%v, %v) = %q, want %q", c.started, c.done, got, c.want)
		}
	}
}

func TestTodayClashText(t *testing.T) {
	for _, c := range []struct {
		in   clashRow
		want string
	}{
		{clashRow{Room: "Balcony", Channel: "Booking.com", First: "2027-03-14", End: "2027-03-16", Other: "Ito (direct)"},
			"Balcony: Booking.com 14-16 Mar overlaps Ito (direct)"},
		{clashRow{Room: "Loft", Channel: "Airbnb", First: "2027-02-27", End: "2027-03-02"},
			"Loft: Airbnb 27 Feb-2 Mar overlaps another booking"},
	} {
		if got := clashText(c.in); got != c.want {
			t.Errorf("clashText = %q, want %q", got, c.want)
		}
	}
}

const todayCell = `{"occupied":3,"active":4,
 "arrivals":[{"id":7,"code":"ABCD1234","guest":"Ito","room":"201 Balcony","arrival_time":"15:00","check_in":"2027-03-13","check_out":"2027-03-15","nights":2,"source":"direct","status":"arrived","currency":"EUR","balance_cents":600,"channel":""},
  {"id":0,"code":"","guest":"","room":"Balcony","arrival_time":"","check_in":"2027-03-13","check_out":"2027-03-14","nights":1,"source":"ical","status":"confirmed","currency":"","balance_cents":0,"channel":"booking"}],
 "departures":[{"id":8,"code":"WXYZ5678","guest":"Mara","room":"202 Loft","check_in":"2027-03-11","check_out":"2027-03-13","nights":2,"source":"manual","status":"confirmed","currency":"EUR","balance_cents":0,"channel":""}],
 "staying":[{"id":9,"code":"QRST9012","guest":"Noor","room":"203 Loft","check_in":"2027-03-12","check_out":"2027-03-16","nights":4,"source":"direct","status":"arrived","currency":"EUR","balance_cents":0,"channel":""}]}`

const clashCell = `[{"room":"Balcony","channel":"booking","first":"2027-03-14","end":"2027-03-16","other":"Ito","other_source":"direct"}]`

func todayHost(t *testing.T, settings string) *fakeHost {
	h := newFakeHost(t)
	h.settings = settings
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "'occupied'"):
			return todayCell, nil
		case strings.Contains(c.sql, "FROM stay_ical_clashes"):
			return clashCell, nil
		case strings.Contains(c.sql, "FROM stay_checkin WHERE booking_id"):
			return `[{"id":7,"status":"partial"}]`, nil
		}
		return "null", nil
	}
	return h
}

func TestTodayReply(t *testing.T) {
	// 2027-03-12T23:30Z is already the 13th in Madrid (UTC+1 until the 28th).
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2027, 3, 12, 23, 30, 0, 0, time.UTC) }

	h := todayHost(t, `{"timezone":"Europe/Madrid"}`)
	status, body := adminGet(t, "/admin/today", asEditor, nil)
	if status != http.StatusOK || body["date"] != "2027-03-13" {
		t.Fatalf("%d date=%v", status, body["date"])
	}
	if h.calls[0].args[0] != "2027-03-13" {
		t.Errorf("today arg = %v", h.calls[0].args)
	}
	if body["arriving"] != 2.0 || body["checked_in"] != 1.0 || body["leaving"] != 1.0 || body["in_house"] != 1.0 || body["occupancy_pct"] != 75.0 {
		t.Errorf("figures = %v", body)
	}
	arrivals := body["arrivals"].([]any)
	first, ical := arrivals[0].(map[string]any), arrivals[1].(map[string]any)
	if first["balance_cents"] != 600.0 || first["guest"] != "Ito" {
		t.Errorf("first arrival = %v", first)
	}
	if ical["channel"] != "Booking.com" || ical["guest"] != "" || ical["source"] != "ical" || ical["balance_cents"] != 0.0 {
		t.Errorf("imported arrival = %v", ical)
	}
	if first["checkin"] != "half_done" || ical["checkin"] != nil {
		t.Errorf("check-in state: booking %v, channel %v", first["checkin"], ical["checkin"])
	}
	clash := body["clashes"].([]any)[0].(map[string]any)
	if clash["text"] != "Balcony: Booking.com 14-16 Mar overlaps Ito (direct)" {
		t.Errorf("clash = %v", clash)
	}
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
		for _, bad := range []string{"guest_email", "guest_phone", "secret", "pay_code", "stripe"} {
			if strings.Contains(c.sql, bad) {
				t.Errorf("Today reads %q", bad)
			}
		}
	}
	if !strings.Contains(h.calls[0].sql, "expires_at > now()") || !strings.Contains(h.calls[0].sql, "stay_ical_events") {
		t.Error("occupancy must use the live-night rule and imported arrivals must be listed")
	}

	// Without a zone the same instant is still the 12th (UTC).
	h = todayHost(t, `{}`)
	if _, body := adminGet(t, "/admin/today", asOwner, nil); body["date"] != "2027-03-12" {
		t.Errorf("UTC date = %v", body["date"])
	}
	if status, _ := adminGet(t, "/admin/today", nil, nil); status != http.StatusForbidden {
		t.Errorf("no user: %d", status)
	}
}

func TestTodayMarkArrivedDeparted(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	status, body := adminPost(t, "/admin/bookings/{id}/arrived", map[string]string{"id": "7"}, asEditor, "")
	if status != http.StatusOK || body["status"] != "arrived" {
		t.Fatalf("arrived: %d %v", status, body)
	}
	c := h.calls[0]
	if !strings.Contains(c.sql, "status = 'confirmed'") || !strings.Contains(c.sql, "check_in <= $2::date") || c.args[0] != int64(7) || c.args[1] != "2027-01-01" {
		t.Errorf("arrived SQL/args = %.120q %v", c.sql, c.args)
	}
	status, body = adminPost(t, "/admin/bookings/{id}/departed", map[string]string{"id": "7"}, asOwner, "")
	if status != http.StatusOK || body["status"] != "departed" {
		t.Fatalf("departed: %d %v", status, body)
	}
	if last := h.calls[len(h.calls)-1]; !strings.Contains(last.sql, "status IN ('arrived', 'confirmed')") {
		t.Errorf("departed SQL = %.120q", last.sql)
	}
	for _, p := range []string{"/admin/bookings/{id}/arrived", "/admin/bookings/{id}/departed"} {
		if status, _ := adminPost(t, p, map[string]string{"id": "7"}, nil, ""); status != http.StatusForbidden {
			t.Errorf("%s without a user: %d", p, status)
		}
		for _, id := range []string{"x", "0", "-3", ""} {
			if status, _ := adminPost(t, p, map[string]string{"id": id}, asEditor, ""); status != http.StatusNotFound {
				t.Errorf("%s id %q: %d, want 404", p, id, status)
			}
		}
	}
}

// The host reports no row changed: an already arrived booking is fine, any
// other state is a conflict and an unknown id is not found.
func TestTodayMarkNoRowChanged(t *testing.T) {
	var current string
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return current, nil }
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBExec && out != nil {
			return jsonInto(`{"rows_affected":0}`, out)
		}
		return inner(fn, args, out)
	}
	for _, c := range []struct {
		route, state string
		want         int
	}{
		{"arrived", `"arrived"`, 200},
		{"arrived", `"cancelled"`, 409},
		{"arrived", `"held"`, 409},
		{"arrived", `null`, 404},
		{"departed", `"departed"`, 200},
		{"departed", `"cancelled"`, 409},
	} {
		current = c.state
		if status, _ := adminPost(t, "/admin/bookings/{id}/"+c.route, map[string]string{"id": "7"}, asEditor, ""); status != c.want {
			t.Errorf("%s of a %s booking: %d, want %d", c.route, c.state, status, c.want)
		}
	}
}

// seedBookingNights inserts a booking on the unit labelled label with its
// nights, and returns the booking id. Real-Postgres tests only.
func seedBookingNights(t *testing.T, e *pgEnvT, code, status, label, guest, in, out string) int64 {
	t.Helper()
	seed(t, e, `WITH u AS (SELECT id, room_type_id FROM stay_units WHERE label = $4),
b AS (INSERT INTO stay_bookings (code, secret, pay_code, source, status, room_type_id, unit_id, check_in, check_out, adults,
    guest_name, guest_email, balance_cents, currency, total_cents, quote)
  SELECT $1, md5($1), $1 || '-pay-code', 'direct', $2, u.room_type_id, u.id, $5::date, $6::date, 2, $3, 'guest@example.test', 600, 'EUR', 20000, '{}' FROM u
  RETURNING id, unit_id)
INSERT INTO stay_nights (unit_id, night, booking_id)
SELECT b.unit_id, d::date, b.id FROM b, generate_series($5::date, $6::date - 1, interval '1 day') d`, code, status, guest, label, in, out)
	return count(t, e, `SELECT id FROM stay_bookings WHERE code = $1`, code)
}

func TestTodayPG(t *testing.T) {
	e := openPG(t)
	rt, _ := pgFixture(t, e, 3) // units 101, 102, 103
	// now() in the plugin is 2027-01-01: arrivals today are on the 1st.
	arriving := seedBookingNights(t, e, "ARRIVE01", "confirmed", "101", "Ito", "2027-01-01", "2027-01-03")
	seedBookingNights(t, e, "LEAVE001", "confirmed", "102", "Mara", "2026-12-30", "2027-01-01")
	seedBookingNights(t, e, "STAYING1", "arrived", "103", "Noor", "2026-12-31", "2027-01-04")
	seedBookingNights(t, e, "OLDGONE1", "cancelled", "102", "Zed", "2027-01-01", "2027-01-02")
	seed(t, e, `DELETE FROM stay_nights WHERE booking_id = (SELECT id FROM stay_bookings WHERE code = 'OLDGONE1')`) // a cancelled booking holds no nights
	// A channel reservation arriving today (a unit is not needed for the list) and a clash.
	seed(t, e, `INSERT INTO stay_ical_feeds (room_type_id, channel, url, url_host, url_tail) VALUES ($1, 'booking', 'https://admin.booking.com/x.ics', 'admin.booking.com', '.ics')`, rt)
	seed(t, e, `INSERT INTO stay_ical_events (feed_id, uid, check_in, check_out) SELECT id, 'u1', '2027-01-01', '2027-01-03' FROM stay_ical_feeds`)
	seed(t, e, `INSERT INTO stay_ical_clashes (event_id, night) SELECT id, d::date FROM stay_ical_events, generate_series('2027-01-01'::date, '2027-01-02', interval '1 day') d`)

	status, body := adminGet(t, "/admin/today", asEditor, nil)
	if status != http.StatusOK {
		t.Fatalf("today: %d %v", status, body)
	}
	if body["date"] != "2027-01-01" || body["arriving"] != 2.0 || body["leaving"] != 1.0 || body["in_house"] != 1.0 || body["checked_in"] != 0.0 {
		t.Errorf("figures = %v", body)
	}
	// Live nights tonight: units 101 (arriving) and 103 (staying) of 3 -> 67.
	if body["occupancy_pct"] != 67.0 {
		t.Errorf("occupancy = %v", body["occupancy_pct"])
	}
	cl := body["clashes"].([]any)
	// One clash row per overlapped booking: Ito (101) and Noor (103).
	if len(cl) != 2 || !strings.Contains(cl[0].(map[string]any)["text"].(string), "Booking.com 1-3 Jan overlaps Ito (direct)") {
		t.Errorf("clashes = %v", cl)
	}

	// confirmed -> arrived -> departed; repeats are fine.
	path := map[string]string{"id": fmt.Sprint(arriving)}
	for _, step := range []string{"arrived", "arrived", "departed", "departed"} {
		if status, body := adminPost(t, "/admin/bookings/{id}/"+step, path, asEditor, ""); status != http.StatusOK {
			t.Fatalf("%s: %d %v", step, status, body)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM stay_bookings WHERE id = $1 AND status = 'departed'`, arriving); n != 1 {
		t.Error("booking is not departed")
	}
	if status, _ := adminPost(t, "/admin/bookings/{id}/arrived", path, asEditor, ""); status != http.StatusConflict {
		t.Errorf("arrived after departed: %d, want 409", status)
	}
	// A booking that starts in the future cannot be marked arrived.
	future := seedBookingNights(t, e, "FUTURE01", "confirmed", "102", "Ola", "2027-02-01", "2027-02-03")
	if status, _ := adminPost(t, "/admin/bookings/{id}/arrived", map[string]string{"id": fmt.Sprint(future)}, asEditor, ""); status != http.StatusConflict {
		t.Errorf("future arrival: %d, want 409", status)
	}
	if status, _ := adminPost(t, "/admin/bookings/{id}/arrived", map[string]string{"id": "999999"}, asEditor, ""); status != http.StatusNotFound {
		t.Errorf("unknown booking: %d, want 404", status)
	}
}

// An in-house guest's capped extra keeps counting against its cap.
func TestExtrasCapCountsArrivedPG(t *testing.T) {
	e := openPG(t)
	pgFixture(t, e, 1)
	seed(t, e, `INSERT INTO stay_extras (code, name, price_cents, unit, cap_per_night) VALUES ('crib', 'Crib', 1000, 'night', 1)`)
	id := seedBookingNights(t, e, "CRIB0001", "confirmed", "101", "Ito", "2027-01-01", "2027-01-03")
	seed(t, e, `INSERT INTO stay_booking_extras (booking_id, extra_id, qty, unit_cents, total_cents) SELECT $1, id, 1, 1000, 2000 FROM stay_extras`, id)
	left := func() int {
		got, err := listExtras(stayQuery{CheckIn: "2027-01-01", CheckOut: "2027-01-03", Adults: 2})
		if err != nil || len(got) != 1 {
			t.Fatalf("listExtras = %v, %v", got, err)
		}
		return got[0].Left
	}
	for _, status := range []string{"confirmed", "arrived"} {
		seed(t, e, `UPDATE stay_bookings SET status = $2 WHERE id = $1`, id, status)
		if n := left(); n != 0 {
			t.Errorf("%s: left = %d, want 0 (the crib is taken)", status, n)
		}
	}
	seed(t, e, `UPDATE stay_bookings SET status = 'departed' WHERE id = $1`, id)
	if n := left(); n != 1 {
		t.Errorf("departed: left = %d, want 1", n)
	}
}

// The extras cap statements keep counting arrived bookings.
func TestExtrasCapStatusesIncludeArrived(t *testing.T) {
	for name, sql := range map[string]string{"listExtrasSQL": listExtrasSQL, "overCapCTE": overCapCTE} {
		if !strings.Contains(sql, "'held', 'confirmed', 'arrived'") {
			t.Errorf("%s does not count arrived bookings", name)
		}
	}
}
