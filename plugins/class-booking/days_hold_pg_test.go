package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// deskDays is a desk room with an active day rule, a day pass on sale and one
// day session per date, starting tomorrow.
type deskDays struct {
	room, product int64
	dates         []string
	sessions      []int64
}

// seedDeskDays seeds n consecutive days, each with desks desks (n <= 14).
func seedDeskDays(t *testing.T, e *pgEnvT, n, desks int) deskDays {
	t.Helper()
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Desk room', 30)`)
	d := deskDays{room: count(t, e, `SELECT max(id) FROM cb_rooms`)}
	seed(t, e, `INSERT INTO cb_rules (kind, title, class_name, room_id, weekday, start_local, duration_minutes, valid_from)
		VALUES ('day', 'Desk day', 'Desk day', $1, 1, '08:00', 660, current_date)`, d.room)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to, credits) VALUES ('Day pass', 'drop-in', 2500, 'EUR', 'kind:day', 1)`)
	d.product = count(t, e, `SELECT max(id) FROM cb_products`)
	for i := 1; i <= n; i++ {
		day := time.Now().UTC().AddDate(0, 0, i)
		date := day.Format(dayLayout)
		seed(t, e, `INSERT INTO cb_sessions (kind, occurs_on, class_id, class_name, room_id, starts_at, ends_at, capacity, status)
			VALUES ('day', $1::date, NULL, 'Desk day', $2, ($1::date + time '08:00') AT TIME ZONE 'UTC', ($1::date + time '19:00') AT TIME ZONE 'UTC', $3, 'scheduled')`, date, d.room, desks)
		d.dates = append(d.dates, date)
		d.sessions = append(d.sessions, count(t, e, `SELECT max(id) FROM cb_sessions`))
	}
	return d
}

func mustHold(t *testing.T, customer int64, dates []string) dayHold {
	t.Helper()
	res, err := holdDays(customer, dates, pgSettings())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestDaysHoldWritesOnePurchase(t *testing.T) {
	e := openPG(t)
	d := seedDeskDays(t, e, 3, 4)
	c := addCustomer(t, e, true)
	res := mustHold(t, c, d.dates)
	if res.Reason != "ok" || res.PurchaseID == 0 {
		t.Fatalf("%+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE purchase_id = $1 AND status = 'held' AND customer_id = $2`, res.PurchaseID, c); n != 3 {
		t.Errorf("%d held bookings, want 3", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'pending' AND amount_cents = 7500 AND credits = 3 AND method = 'stripe'`, res.PurchaseID); n != 1 {
		t.Error("purchase is not one pending row of 3 x the price and 3 credits")
	}
	if n := balance(t, e, c); n != 0 {
		t.Errorf("a hold spent %d credits", n)
	}
	if res := mustHold(t, c, d.dates[:1]); res.Reason != "already" {
		t.Errorf("second hold of a held date: %+v", res)
	}
}

func TestDaysHoldDatesLimits(t *testing.T) {
	e := openPG(t)
	d := seedDeskDays(t, e, 3, 4)
	c := addCustomer(t, e, true)
	var many []string
	for i := range 15 {
		many = append(many, time.Now().UTC().AddDate(0, 0, i+1).Format(dayLayout))
	}
	if res := mustHold(t, c, many); res.Reason != "dates" {
		t.Errorf("15 dates: %+v", res)
	}
	if res := mustHold(t, c, nil); res.Reason != "dates" {
		t.Errorf("no dates: %+v", res)
	}
	if res := mustHold(t, c, []string{d.dates[0], d.dates[0]}); res.Reason != "ok" {
		t.Fatalf("duplicates: %+v", res)
	} else if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE purchase_id = $1`, res.PurchaseID); n != 1 {
		t.Errorf("duplicate dates made %d bookings, want 1", n)
	}
	past := time.Now().UTC().AddDate(0, 0, -2).Format(dayLayout)
	far := time.Now().UTC().AddDate(0, 0, 40).Format(dayLayout)
	d2 := addCustomer(t, e, true)
	for _, bad := range []string{past, far, "2031-02-03"} {
		if res := mustHold(t, d2, []string{d.dates[1], bad}); res.Reason != "closed" {
			t.Errorf("date %s: %+v, want closed", bad, res)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1`, d2); n != 0 {
		t.Errorf("a refused hold wrote %d bookings", n)
	}
}

func daysForm(extra url.Values) url.Values {
	f := url.Values{"action": {"hold"}}
	for k, v := range extra {
		f[k] = v
	}
	return f
}

func TestDaysHoldRoute(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	d := seedDeskDays(t, e, 2, 4)
	dates := strings.Join(d.dates, ",")

	// The update action only redirects.
	res, err := serve(publicReq("POST", "/days/hold", nil, url.Values{"action": {"update"}, "dates": d.dates}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/day-pass?dates="+url.QueryEscape(dates) {
		t.Errorf("update: %d %q", res.Status, res.Headers["Location"])
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != 0 {
		t.Error("update wrote a purchase")
	}

	// A guest without a time token holds nothing.
	guest := daysForm(url.Values{"dates": {dates}, "email": {"guest@example.test"}})
	res, err = serve(publicReq("POST", "/days/hold", nil, guest, nil))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Headers["Location"], "e=again") || res.Headers["Cache-Control"] != "private, no-store" {
		t.Errorf("no ft: %d %q %q", res.Status, res.Headers["Location"], res.Headers["Cache-Control"])
	}
	if bookingCount(t, e) != 0 {
		t.Error("a guest without ft held a desk")
	}

	// A filled-in honeypot holds nothing either.
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	tok := formToken(key)
	now = func() time.Time { return at.Add(3 * time.Second) }
	t.Cleanup(func() { now = time.Now })
	bot := daysForm(url.Values{"dates": {dates}, "email": {"bot@example.test"}, "ft": {tok}, "website": {"x"}})
	if _, err = serve(publicReq("POST", "/days/hold", nil, bot, nil)); err != nil || bookingCount(t, e) != 0 {
		t.Fatalf("honeypot: %v, %d bookings", err, bookingCount(t, e))
	}

	// A guest with a fresh token holds all dates and goes to the details step.
	guest.Set("ft", tok)
	res, err = serve(publicReq("POST", "/days/hold", nil, guest, nil))
	if err != nil {
		t.Fatal(err)
	}
	if loc := res.Headers["Location"]; res.Status != http.StatusSeeOther || !strings.HasPrefix(loc, "/book?hold=") || !strings.Contains(loc, "step=details") {
		t.Fatalf("guest hold: %d %q", res.Status, loc)
	}
	if got := bookingCount(t, e); got != 2 {
		t.Errorf("%d bookings, want 2", got)
	}
	if v := count(t, e, `SELECT count(*) FROM cb_customers WHERE email = 'guest@example.test' AND signed_in_at IS NULL`); v != 1 {
		t.Error("guest customer is not an unverified row")
	}
	// Fifteen dates are refused before any database work.
	var many []string
	for i := range 15 {
		many = append(many, fmt.Sprintf("2031-01-%02d", i+1))
	}
	res, err = serve(publicReq("POST", "/days/hold", nil, daysForm(url.Values{"dates": many}), nil))
	if err != nil || !strings.Contains(res.Headers["Location"], "e=dates") {
		t.Errorf("15 dates: %+v %v", res, err)
	}
}

func bookingCount(t *testing.T, e *pgEnvT) int64 {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM cb_bookings`)
}

func guestHoldForm(t *testing.T, email string, dates []string) sdk.HTTPResponse {
	t.Helper()
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	now = time.Now
	at := time.Now()
	tok := formToken(key)
	now = func() time.Time { return at.Add(3 * time.Second) }
	t.Cleanup(func() { now = time.Now })
	f := daysForm(url.Values{"dates": {strings.Join(dates, ",")}, "email": {email}, "ft": {tok}})
	res, err := serve(publicReq("POST", "/days/hold", nil, f, nil))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestGuestHoldLimits(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	d := seedDeskDays(t, e, 4, 8)
	// More dates than an unproven address may hold.
	if res := guestHoldForm(t, "a@example.test", d.dates); !strings.Contains(res.Headers["Location"], "e=dates") || bookingCount(t, e) != 0 {
		t.Errorf("4 dates: %q, %d bookings", res.Headers["Location"], bookingCount(t, e))
	}
	// Holds never use the sign-in mail budget.
	if res := guestHoldForm(t, "b@example.test", d.dates[:1]); !strings.Contains(res.Headers["Location"], "step=details") {
		t.Fatalf("hold: %q", res.Headers["Location"])
	}
	if n := count(t, e, `SELECT count(*) FROM cb_rate_counters WHERE key = $1`, overallKey); n != 0 {
		t.Error("a guest hold used the sign-in mail budget")
	}
	// One address, then the whole site, then the unpaid days held at once.
	for i := range guestHoldsPerEmail + 1 {
		res := guestHoldForm(t, "c@example.test", d.dates[1:2])
		if busy := strings.Contains(res.Headers["Location"], "e=busy"); busy != (i >= guestHoldsPerEmail) {
			t.Errorf("attempt %d for one address: %q", i, res.Headers["Location"])
		}
	}
	old := guestHoldsPerHour
	guestHoldsPerHour = 5
	t.Cleanup(func() { guestHoldsPerHour = old })
	if res := guestHoldForm(t, "d@example.test", d.dates[2:3]); !strings.Contains(res.Headers["Location"], "e=busy") {
		t.Errorf("site cap: %q", res.Headers["Location"])
	}
	guestHoldsPerHour = old
	oldHeld := guestHeldCap
	guestHeldCap = 1
	t.Cleanup(func() { guestHeldCap = oldHeld })
	if res := guestHoldForm(t, "f@example.test", d.dates[3:4]); !strings.Contains(res.Headers["Location"], "e=busy") {
		t.Errorf("held cap: %q", res.Headers["Location"])
	}
}
