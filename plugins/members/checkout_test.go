package main

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const checkoutAnswerURL = "https://checkout.stripe.com/c/pay/cs_test_a1"

type checkoutRig struct {
	h     *fakeHost
	m     *model
	st    *stripeFake
	tiers map[string]tier
	taken int
}

func newCheckoutRig(t *testing.T) *checkoutRig {
	t.Helper()
	h, m := site(t)
	r := &checkoutRig{h: h, m: m, tiers: map[string]tier{}}
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	r.st = useStripe(t)
	r.st.answers["POST "+stripeAPI+"/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_a1","url":"` + checkoutAnswerURL + `"}`}
	h.db[sqlTierBySlug] = func(a []any) (string, int64, error) {
		if t, ok := r.tiers[argStr(a, 0)]; ok {
			return mustJSON([]tier{t}), 0, nil
		}
		return "[]", 0, nil
	}
	h.db[sqlListTiers] = func([]any) (string, int64, error) {
		var all []tier
		for _, t := range r.tiers {
			all = append(all, t)
		}
		return mustJSON(all), 0, nil
	}
	h.db[sqlFoundingTaken] = func([]any) (string, int64, error) { return mustJSON(map[string]int{"n": r.taken}), 0, nil }
	cap5 := 5
	r.tiers["pro"] = tier{ID: 1, Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(500), Annual: i64(5000), TrialDays: 14,
		MonthlyPriceID: "price_m1", MonthlyPriceAmount: i64(500), AnnualPriceID: "price_y1", AnnualPriceAmount: i64(5000), PriceCurrency: "EUR"}
	r.tiers["founding"] = tier{ID: 2, Slug: "founding", Name: "Founding", Currency: "EUR", Monthly: i64(300), Founding: true, FoundingCap: &cap5,
		MonthlyPriceID: "price_f1", MonthlyPriceAmount: i64(300), PriceCurrency: "EUR"}
	r.tiers["old"] = tier{ID: 3, Slug: "old", Name: "Old", Currency: "EUR", Monthly: i64(100), Archived: true,
		MonthlyPriceID: "price_o1", MonthlyPriceAmount: i64(100), PriceCurrency: "EUR"}
	return r
}

func checkoutForm(extra url.Values) url.Values {
	v := url.Values{"tier": {"pro"}, "interval": {"month"}, "email": {"ada@example.com"}, "from": {"/posts/margins"}}
	for k, vs := range extra {
		v[k] = vs
	}
	return v
}

func (r *checkoutRig) created() []fetched {
	var out []fetched
	for _, c := range r.st.calls {
		if c.method == "POST" && strings.HasSuffix(c.url, "/v1/checkout/sessions") {
			out = append(out, c)
		}
	}
	return out
}

func TestCheckoutSession(t *testing.T) {
	t.Run("happy path builds the session from the server row", func(t *testing.T) {
		r := newCheckoutRig(t)
		res := post("/checkout", checkoutForm(url.Values{"price": {"price_attacker"}, "trial_period_days": {"999"}}), nil)
		if res.Status != 200 || !strings.Contains(res.Body, `href="`+checkoutAnswerURL+`"`) {
			t.Fatalf("%d %s", res.Status, res.Body)
		}
		if _, ok := res.Headers["Location"]; ok {
			t.Fatal("answer has a Location header")
		}
		calls := r.created()
		if len(calls) != 1 {
			t.Fatalf("%d session calls", len(calls))
		}
		f := calls[0].form()
		want := map[string]string{
			"mode": "subscription", "line_items[0][price]": "price_m1", "line_items[0][quantity]": "1",
			"allow_promotion_codes": "true", "customer_email": "ada@example.com",
			"metadata[hm_tier]": "pro", "metadata[hm_interval]": "month", "subscription_data[metadata][hm_tier]": "pro",
			"subscription_data[trial_period_days]": "14",
			"success_url":                          "https://site.example.com/welcome?session_id={CHECKOUT_SESSION_ID}&from=%2Fposts%2Fmargins",
			"cancel_url":                           "https://site.example.com/subscribe?from=%2Fposts%2Fmargins",
		}
		for k, v := range want {
			if f.Get(k) != v {
				t.Errorf("%s = %q, want %q", k, f.Get(k), v)
			}
		}
		if f.Get("customer") != "" || f.Get("client_reference_id") != "" {
			t.Errorf("anonymous checkout carries a customer: %v", f)
		}
		if strings.Contains(calls[0].body, "price_attacker") || calls[0].headers["Idempotency-Key"] == "" {
			t.Errorf("body %s headers %v", calls[0].body, calls[0].headers)
		}
		assertNoSecrets(t, r.h.logs, testStripeKey)
		if strings.Contains(res.Body, testStripeKey) {
			t.Error("page holds the key")
		}
	})

	t.Run("annual interval uses the annual price", func(t *testing.T) {
		r := newCheckoutRig(t)
		post("/checkout", checkoutForm(url.Values{"interval": {"year"}}), nil)
		if got := r.created()[0].form().Get("line_items[0][price]"); got != "price_y1" {
			t.Fatalf("price %q", got)
		}
	})

	t.Run("a from that is not a same-site path becomes the root", func(t *testing.T) {
		for _, from := range []string{"https://evil.example", "//evil.example", "/\\evil.example", "javascript:alert(1)", ""} {
			r := newCheckoutRig(t)
			post("/checkout", checkoutForm(url.Values{"from": {from}}), nil)
			f := r.created()[0].form()
			if !strings.HasSuffix(f.Get("success_url"), "&from=%2F") || !strings.HasSuffix(f.Get("cancel_url"), "?from=%2F") {
				t.Errorf("from %q: %s %s", from, f.Get("success_url"), f.Get("cancel_url"))
			}
		}
	})

	t.Run("refused choices make no Stripe call", func(t *testing.T) {
		cases := map[string]url.Values{
			"unknown tier":     {"tier": {"nope"}},
			"bad slug":         {"tier": {"Pro;"}},
			"archived tier":    {"tier": {"old"}},
			"interval week":    {"interval": {"week"}},
			"interval missing": {"interval": {""}},
			"year not sold":    {"tier": {"founding"}, "interval": {"year"}},
			"bad email":        {"email": {"nope"}},
		}
		for name, extra := range cases {
			r := newCheckoutRig(t)
			res := post("/checkout", checkoutForm(extra), nil)
			if res.Status != 422 || len(r.st.calls) != 0 {
				t.Errorf("%s: status %d, %d calls", name, res.Status, len(r.st.calls))
			}
		}
	})

	t.Run("a price that is not the one on offer is refused", func(t *testing.T) {
		r := newCheckoutRig(t)
		pro := r.tiers["pro"]
		pro.Monthly = i64(900) // edited, not synced yet
		r.tiers["pro"] = pro
		if res := post("/checkout", checkoutForm(nil), nil); res.Status != 422 || len(r.st.calls) != 0 {
			t.Fatalf("status %d, %d calls", res.Status, len(r.st.calls))
		}
	})

	t.Run("a founding tier at its cap is full", func(t *testing.T) {
		r := newCheckoutRig(t)
		r.taken = 5
		res := post("/checkout", checkoutForm(url.Values{"tier": {"founding"}}), nil)
		if res.Status != 422 || len(r.st.calls) != 0 || !strings.Contains(res.Body, "full") {
			t.Fatalf("status %d body %s", res.Status, res.Body)
		}
		r.taken = 4
		if res := post("/checkout", checkoutForm(url.Values{"tier": {"founding"}}), nil); res.Status != 200 {
			t.Fatalf("below the cap: %d", res.Status)
		}
	})

	t.Run("no key stored is the same notice even when the site address is unknown", func(t *testing.T) {
		r := newCheckoutRig(t)
		r.h.settings = `{}`
		r.h.hostErr[sdk.FnEntitiesGet] = &sdk.HostError{Code: sdk.ErrInternal, Message: "x"}
		res := post("/checkout", checkoutForm(nil), nil)
		if res.Status != 200 || !strings.Contains(res.Body, "Payments are not set up") {
			t.Fatalf("%d %s", res.Status, res.Body)
		}
	})

	t.Run("no key stored says payments are not set up and calls nobody", func(t *testing.T) {
		r := newCheckoutRig(t)
		r.h.settings = `{}`
		res := post("/checkout", checkoutForm(nil), nil)
		if !strings.Contains(res.Body, "Payments are not set up") || len(r.st.calls) != 0 || strings.Contains(res.Body, "checkout.stripe.com") {
			t.Fatalf("%d %s calls %d", res.Status, res.Body, len(r.st.calls))
		}
		if len(r.h.callsOf(sdk.FnHTTPFetch)) != 0 {
			t.Fatal("fetched")
		}
	})

	t.Run("a foreign Origin is refused, the site's own is accepted", func(t *testing.T) {
		r := newCheckoutRig(t)
		req := formReq("/checkout", checkoutForm(nil), nil)
		req.Headers["origin"] = "https://evil.example"
		if res := do(req); res.Status != 403 || len(r.st.calls) != 0 {
			t.Fatalf("foreign: %d", res.Status)
		}
		req.Headers["origin"] = "https://site.example.com"
		if res := do(req); res.Status != 200 {
			t.Fatalf("own: %d", res.Status)
		}
	})

	t.Run("a wrong content type is refused", func(t *testing.T) {
		r := newCheckoutRig(t)
		req := formReq("/checkout", checkoutForm(nil), nil)
		req.Headers["content-type"] = "application/json"
		if res := do(req); res.Status != 415 || len(r.st.calls) != 0 {
			t.Fatalf("%d", res.Status)
		}
	})

	t.Run("an answer URL on another host gives no link", func(t *testing.T) {
		for _, bad := range []string{"https://evil.example/pay", "http://checkout.stripe.com/x", "https://checkout.stripe.com:444/x", ""} {
			r := newCheckoutRig(t)
			r.st.answers["POST "+stripeAPI+"/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_a1","url":"` + bad + `"}`}
			res := post("/checkout", checkoutForm(nil), nil)
			if res.Status == 200 || strings.Contains(res.Body, "href=\""+bad) && bad != "" || strings.Contains(res.Body, "Continue to secure checkout") {
				t.Errorf("%q: %d %s", bad, res.Status, res.Body)
			}
			if _, ok := res.Headers["Location"]; ok {
				t.Error("Location header")
			}
		}
	})

	t.Run("a Stripe failure is a notice without Stripe's text", func(t *testing.T) {
		r := newCheckoutRig(t)
		r.st.answers["POST "+stripeAPI+"/v1/checkout/sessions"] = [2]string{"402", `{"error":"` + testStripeKey + `"}`}
		res := post("/checkout", checkoutForm(nil), nil)
		if res.Status != 503 || strings.Contains(res.Body, testStripeKey) {
			t.Fatalf("%d %s", res.Status, res.Body)
		}
		assertNoSecrets(t, r.h.logs, testStripeKey)
	})

	t.Run("a signed-in member checks out under their own address and customer", func(t *testing.T) {
		r := newCheckoutRig(t)
		r.m.members = append(r.m.members, &memberRow{ID: 9, Email: "grace@example.com", Status: "active"})
		raw, _, err := createSession(9)
		if err != nil {
			t.Fatal(err)
		}
		res := post("/checkout", checkoutForm(url.Values{"email": {"other@example.com"}}), map[string]string{"s": raw})
		f := r.created()[0].form()
		if res.Status != 200 || f.Get("customer_email") != "grace@example.com" || f.Get("client_reference_id") != "9" || f.Get("customer") != "" {
			t.Fatalf("%d %v", res.Status, f)
		}
		r.m.plans[9] = planState{CustomerID: "cus_test9"}
		r.st.calls = nil
		post("/checkout", checkoutForm(nil), map[string]string{"s": raw})
		f = r.created()[0].form()
		if f.Get("customer") != "cus_test9" || f.Get("customer_email") != "" {
			t.Fatalf("%v", f)
		}
	})

	t.Run("a member with a live subscription is sent to Manage billing", func(t *testing.T) {
		r := newCheckoutRig(t)
		r.m.members = append(r.m.members, &memberRow{ID: 9, Email: "grace@example.com", Status: "active"})
		raw, _, err := createSession(9)
		if err != nil {
			t.Fatal(err)
		}
		since := now().Add(-time.Hour)
		lapsed := now().AddDate(0, 0, -30)
		cases := []struct {
			plan planState
			live bool
		}{
			{planState{Tier: "pro", Status: "active", CustomerID: "cus_test9"}, true},
			{planState{Tier: "pro", Status: "trialing", CustomerID: "cus_test9"}, true},
			{planState{Tier: "pro", Status: "past_due", PastDueSince: &since, CustomerID: "cus_test9"}, true},
			{planState{Tier: "pro", Status: "past_due", PastDueSince: &lapsed, CustomerID: "cus_test9"}, false},
			{planState{Tier: "pro", Status: "canceled", PeriodEnd: &since, CustomerID: "cus_test9"}, false},
			{planState{CompTier: "pro", CustomerID: "cus_test9"}, false},
		}
		for _, c := range cases {
			r.m.plans[9] = c.plan
			r.st.calls = nil
			res := post("/checkout", checkoutForm(nil), map[string]string{"s": raw})
			if c.live {
				if res.Status != 409 || len(r.st.calls) != 0 || !strings.Contains(res.Body, portalPath) {
					t.Errorf("%+v: %d calls %d %s", c.plan, res.Status, len(r.st.calls), res.Body)
				}
			} else if res.Status != 200 || len(r.created()) != 1 {
				t.Errorf("%+v: %d calls %d", c.plan, res.Status, len(r.created()))
			}
		}
	})

	t.Run("the same choice twice sends the same idempotency key", func(t *testing.T) {
		r := newCheckoutRig(t)
		post("/checkout", checkoutForm(nil), nil)
		post("/checkout", checkoutForm(nil), nil)
		post("/checkout", checkoutForm(url.Values{"interval": {"year"}}), nil)
		c := r.created()
		if c[0].headers["Idempotency-Key"] != c[1].headers["Idempotency-Key"] || c[0].headers["Idempotency-Key"] == c[2].headers["Idempotency-Key"] {
			t.Fatalf("keys %q %q %q", c[0].headers["Idempotency-Key"], c[1].headers["Idempotency-Key"], c[2].headers["Idempotency-Key"])
		}
	})
}

func (r *checkoutRig) addTier(t tier) {
	t.Currency, t.PriceCurrency = "EUR", "EUR"
	r.tiers[t.Slug] = t
}

func quarterTier(slug string) tier {
	return tier{ID: 10, Slug: slug, Name: "Quarter", Quarterly: i64(900), QuarterlyPriceID: "price_q1", QuarterlyPriceAmount: i64(900)}
}

func TestCheckoutQuarter(t *testing.T) {
	r := newCheckoutRig(t)
	q := quarterTier("box")
	q.Monthly, q.MonthlyPriceID, q.MonthlyPriceAmount = i64(400), "price_bm", i64(400)
	r.addTier(q)
	post("/checkout", checkoutForm(url.Values{"tier": {"box"}, "interval": {"quarter"}}), nil)
	calls := r.created()
	if len(calls) != 1 {
		t.Fatalf("%d session calls", len(calls))
	}
	f := calls[0].form()
	if f.Get("line_items[0][price]") != "price_q1" || f.Get("metadata[hm_interval]") != "quarter" {
		t.Fatalf("form %v", f)
	}
}

func TestCheckoutQuarterFallback(t *testing.T) {
	t.Run("a quarter-only tier charges its own period", func(t *testing.T) {
		r := newCheckoutRig(t)
		r.addTier(quarterTier("box"))
		post("/checkout", checkoutForm(url.Values{"tier": {"box"}, "interval": {"month"}}), nil)
		f := r.created()[0].form()
		if f.Get("line_items[0][price]") != "price_q1" || f.Get("metadata[hm_interval]") != "quarter" {
			t.Fatalf("form %v", f)
		}
	})
	t.Run("a month and year tier asked for quarter sells its own", func(t *testing.T) {
		r := newCheckoutRig(t)
		post("/checkout", checkoutForm(url.Values{"interval": {"quarter"}}), nil)
		f := r.created()[0].form()
		if f.Get("line_items[0][price]") != "price_m1" || f.Get("metadata[hm_interval]") != "month" {
			t.Fatalf("form %v", f)
		}
	})
	t.Run("a period the tier sells but has not synced is not swapped", func(t *testing.T) {
		for name, stale := range map[string]func(*tier){
			"stale amount": func(q *tier) { q.MonthlyPriceAmount = i64(300) },
			"no price id":  func(q *tier) { q.MonthlyPriceID = "" },
		} {
			r := newCheckoutRig(t)
			q := quarterTier("box")
			q.Monthly, q.MonthlyPriceID, q.MonthlyPriceAmount = i64(400), "price_bm", i64(400)
			stale(&q)
			r.addTier(q)
			res := post("/checkout", checkoutForm(url.Values{"tier": {"box"}, "interval": {"month"}}), nil)
			if res.Status != 422 || len(r.created()) != 0 {
				t.Errorf("%s: status %d, %d session calls", name, res.Status, len(r.created()))
			}
		}
	})
	t.Run("the page and checkout agree for a tier without the asked period", func(t *testing.T) {
		r := newCheckoutRig(t)
		r.addTier(quarterTier("box"))
		twelve := tier{ID: 11, Slug: "twelve", Name: "Twelve", Annual: i64(9000), AnnualPriceID: "price_t12", AnnualPriceAmount: i64(9000)}
		r.addTier(twelve)
		r.h.db[sqlListTiers] = func([]any) (string, int64, error) { return mustJSON([]tier{r.tiers["box"], r.tiers["twelve"]}), 0, nil }
		cards := pricingContent(nil, "/", settings{})["tiers"].([]map[string]any)
		if cards[1]["monthly"] != cards[1]["annual"] || cards[1]["monthly"] == "" {
			t.Fatalf("page shows %v", cards[1])
		}
		post("/checkout", checkoutForm(url.Values{"tier": {"twelve"}, "interval": {"month"}}), nil)
		calls := r.created()
		if len(calls) != 1 {
			t.Fatalf("%d session calls", len(calls))
		}
		if f := calls[0].form(); f.Get("line_items[0][price]") != "price_t12" || f.Get("metadata[hm_interval]") != "year" {
			t.Fatalf("form %v", f)
		}
	})
	t.Run("tiers without a 3-month price keep the old answers", func(t *testing.T) {
		r := newCheckoutRig(t)
		post("/checkout", checkoutForm(url.Values{"interval": {"year"}}), nil)
		if got := r.created()[0].form().Get("line_items[0][price]"); got != "price_y1" {
			t.Fatalf("price %q", got)
		}
		res := post("/checkout", checkoutForm(url.Values{"tier": {"founding"}, "interval": {"year"}}), nil)
		if res.Status != 422 || len(r.created()) != 1 {
			t.Fatalf("%d, %d calls", res.Status, len(r.created()))
		}
	})
}

func TestCheckoutNeedsConfirm(t *testing.T) {
	r := newCheckoutRig(t)
	c := quarterTier("box")
	c.ConfirmText = "I am over 18"
	r.addTier(c)
	res := post("/checkout", checkoutForm(url.Values{"tier": {"box"}, "interval": {"quarter"}}), nil)
	if res.Status != 422 || len(r.created()) != 0 || len(r.st.calls) != 0 {
		t.Fatalf("%d, %d calls", res.Status, len(r.st.calls))
	}
	res = post("/checkout", checkoutForm(url.Values{"tier": {"box"}, "interval": {"quarter"}, "confirm_box": {"1"}}), nil)
	if res.Status != 200 || len(r.created()) != 1 {
		t.Fatalf("%d, %d calls", res.Status, len(r.created()))
	}
}

func TestCheckoutDelivery(t *testing.T) {
	both := func() *checkoutRig {
		r := newCheckoutRig(t)
		d := quarterTier("box")
		d.IncludesDelivery, d.PickupAllowed, d.DeliveryCountries = true, true, []string{"GB", "IE"}
		r.addTier(d)
		return r
	}
	form := func(fulfil string, extra url.Values) url.Values {
		v := checkoutForm(url.Values{"tier": {"box"}, "interval": {"quarter"}})
		if fulfil != "" {
			v.Set("fulfil_box", fulfil)
		}
		for k, vs := range extra {
			v[k] = vs
		}
		return v
	}
	t.Run("delivery sends the countries from the tier row", func(t *testing.T) {
		r := both()
		post("/checkout", form("delivery", url.Values{"delivery_countries": {"US"}}), nil)
		f := r.created()[0].form()
		if f.Get("shipping_address_collection[allowed_countries][0]") != "GB" || f.Get("shipping_address_collection[allowed_countries][1]") != "IE" ||
			f.Get("shipping_address_collection[allowed_countries][2]") != "" || f.Get("metadata[hm_fulfil]") != "delivery" ||
			f.Get("subscription_data[metadata][hm_fulfil]") != "delivery" {
			t.Fatalf("form %v", f)
		}
	})
	t.Run("pickup sends no address collection", func(t *testing.T) {
		r := both()
		post("/checkout", form("pickup", nil), nil)
		f := r.created()[0].form()
		if f.Get("metadata[hm_fulfil]") != "pickup" {
			t.Fatalf("form %v", f)
		}
		for k := range f {
			if strings.HasPrefix(k, "shipping_address_collection") {
				t.Fatalf("pickup carries %s", k)
			}
		}
	})
	t.Run("a missing or unknown choice is refused before Stripe", func(t *testing.T) {
		for _, v := range []string{"", "ship", "Delivery"} {
			r := both()
			res := post("/checkout", form(v, nil), nil)
			if res.Status != 422 || len(r.st.calls) != 0 {
				t.Errorf("%q: %d, %d calls", v, res.Status, len(r.st.calls))
			}
		}
	})
	t.Run("a tier with one option needs no choice", func(t *testing.T) {
		r := newCheckoutRig(t)
		d := quarterTier("box")
		d.PickupAllowed = true
		r.addTier(d)
		post("/checkout", form("", nil), nil)
		if got := r.created()[0].form().Get("metadata[hm_fulfil]"); got != "pickup" {
			t.Fatalf("fulfil %q", got)
		}
	})
	t.Run("posted address and metadata keys change nothing", func(t *testing.T) {
		r := both()
		post("/checkout", form("delivery", nil), nil)
		post("/checkout", form("delivery", url.Values{
			"line1": {"1 Fake St"}, "country": {"US"}, "delivery_address": {"{}"},
			"shipping_address_collection[allowed_countries][0]": {"US"}, "metadata[hm_tier]": {"pro"}, "metadata[extra]": {"x"},
		}), nil)
		calls := r.created()
		if len(calls) != 2 || calls[0].body != calls[1].body {
			t.Fatalf("%d calls; bodies differ:\n%v\n%v", len(calls), calls[0].body, calls[len(calls)-1].body)
		}
	})
}
