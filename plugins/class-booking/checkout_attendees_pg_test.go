package main

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"
)

// TestPGStripeAgeRangeAndPartyUseTheDesk: with Stripe configured, a class with
// an age range cannot be bought by card, the pay-at-desk path books the named
// attendee, and a party is not held by card.
func TestPGStripeAgeRangeAndPartyUseTheDesk(t *testing.T) {
	e := openPG(t)
	hookEnv(e)
	withBookHost(t)
	st := useStripe(t)
	seed(t, e, `INSERT INTO cb_stripe_state (id, mode) VALUES (1, 'test') ON CONFLICT DO NOTHING`)
	dropIn := seedSyncedProduct(t, e, "drop-in", 2200)
	aged := bookFixture(t, e, 5)
	seed(t, e, `INSERT INTO cb_class_rules (class_id, min_age, max_age) VALUES ('c1', 10, 12)`)
	open := seedSession(t, e, "c2", 5, time.Now().Add(72*time.Hour).Truncate(time.Minute))
	cust := signedIn(t, e, addCustomer(t, e, true))
	sid := strconv.FormatInt(aged, 10)
	product := strconv.FormatInt(dropIn, 10)

	// The screen asks who is coming and offers no card form.
	got := pagePG(t, e, cust.id, "/book", map[string]string{"session": sid})
	if got["screen"] != "confirm" || got["expect"] != "desk" || got["picker"] != true || got["options"] != nil {
		t.Fatalf("age-ranged class: %v", got)
	}
	// A forged card checkout is refused: nothing held, nothing sent to Stripe.
	res := cust.post("/checkout", url.Values{"product": {product}, "session": {sid}})
	if res.Status != http.StatusSeeOther || len(st.calls) != 0 ||
		count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1`, aged) != 0 {
		t.Fatalf("card checkout of an age-ranged class: %d, %d Stripe calls", res.Status, len(st.calls))
	}
	// The desk path with a named attendee in range books.
	dob := time.Now().AddDate(-11, -1, 0).Format("2006-01-02")
	res = cust.post("/checkout", url.Values{"product": {product}, "session": {sid}, "pay": {"desk"}, "new_name": {"Ana"}, "new_dob": {dob}})
	if res.Status != http.StatusSeeOther {
		t.Fatalf("desk: %d", res.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings b JOIN cb_attendees a ON a.booking_id = b.id
		WHERE b.session_id = $1 AND b.customer_id = $2 AND b.source = 'desk' AND b.status = 'booked' AND a.first_name = 'Ana'`, aged, cust.id); n != 1 {
		t.Fatalf("the named attendee was not booked at the desk (%d)", n)
	}

	// Without an age range the pay screen carries the picker and the desk form.
	if p := pagePG(t, e, cust.id, "/book", map[string]string{"session": strconv.FormatInt(open, 10)}); p["screen"] != "pay" || p["picker"] != true || p["desk"] == nil {
		t.Fatalf("pay screen: %v", p)
	}
	// A party is not held by card, in a class without an age range.
	res = cust.post("/checkout", url.Values{"product": {product}, "session": {strconv.FormatInt(open, 10)},
		"new_name": {"Bo", "Cy"}, "new_dob": {"2012-02-02", "2013-03-03"}})
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/book?session="+strconv.FormatInt(open, 10)+"&step=card" ||
		len(st.calls) != 0 || count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1`, open) != 0 {
		t.Fatalf("card party: %d %q, %d Stripe calls", res.Status, res.Headers["Location"], len(st.calls))
	}
}
