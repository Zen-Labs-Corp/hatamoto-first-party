package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// dayCheckoutRig is a hold of three desk days, Stripe answering.
type dayCheckoutRig struct {
	e      *pgEnvT
	st     *stripeFake
	d      deskDays
	cust   *pgCustomer
	hold   dayHold
	holdTk string
}

func newDayCheckoutRig(t *testing.T) *dayCheckoutRig {
	t.Helper()
	e := openPG(t)
	hookEnv(e)
	withBookHost(t)
	r := &dayCheckoutRig{e: e, st: useStripe(t)}
	seed(t, e, `INSERT INTO cb_stripe_state (id, mode) VALUES (1, 'test') ON CONFLICT DO NOTHING`)
	r.st.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_day1","url":"https://checkout.stripe.com/c/pay/cs_test_day1"}`}
	r.d = seedDeskDays(t, e, 3, 4)
	id := addCustomer(t, e, true)
	r.cust = signedIn(t, e, id)
	r.hold = mustHold(t, id, r.d.dates)
	if r.hold.Reason != "ok" {
		t.Fatalf("%+v", r.hold)
	}
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	r.holdTk = signID(key, "hold", r.hold.PurchaseID)
	return r
}

func (r *dayCheckoutRig) form(extra url.Values) url.Values {
	f := url.Values{"hold": {r.holdTk}, "terms": {"1"}}
	for k, v := range extra {
		f[k] = v
	}
	return f
}

func TestDayCheckoutOneLinePerDate(t *testing.T) {
	r := newDayCheckoutRig(t)
	res := r.cust.post("/checkout", r.form(nil))
	if res.Status != http.StatusSeeOther || !strings.HasPrefix(res.Headers["Location"], "/book?") || !strings.Contains(res.Headers["Location"], "step=details") {
		t.Fatalf("%d %q", res.Status, res.Headers["Location"])
	}
	if res.Headers["Cache-Control"] != "private, no-store" {
		t.Errorf("Cache-Control %q", res.Headers["Cache-Control"])
	}
	if len(r.st.calls) != 1 {
		t.Fatalf("%d Stripe calls, want 1", len(r.st.calls))
	}
	f := r.st.calls[0].form()
	pid := itoa(int(r.hold.PurchaseID))
	for i, date := range r.d.dates {
		day, _ := time.Parse(dayLayout, date)
		p := "line_items[" + itoa(i) + "]"
		if f.Get(p+"[price_data][unit_amount]") != "2500" || f.Get(p+"[quantity]") != "1" || f.Get(p+"[price_data][currency]") != "eur" ||
			!strings.HasSuffix(f.Get(p+"[price_data][product_data][name]"), ", "+day.Format("Mon 2 Jan")) {
			t.Errorf("line %d: %v", i, f)
		}
	}
	if f.Get("line_items[3][quantity]") != "" {
		t.Error("more lines than dates")
	}
	if f.Get("mode") != "payment" || f.Get("metadata[cb_hold]") != pid || f.Get("metadata[cb_purchase]") != pid ||
		f.Get("payment_intent_data[metadata][cb_hold]") != pid || f.Get("metadata[cb_booking]") != "" || f.Get("client_reference_id") != pid {
		t.Errorf("form %v", f)
	}
	if f.Get("allow_promotion_codes") != "true" || f.Get("tax_id_collection[enabled]") != "true" || f.Get("billing_address_collection") != "required" {
		t.Errorf("default Checkout options missing: %v", f)
	}
	if !strings.Contains(f.Get("success_url"), "step=booked") || !strings.Contains(f.Get("cancel_url"), "step=details") {
		t.Errorf("urls %q %q", f.Get("success_url"), f.Get("cancel_url"))
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND stripe_checkout_id = 'cs_test_day1' AND checkout_url IS NOT NULL`, r.hold.PurchaseID); n != 1 {
		t.Error("the Checkout was not stored")
	}
	// An open Checkout is not made twice.
	r.cust.post("/checkout", r.form(nil))
	if len(r.st.calls) != 1 {
		t.Errorf("%d Stripe calls after a repeat, want 1", len(r.st.calls))
	}
}

func TestDayCheckoutRefusals(t *testing.T) {
	r := newDayCheckoutRig(t)
	// Another customer's session.
	other := signedIn(t, r.e, addCustomer(t, r.e, true))
	if res := other.post("/checkout", r.form(nil)); res.Status != http.StatusForbidden {
		t.Errorf("another customer: %d", res.Status)
	}
	// A guest without a time token, and with one for a customer who signed in.
	if res, err := serve(publicReq("POST", "/checkout", nil, r.form(nil), nil)); err != nil || res.Status != http.StatusForbidden {
		t.Errorf("guest without ft: %+v %v", res, err)
	}
	// A forged token.
	if res := r.cust.post("/checkout", url.Values{"hold": {"1.00000000000000000000000000000000"}, "terms": {"1"}}); res.Headers["Location"] != "/day-pass?e=closed" && res.Headers["Location"] != "/day-pass" {
		t.Errorf("forged token: %d %q", res.Status, res.Headers["Location"])
	}
	// Terms missing and not accepted before.
	seed(t, r.e, `DELETE FROM cb_terms_acceptances WHERE customer_id = $1`, r.cust.id)
	res := r.cust.post("/checkout", url.Values{"hold": {r.holdTk}})
	if loc := res.Headers["Location"]; !strings.Contains(loc, "step=details") || !strings.Contains(loc, "e=terms") {
		t.Errorf("no terms: %d %q", res.Status, loc)
	}
	// A lapsed hold is refused.
	seed(t, r.e, `UPDATE cb_bookings SET hold_expires_at = now() - interval '1 minute' WHERE purchase_id = $1`, r.hold.PurchaseID)
	if res := r.cust.post("/checkout", r.form(nil)); !strings.HasPrefix(res.Headers["Location"], "/day-pass") {
		t.Errorf("lapsed hold: %q", res.Headers["Location"])
	}
	if len(r.st.calls) != 0 {
		t.Errorf("%d Stripe calls for refused posts", len(r.st.calls))
	}
}

func TestDayCheckoutGuestWithTimeToken(t *testing.T) {
	e := openPG(t)
	hookEnv(e)
	withBookHost(t)
	st := useStripe(t)
	seed(t, e, `INSERT INTO cb_stripe_state (id, mode) VALUES (1, 'test') ON CONFLICT DO NOTHING`)
	st.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_g1","url":"https://checkout.stripe.com/c/pay/cs_test_g1"}`}
	d := seedDeskDays(t, e, 1, 4)
	guest := addCustomer(t, e, true) // signed_in_at is NULL: a guest
	hold := mustHold(t, guest, d.dates)
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	ft := formToken(key)
	now = func() time.Time { return at.Add(5 * time.Second) }
	t.Cleanup(func() { now = time.Now })
	form := url.Values{"hold": {signID(key, "hold", hold.PurchaseID)}, "terms": {"1"}, "ft": {ft}}
	res, err := serve(publicReq("POST", "/checkout", nil, form, nil))
	if err != nil || res.Status != http.StatusSeeOther || len(st.calls) != 1 {
		t.Fatalf("%+v %v, %d Stripe calls", res, err, len(st.calls))
	}
	// A customer who has signed in is not a guest: the same post is refused.
	seed(t, e, `UPDATE cb_customers SET signed_in_at = now() WHERE id = $1`, guest)
	seed(t, e, `UPDATE cb_purchases SET checkout_url = NULL, stripe_checkout_id = NULL WHERE id = $1`, hold.PurchaseID)
	if res, err := serve(publicReq("POST", "/checkout", nil, form, nil)); err != nil || res.Status != http.StatusForbidden {
		t.Errorf("verified customer without a session: %+v %v", res, err)
	}
}

func TestDayCheckoutStripeErrorReleases(t *testing.T) {
	r := newDayCheckoutRig(t)
	r.st.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"500", `{}`}
	res := r.cust.post("/checkout", r.form(nil))
	if !strings.HasPrefix(res.Headers["Location"], "/day-pass") || !strings.Contains(res.Headers["Location"], "e=busy") {
		t.Errorf("%d %q", res.Status, res.Headers["Location"])
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE purchase_id = $1 AND status = 'cancelled'`, r.hold.PurchaseID); n != 3 {
		t.Errorf("%d bookings released, want 3", n)
	}
}
