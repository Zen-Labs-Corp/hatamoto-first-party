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

	// A guest with a fresh token is sent to check their email; nothing is held.
	guest.Set("ft", tok)
	res, err = serve(publicReq("POST", "/days/hold", nil, guest, nil))
	if err != nil {
		t.Fatal(err)
	}
	if loc := res.Headers["Location"]; res.Status != http.StatusSeeOther || loc != "/signin?step=sent" {
		t.Fatalf("guest hold: %d %q", res.Status, loc)
	}
	if got := bookingCount(t, e); got != 0 {
		t.Errorf("%d bookings for an unproven address, want 0", got)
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

// A visitor without a session gets the same answer whoever the address is, and
// nothing is held for them.
func TestGuestFormAnswersAlike(t *testing.T) {
	e := openPG(t)
	bh := withBookHost(t)
	d := seedDeskDays(t, e, 2, 4)
	known := addCustomer(t, e, true)
	seed(t, e, `UPDATE cb_customers SET signed_in_at = now(), email = 'member@example.test' WHERE id = $1`, known)
	booked := addCustomer(t, e, true)
	seed(t, e, `UPDATE cb_customers SET email = 'booked@example.test' WHERE id = $1`, booked)
	if h := mustHold(t, booked, d.dates[:1]); h.Reason != "ok" {
		t.Fatalf("%+v", h)
	}
	before := bookingCount(t, e)
	var answers []string
	for _, email := range []string{
		"member@example.test", "booked@example.test", "new@example.test",
	} {
		res := guestHoldForm(t, email, d.dates[:1])
		answers = append(answers, fmt.Sprintf("%d %s %s", res.Status, res.Headers["Location"], res.Headers["Cache-Control"]))
	}
	if answers[0] != answers[1] || answers[1] != answers[2] || !strings.Contains(answers[0], "/signin?step=sent") {
		t.Errorf("answers differ: %q", answers)
	}
	if got := bookingCount(t, e); got != before {
		t.Errorf("%d bookings, want %d", got, before)
	}
	if n := len(bh.sent()); n != 3 {
		t.Errorf("%d sign-in mails, want 3", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE signed_in_at IS NOT NULL AND id <> $1`, known); n != 0 {
		t.Error("the form signed somebody in")
	}
}

// The form has its own caps, per address and for the site, and a post that is
// over them sends no mail.
func TestGuestFormCaps(t *testing.T) {
	e := openPG(t)
	bh := withBookHost(t)
	d := seedDeskDays(t, e, 1, 4)
	for i := range guestFormsPerEmail + 1 {
		res := guestHoldForm(t, "c@example.test", d.dates)
		if busy := strings.Contains(res.Headers["Location"], "e=busy"); busy != (i >= guestFormsPerEmail) {
			t.Errorf("post %d for one address: %q", i, res.Headers["Location"])
		}
	}
	if n := len(bh.sent()); n != guestFormsPerEmail {
		t.Errorf("%d mails, want %d", n, guestFormsPerEmail)
	}
	old := guestFormsPerHour
	guestFormsPerHour = 3
	t.Cleanup(func() { guestFormsPerHour = old })
	if res := guestHoldForm(t, "d@example.test", d.dates); !strings.Contains(res.Headers["Location"], "e=busy") {
		t.Errorf("site cap: %q", res.Headers["Location"])
	}
}
