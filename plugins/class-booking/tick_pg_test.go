package main

import (
	"testing"
	"time"
)

func TestPGTickReleasesExpiredHolds(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	seedBooking(t, e, s, "held", "-10 minutes")
	seedBooking(t, e, s, "held", "10 minutes")
	seedBooking(t, e, s, "booked", "")
	tick(time.Minute)
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE status = 'cancelled' AND cancelled_at IS NOT NULL`); n != 1 {
		t.Errorf("%d released holds, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE status = 'held'`); n != 1 {
		t.Errorf("%d holds left, want the unexpired one", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE status = 'booked'`); n != 1 {
		t.Error("a booked row changed")
	}
}

func TestPGTickPromotes(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 1)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 1, "", "all")
	seed(t, e, `INSERT INTO cb_waitlist (session_id, customer_id) VALUES ($1, $2)`, s, c)
	// A held place that ran out frees the place in the same run.
	seedBooking(t, e, s, "held", "-1 minutes")
	tick(time.Minute)
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1 AND customer_id = $2 AND status = 'booked' AND source = 'credit'`, s, c); n != 1 {
		t.Fatal("the waiter was not booked")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_waitlist`); n != 0 {
		t.Error("the entry is still listed")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'waitlist_promoted'`); n != 1 {
		t.Error("no promoted mail row")
	}
	// A second run changes nothing.
	tick(time.Minute)
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE status = 'booked'`); n != 1 {
		t.Errorf("%d bookings after the second run", n)
	}
}

func TestPGTickCleansStrangers(t *testing.T) {
	e := openPG(t)
	bookFixture(t, e, 5)
	old := `now() - interval '49 hours'`
	mk := func(email, extra string) int64 {
		seed(t, e, `INSERT INTO cb_customers (email, created_at`+extra+`) VALUES ($1, `+old+`)`, email)
		return count(t, e, `SELECT max(id) FROM cb_customers`)
	}
	stranger := mk("stranger@example.test", "")
	named := mk("named@example.test", "")
	seed(t, e, `UPDATE cb_customers SET name = 'Lea' WHERE id = $1`, named)
	signed := mk("signed@example.test", "")
	seed(t, e, `UPDATE cb_customers SET signed_in_at = now() WHERE id = $1`, signed)
	booked := mk("booked@example.test", "")
	seedBooking(t, e, 1, "booked", "")
	seed(t, e, `UPDATE cb_bookings SET customer_id = $1 WHERE customer_id = (SELECT max(id) FROM cb_customers)`, booked)
	termsOnly := mk("terms@example.test", "")
	seed(t, e, `INSERT INTO cb_terms_acceptances (customer_id, version) VALUES ($1, 1)`, termsOnly)
	live := mk("live@example.test", "")
	seed(t, e, `INSERT INTO cb_signin_tokens (token_hash, customer_id, expires_at) VALUES ('h1', $1, now() + interval '10 minutes')`, live)
	recent := addCustomer(t, e, false)
	// An expired link of a stranger goes first, then the stranger.
	seed(t, e, `INSERT INTO cb_signin_tokens (token_hash, customer_id, expires_at) VALUES ('h2', $1, now() - interval '30 hours')`, stranger)
	tick(time.Minute)
	for name, tc := range map[string]struct {
		id   int64
		gone bool
	}{"stranger": {stranger, true}, "named": {named, false}, "signed in": {signed, false}, "with a booking": {booked, false},
		"with terms": {termsOnly, false}, "with a live link": {live, false}, "recent": {recent, false}} {
		got := count(t, e, `SELECT count(*) FROM cb_customers WHERE id = $1`, tc.id)
		if (got == 0) != tc.gone {
			t.Errorf("%s: %d rows, want gone = %v", name, got, tc.gone)
		}
	}
}

func TestPGTickDeletesExpiredRows(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	seed(t, e, `INSERT INTO cb_signin_tokens (token_hash, customer_id, expires_at) VALUES ('a', $1, now() - interval '1 minute'), ('b', $1, now() + interval '1 hour')`, c)
	seed(t, e, `INSERT INTO cb_auth_sessions (token_hash, customer_id, expires_at) VALUES ('a', $1, now() - interval '1 minute'), ('b', $1, now() + interval '1 hour')`, c)
	seed(t, e, `INSERT INTO cb_rate_counters (key, window_start, n) VALUES ('all', now() - interval '3 hours', 5), ('all', date_trunc('hour', now()), 1)`)
	// A waitlist entry of a session that started, one of a cancelled session, one of an open session.
	past := seedSession(t, e, "c2", 5, time.Now().Add(-time.Hour))
	cancelled := seedSession(t, e, "c3", 5, time.Now().Add(72*time.Hour))
	seed(t, e, `UPDATE cb_sessions SET status = 'cancelled' WHERE id = $1`, cancelled)
	seed(t, e, `INSERT INTO cb_waitlist (session_id, customer_id) VALUES ($1, $2), ($3, $2), ($4, $2)`, past, c, cancelled, s)
	seed(t, e, `UPDATE cb_sessions SET capacity = 1 WHERE id = $1`, s)
	seedBooking(t, e, s, "booked", "")
	tick(time.Minute)
	for table, want := range map[string]int64{"cb_signin_tokens": 1, "cb_auth_sessions": 1, "cb_rate_counters": 1, "cb_waitlist": 1} {
		if got := count(t, e, `SELECT count(*) FROM `+table); got != want {
			t.Errorf("%s: %d rows, want %d", table, got, want)
		}
	}
}
