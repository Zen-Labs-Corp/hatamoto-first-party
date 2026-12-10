package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// TestUnconfiguredPath (ISC-8, A5): with no Stripe keys saved every pay
// surface behaves like the booking-only plugin: the pricing page lists but does
// not sell, the class page keeps the desk confirm, a checkout goes back to the
// pay step, the portal and the webhook say "not set up", and nothing fetches or
// logs.
func TestUnconfiguredPath(t *testing.T) {
	pr := newPricingRig(t, true, false)
	f := useStripe(t)
	pr.view["source"] = "desk"
	pr.view["booking_id"], pr.view["booking_status"] = nil, nil

	c := pr.page(t, "/pricing", nil)
	for _, it := range itemsOf(c) {
		if it["buy"] != nil && it["buy"] != false && it["buy"] != "" {
			t.Errorf("an item is for sale without Stripe: %v", it)
		}
	}
	book := pr.page(t, "/book", map[string]string{"session": "9"})
	if book["screen"] != "confirm" || book["expect"] != "desk" || book["options"] != nil {
		t.Errorf("book screen %v", book)
	}

	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"product": {"2"}, "session": {"9"}, "csrf": {csrfFor(key, hashToken(pr.cookies[sessionCookieName]))}}
	req := publicReq(http.MethodPost, "/checkout", nil, form, pr.cookies)
	if res, _ := serve(req); res.Status != http.StatusSeeOther || res.Headers["Location"] != "/book?product=2&session=9&step=pay" {
		t.Errorf("checkout: %d %q", res.Status, res.Headers["Location"])
	}

	res, _ := serve(publicReq(http.MethodGet, "/portal", nil, nil, pr.cookies))
	if res.Status != http.StatusOK || strings.Contains(res.Body, "stripe.com") {
		t.Errorf("portal: %d %s", res.Status, res.Body)
	}

	body := eventBody("evt_u1", "invoice.paid", `{"id":"in_1","subscription":"sub_1"}`)
	hook := hookReq(body, "t=1,v1=00")
	if res, _ := serve(hook); res.Status != http.StatusBadRequest || !strings.Contains(res.Body, "not configured") {
		t.Errorf("webhook: %d %s", res.Status, res.Body)
	}

	if len(f.calls) != 0 {
		t.Errorf("%d fetches without Stripe keys", len(f.calls))
	}
	if len(pr.logs) != 0 {
		t.Errorf("logs %v", pr.logs)
	}
}
