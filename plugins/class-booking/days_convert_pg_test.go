package main

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func convertTo(t *testing.T, purchase, cust int64, use string, pay bool) holdConverted {
	t.Helper()
	s := pgSettings()
	s.PayAtDesk = pay
	res, err := convertHold(purchase, cust, use, s)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func heldCount(t *testing.T, e *pgEnvT, purchase int64) int64 {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM cb_bookings WHERE purchase_id = $1 AND status = 'held'`, purchase)
}

func TestConvertSpansLotsEarliestExpiryFirst(t *testing.T) {
	e := openPG(t)
	d := seedDeskDays(t, e, 3, 4)
	c := addCustomer(t, e, true)
	later := time.Now().Add(90 * 24 * time.Hour).UTC().Format(time.RFC3339)
	sooner := time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	two := seedCredits(t, e, c, 2, later, "kind:day")
	one := seedCredits(t, e, c, 1, sooner, "kind:day")
	hold := mustHold(t, c, d.dates)
	if res := convertTo(t, hold.PurchaseID, c, "credit", false); res.Reason != "ok" || res.Booked != 3 {
		t.Fatalf("%+v", res)
	}
	for i, want := range []int64{one, two, two} {
		got := count(t, e, `SELECT purchase_id FROM cb_bookings WHERE session_id = $1 AND status = 'booked' AND source = 'credit'`, d.sessions[i])
		if got != want {
			t.Errorf("date %d paid by lot %d, want %d", i, got, want)
		}
	}
	if n := balance(t, e, c); n != 0 {
		t.Errorf("credits left %d, want 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE customer_id = $1 AND delta = -1 AND reason = 'booking' AND booking_id IS NOT NULL`, c); n != 3 {
		t.Errorf("%d spend rows, want 3", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'expired'`, hold.PurchaseID); n != 1 {
		t.Error("the hold purchase is not expired")
	}
	first := count(t, e, `SELECT min(id) FROM cb_bookings WHERE customer_id = $1`, c)
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked'`); n != 1 || count(t, e, `SELECT ref_id FROM cb_mail_queue WHERE kind = 'booked'`) != first {
		t.Errorf("%d booked mails queued, want one for the first booking", n)
	}
}

func TestConvertNeedsEveryDate(t *testing.T) {
	e := openPG(t)
	d := seedDeskDays(t, e, 3, 4)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 2, "", "kind:day")
	hold := mustHold(t, c, d.dates)
	if res := convertTo(t, hold.PurchaseID, c, "credit", false); res.Reason != "no_payment" {
		t.Fatalf("%+v, want no_payment", res)
	}
	if heldCount(t, e, hold.PurchaseID) != 3 || balance(t, e, c) != 2 {
		t.Error("a refused conversion changed the hold or the credits")
	}
	// Credits that expire before the last date do not pay it.
	d2 := addCustomer(t, e, true)
	seedCredits(t, e, d2, 3, time.Now().Add(36*time.Hour).UTC().Format(time.RFC3339), "kind:day")
	h2 := mustHold(t, d2, d.dates)
	if res := convertTo(t, h2.PurchaseID, d2, "credit", false); res.Reason != "no_payment" {
		t.Errorf("expiring credits: %+v", res)
	}
}

func TestConvertIgnoresClassCredits(t *testing.T) {
	e := openPG(t)
	d := seedDeskDays(t, e, 2, 4)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 5, "", "all")
	seed(t, e, `INSERT INTO cb_credits (customer_id, delta, reason) VALUES ($1, 5, 'adjust')`, c)
	hold := mustHold(t, c, d.dates)
	if res := convertTo(t, hold.PurchaseID, c, "credit", false); res.Reason != "no_payment" {
		t.Fatalf("%+v, want no_payment", res)
	}
}

func TestConvertDesk(t *testing.T) {
	e := openPG(t)
	d := seedDeskDays(t, e, 2, 4)
	c := addCustomer(t, e, true)
	hold := mustHold(t, c, d.dates)
	if res := convertTo(t, hold.PurchaseID, c, "desk", false); res.Reason != "no_payment" {
		t.Fatalf("desk off: %+v", res)
	}
	if res := convertTo(t, hold.PurchaseID, c, "desk", true); res.Reason != "ok" || res.Booked != 2 {
		t.Fatalf("desk on: %+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND status = 'booked' AND source = 'desk' AND purchase_id IS NULL AND desk_product_id = $2 AND hold_expires_at IS NULL`, c, d.product); n != 2 {
		t.Errorf("%d desk bookings of the day product, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Error("the desk wrote credit rows")
	}
	// A converted hold cannot be converted again.
	if res := convertTo(t, hold.PurchaseID, c, "desk", true); res.Reason != "closed" {
		t.Errorf("second conversion: %+v", res)
	}
}

func TestConvertNeverOverspends(t *testing.T) {
	e := openPG(t)
	d := seedDeskDays(t, e, 2, 4)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 1, "", "kind:day")
	h1 := mustHold(t, c, d.dates[:1])
	h2 := mustHold(t, c, d.dates[1:])
	var mu sync.Mutex
	tally := map[string]int{}
	startTogether(2, func(i int) {
		res := convertTo(t, []int64{h1.PurchaseID, h2.PurchaseID}[i], c, "credit", false)
		mu.Lock()
		tally[res.Reason]++
		mu.Unlock()
	})
	if tally["ok"] != 1 || tally["no_payment"] != 1 {
		t.Errorf("%v, want one ok and one no_payment", tally)
	}
	if n := balance(t, e, c); n != 0 {
		t.Errorf("balance %d, want 0", n)
	}
}

func TestDayCheckoutPaysWithCredits(t *testing.T) {
	r := newDayCheckoutRig(t)
	seedCredits(t, r.e, r.cust.id, 3, "", "kind:day")
	r.cust.post("/checkout", r.form(nil)) // opens a Checkout first
	r.st.answers["POST https://api.stripe.com/v1/checkout/sessions/cs_test_day1/expire"] = [2]string{"200", `{}`}
	res := r.cust.post("/checkout", r.form(url.Values{"use": {"credits"}}))
	if res.Status != http.StatusSeeOther || !strings.Contains(res.Headers["Location"], "step=booked") {
		t.Fatalf("%d %q", res.Status, res.Headers["Location"])
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND status = 'booked' AND source = 'credit'`, r.cust.id); n != 3 {
		t.Errorf("%d booked, want 3", n)
	}
	expired := false
	for _, c := range r.st.calls {
		expired = expired || strings.HasSuffix(c.url, "/cs_test_day1/expire")
	}
	if !expired {
		t.Error("the open Checkout was not expired")
	}
	// Paying again changes nothing.
	r.cust.post("/checkout", r.form(url.Values{"use": {"credits"}}))
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE delta = -1`); n != 3 {
		t.Errorf("%d spend rows after a second post, want 3", n)
	}
}

// A Stripe grant that commits while the credit conversion waits for the same
// hold must win: the conversion neither re-books the days nor expires the paid
// purchase.
func TestConvertLosesToGrant(t *testing.T) {
	e := openPG(t)
	d := seedDeskDays(t, e, 2, 4)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 2, "", "kind:day")
	hold := mustHold(t, c, d.dates)
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+e.schema); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE cb_purchases SET status = 'paid', paid_at = now() WHERE id = $1`, hold.PurchaseID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE cb_bookings SET status = 'booked', source = 'card', hold_expires_at = NULL WHERE purchase_id = $1`, hold.PurchaseID); err != nil {
		t.Fatal(err)
	}
	done := make(chan holdConverted, 1)
	go func() { done <- convertTo(t, hold.PurchaseID, c, "credit", false) }()
	watch, err := pgx.Connect(ctx, os.Getenv(pgEnv))
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close(ctx)
	for waiting := 0; waiting == 0; {
		if err := watch.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%cb_purchases%'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if res := <-done; res.Reason == "ok" {
		t.Fatalf("converted a paid hold: %+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND status = 'booked' AND source = 'card'`, c); n != 2 {
		t.Errorf("%d card bookings, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'paid'`, hold.PurchaseID); n != 1 {
		t.Error("the paid purchase was expired")
	}
	if n := balance(t, e, c); n != 2 {
		t.Errorf("credits %d, want 2 untouched", n)
	}
}
