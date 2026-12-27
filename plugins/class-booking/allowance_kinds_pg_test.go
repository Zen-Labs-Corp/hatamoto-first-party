package main

import (
	"testing"
	"time"
)

// planLot is a day or hour lot of a plan invoice: one purchase and a grant row.
func planLot(t *testing.T, e *pgEnvT, cust int64, kind string, n int, expires string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO cb_purchases (customer_id, amount_cents, currency, method, status, paid_at) VALUES ($1, 0, 'EUR', 'stripe', 'paid', now())`, cust)
	pu := count(t, e, `SELECT max(id) FROM cb_purchases`)
	seed(t, e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at) VALUES ($1, $2, $3, 'purchase', $4, $5::timestamptz)`, cust, kind, n, pu, expires)
	return pu
}

func kindSum(t *testing.T, e *pgEnvT, purchase int64, kind string) int64 {
	t.Helper()
	return count(t, e, `SELECT COALESCE(sum(delta), 0) FROM cb_credits WHERE purchase_id = $1 AND kind = $2`, purchase, kind)
}

func TestPGExpiryWritesOneRowPerKind(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	future := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	days := planLot(t, e, c, "day", 6, past)
	seed(t, e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at) VALUES ($1, 'hour', 240, 'purchase', $2, $3::timestamptz)`, c, days, past)
	seed(t, e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at) VALUES ($1, 'day', -2, 'booking', $2, $3::timestamptz)`, c, days, past)
	live := planLot(t, e, c, "hour", 120, future)
	session := seedCredits(t, e, c, 3, past, "all")

	expireCredits()
	for _, w := range []struct {
		name  string
		lot   int64
		kind  string
		delta int64
	}{{"day", days, "day", -4}, {"hour", days, "hour", -240}, {"session", session, "session", -3}} {
		if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE purchase_id = $1 AND kind = $2 AND reason = 'expiry' AND delta = $3`, w.lot, w.kind, w.delta); n != 1 {
			t.Errorf("%s: %d expiry rows of %d, want 1", w.name, n, w.delta)
		}
	}
	if kindSum(t, e, days, "day") != 0 || kindSum(t, e, days, "hour") != 0 || kindSum(t, e, session, "session") != 0 || kindSum(t, e, live, "hour") != 120 {
		t.Error("balances changed beyond the expired lots")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'expiry' AND kind = 'session' AND purchase_id = $1`, days); n != 0 {
		t.Error("a day or hour lot expired as a session credit")
	}
	rows := count(t, e, `SELECT count(*) FROM cb_credits`)
	expireCredits()
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != rows {
		t.Error("a second run wrote rows")
	}
}

func TestPGRefundVoidsEachKind(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	p := paidPack(t, e, c, "pi_k1") // session: 5 granted, 1 + 1 used = 3 left
	seed(t, e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id) VALUES ($1, 'hour', 240, 'purchase', $2), ($1, 'hour', -60, 'booking', $2), ($1, 'day', 6, 'purchase', $2)`, c, p)
	if out, err := applyRefund(fullRefund("pi_k1", "")); err != nil || out != "voided" {
		t.Fatalf("%q %v", out, err)
	}
	for kind, want := range map[string]int64{"session": -3, "hour": -180, "day": -6} {
		if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE purchase_id = $1 AND kind = $2 AND reason = 'refund' AND delta = $3`, p, kind, want); n != 1 {
			t.Errorf("%s: want one refund row of %d, got %d", kind, want, n)
		}
		if kindSum(t, e, p, kind) != 0 {
			t.Errorf("%s: lot not void", kind)
		}
	}
}

// A day booking that spent plan days gets no session credit for it from the
// class and day cancel paths: the day goes back to the plan lot as a day row.
func TestPGDayCancelIgnoresPlanSpend(t *testing.T) {
	r := newDayCancelRig(t, "")
	r.payByPack(t)
	r.startsIn(t, "48 hours")
	b := r.booking(t, r.d.sessions[0])
	lot := planLot(t, r.e, r.id, "day", 6, time.Now().Add(20*24*time.Hour).UTC().Format(time.RFC3339))
	seed(t, r.e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, booking_id, expires_at) VALUES ($1, 'day', -1, 'booking', $2, $3, now() + interval '20 days')`, r.id, lot, b)
	r.cancel(r.d.sessions[0], "0")
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND reason = 'cancel' AND kind = 'session' AND delta = 1`, b); n != 1 {
		t.Error("the session day credit did not come back as one")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND reason = 'cancel' AND kind = 'day' AND delta = 1 AND purchase_id = $2`, b, lot); n != 1 {
		t.Error("the plan day did not go back to its lot as one day row")
	}
	if got := kindSum(t, r.e, lot, "day"); got != 6 {
		t.Errorf("plan lot = %d, want 6", got)
	}
}

func TestPGDayCancelPlanOnlyGivesTheDayBack(t *testing.T) {
	r := newDayCancelRig(t, "")
	r.startsIn(t, "48 hours")
	if res, err := convertHold(r.pid, r.id, "desk", pgSettings()); err != nil || res.Reason != "ok" {
		t.Fatalf("%+v %v", res, err)
	}
	b := r.booking(t, r.d.sessions[0])
	lot := planLot(t, r.e, r.id, "day", 6, time.Now().Add(20*24*time.Hour).UTC().Format(time.RFC3339))
	seed(t, r.e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, booking_id, expires_at) VALUES ($1, 'day', -1, 'booking', $2, $3, now() + interval '20 days')`, r.id, lot, b)
	r.cancel(r.d.sessions[0], "0")
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled'`, b); n != 1 {
		t.Fatal("booking not cancelled")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND reason = 'cancel' AND kind = 'day' AND delta = 1 AND purchase_id = $2`, b, lot); n != 1 {
		t.Error("the plan day did not go back")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND reason = 'cancel' AND kind = 'session'`, b); n != 0 {
		t.Errorf("%d session give-back rows for a plan spend, want 0", n)
	}
}

func TestPGClassCancelIgnoresPlanSpend(t *testing.T) {
	r := newCancelRig(t, "")
	exp := time.Now().Add(60 * 24 * time.Hour).UTC().Format(time.RFC3339)
	lot := seedCredits(t, r.e, r.id, 1, exp, "all")
	b := mustBook(t, args(r.session, r.id))
	plan := planLot(t, r.e, r.id, "hour", 240, exp)
	seed(t, r.e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, booking_id, expires_at) VALUES ($1, 'hour', -60, 'booking', $2, $3, $4::timestamptz)`, r.id, plan, b.BookingID, exp)
	r.cancel(t, r.session, "0")
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND reason = 'cancel' AND kind = 'session' AND delta = 1 AND purchase_id = $2`, b.BookingID, lot); n != 1 {
		t.Error("the class credit did not come back as one")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND reason = 'cancel' AND kind = 'hour'`, b.BookingID); n != 0 {
		t.Error("an hour spend came back as a give-back")
	}
}

func TestPGStudioCancelIgnoresPlanSpend(t *testing.T) {
	e := pgStudio(t)
	s := bookFixture(t, e, 10)
	exp := time.Now().Add(60 * 24 * time.Hour).UTC().Format(time.RFC3339)
	c := addCustomer(t, e, true)
	lot := seedCredits(t, e, c, 2, exp, "all")
	b := mustBook(t, args(s, c)).BookingID
	plan := planLot(t, e, c, "day", 6, exp)
	seed(t, e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, booking_id, expires_at) VALUES ($1, 'day', -3, 'booking', $2, $3, $4::timestamptz)`, c, plan, b, exp)
	studioCancel(t, s)
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND reason = 'session_cancelled' AND kind = 'session' AND delta = 1 AND purchase_id = $2`, b, lot); n != 1 {
		t.Error("the class credit did not come back as one")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND reason = 'session_cancelled' AND kind <> 'session'`, b); n != 0 {
		t.Error("a plan spend came back as a give-back")
	}
}
