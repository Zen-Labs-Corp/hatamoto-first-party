package main

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// roomRig is one hourly room open every day 08:00 to 20:00 (UTC), 25.00 an
// hour, 15 minutes buffer, and a day three days ahead.
type roomRig struct {
	e    *pgEnvT
	room int64
	day  time.Time
	s    settings
}

func newRoomRig(t *testing.T) *roomRig {
	t.Helper()
	e := openPG(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Canal Room', 6)`)
	r := &roomRig{e: e, room: count(t, e, `SELECT max(id) FROM cb_rooms`), s: pgSettings()}
	r.s.RoomStepMinutesDefault = 15
	var hours []string
	for d := range 7 {
		hours = append(hours, `{"day":`+strconv.Itoa(d)+`,"opens":"08:00","closes":"20:00"}`)
	}
	seed(t, e, `INSERT INTO cb_room_hours (room_id, enabled, open_hours, hour_price, buffer_minutes) VALUES ($1, true, $2::jsonb, 2500, 15)`,
		r.room, "["+strings.Join(hours, ",")+"]")
	n := time.Now().UTC().AddDate(0, 0, 3)
	r.day = time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	return r
}

// at is the instant of hh:mm on the rig's day.
func (r *roomRig) at(hh, mm int) time.Time { return r.day.Add(time.Duration(hh*60+mm) * time.Minute) }

func (r *roomRig) hold(t *testing.T, cust int64, start time.Time, minutes int) roomHold {
	t.Helper()
	res, err := holdRoom(cust, r.room, start, time.Duration(minutes)*time.Minute, holdOnline, r.s)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestRoomHoldWritesPurchaseAndBooking(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	res := r.hold(t, c, r.at(10, 0), 120)
	if res.Reason != "ok" || res.PurchaseID == 0 || res.BookingID == 0 {
		t.Fatalf("%+v", res)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND product_id IS NULL AND amount_cents = 5000 AND currency = 'EUR' AND status = 'pending' AND method = 'stripe' AND customer_id = $2`, res.PurchaseID, c); n != 1 {
		t.Error("purchase is not one pending product-less row of the server price")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND room_id = $2 AND session_id IS NULL AND status = 'held' AND price_cents = 5000
	  AND purchase_id = $3 AND hold_id = $3 AND starts_at = $4::timestamptz AND ends_at = $5::timestamptz AND hold_expires_at > now()`,
		res.BookingID, r.room, res.PurchaseID, r.at(10, 0).Format(time.RFC3339), r.at(12, 0).Format(time.RFC3339)); n != 1 {
		t.Error("booking is not one held room booking of that purchase")
	}
	if n := count(t, r.e, `SELECT hold_seq FROM cb_room_hours WHERE room_id = $1`, r.room); n != 1 {
		t.Errorf("hold_seq = %d, want 1", n)
	}
}

func TestRoomHoldOverlapBufferBlockSession(t *testing.T) {
	r := newRoomRig(t)
	a, b := addCustomer(t, r.e, true), addCustomer(t, r.e, true)
	if res := r.hold(t, a, r.at(12, 15), 60); res.Reason != "ok" { // 12:15-13:15
		t.Fatalf("first: %+v", res)
	}
	for _, c := range []struct {
		h, m, mins int
		want       string
	}{
		{12, 15, 60, "taken"}, // same slot
		{11, 30, 60, "taken"}, // overlaps the start
		{13, 0, 60, "taken"},  // overlaps the end
		{11, 15, 60, "taken"}, // ends 12:15, the buffer makes 12:30 > 12:15
		{11, 0, 60, "ok"},     // ends 12:00, plus buffer 12:15 == start
		{13, 30, 60, "ok"},    // starts 13:30 == end 13:15 + buffer
	} {
		if res := r.hold(t, b, r.at(c.h, c.m), c.mins); res.Reason != c.want {
			t.Errorf("%02d:%02d +%d: %q, want %q", c.h, c.m, c.mins, res.Reason, c.want)
		}
		if c.want == "ok" {
			seed(t, r.e, `UPDATE cb_bookings SET status = 'cancelled' WHERE customer_id = $1`, b)
		}
	}
	// One minute past the buffer edge is free (the form step is 15; direct SQL
	// of an off-step start is not reachable, so shift the neighbour instead).
	seed(t, r.e, `UPDATE cb_bookings SET starts_at = starts_at + interval '1 minute', ends_at = ends_at + interval '1 minute' WHERE customer_id = $1`, a)
	if res := r.hold(t, b, r.at(11, 0), 60); res.Reason != "ok" {
		t.Errorf("a minute clear of the buffer: %+v", res)
	}
	seed(t, r.e, `UPDATE cb_bookings SET status = 'cancelled' WHERE customer_id = $1`, b)

	seed(t, r.e, `INSERT INTO cb_room_blocks (room_id, starts_at, ends_at) VALUES ($1, $2::timestamptz, $3::timestamptz)`,
		r.room, r.at(16, 0).Format(time.RFC3339), r.at(17, 0).Format(time.RFC3339))
	if res := r.hold(t, b, r.at(16, 30), 60); res.Reason != "taken" {
		t.Errorf("block: %+v", res)
	}
	if res := r.hold(t, b, r.at(17, 0), 60); res.Reason != "ok" { // a block has no buffer
		t.Errorf("right after a block: %+v", res)
	}
	seed(t, r.e, `UPDATE cb_bookings SET status = 'cancelled' WHERE customer_id = $1`, b)
	seed(t, r.e, `INSERT INTO cb_sessions (class_id, room_id, starts_at, ends_at, capacity) VALUES ('yoga', $1, $2::timestamptz, $3::timestamptz, 10)`,
		r.room, r.at(18, 0).Format(time.RFC3339), r.at(19, 0).Format(time.RFC3339))
	if res := r.hold(t, b, r.at(18, 30), 30); res.Reason != "taken" {
		t.Errorf("class session: %+v", res)
	}
}

func TestRoomHoldRefusals(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	for name, c := range map[string]struct {
		start time.Time
		mins  int
		want  string
	}{
		"before opening": {r.at(6, 0), 60, "closed"},
		"past closing":   {r.at(19, 30), 60, "closed"},
		"too long":       {r.at(9, 0), 600, "closed"},
		"off step":       {r.at(9, 10), 60, "closed"},
		"past":           {time.Now().UTC().Add(-3 * time.Hour), 60, "closed"},
	} {
		if res := r.hold(t, 0, c.start, c.mins); res.Reason != c.want {
			t.Errorf("%s: %q, want %q", name, res.Reason, c.want)
		}
	}
	// A customer that is gone: the statement refuses on its own.
	if res := r.hold(t, c+1000, r.at(9, 0), 60); res.Reason != "closed" {
		t.Errorf("unknown customer: %+v", res)
	}
	seed(t, r.e, `UPDATE cb_room_hours SET enabled = false WHERE room_id = $1`, r.room)
	if res := r.hold(t, c, r.at(9, 0), 60); res.Reason != "closed" {
		t.Errorf("disabled room: %+v", res)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings`) + count(t, r.e, `SELECT count(*) FROM cb_purchases`); n != 0 {
		t.Errorf("refused holds wrote %d rows", n)
	}
}

// The desk mode books at once without a purchase.
func TestRoomHoldDeskMode(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	res, err := holdRoom(c, r.room, r.at(9, 0), time.Hour, holdDesk, r.s)
	if err != nil || res.Reason != "ok" || res.PurchaseID != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked' AND source = 'desk' AND purchase_id IS NULL AND hold_expires_at IS NULL AND price_cents = 2500`, res.BookingID); n != 1 {
		t.Error("not a booked desk booking at the server price")
	}
}

func roomForm(r *roomRig, extra url.Values) url.Values {
	f := url.Values{"room_id": {strconv.FormatInt(r.room, 10)}, "day": {r.day.Format(dayLayout)}, "time": {"10:00"}, "length": {"60"}}
	for k, v := range extra {
		f[k] = v
	}
	return f
}

func TestRoomHoldRoute(t *testing.T) {
	r := newRoomRig(t)
	withBookHost(t)
	c := signedIn(t, r.e, addCustomer(t, r.e, true))

	// Extra price fields are ignored: the booking costs the room's price.
	res := c.post("/rooms/hold", roomForm(r, url.Values{"price": {"1"}, "amount": {"1"}, "amount_cents": {"1"}, "currency": {"USD"}, "ends_at": {"x"}}))
	loc := res.Headers["Location"]
	if res.Status != 303 || !strings.HasPrefix(loc, "/book?") || !strings.Contains(loc, "step=details") || res.Headers["Cache-Control"] != "private, no-store" {
		t.Fatalf("hold: %d %q %q", res.Status, loc, res.Headers["Cache-Control"])
	}
	key, _ := signingKey()
	u, _ := url.Parse(loc)
	pid, ok := verifyID(key, "rhold", u.Query().Get("hold"))
	if !ok {
		t.Fatalf("no rhold token in %q", loc)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND amount_cents = 2500 AND currency = 'EUR' AND product_id IS NULL`, pid); n != 1 {
		t.Error("purchase is not the server price")
	}
	// The same slot again by another customer is taken, back on the summary.
	d := signedIn(t, r.e, addCustomer(t, r.e, true))
	res = d.post("/rooms/hold", roomForm(r, nil))
	want := "/book?day=" + r.day.Format(dayLayout) + "&e=taken&length=60&room=" + strconv.FormatInt(r.room, 10) + "&step=room&time=10%3A00"
	if res.Status != 303 || res.Headers["Location"] != want {
		t.Errorf("taken: %d %q, want %q", res.Status, res.Headers["Location"], want)
	}
	// A bad csrf value and a bad slot write nothing.
	if res := d.post("/rooms/hold", roomForm(r, url.Values{"csrf": {"nope"}, "time": {"12:00"}})); res.Status != 403 {
		t.Errorf("bad csrf: %d", res.Status)
	}
	for _, bad := range []url.Values{{"room_id": {"abc"}}, {"day": {"2030-13-40"}}, {"time": {"25:00"}}, {"length": {"-60"}}, {"length": {"99999"}}} {
		if res := d.post("/rooms/hold", roomForm(r, bad)); !strings.HasPrefix(res.Headers["Location"], "/meeting-rooms") {
			t.Errorf("%v: %d %q", bad, res.Status, res.Headers["Location"])
		}
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings`); n != 1 {
		t.Errorf("%d bookings, want 1", n)
	}
}

// A guest gets a sign-in link back to the summary and nothing is held for the
// address; the honeypot and a missing time token hold nothing either.
func TestRoomHoldGuest(t *testing.T) {
	r := newRoomRig(t)
	bh := withBookHost(t)
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	tok := formToken(key)
	now = func() time.Time { return at.Add(3 * time.Second) }
	t.Cleanup(func() { now = time.Now })
	post := func(extra url.Values) string {
		res, err := serve(publicReq("POST", "/rooms/hold", nil, roomForm(r, extra), nil))
		if err != nil {
			t.Fatal(err)
		}
		return res.Headers["Location"]
	}
	if loc := post(url.Values{"email": {"guest@example.test"}}); !strings.Contains(loc, "e=again") {
		t.Errorf("no ft: %q", loc)
	}
	if loc := post(url.Values{"email": {"guest@example.test"}, "ft": {tok}, "cb-hp": {"x"}}); strings.Contains(loc, "signin") {
		t.Errorf("honeypot: %q", loc)
	}
	if loc := post(url.Values{"email": {"nope"}, "ft": {tok}}); !strings.Contains(loc, "e=email") {
		t.Errorf("bad email: %q", loc)
	}
	if n := len(bh.sent()); n != 0 {
		t.Fatalf("%d mails before a valid guest post", n)
	}
	if loc := post(url.Values{"email": {"guest@example.test"}, "ft": {tok}}); loc != "/signin?step=sent" {
		t.Fatalf("guest: %q", loc)
	}
	if n := bookingCount(t, r.e) + count(t, r.e, `SELECT count(*) FROM cb_purchases`); n != 0 {
		t.Errorf("%d rows for an unproven address, want 0", n)
	}
	mails := bh.sent()
	if len(mails) != 1 || !strings.Contains(mails[0].Text, url.QueryEscape("/book?step=room&room="+strconv.FormatInt(r.room, 10)+"&day="+r.day.Format(dayLayout)+"&time=10:00&length=60")) {
		t.Errorf("sign-in mail does not return to the summary: %+v", mails)
	}
}

// planOf gives the customer an active plan whose hour grant is `hours` (0 =
// unlimited) with `left` minutes left in a lot that ends in 20 days, and a
// room discount of `percent` (0 = none). It returns the membership id.
func planOf(t *testing.T, e *pgEnvT, cust int64, hours, left, percent int, status string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency) VALUES ('Desk plan', 'membership', 11900, 'EUR')`)
	prod := count(t, e, `SELECT max(id) FROM cb_products`)
	if hours > 0 {
		seed(t, e, `INSERT INTO cb_plan_grants (product_id, kind, quantity) VALUES ($1, 'hour', $2)`, prod, hours)
	} else {
		seed(t, e, `INSERT INTO cb_plan_grants (product_id, kind, quantity) VALUES ($1, 'hour', NULL)`, prod)
	}
	if percent > 0 {
		seed(t, e, `INSERT INTO cb_discounts (product_id, applies_to, percent) VALUES ($1, 'room', $2)`, prod, percent)
	}
	seed(t, e, `INSERT INTO cb_memberships (customer_id, product_id, stripe_subscription_id, status, current_period_end)
		VALUES ($1, $2, $4, $3, now() + interval '20 days')`, cust, prod, status, "sub_"+strconv.FormatInt(cust, 10))
	ms := count(t, e, `SELECT max(id) FROM cb_memberships`)
	seed(t, e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, membership_id, stripe_invoice_id)
		VALUES ($1, $2, 11900, 'EUR', 'stripe', 'paid', $3, $4)`, cust, prod, ms, "in_plan_"+strconv.FormatInt(cust, 10))
	if left > 0 {
		seed(t, e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at)
			SELECT $1, 'hour', $2, 'purchase', max(id), now() + interval '20 days' FROM cb_purchases WHERE membership_id = $3`, cust, left, ms)
	}
	return ms
}

func (r *roomRig) holdAs(t *testing.T, cust int64, start time.Time, minutes int, mode string) roomHold {
	t.Helper()
	res, err := holdRoom(cust, r.room, start, time.Duration(minutes)*time.Minute, mode, r.s)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestRoomHoldWithoutPlanKeepsThePrice(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	res := r.hold(t, c, r.at(10, 0), 120)
	if res.Reason != "ok" || res.Use != 0 || res.Card != 5000 {
		t.Fatalf("%+v", res)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND source = 'card' AND allowance_used = 0 AND card_amount = 5000 AND price_cents = 5000 AND membership_id IS NULL`, res.BookingID); n != 1 {
		t.Error("booking is not a plain card booking of the public price")
	}
}

func TestRoomHoldSpendsPartOfTheLot(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	planOf(t, r.e, c, 4, 60, 20, "active") // 1 h left, 20 % off: 2 h cost 4000
	res := r.hold(t, c, r.at(10, 0), 120)
	if res.Reason != "ok" || res.Use != 60 || res.Card != 2000 {
		t.Fatalf("%+v", res)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND amount_cents = 2000 AND status = 'pending'`, res.PurchaseID); n != 1 {
		t.Error("purchase is not the card part")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND source = 'card' AND allowance_used = 60 AND card_amount = 2000 AND price_cents = 2000 AND membership_id IS NULL`, res.BookingID); n != 1 {
		t.Error("booking does not carry the split")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE kind = 'hour' AND reason = 'booking' AND delta = -60 AND booking_id = $1 AND purchase_id <> $2 AND expires_at > now()`, res.BookingID, res.PurchaseID); n != 1 {
		t.Error("no spend row on the plan lot")
	}
	if n := count(t, r.e, `SELECT sum(delta) FROM cb_credits WHERE kind = 'hour'`); n != 0 {
		t.Errorf("%d minutes left, want 0", n)
	}
}

func TestRoomHoldCoveredByThePlan(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	planOf(t, r.e, c, 4, 240, 0, "active")
	res := r.hold(t, c, r.at(10, 0), 120)
	if res.Reason != "ok" || res.Use != 120 || res.Card != 0 {
		t.Fatalf("%+v", res)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND source = 'membership' AND allowance_used = 120 AND card_amount = 0`, res.BookingID); n != 1 {
		t.Error("booking is not covered by the membership")
	}
}

func TestRoomHoldPastDuePlanPaysThePublicPrice(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	planOf(t, r.e, c, 4, 240, 20, "past_due")
	res := r.hold(t, c, r.at(10, 0), 120)
	if res.Reason != "ok" || res.Use != 0 || res.Card != 5000 {
		t.Fatalf("%+v", res)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE reason = 'booking'`); n != 0 {
		t.Error("a past due plan spent hours")
	}
}

func TestRoomHoldStaffModesSpendNothing(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	planOf(t, r.e, c, 4, 240, 0, "active")
	d := r.holdAs(t, c, r.at(10, 0), 120, holdDesk)
	l := r.holdAs(t, c, r.at(14, 0), 60, holdLink)
	if d.Reason != "ok" || d.Use != 0 || l.Reason != "ok" || l.Use != 0 {
		t.Fatalf("%+v %+v", d, l)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE reason = 'booking'`); n != 0 {
		t.Errorf("%d spend rows for staff holds", n)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND source = 'desk' AND allowance_used = 0`, d.BookingID); n != 1 {
		t.Error("desk booking is not a plain desk booking")
	}
}

func TestRoomHoldStaffModesKeepThePublicPrice(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	planOf(t, r.e, c, 4, 240, 20, "active")
	d := r.holdAs(t, c, r.at(10, 0), 120, holdDesk)
	l := r.holdAs(t, c, r.at(14, 0), 120, holdLink)
	if d.Card != 5000 || l.Card != 5000 {
		t.Fatalf("staff holds got the member price: %+v %+v", d, l)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id IN ($1, $2) AND price_cents = 5000`, d.BookingID, l.BookingID); n != 2 {
		t.Error("staff booking price is not the public price")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND amount_cents = 5000`, l.PurchaseID); n != 1 {
		t.Error("link purchase is not the public price")
	}
}

func TestRoomHoldUnlimitedPlanWritesNoLedgerRow(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	planOf(t, r.e, c, 0, 0, 0, "active")
	res := r.hold(t, c, r.at(10, 0), 90)
	if res.Reason != "ok" || res.Use != 90 || res.Card != 0 {
		t.Fatalf("%+v", res)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE kind = 'hour'`); n != 0 {
		t.Errorf("%d ledger rows, want none", n)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND allowance_used = 90 AND source = 'membership'`, res.BookingID); n != 1 {
		t.Error("booking does not record the unlimited use")
	}
}

func TestAllowanceQuoteMatchesTheHold(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	planOf(t, r.e, c, 4, 60, 20, "active")
	var q struct {
		Plan        string `json:"plan"`
		UnitsLeft   int    `json:"units_left"`
		UnitsOf     int    `json:"units_of"`
		Use         int    `json:"use"`
		MemberPrice int    `json:"member_price"`
		Card        int    `json:"card"`
		Percent     int    `json:"percent"`
	}
	if err := dbJSON(allowanceQuoteSQL("hour", "room"), &q, c, 120, 5000, 1); err != nil {
		t.Fatal(err)
	}
	if q.Plan != "Desk plan" || q.UnitsLeft != 60 || q.UnitsOf != 60 || q.Use != 60 || q.MemberPrice != 4000 || q.Card != 2000 || q.Percent != 20 {
		t.Errorf("%+v", q)
	}
	if n := count(t, r.e, `SELECT sum(delta) FROM cb_credits WHERE kind = 'hour'`); n != 60 {
		t.Error("a quote spent hours")
	}
}

// A cancel puts hours back as a positive row; it is not a bigger grant, so the
// "of N" of the account line stays the size of the plan's lot.
func TestAllowanceOfIgnoresReturnedHours(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	planOf(t, r.e, c, 4, 240, 0, "active")
	seed(t, r.e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at)
		SELECT $1, 'hour', -120, 'booking', purchase_id, expires_at FROM cb_credits WHERE customer_id = $1 LIMIT 1`, c)
	seed(t, r.e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at)
		SELECT $1, 'hour', 120, 'cancel', purchase_id, expires_at FROM cb_credits WHERE customer_id = $1 LIMIT 1`, c)
	seed(t, r.e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at)
		SELECT $1, 'hour', -120, 'booking', purchase_id, expires_at FROM cb_credits WHERE customer_id = $1 LIMIT 1`, c)
	seed(t, r.e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at)
		SELECT $1, 'hour', 120, 'cancel', purchase_id, expires_at FROM cb_credits WHERE customer_id = $1 LIMIT 1`, c)
	var q struct {
		UnitsLeft int `json:"units_left"`
		UnitsOf   int `json:"units_of"`
	}
	if err := dbJSON(allowanceQuoteSQL("hour", "room"), &q, c, 60, 5000, 1); err != nil {
		t.Fatal(err)
	}
	if q.UnitsLeft != 240 || q.UnitsOf != 240 {
		t.Errorf("left %d of %d, want 240 of 240", q.UnitsLeft, q.UnitsOf)
	}
}
