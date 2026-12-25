package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestCalendarUnitsPerPage(t *testing.T) {
	for _, c := range []struct{ days, want int }{{14, 60}, {1, 60}, {16, 60}, {17, 58}, {31, 32}, {62, 16}} {
		if got := unitsPerPage(c.days); got != c.want {
			t.Errorf("unitsPerPage(%d) = %d, want %d", c.days, got, c.want)
		}
	}
	if got := unitsPerPage(5000); got != 1 {
		t.Errorf("unitsPerPage(5000) = %d, want 1", got)
	}
}

func TestCalendarValidation(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"units":[],"next_unit":0}`, nil }
	for name, q := range map[string]map[string][]string{
		"63 days":    {"days": {"63"}},
		"0 days":     {"days": {"0"}},
		"text days":  {"days": {"x"}},
		"bad from":   {"from": {"14-03-2027"}},
		"year":       {"from": {"1999-01-01"}},
		"bad cursor": {"unit_after": {"-1"}},
		"text after": {"unit_after": {"abc"}},
	} {
		if status, _ := adminGet(t, "/admin/calendar", asEditor, q); status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, status)
		}
	}
	if len(h.calls) != 0 {
		t.Error("a bad request reached the database")
	}
	if status, _ := adminGet(t, "/admin/calendar", nil, nil); status != http.StatusForbidden {
		t.Errorf("no user: %d", status)
	}
	// Defaults: 14 days from the hotel's today, 60 units a page.
	status, body := adminGet(t, "/admin/calendar", asEditor, nil)
	if status != http.StatusOK || body["from"] != "2027-01-01" || body["days"] != 14.0 || body["next_unit"] != 0.0 {
		t.Fatalf("%d %v", status, body)
	}
	if a := h.calls[0].args; a[0] != "2027-01-01" || a[1] != 14 || a[2] != int64(0) || a[3] != 60 {
		t.Errorf("args = %v", a)
	}
}

func TestCalendarPaging(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"units":[{"id":4,"label":"104","room_type":"Double","bars":[]}],"next_unit":4}`, nil
	}
	_, body := adminGet(t, "/admin/calendar", asOwner, map[string][]string{"days": {"62"}, "from": {"2027-03-01"}, "unit_after": {"3"}})
	if a := h.calls[0].args; a[1] != 62 || a[2] != int64(3) || a[3] != 16 {
		t.Errorf("args = %v: 62 days is 16 units a page after unit 3", a)
	}
	if body["next_unit"] != 4.0 {
		t.Errorf("next_unit = %v", body["next_unit"])
	}
	sql := h.calls[0].sql
	for _, want := range []string{"expires_at > now()", "COALESCE(n.booking_id, n.hold_id, n.ical_event_id)", "stay_ical_clashes", "stay_closed_dates"} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL lacks %q", want)
		}
	}
	for _, bad := range []string{"guest_email", "guest_phone", "secret", "pay_code", "session_id", "ical_token", "url"} {
		for _, w := range strings.Fields(strings.NewReplacer("(", " ", ")", " ", ",", " ", ".", " ").Replace(sql)) {
			if w == bad {
				t.Errorf("the calendar selects %s", bad)
			}
		}
	}
	assertGuardWords(t, sql)
}

func TestCalendarBarsAsAnswered(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"units":[{"id":1,"label":"201","room_type":"Balcony","bars":[
{"first":"2027-03-14","end":"2027-03-17","source":"direct","label":"Sato","booking_id":7,"clash":true,"held":false},
{"first":"2027-03-14","end":"2027-03-16","source":"ical","label":"booking","clash":true,"held":false},
{"first":"2027-03-18","end":"2027-03-21","source":"block","label":"Pipes","block_id":3,"clash":false,"held":false}]},
{"id":2,"label":"202","room_type":"Balcony"}],"next_unit":0}`, nil
	}
	_, body := adminGet(t, "/admin/calendar", asEditor, map[string][]string{"from": {"2027-03-14"}})
	units := body["units"].([]any)
	bars := units[0].(map[string]any)["bars"].([]any)
	direct, ical, block := bars[0].(map[string]any), bars[1].(map[string]any), bars[2].(map[string]any)
	if direct["booking_id"] != 7.0 || direct["clash"] != true || direct["label"] != "Sato" {
		t.Errorf("direct = %v", direct)
	}
	if ical["label"] != "Booking.com" || ical["clash"] != true || ical["booking_id"] != nil {
		t.Errorf("ical = %v", ical)
	}
	if block["block_id"] != 3.0 || block["label"] != "Pipes" || block["end"] != "2027-03-21" {
		t.Errorf("block = %v", block)
	}
	if empty := units[1].(map[string]any)["bars"].([]any); len(empty) != 0 {
		t.Errorf("a unit without bars must answer [] (got %v)", empty)
	}
}

func TestCalendarPG(t *testing.T) {
	e := openPG(t)
	rt, _ := pgFixture(t, e, 2) // units 101, 102 of rt-1
	seed(t, e, `INSERT INTO stay_room_types (id, slug, name, max_adults) VALUES ('rt-2', 'loft', 'Loft', 2)`)
	seed(t, e, `INSERT INTO stay_units (room_type_id, label) VALUES ('rt-2', '901')`)
	seedBookingNights(t, e, "CAL00001", "confirmed", "101", "Ito Sato", "2027-03-14", "2027-03-17")
	// Lapsed and live holds on 102.
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, hold_id, expires_at) SELECT id, '2027-03-25', 901, now() - interval '5 minutes' FROM stay_units WHERE label = '102'`)
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, hold_id, expires_at) SELECT id, '2027-03-27', 902, now() + interval '5 minutes' FROM stay_units WHERE label = '102'`)
	// A channel reservation 14-16 placed on 102 with an unplaced night.
	seed(t, e, `INSERT INTO stay_ical_feeds (room_type_id, channel, url, url_host, url_tail) VALUES ($1, 'booking', 'https://admin.booking.com/x.ics', 'admin.booking.com', '.ics')`, rt)
	seed(t, e, `INSERT INTO stay_ical_events (feed_id, uid, check_in, check_out) SELECT id, 'u1', '2027-03-14', '2027-03-16' FROM stay_ical_feeds`)
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, ical_event_id, source, expires_at)
SELECT u.id, d::date, ev.id, 'ical', 'infinity' FROM stay_units u, stay_ical_events ev, generate_series('2027-03-14'::date, '2027-03-15', interval '1 day') d WHERE u.label = '102'`)
	seed(t, e, `INSERT INTO stay_ical_clashes (event_id, night) SELECT id, '2027-03-15' FROM stay_ical_events`)
	// A block on 101 and a hotel-wide block.
	seed(t, e, `INSERT INTO stay_closed_dates (unit_id, first_night, last_night, note) SELECT id, '2027-03-18', '2027-03-20', 'Pipes' FROM stay_units WHERE label = '101'`)
	seed(t, e, `INSERT INTO stay_closed_dates (first_night, last_night, note) VALUES ('2027-04-02', '2027-04-03', '')`)

	find := func(units []any, label string) []any {
		for _, u := range units {
			if m := u.(map[string]any); m["label"] == label {
				return m["bars"].([]any)
			}
		}
		t.Fatalf("no unit %s in %v", label, units)
		return nil
	}
	_, body := adminGet(t, "/admin/calendar", asEditor, map[string][]string{"from": {"2027-03-12"}, "days": {"20"}})
	units := body["units"].([]any)
	if len(units) != 3 || body["next_unit"] != 0.0 {
		t.Fatalf("%d units, next %v", len(units), body["next_unit"])
	}
	b101 := find(units, "101")
	if len(b101) != 2 {
		t.Fatalf("101 bars = %v", b101)
	}
	booking, block := b101[0].(map[string]any), b101[1].(map[string]any)
	if booking["source"] != "direct" || booking["first"] != "2027-03-14" || booking["end"] != "2027-03-17" || booking["label"] != "Sato" ||
		booking["booking_id"] == nil || booking["clash"] != true {
		t.Errorf("booking bar = %v (the channel clash on the same type and nights flags it)", booking)
	}
	if block["source"] != "block" || block["first"] != "2027-03-18" || block["end"] != "2027-03-21" || block["label"] != "Pipes" || block["block_id"] == nil {
		t.Errorf("block bar = %v", block)
	}
	b102 := find(units, "102")
	if len(b102) != 2 {
		t.Fatalf("102 bars (the lapsed hold must not be drawn) = %v", b102)
	}
	ical, held := b102[0].(map[string]any), b102[1].(map[string]any)
	if ical["source"] != "ical" || ical["label"] != "Booking.com" || ical["first"] != "2027-03-14" || ical["end"] != "2027-03-16" || ical["clash"] != true {
		t.Errorf("ical bar = %v", ical)
	}
	if held["label"] != "held" || held["held"] != true || held["first"] != "2027-03-27" {
		t.Errorf("held bar = %v", held)
	}
	if b := find(units, "901"); len(b) != 0 {
		t.Errorf("901 has bars %v", b)
	}

	// The hotel-wide block shows on every unit.
	_, body = adminGet(t, "/admin/calendar", asEditor, map[string][]string{"from": {"2027-04-01"}, "days": {"7"}})
	for _, u := range body["units"].([]any) {
		bars := u.(map[string]any)["bars"].([]any)
		if len(bars) != 1 || bars[0].(map[string]any)["source"] != "block" || bars[0].(map[string]any)["label"] != "Closed" {
			t.Errorf("unit %v: bars = %v", u.(map[string]any)["label"], bars)
		}
	}

	// Bars are clipped to the window: booking 14-17 in a window of 15-17 (nights 15, 16, 17).
	_, body = adminGet(t, "/admin/calendar", asEditor, map[string][]string{"from": {"2027-03-15"}, "days": {"3"}})
	bars := find(body["units"].([]any), "101")
	if len(bars) != 1 || bars[0].(map[string]any)["first"] != "2027-03-15" || bars[0].(map[string]any)["end"] != "2027-03-17" {
		t.Errorf("clipped booking = %v", bars)
	}
	// ...and a block that starts before and ends after the window.
	_, body = adminGet(t, "/admin/calendar", asEditor, map[string][]string{"from": {"2027-03-19"}, "days": {"1"}})
	bars = find(body["units"].([]any), "101")
	if len(bars) != 1 || bars[0].(map[string]any)["first"] != "2027-03-19" || bars[0].(map[string]any)["end"] != "2027-03-20" {
		t.Errorf("clipped block = %v", bars)
	}

	// Paging by unit: 62 days is 16 a page; make 17 units and follow the cursor.
	for i := range 17 {
		seed(t, e, `INSERT INTO stay_units (room_type_id, label) VALUES ('rt-2', $1)`, fmt.Sprintf("L%02d", i))
	}
	_, body = adminGet(t, "/admin/calendar", asEditor, map[string][]string{"from": {"2027-03-01"}, "days": {"62"}})
	first := body["units"].([]any)
	next := body["next_unit"].(float64)
	if len(first) != 16 || next == 0 {
		t.Fatalf("page 1: %d units, next %v", len(first), next)
	}
	seen := map[any]bool{}
	for _, u := range first {
		seen[u.(map[string]any)["id"]] = true
	}
	for next != 0 {
		_, body = adminGet(t, "/admin/calendar", asEditor, map[string][]string{"from": {"2027-03-01"}, "days": {"62"}, "unit_after": {fmt.Sprint(int64(next))}})
		for _, u := range body["units"].([]any) {
			if seen[u.(map[string]any)["id"]] {
				t.Fatalf("unit %v on two pages", u)
			}
			seen[u.(map[string]any)["id"]] = true
		}
		next = body["next_unit"].(float64)
	}
	if len(seen) != 3+17 {
		t.Errorf("%d units over all pages, want 20", len(seen))
	}
}

// The banner sum is in the reply only when a booking owes a balance, and a
// failed read leaves it out without failing the calendar.
func TestCalendarBalanceBanner(t *testing.T) {
	h := newFakeHost(t)
	sum := `{"count":3,"cents":124000}`
	var fail bool
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "balance_paid_at IS NULL") && fail:
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		case strings.Contains(c.sql, "balance_paid_at IS NULL"):
			return sum, nil
		}
		return `{"units":[],"next_unit":0}`, nil
	}
	_, body := adminGet(t, "/admin/calendar", asOwner, nil)
	b, _ := body["balance_due"].(map[string]any)
	if b["count"] != 3.0 || b["cents"] != 124000.0 || b["currency"] != "EUR" {
		t.Errorf("balance_due = %v", body["balance_due"])
	}
	sum = `{"count":0,"cents":0}`
	if _, body = adminGet(t, "/admin/calendar", asOwner, nil); body["balance_due"] != nil {
		t.Errorf("count 0: %v", body["balance_due"])
	}
	fail = true
	status, body := adminGet(t, "/admin/calendar", asOwner, nil)
	if status != http.StatusOK || body["balance_due"] != nil || body["units"] == nil {
		t.Errorf("read error: %d %v", status, body)
	}
}
