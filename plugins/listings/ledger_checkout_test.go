package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	ledgerOfferBoth = `{"plan":{"title":"Five entries","price_minor":9900,"currency":"GBP","credits":5,"days":30,"featured_days":0},"addon":{"title":"Featured week","price_minor":1500,"currency":"GBP","credits":0,"days":30,"featured_days":7}}`
	ledgerOfferOne  = `{"plan":{"title":"Five entries","price_minor":9900,"currency":"GBP","credits":5,"days":30,"featured_days":0},"addon":null}`
)

// ledgerBuyHost is a checkout host whose credit plan query answers offer and
// whose purchase insert answers row 31.
func ledgerBuyHost(t *testing.T, offer string) (*fakeHost, *stripeFake, []byte) {
	h, f, key := checkoutHost(t, true, false)
	base := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case ledgerOfferSQL:
			return offer, nil
		case ledgerPurchaseSQL:
			return `{"id":31}`, nil
		}
		return base(c)
	}
	return h, f, key
}

func ledgerForm(t *testing.T, key []byte, extra url.Values) url.Values {
	f := suggestForm(t, key, "p1", url.Values{"cplan": {"4"}})
	for k, v := range extra {
		f[k] = v
	}
	return f
}

func postLedgerBuy(t *testing.T, key []byte, f url.Values, sid bool) sdk.HTTPResponse {
	t.Helper()
	var cookies map[string]string
	if sid {
		cookies = map[string]string{"sid": testSID}
	}
	return serveSessionPost(contributorFormReq("/checkout", f, cookies), checkoutAction)
}

func TestLedgerBuyUsesThePlanRows(t *testing.T) {
	h, f, key := ledgerBuyHost(t, ledgerOfferBoth)
	r := postLedgerBuy(t, key, ledgerForm(t, key, url.Values{"addon": {"5"}, "amount": {"1"}, "currency": {"USD"}, "price": {"1"}, "unit_amount": {"1"}}), true)
	path, v := viewOf(t, key, location(t, r))
	if path != "/account" || v.K != "leave_credits" || v.M != "31" {
		t.Fatalf("redirect view %q %+v", path, v)
	}
	if len(f.calls) != 1 {
		t.Fatalf("stripe calls = %d, want 1", len(f.calls))
	}
	form := f.calls[0].form()
	for k, want := range map[string]string{
		"line_items[0][price_data][unit_amount]": "9900", "line_items[0][price_data][currency]": "gbp",
		"line_items[1][price_data][unit_amount]": "1500", "line_items[1][price_data][product_data][name]": "Featured week",
		"client_reference_id": "lcr-31", "metadata[credit_id]": "31",
	} {
		if form.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, form.Get(k), want)
		}
	}
	ret := form.Get("success_url")
	if !strings.HasPrefix(ret, "https://shop.example/p/listings/checkout/return?b=") || !strings.HasSuffix(ret, "&s=31") || form.Get("cancel_url") != ret+"&x=1" {
		t.Errorf("return urls %q %q", ret, form.Get("cancel_url"))
	}
	ins := planSQLCalls(h, "INSERT INTO lst_credits")
	if len(ins) != 1 {
		t.Fatalf("%d purchase inserts", len(ins))
	}
	// kind, delta, plan, add-on, title, days, featured days, amount, currency
	for i, want := range []string{"entry", "5", "4", "5", "Five entries + Featured week", "30", "0", "11400", "GBP"} {
		if got := fmt.Sprint(ins[0].args[i+1]); got != want {
			t.Errorf("insert arg %d = %q, want %q", i+2, got, want)
		}
	}
	stored := planSQLCalls(h, "SET session_id")
	if len(stored) != 1 || stored[0].args[1] != "cs_test_abc123" {
		t.Errorf("stored = %+v", stored)
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "lst_placements") {
			t.Errorf("a credit purchase touched placements: %.60s", c.sql)
		}
	}
}

func TestLedgerBuyRefusals(t *testing.T) {
	cases := []struct {
		name   string
		offer  string
		form   url.Values
		signed bool
		stripe bool
		want   string
	}{
		{"signed out", ledgerOfferOne, nil, false, true, "signed_out"},
		{"stripe not configured", ledgerOfferOne, nil, true, false, "pay_off"},
		{"bad plan id", ledgerOfferOne, url.Values{"cplan": {"0"}}, true, true, "gone"},
		{"plan id with letters", ledgerOfferOne, url.Values{"cplan": {"4a"}}, true, true, "gone"},
		{"bad add-on id", ledgerOfferBoth, url.Values{"addon": {"x"}}, true, true, "gone"},
		{"plan missing", `{"plan":null,"addon":null}`, nil, true, true, "gone"},
		{"add-on missing", ledgerOfferOne, url.Values{"addon": {"5"}}, true, true, "gone"},
		{"add-on of another currency", strings.Replace(ledgerOfferBoth, `"currency":"GBP","credits":0`, `"currency":"EUR","credits":0`, 1), url.Values{"addon": {"5"}}, true, true, "gone"},
		{"add-on grants entry credits", strings.Replace(ledgerOfferBoth, `"credits":0`, `"credits":2`, 1), url.Values{"addon": {"5"}}, true, true, "gone"},
		{"add-on on a feature-only plan", strings.Replace(ledgerOfferBoth, `"credits":5`, `"credits":0`, 1), url.Values{"addon": {"5"}}, true, true, "gone"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			offer := tc.offer
			h, f, key := ledgerBuyHost(t, offer)
			if !tc.stripe {
				h.settings = `{}`
			}
			r := postLedgerBuy(t, key, ledgerForm(t, key, tc.form), tc.signed)
			if _, v := viewOf(t, key, location(t, r)); v.K != "msg" || v.M != tc.want {
				t.Errorf("view %+v, want msg %s", v, tc.want)
			}
			if len(planSQLCalls(h, "INSERT INTO lst_credits")) != 0 || len(f.calls) != 0 {
				t.Error("a refused request wrote a purchase or called Stripe")
			}
		})
	}
}

func TestLedgerBuyFeatureOnlyPlan(t *testing.T) {
	h, f, key := ledgerBuyHost(t, `{"plan":{"title":"Boost","price_minor":500,"currency":"GBP","credits":0,"days":30,"featured_days":7},"addon":null}`)
	postLedgerBuy(t, key, ledgerForm(t, key, nil), true)
	ins := planSQLCalls(h, "INSERT INTO lst_credits")
	if len(ins) != 1 || ins[0].args[1] != "feature" || fmt.Sprint(ins[0].args[2]) != "1" || len(f.calls) != 1 {
		t.Errorf("feature-only purchase = %+v", ins)
	}
}

func TestLedgerBuyTaxAndInvoiceSettings(t *testing.T) {
	h, f, key := ledgerBuyHost(t, ledgerOfferOne)
	h.settings = strings.Replace(stripeSettings, "{", `{"stripe_tax":true,"stripe_invoices":true,`, 1)
	postLedgerBuy(t, key, ledgerForm(t, key, nil), true)
	form := f.calls[0].form()
	if form.Get("automatic_tax[enabled]") != "true" || form.Get("invoice_creation[enabled]") != "true" {
		t.Errorf("tax %q invoice %q", form.Get("automatic_tax[enabled]"), form.Get("invoice_creation[enabled]"))
	}
}

func TestLedgerBuyStripeDownCancelsThePurchase(t *testing.T) {
	h, f, key := ledgerBuyHost(t, ledgerOfferOne)
	f.answers[sessionsURL] = [2]string{"503", `{}`}
	r := postLedgerBuy(t, key, ledgerForm(t, key, nil), true)
	if _, v := viewOf(t, key, location(t, r)); v.K != "msg" || v.M != "pay_down" {
		t.Errorf("view %+v, want msg pay_down", v)
	}
	if n := len(planSQLCalls(h, "SET status = 'cancelled'")); n != 1 {
		t.Errorf("%d cancellations, want 1", n)
	}
	if n := len(planSQLCalls(h, "SET session_id")); n != 0 {
		t.Error("a session was stored after a Stripe failure")
	}
}

// A form without cplan is still a placement hold.
func TestCheckoutActionKeepsPlacements(t *testing.T) {
	_, f, key := checkoutHost(t, true, false)
	r := serveSessionPost(contributorFormReq("/checkout", buyForm(t, key, catA, nil), map[string]string{"sid": testSID}), checkoutAction)
	if _, v := viewOf(t, key, location(t, r)); v.K != "leave" || v.M != "41" {
		t.Errorf("view %+v, want leave 41", v)
	}
	if got := f.calls[0].form().Get("client_reference_id"); got != "lst-41" {
		t.Errorf("client_reference_id = %q, want lst-41", got)
	}
}

func TestCheckoutReturnAnyCredits(t *testing.T) {
	h := newFakeHost(t)
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	get := func(q map[string][]string) sdk.HTTPResponse {
		return serveCheckoutReturnAny(sdk.HTTPRequest{Method: "GET", Pattern: "/checkout/return", Query: q})
	}
	b := signBack(key, back{P: "/account"})
	for x, want := range map[string]string{"": "credits_paid", "1": "credits_cancel"} {
		q := map[string][]string{"b": {b}, "s": {"31"}}
		if x != "" {
			q["x"] = []string{x}
		}
		path, v := viewOf(t, key, location(t, get(q)))
		if path != "/account" || v.K != want || v.M != "31" {
			t.Errorf("x=%q: %q %+v, want %s", x, path, v, want)
		}
	}
	if loc := location(t, get(map[string][]string{"b": {"a.b"}, "s": {"31"}})); loc != "/" {
		t.Errorf("forged b: %q, want /", loc)
	}
	if loc := location(t, get(map[string][]string{"b": {b}, "s": {"x1"}})); loc != "/account" {
		t.Errorf("bad s: %q, want the back path", loc)
	}
	// Without s the placement return answers, with its own view kinds.
	if _, v := viewOf(t, key, location(t, get(map[string][]string{"b": {b}, "p": {"41"}}))); v.K != "paid" || v.M != "41" {
		t.Errorf("placement return view %+v", v)
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("the return route touched the database: %d calls", len(h.dbCalls()))
	}
}

func TestLedgerCheckoutSQLAvoidsGuardWords(t *testing.T) {
	for _, q := range []string{ledgerOfferSQL, ledgerPurchaseSQL, ledgerCancelSQL} {
		assertGuardWords(t, q)
	}
}
