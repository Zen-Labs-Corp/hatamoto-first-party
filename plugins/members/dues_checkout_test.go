package main

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func invoiceForm(extra url.Values) url.Values {
	v := url.Values{"pay": {"invoice"}, "tier": {"pro"}, "email": {"grace@example.com"}, "from": {"/posts/margins"}, "terms": {"1"},
		"company": {"Example Ltd"}, "billing_email": {"accounts@example.com"}, "line1": {"1 Main Street"}, "city": {"Town"},
		"postcode": {"AB1 2CD"}, "country": {"GB"}, "tax_number": {"GB123456789"}}
	for k, vs := range extra {
		v[k] = vs
	}
	return v
}

// signedIn makes a session for the rig's member 1 and returns its cookies.
func (r *dueRig) signedIn(t *testing.T) map[string]string {
	t.Helper()
	raw, _, err := createSession(1)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{sessionCookie: raw}
}

func TestInvoiceNeedsConfirmedEmail(t *testing.T) {
	r := newDueRig(t)
	res := post("/checkout", invoiceForm(nil), nil)
	if res.Status != 303 || loc(res) != "/subscribe?sent=invoice" {
		t.Fatalf("%d %q", res.Status, loc(res))
	}
	if len(r.st.calls) != 0 || len(r.order) != 0 {
		t.Fatalf("a signed-out request reached Stripe or the plan: %v", r.order)
	}
	if len(r.h.mails) != 1 || r.h.mails[0]["subject"] != "Confirm your email to get your invoice" {
		t.Fatalf("mails %v", r.h.mails)
	}
	if to := r.h.mails[0]["to"].([]any); to[0] != "grace@example.com" {
		t.Errorf("link went to %v, not the sign-in address", to)
	}
	raw := lastToken(t, r.h)
	if r.m.tokens[len(r.m.tokens)-1].Purpose != "invoice" {
		t.Errorf("token purpose %q", r.m.tokens[len(r.m.tokens)-1].Purpose)
	}
	key := dueRequestPrefix + hashToken(raw)
	if r.h.kv[key] == "" || r.h.kvTTL[key] != 900 {
		t.Fatalf("held request %q ttl %v", r.h.kv[key], r.h.kvTTL[key])
	}
	for _, c := range r.h.dbCalls() {
		for _, a := range c.args {
			if s, ok := a.(string); ok && (strings.Contains(s, "accounts@") || strings.Contains(s, "Main Street")) {
				t.Errorf("database argument holds a billing detail: %q", s)
			}
		}
	}
	assertNoSecrets(t, r.h.logs, raw, "Main Street")

	// A mail scanner's GET consumes nothing and creates nothing.
	if res := do(sdk.HTTPRequest{Method: "GET", Pattern: "/verify", Query: map[string][]string{"t": {raw}}}); res.Status != 303 || len(r.st.calls) != 0 || r.h.kv[key] == "" {
		t.Fatalf("GET /verify: %d, %d Stripe calls, held %q", res.Status, len(r.st.calls), r.h.kv[key])
	}

	// The link is used: the member is confirmed, signed in, and the join runs.
	res = post("/verify", url.Values{"t": {raw}}, nil)
	if loc(res) != "/welcome?sent=invoice&from=%2Fposts%2Fmargins" || len(res.SetCookies) != 1 || res.SetCookies[0].Name != sessionCookie {
		t.Fatalf("verify: %q %v", loc(res), res.SetCookies)
	}
	if _, held := r.h.kv[key]; held {
		t.Error("held request was not deleted")
	}
	if r.stripeCount("POST /v1/customers") != 1 || r.stripeCount("POST /v1/subscriptions") != 1 {
		t.Errorf("Stripe calls %v", r.order)
	}
	if m := r.m.byEmail("grace@example.com"); m == nil || m.Status != "active" {
		t.Errorf("member %+v", m)
	}
	if to := r.h.mails[len(r.h.mails)-1]["to"].([]any); to[0] != "grace@example.com" || !strings.Contains(r.h.mails[len(r.h.mails)-1]["subject"].(string), "invoice") {
		t.Errorf("invoice mail %v", r.h.mails[len(r.h.mails)-1])
	}
	// The link works once.
	if res := post("/verify", url.Values{"t": {raw}}, nil); loc(res) != linkErrPath {
		t.Errorf("second use: %q", loc(res))
	}
}

func TestInvoiceSignedOutFailureLandsOnSubscribe(t *testing.T) {
	r := newDueRig(t)
	post("/checkout", invoiceForm(nil), nil)
	raw := lastToken(t, r.h)
	r.st.answer = func(c fetched) ([2]string, bool) { return [2]string{"400", `{}`}, true }
	res := post("/verify", url.Values{"t": {raw}}, nil)
	if loc(res) != "/subscribe?e=vat" || len(res.SetCookies) != 1 {
		t.Fatalf("%q %v: the member is signed in and sees the VAT line", loc(res), res.SetCookies)
	}
	assertNoSecrets(t, r.h.logs, raw, "Main Street", "123456789")
}

// A key without the Customers or Tax IDs permission is answered with 403; that
// is not a wrong VAT number.
func TestInvoiceKeyWithoutPermissionIsNotAVATError(t *testing.T) {
	r := newDueRig(t)
	post("/checkout", invoiceForm(nil), nil)
	raw := lastToken(t, r.h)
	r.st.answer = func(c fetched) ([2]string, bool) { return [2]string{"403", `{}`}, true }
	res := post("/verify", url.Values{"t": {raw}}, nil)
	if loc(res) != "/subscribe?e=invoice" {
		t.Fatalf("%q, want /subscribe?e=invoice", loc(res))
	}
}

func TestInvoiceSignedOutRateLimits(t *testing.T) {
	r := newDueRig(t)
	for i := 0; i < signInsPerHour+2; i++ {
		res := post("/checkout", invoiceForm(nil), nil)
		if loc(res) != "/subscribe?sent=invoice" {
			t.Fatalf("answer %d: %q", i, loc(res))
		}
	}
	if len(r.h.mails) != signInsPerHour {
		t.Errorf("%d mails for one address, limit %d", len(r.h.mails), signInsPerHour)
	}
	if len(r.st.calls) != 0 {
		t.Error("Stripe was called")
	}

	// A different address: the site-wide budget of mails to new addresses.
	r = newDueRig(t)
	r.h.quota = 3 // budget 1
	for _, e := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		res := post("/checkout", invoiceForm(url.Values{"email": {e}}), nil)
		if loc(res) != "/subscribe?sent=invoice" {
			t.Fatalf("%q", loc(res))
		}
	}
	if len(r.h.mails) != 1 {
		t.Errorf("%d mails to new addresses, budget 1", len(r.h.mails))
	}
}

func TestInvoiceSignupIgnoresClientValues(t *testing.T) {
	t.Run("signed in: the tier row decides", func(t *testing.T) {
		r := newDueRig(t)
		cookies := r.signedIn(t)
		res := post("/checkout", invoiceForm(url.Values{"price": {"price_attacker"}, "amount": {"1"}, "interval": {"month"},
			"collection_method": {"charge_automatically"}, "days_until_due": {"999"}, "trial_period_days": {"999"}}), cookies)
		if loc(res) != "/welcome?sent=invoice&from=%2Fposts%2Fmargins" {
			t.Fatalf("%d %q", res.Status, loc(res))
		}
		var sub url.Values
		for _, c := range r.st.calls {
			if strings.HasSuffix(c.url, "/v1/subscriptions") {
				sub = c.form()
			}
			if strings.Contains(c.body, "attacker") {
				t.Errorf("client value reached Stripe: %s", c.body)
			}
		}
		if sub.Get("items[0][price]") != "price_y1" || sub.Get("collection_method") != "send_invoice" || sub.Get("days_until_due") != "30" || sub.Get("trial_period_days") != "14" {
			t.Errorf("subscription %v", sub)
		}
	})

	refused := map[string]func(r *dueRig){
		"tier not invoice_allowed": func(r *dueRig) { tr := r.tiers["pro"]; tr.InvoiceAllowed = false; r.tiers["pro"] = tr },
		"archived tier":            func(r *dueRig) { tr := r.tiers["pro"]; tr.Archived = true; r.tiers["pro"] = tr },
		"unsynced price":           func(r *dueRig) { tr := r.tiers["pro"]; tr.AnnualPriceAmount = i64(1); r.tiers["pro"] = tr },
	}
	for name, edit := range refused {
		for _, signedIn := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				r := newDueRig(t)
				edit(r)
				var cookies map[string]string
				if signedIn {
					cookies = r.signedIn(t)
				}
				res := post("/checkout", invoiceForm(nil), cookies)
				if loc(res) != "/subscribe?e=invoice_tier" {
					t.Fatalf("%q", loc(res))
				}
				if len(r.st.calls) != 0 || len(r.h.mails) != 0 || len(r.h.kv) != 0 {
					t.Errorf("a refused tier made Stripe calls %d, mails %d, kv %d", len(r.st.calls), len(r.h.mails), len(r.h.kv))
				}
			})
		}
	}

	t.Run("incomplete form", func(t *testing.T) {
		r := newDueRig(t)
		for field, want := range map[string]string{"company": "fields", "country": "fields", "terms": "fields", "billing_email": "fields"} {
			res := post("/checkout", invoiceForm(url.Values{field: {""}}), r.signedIn(t))
			if loc(res) != "/subscribe?e="+want {
				t.Errorf("%s: %q", field, loc(res))
			}
		}
		if len(r.st.calls) != 0 {
			t.Error("Stripe was called")
		}
	})

	t.Run("a member with a plan gets the billing page", func(t *testing.T) {
		r := newDueRig(t)
		end := t0.AddDate(0, 6, 0)
		r.m.plans[1] = planState{Status: "active", PeriodEnd: &end}
		res := post("/checkout", invoiceForm(nil), r.signedIn(t))
		if res.Status != 409 || len(r.st.calls) != 0 {
			t.Fatalf("%d, %d calls", res.Status, len(r.st.calls))
		}
	})
}

func TestCheckoutWithoutPayInvoiceIsUnchanged(t *testing.T) {
	r := newDueRig(t)
	res := post("/checkout", checkoutForm(nil), nil)
	if res.Status != 200 || len(r.created()) != 1 || r.stripeCount("POST /v1/subscriptions") != 0 {
		t.Fatalf("%d", res.Status)
	}
}
