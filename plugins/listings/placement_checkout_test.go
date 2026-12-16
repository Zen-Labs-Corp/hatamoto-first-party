package main

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	stripeSettings = `{"alerts_path":"/account","stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	sessionsURL    = "POST https://api.stripe.com/v1/checkout/sessions"
)

// checkoutHost answers a signed-in manager of p1 (categories catA, area ar1)
// and plan 3 (a category plan for catA, 2900 GBP). full makes the slot SQL
// answer null.
func checkoutHost(t *testing.T, manager, full bool) (*fakeHost, *stripeFake, []byte) {
	h, _, key := suggestHost(t, nil, manager)
	h.settings = stripeSettings
	f := useStripe(h)
	f.answers[sessionsURL] = [2]string{"200", `{"id":"cs_test_abc123","url":"https://checkout.stripe.com/c/pay/cs_test_abc123"}`}
	base := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM lst_plans p, lst_entries e"):
			return `{"title":"Category spot","kind":"category","scope_ids":["` + catA + `"],"area_id":"ar1","refs":["` + catA + `","ar1"]}`, nil
		case c.sql == takeSlotSQL:
			if full {
				return `null`, nil
			}
			return `{"id":41,"slot":1,"amount_minor":2900,"currency":"GBP"}`, nil
		}
		return base(c)
	}
	return h, f, key
}

func buyForm(t *testing.T, key []byte, scope string, extra url.Values) url.Values {
	f := suggestForm(t, key, "p1", url.Values{"plan": {"3"}, "s": {scope}})
	for k, v := range extra {
		f[k] = v
	}
	return f
}

func postBuy(t *testing.T, key []byte, f url.Values, sid bool) sdk.HTTPResponse {
	t.Helper()
	var cookies map[string]string
	if sid {
		cookies = map[string]string{"sid": testSID}
	}
	return serveSessionPost(contributorFormReq("/checkout", f, cookies), buyPlacement)
}

func TestBuyPlacementRefusals(t *testing.T) {
	cases := []struct {
		name    string
		host    func(t *testing.T) (*fakeHost, *stripeFake, []byte)
		scope   string
		signed  bool
		want    string
		noTake  bool
		noFetch bool
	}{
		{"signed out", func(t *testing.T) (*fakeHost, *stripeFake, []byte) { return checkoutHost(t, true, false) }, catA, false, "signed_out", true, true},
		{"not manager", func(t *testing.T) (*fakeHost, *stripeFake, []byte) { return checkoutHost(t, false, false) }, catA, true, "not_manager", true, true},
		{"scope is no category of the entry", func(t *testing.T) (*fakeHost, *stripeFake, []byte) { return checkoutHost(t, true, false) }, catB, true, "gone", true, true},
		{"area id is no category scope", func(t *testing.T) (*fakeHost, *stripeFake, []byte) { return checkoutHost(t, true, false) }, "ar1", true, "gone", true, true},
		{"full", func(t *testing.T) (*fakeHost, *stripeFake, []byte) { return checkoutHost(t, true, true) }, catA, true, "just_taken", false, true},
		{"stripe not configured", func(t *testing.T) (*fakeHost, *stripeFake, []byte) {
			h, f, k := checkoutHost(t, true, false)
			h.settings = `{}`
			return h, f, k
		}, catA, true, "pay_off", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, f, key := tc.host(t)
			r := postBuy(t, key, buyForm(t, key, tc.scope, nil), tc.signed)
			if _, v := viewOf(t, key, location(t, r)); v.K != "msg" || v.M != tc.want {
				t.Errorf("view %+v, want msg %s", v, tc.want)
			}
			if tc.noTake && len(planSQLCalls(h, "INSERT INTO lst_placements")) != 0 {
				t.Error("a refused request inserted a placement")
			}
			if tc.noFetch && len(f.calls) != 0 {
				t.Errorf("a refused request called Stripe: %d", len(f.calls))
			}
		})
	}
}

func TestBuyPlacementUsesThePlanRow(t *testing.T) {
	h, f, key := checkoutHost(t, true, false)
	r := postBuy(t, key, buyForm(t, key, catA, url.Values{"amount": {"1"}, "currency": {"usd"}, "price": {"1"}, "e": {"p1"}}), true)
	loc := location(t, r)
	path, v := viewOf(t, key, loc)
	if path != "/account" || v.K != "leave" || v.M != "41" {
		t.Fatalf("redirect %q view %+v", loc, v)
	}
	if len(f.calls) != 1 {
		t.Fatalf("stripe calls = %d, want 1", len(f.calls))
	}
	form := f.calls[0].form()
	if form.Get("line_items[0][price_data][unit_amount]") != "2900" || form.Get("line_items[0][price_data][currency]") != "gbp" ||
		form.Get("client_reference_id") != "lst-41" || form.Get("line_items[0][price_data][product_data][name]") != "Category spot" {
		t.Errorf("session form = %v", form)
	}
	ret := form.Get("success_url")
	if !strings.HasPrefix(ret, "https://shop.example/p/listings/checkout/return?b=") || !strings.HasPrefix(form.Get("cancel_url"), ret) || !strings.HasSuffix(form.Get("cancel_url"), "&x=1") {
		t.Errorf("return urls %q %q", ret, form.Get("cancel_url"))
	}
	stored := planSQLCalls(h, "SET session_id")
	if len(stored) != 1 || stored[0].args[1] != "cs_test_abc123" || stored[0].args[2] != "https://checkout.stripe.com/c/pay/cs_test_abc123" {
		t.Fatalf("stored = %+v", stored)
	}
	take := planSQLCalls(h, "WITH p AS")
	if len(take) != 1 || take[0].args[0] != int64(3) && take[0].args[0] != 3 || take[0].args[4] != "held" {
		t.Errorf("take = %+v", take)
	}
	if strings.HasPrefix(loc, "http") || strings.Contains(loc, "stripe") {
		t.Errorf("Location %q is not a same-site path", loc)
	}
	for _, l := range h.logs {
		if strings.Contains(l, testStripeKey) || strings.Contains(l, "@") {
			t.Errorf("log holds a secret: %q", l)
		}
	}
}

func TestBuyPlacementStripeDownCancelsTheHold(t *testing.T) {
	h, f, key := checkoutHost(t, true, false)
	f.answers[sessionsURL] = [2]string{"500", `{"error":"` + testStripeKey + `"}`}
	r := postBuy(t, key, buyForm(t, key, catA, nil), true)
	if _, v := viewOf(t, key, location(t, r)); v.M != "pay_down" {
		t.Errorf("view %+v", v)
	}
	if n := len(planSQLCalls(h, "WHERE id = $1::bigint AND status = 'held'")); n != 1 {
		t.Errorf("cancel updates = %d, want 1", n)
	}
	if len(planSQLCalls(h, "SET session_id")) != 0 {
		t.Error("a session was stored")
	}
	for _, l := range h.logs {
		if strings.Contains(l, testStripeKey) {
			t.Errorf("log holds the key: %q", l)
		}
	}
}

func TestCheckoutReturn(t *testing.T) {
	h := newFakeHost(t)
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	get := func(q map[string][]string) sdk.HTTPResponse {
		return serveCheckoutReturn(sdk.HTTPRequest{Method: "GET", Pattern: "/checkout/return", Query: q})
	}
	if loc := location(t, get(nil)); loc != "/" {
		t.Errorf("no b: %q, want /", loc)
	}
	if loc := location(t, get(map[string][]string{"b": {"a.b"}, "p": {"41"}})); loc != "/" {
		t.Errorf("forged b: %q, want /", loc)
	}
	b := signBack(key, back{P: "/account"})
	for q, want := range map[string]string{"": "paid", "1": "cancel"} {
		query := map[string][]string{"b": {b}, "p": {"41"}}
		if q != "" {
			query["x"] = []string{q}
		}
		path, v := viewOf(t, key, location(t, get(query)))
		if path != "/account" || v.K != want || v.M != "41" {
			t.Errorf("x=%q: %q %+v, want %s", q, path, v, want)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("the return route touched the database: %d calls", len(h.dbCalls()))
	}
}

func TestNoCardFieldsInSections(t *testing.T) {
	files, _ := filepath.Glob("sections/*.html")
	card := regexp.MustCompile(`(?i)name="[^"]*(card|cvc|cvv|expiry|pan)[^"]*"|autocomplete="cc-`)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if card.Match(raw) {
			t.Errorf("%s has a card input", f)
		}
	}
}
