package main

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func roomQuery(r *roomRig, extra map[string]string) map[string]string {
	q := map[string]string{"step": "room", "room": strconv.FormatInt(r.room, 10), "day": r.day.Format(dayLayout), "time": "10:00", "length": "120"}
	for k, v := range extra {
		q[k] = v
	}
	return q
}

func roomContentJSON(t *testing.T, c map[string]any) string {
	t.Helper()
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRoomSummaryScreen(t *testing.T) {
	r := newRoomRig(t)
	withBookHost(t)
	seed(t, r.e, `UPDATE cb_room_hours SET entry_id = 'space-canal' WHERE room_id = $1`, r.room)
	seed(t, r.e, `UPDATE cb_rooms SET arrival_text = 'Door code 4711' WHERE id = $1`, r.room)
	r.e.entries = map[string][]fakeEntry{"space": {{ID: "space-canal", Name: "Canal Room", Slug: "canal", Attributes: map[string]any{"capacity": 6, "equipment": []string{"Screen", "Whiteboard"}}}}}
	key, _ := signingKey()
	s := r.s

	c, err := roomBookContent(roomQuery(r, nil), nil, s, key)
	if err != nil {
		t.Fatal(err)
	}
	date, _ := roomLines(r.at(10, 0), r.at(12, 0), s.Loc)
	if c["screen"] != "room" || c["room"] != "Canal Room" || c["date"] != date || c["hours"] != "10:00 to 12:00" || c["facts"] != "6 people · screen, whiteboard" ||
		c["total"] != "EUR 50" || c["price_line"] != "2 hours at EUR 25 an hour" || c["guest"] != true || c["csrf"] != nil {
		t.Errorf("summary = %v", c)
	}
	if strings.Contains(roomContentJSON(t, c), "4711") {
		t.Error("the public summary prints arrival text")
	}
	if got := c["hold_line"]; got != "The room is held for you for 30 minutes while you pay." {
		t.Errorf("hold line %q", got)
	}
	s.HoldMinutes = 45
	c, _ = roomBookContent(roomQuery(r, nil), nil, s, key)
	if got := c["hold_line"].(string); !strings.Contains(got, "45 minutes") || strings.Contains(got, "15") {
		t.Errorf("hold line %q, want 45 and never 15", got)
	}
	// Signed in: csrf, no guest field. A room entry id and the page notice work too.
	c, _ = roomBookContent(roomQuery(r, map[string]string{"room": "space-canal", "e": "taken"}), &customerSession{CustomerID: 1, CSRF: "c5"}, s, key)
	if c["csrf"] != "c5" || c["guest"] != nil || c["notice"] != roomNotices["taken"] || c["room_id"] != strconv.FormatInt(r.room, 10) {
		t.Errorf("signed in = %v", c)
	}
	// A cap lowers the price: 5 hours with a day price of 60.00.
	seed(t, r.e, `UPDATE cb_room_hours SET day_price = 6000, max_minutes = 600 WHERE room_id = $1`, r.room)
	c, _ = roomBookContent(roomQuery(r, map[string]string{"length": "300"}), nil, s, key)
	if c["total"] != "EUR 60" || c["price_line"] != nil {
		t.Errorf("capped = %v", c)
	}
}

// A start that is refused, taken or unknown is a closed screen with a way back.
func TestRoomSummaryRefused(t *testing.T) {
	r := newRoomRig(t)
	withBookHost(t)
	key, _ := signingKey()
	c := addCustomer(t, r.e, true)
	if res := r.hold(t, c, r.at(10, 0), 60); res.Reason != "ok" {
		t.Fatal(res)
	}
	day := r.day.Format(dayLayout)
	for name, tc := range map[string]struct {
		extra map[string]string
		text  string
		href  string
	}{
		"taken":     {nil, roomNotices["taken"], "/meeting-rooms?day=" + day + "&length=120"},
		"too long":  {map[string]string{"length": "999", "time": "13:00"}, roomNotices["closed"], "/meeting-rooms?day=" + day + "&length=60"},
		"off hours": {map[string]string{"time": "06:00"}, roomNotices["closed"], "/meeting-rooms?day=" + day + "&length=120"},
		"bad time":  {map[string]string{"time": "25:99"}, roomNotices["closed"], ""},
		"unknown":   {map[string]string{"room": "99999"}, "That room cannot be booked by the hour.", "/meeting-rooms"},
		"no room":   {map[string]string{"room": ""}, "Pick a room and a time first.", "/meeting-rooms"},
	} {
		out, err := roomBookContent(roomQuery(r, tc.extra), nil, r.s, key)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if out["screen"] != "closed" || out["text"] != tc.text || (tc.href != "" && out["href"] != tc.href) {
			t.Errorf("%s: %v", name, out)
		}
	}
	if got := bookingCountRoom(t, r); got != 1 {
		t.Errorf("a summary wrote bookings: %d", got)
	}
}

func bookingCountRoom(t *testing.T, r *roomRig) int64 {
	return count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE room_id = $1`, r.room)
}

// The signed token names the hold: the owner sees details and the booking,
// nobody else sees anything, and the day-hold token still reaches the days screens.
func TestRoomHoldScreens(t *testing.T) {
	r := newRoomRig(t)
	withBookHost(t)
	seed(t, r.e, `UPDATE cb_rooms SET arrival_text = 'Door code 4711' WHERE id = $1`, r.room)
	key, _ := signingKey()
	s := r.s
	owner := addCustomer(t, r.e, false) // terms not accepted yet
	verify(t, r.e, owner)
	other := addCustomer(t, r.e, true)
	hold := r.hold(t, owner, r.at(10, 0), 120)
	tok := signID(key, "rhold", hold.PurchaseID)
	ownerSess := &customerSession{CustomerID: owner, CSRF: "c5"}
	q := map[string]string{"step": "details", "hold": tok}

	c, err := bookContent(q, ownerSess, s, key)
	if err != nil {
		t.Fatal(err)
	}
	if c["screen"] != "room_details" || c["total"] != "EUR 50" || c["pay_label"] != "Pay EUR 50" || c["csrf"] != "c5" || c["hold"] != tok || c["terms"] == nil {
		t.Errorf("details = %v", c)
	}
	if strings.Contains(roomContentJSON(t, c), "4711") {
		t.Error("details print arrival text")
	}
	out := renderSection(t, "class_book", c)
	has(t, "details html", out, []string{`action="/p/class-booking/checkout"`, `name="room_hold" value="` + tok + `"`, "Pay EUR 50", `action="/p/class-booking/holds/release"`, "Let go of this room"})

	if c, _ := bookContent(q, &customerSession{CustomerID: other, CSRF: "x"}, s, key); c["screen"] != "closed" || strings.Contains(roomContentJSON(t, c), "EUR") {
		t.Errorf("another customer sees %v", c)
	}
	if c, _ := bookContent(q, nil, s, key); c["screen"] != "closed" {
		t.Errorf("no session sees %v", c)
	}
	if c, _ := bookContent(map[string]string{"step": "details", "hold": tok + "x"}, ownerSess, s, key); c["screen"] != "closed" || c["text"] != "This hold has ended." {
		t.Errorf("forged token: %v", c)
	}
	// Not paid yet: the booked step waits.
	if c, _ := bookContent(map[string]string{"step": "booked", "hold": tok}, ownerSess, s, key); c["waiting"] == nil {
		t.Errorf("unpaid booked = %v", c)
	}
	// Paid: booked with the calendar link and the arrival text for the owner only.
	seed(t, r.e, `UPDATE cb_purchases SET status = 'paid', paid_at = now() WHERE id = $1`, hold.PurchaseID)
	seed(t, r.e, `UPDATE cb_bookings SET status = 'booked', hold_expires_at = NULL WHERE id = $1`, hold.BookingID)
	c, _ = bookContent(map[string]string{"step": "booked", "hold": tok}, ownerSess, s, key)
	lines, _ := c["arrival"].([]string)
	if c["screen"] != "room_booked" || len(lines) != 1 || lines[0] != "Door code 4711" || c["ics_url"] == nil || c["cancel_line"] != "Free to cancel up to 24 hours before." {
		t.Errorf("booked = %v", c)
	}
	if c, _ := bookContent(map[string]string{"step": "booked", "hold": tok}, &customerSession{CustomerID: other}, s, key); strings.Contains(roomContentJSON(t, c), "4711") {
		t.Error("booked screen leaks arrival text to another customer")
	}
	// A lapsed hold has ended and links back to the day.
	late := r.hold(t, other, r.at(15, 0), 60)
	seed(t, r.e, `UPDATE cb_bookings SET hold_expires_at = now() - interval '1 minute' WHERE id = $1`, late.BookingID)
	c, _ = bookContent(map[string]string{"step": "details", "hold": signID(key, "rhold", late.PurchaseID)}, &customerSession{CustomerID: other, CSRF: "c"}, s, key)
	if c["screen"] != "closed" || c["href"] != "/meeting-rooms?day="+r.day.Format(dayLayout)+"&length=60" {
		t.Errorf("lapsed = %v", c)
	}
}

// E1 is untouched: a desk-day token reaches the desk-day screens.
func TestRoomScreensKeepDayHold(t *testing.T) {
	r := newDaysBookRig(t, true)
	c, err := bookContent(map[string]string{"step": "details", "hold": r.tok}, ownerSess(r), pgSettings(), r.key)
	if err != nil || c["screen"] != "details" {
		t.Errorf("day hold = %v, %v", c, err)
	}
	if c, _ := bookContent(map[string]string{"step": "room"}, nil, pgSettings(), r.key); c["screen"] != "closed" {
		t.Errorf("step=room without a room: %v", c)
	}
}

// quoteMonth is the month name the summary gives a lot that expires in 20 days.
func quoteMonth(r *roomRig) string {
	return periodMonth(now().AddDate(0, 0, 20), r.s.Loc)
}

// J2: the member's summary carries the plan lines, for 0, 1 and 4 hours left.
func TestRoomSummaryPlanLines(t *testing.T) {
	for name, tc := range map[string]struct {
		left, spent int
		lines       []string
		absent      []string
	}{
		"four hours left": {240, 0, []string{"2 h at member rate", "EUR 40", "From your included hours", "-2 h", "To pay", "EUR 0",
			"You have 4 of 4 room hours left in %MONTH%. After this booking: 2."}, nil},
		"one hour left": {240, 180, []string{"2 h at member rate", "EUR 40", "-1 h", "EUR 20",
			"You have 1 of 4 room hours left in %MONTH%. After this booking: 0."}, nil},
		"none left": {0, 0, []string{"2 h at member rate", "To pay", "EUR 40"}, []string{"From your included", "You have"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRoomRig(t)
			withBookHost(t)
			key, _ := signingKey()
			c := addCustomer(t, r.e, true)
			planOf(t, r.e, c, 4, tc.left, 20, "active")
			if tc.spent > 0 {
				seed(t, r.e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at)
					SELECT $1, 'hour', $2, 'booking', purchase_id, expires_at FROM cb_credits WHERE customer_id = $1 LIMIT 1`, c, -tc.spent)
			}
			sess := &customerSession{CustomerID: c, CSRF: "c5"}
			got, err := roomBookContent(roomQuery(r, nil), sess, r.s, key)
			if err != nil {
				t.Fatal(err)
			}
			out := renderSection(t, "class_book", got)
			for _, l := range tc.lines {
				if want := strings.ReplaceAll(l, "%MONTH%", quoteMonth(r)); !strings.Contains(out, want) {
					t.Errorf("missing %q in\n%s", want, out)
				}
			}
			for _, l := range tc.absent {
				if strings.Contains(out, l) {
					t.Errorf("unexpected %q", l)
				}
			}
			if !strings.Contains(out, `class="cb-allowance"`) {
				t.Error("no plan lines")
			}
			// The anonymous page never has them.
			anon, _ := roomBookContent(roomQuery(r, nil), nil, r.s, key)
			if out := roomContentJSON(t, anon); strings.Contains(out, "member rate") || anon["allowance"] != nil {
				t.Errorf("anonymous summary = %s", out)
			}
		})
	}
}

// A held room shows what the booking stored, and a covered one says "Book room".
func TestRoomDetailsPlanLines(t *testing.T) {
	r := newRoomCheckoutRig(t)
	planOf(t, r.e, r.cust.id, 4, 240, 0, "active")
	tok, _ := r.hold(r.cust, url.Values{"length": {"120"}})
	key, _ := signingKey()
	c, err := roomBookContent(map[string]string{"step": "details", "hold": tok}, &customerSession{CustomerID: r.cust.id, CSRF: "c5"}, r.s, key)
	if err != nil {
		t.Fatal(err)
	}
	out := renderSection(t, "class_book", c)
	for _, want := range []string{"From your included hours", "-2 h", "To pay", "EUR 0", "Book room"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "Pay EUR") {
		t.Error("a covered hold asks for a payment")
	}
}
