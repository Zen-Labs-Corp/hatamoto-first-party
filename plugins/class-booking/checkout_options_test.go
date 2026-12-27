package main

import (
	"net/url"
	"strconv"
	"testing"
)

// optionCases are the two settings on and off, with and without a stored
// Stripe customer.
var optionCases = []struct{ business, promo, customer bool }{
	{true, true, true}, {true, true, false}, {true, false, true}, {true, false, false},
	{false, true, true}, {false, true, false}, {false, false, true}, {false, false, false},
}

func optionSettings(business, promo bool) string {
	return `"checkout_business_fields":` + strconv.FormatBool(business) + `,"checkout_promo_codes":` + strconv.FormatBool(promo)
}

// wantOptions checks the Checkout fields of one case. customer_update is only
// ever sent with a customer.
func wantOptions(t *testing.T, form url.Values, business, promo, customer bool) {
	t.Helper()
	has := func(k, v string) bool { return form.Get(k) == v }
	if got := has("tax_id_collection[enabled]", "true") && has("billing_address_collection", "required"); got != business {
		t.Errorf("business fields %v, want %v: %v", got, business, form)
	}
	if got := has("customer_update[name]", "auto") && has("customer_update[address]", "auto"); got != (business && customer) {
		t.Errorf("customer_update %v, want %v: %v", got, business && customer, form)
	}
	if !business && (form.Has("tax_id_collection[enabled]") || form.Has("billing_address_collection") || form.Has("customer_update[name]")) {
		t.Errorf("business fields sent while off: %v", form)
	}
	if !customer && (form.Has("customer_update[name]") || form.Has("customer_update[address]")) {
		t.Errorf("customer_update sent without a customer: %v", form)
	}
	if got := has("allow_promotion_codes", "true"); got != promo {
		t.Errorf("promotion codes %v, want %v: %v", got, promo, form)
	}
}

func TestCheckoutOptionsFunc(t *testing.T) {
	for _, c := range optionCases {
		form := url.Values{}
		checkoutOptions(form, settings{CheckoutBusiness: c.business, CheckoutPromo: c.promo}, c.customer)
		wantOptions(t, form, c.business, c.promo, c.customer)
	}
}

// The class (pack) and membership Checkouts.
func TestCheckoutOptionsClassForms(t *testing.T) {
	for _, kind := range []string{"pack", "membership"} {
		for _, c := range optionCases {
			r := newCheckoutRig(t)
			r.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `",` + optionSettings(c.business, c.promo) + `}`
			cus := ""
			if c.customer {
				cus = "cus_stored"
			}
			r.start = `{"reason":"ok","purchase_id":31,"booking_id":32,"kind":"` + kind + `","price_id":"price_x","email":"a@example.test","stripe_customer":"` + cus + `"}`
			r.post("/checkout", url.Values{"product": {"4"}, "session": {"7"}})
			if len(r.stripe.calls) != 1 {
				t.Fatalf("%s %+v: %d Stripe calls", kind, c, len(r.stripe.calls))
			}
			wantOptions(t, r.stripe.calls[0].form(), c.business, c.promo, c.customer)
		}
	}
}

func TestCheckoutOptionsDayForm(t *testing.T) {
	for _, c := range optionCases {
		r, _ := dayHoldRig(t, 0)
		r.e.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `",` + optionSettings(c.business, c.promo) + `}`
		if c.customer {
			seed(t, r.e, `UPDATE cb_customers SET stripe_customer_id = 'cus_stored', stripe_customer_mode = 'test' WHERE id = $1`, r.cust.id)
		}
		r.cust.post("/checkout", r.form(nil))
		if len(r.st.calls) != 1 {
			t.Fatalf("%+v: %d Stripe calls", c, len(r.st.calls))
		}
		wantOptions(t, r.st.calls[0].form(), c.business, c.promo, c.customer)
	}
}

func TestCheckoutOptionsRoomForm(t *testing.T) {
	for _, c := range optionCases {
		r := newRoomCheckoutRig(t)
		r.e.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `",` + optionSettings(c.business, c.promo) + `}`
		if c.customer {
			seed(t, r.e, `UPDATE cb_customers SET stripe_customer_id = 'cus_stored', stripe_customer_mode = 'test' WHERE id = $1`, r.cust.id)
		}
		tok, _ := r.hold(r.cust, nil)
		r.checkout(r.cust, tok, nil)
		if len(r.st.calls) != 1 {
			t.Fatalf("%+v: %d Stripe calls", c, len(r.st.calls))
		}
		wantOptions(t, r.st.calls[0].form(), c.business, c.promo, c.customer)
	}
}
