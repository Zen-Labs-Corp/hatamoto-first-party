package main

import (
	"net/http"
	"net/url"
	"testing"
)

func TestHoldReleaseFreesSlot(t *testing.T) {
	r := newRoomCheckoutRig(t)
	tok, _ := r.hold(r.cust, nil)
	if res := r.roomRig.hold(t, addCustomer(t, r.e, true), r.at(10, 0), 60); res.Reason != "taken" {
		t.Fatalf("held slot is %q, want taken", res.Reason)
	}
	// With an open Checkout the session is ended too.
	r.checkout(r.cust, tok, nil)
	r.st.answers["POST https://api.stripe.com/v1/checkout/sessions/cs_test_room1/expire"] = [2]string{"200", `{"id":"cs_test_room1","status":"expired"}`}
	res := r.cust.post("/holds/release", url.Values{"hold": {tok}})
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/meeting-rooms" || res.Headers["Cache-Control"] != "private, no-store" {
		t.Fatalf("release: %d %q %q", res.Status, res.Headers["Location"], res.Headers["Cache-Control"])
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE status = 'expired' AND checkout_url IS NULL`); n != 1 {
		t.Error("the purchase did not expire")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND status = 'cancelled' AND hold_expires_at IS NOT NULL`, r.cust.id); n != 1 {
		t.Error("the held booking was not cancelled with its hold time kept")
	}
	ended := false
	for _, c := range r.st.calls {
		ended = ended || c.url == "https://api.stripe.com/v1/checkout/sessions/cs_test_room1/expire"
	}
	if !ended {
		t.Error("the Checkout session was not ended")
	}
	if res := r.roomRig.hold(t, addCustomer(t, r.e, true), r.at(10, 0), 60); res.Reason != "ok" {
		t.Errorf("slot after release: %q", res.Reason)
	}
	// A replay is a no-op (and does not touch the new holder's booking).
	before := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE status = 'held'`)
	if res := r.cust.post("/holds/release", url.Values{"hold": {tok}}); res.Status != http.StatusSeeOther {
		t.Errorf("replay: %d", res.Status)
	}
	if after := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE status = 'held'`); after != before {
		t.Errorf("replay changed holds: %d -> %d", before, after)
	}
}

func TestHoldReleaseRefusals(t *testing.T) {
	r := newRoomCheckoutRig(t)
	tok, _ := r.hold(r.cust, nil)
	other := signedIn(t, r.e, addCustomer(t, r.e, true))
	if res := other.post("/holds/release", url.Values{"hold": {tok}}); res.Status != http.StatusForbidden {
		t.Errorf("another customer: %d", res.Status)
	}
	if res := r.cust.post("/holds/release", url.Values{"hold": {tok}, "csrf": {"nope"}}); res.Status != http.StatusForbidden {
		t.Errorf("bad csrf: %d", res.Status)
	}
	// No session: sent to sign in. Another Origin: 403.
	res, err := serve(publicReq("POST", "/holds/release", nil, url.Values{"hold": {tok}}, nil))
	if err != nil || res.Status != http.StatusSeeOther || res.Headers["Location"][:7] != "/signin" {
		t.Errorf("no session: %+v %v", res, err)
	}
	req := publicReq("POST", "/holds/release", nil, url.Values{"hold": {tok}, "csrf": {r.cust.csrf}}, map[string]string{sessionCookieName: r.cust.cookie})
	req.Headers["origin"] = "https://elsewhere.example.test"
	if res, err := serve(req); err != nil || res.Status != http.StatusForbidden {
		t.Errorf("other origin: %+v %v", res, err)
	}
	// A forged token changes nothing.
	if res := r.cust.post("/holds/release", url.Values{"hold": {"1.00000000000000000000000000000000"}}); res.Headers["Location"] != "/meeting-rooms" {
		t.Errorf("forged: %d %q", res.Status, res.Headers["Location"])
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE status = 'held'`); n != 1 {
		t.Errorf("%d held bookings, want the hold untouched", n)
	}
	// A paid purchase is not touched.
	seed(t, r.e, `UPDATE cb_purchases SET status = 'paid', paid_at = now()`)
	seed(t, r.e, `UPDATE cb_bookings SET status = 'booked', hold_expires_at = NULL`)
	r.cust.post("/holds/release", url.Values{"hold": {tok}})
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE status = 'booked'`); n != 1 {
		t.Error("a paid booking was released")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE status = 'paid'`); n != 1 {
		t.Error("a paid purchase was changed")
	}
}

// A desk-day hold is released the same way and goes back to the strip.
func TestHoldReleaseDayHold(t *testing.T) {
	r := newDaysBookRig(t, true)
	c := signedIn(t, r.e, r.cust)
	res := c.post("/holds/release", url.Values{"hold": {r.tok}})
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/day-pass" {
		t.Fatalf("%d %q", res.Status, res.Headers["Location"])
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE purchase_id = $1 AND status = 'cancelled'`, r.pid); n != 2 {
		t.Errorf("%d day bookings released, want 2", n)
	}
}
