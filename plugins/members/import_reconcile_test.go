package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// reconRig is a fake Stripe account: customers by id, searchable by address,
// subscriptions by customer.
type reconRig struct {
	f         *stripeFake
	customers map[string]string // id -> JSON of GET /v1/customers/{id} (status 200)
	byEmail   map[string][]string
	listOnly  map[string][]string // answered by the list fallback, not by the search
	subs      map[string]string   // customer id -> JSON array of subscriptions
}

var reconPrices = []priceTier{
	{"supporter", "price_sup_m", "month"}, {"supporter", "price_sup_y", "year"}, {"supporter", "price_sup_q", intervalQuarter},
	{"retired", "price_old_m", "month"},
}

func newReconRig(t *testing.T) *reconRig {
	t.Helper()
	h := newFakeHost(t)
	_ = h
	useClock(t, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	r := &reconRig{f: useStripe(t), customers: map[string]string{}, byEmail: map[string][]string{}, listOnly: map[string][]string{}, subs: map[string]string{}}
	ids := func(list []string) string {
		var parts []string
		for _, id := range list {
			parts = append(parts, `{"id":"`+id+`"}`)
		}
		return `{"data":[` + strings.Join(parts, ",") + `]}`
	}
	r.f.answer = func(c fetched) ([2]string, bool) {
		u, _ := url.Parse(c.url)
		q := u.Query()
		switch {
		case u.Path == "/v1/customers/search":
			q := q.Get("query")
			for email, list := range r.byEmail {
				if q == "email:'"+searchQuote(email)+"'" {
					return [2]string{"200", ids(list)}, true
				}
			}
			return [2]string{"200", `{"data":[]}`}, true
		case u.Path == "/v1/customers":
			return [2]string{"200", ids(r.listOnly[q.Get("email")])}, true
		case strings.HasPrefix(u.Path, "/v1/customers/"):
			if body, ok := r.customers[strings.TrimPrefix(u.Path, "/v1/customers/")]; ok {
				return [2]string{"200", body}, true
			}
		case u.Path == "/v1/subscriptions":
			return [2]string{"200", `{"data":` + r.subs[q.Get("customer")] + `}`}, true
		}
		return [2]string{"404", `{"error":{"message":"No such object"}}`}, true
	}
	return r
}

func sub(id, status, price, interval string, created int64) string {
	return fmt.Sprintf(`{"id":"%s","customer":"cus_x","status":"%s","created":%d,"cancel_at_period_end":false,"items":{"data":[{"current_period_end":1830000000,"price":{"id":"%s","recurring":{"interval":"%s"}}}]}}`,
		id, status, created, price, interval)
}

func (r *reconRig) run(t *testing.T, rec stagedRow, defTier string) stripeResult {
	t.Helper()
	res, err := reconcileRow(withStripe(), rec, reconPrices, defTier, newDeadline(8*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (r *reconRig) urls() []string {
	var out []string
	for _, c := range r.f.calls {
		out = append(out, c.method+" "+c.url)
	}
	return out
}

func TestReconcile(t *testing.T) {
	t.Run("customer id hit", func(t *testing.T) {
		r := newReconRig(t)
		r.customers["cus_Abc1"] = `{"id":"cus_Abc1","email":"A@Example.com"}`
		r.subs["cus_Abc1"] = "[" + sub("sub_1", "active", "price_sup_m", "month", 10) + "]"
		res := r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: "cus_Abc1"}, "")
		if res.Outcome != "paid_found" || res.Tier != "supporter" || res.Interval != "month" || res.SubID != "sub_1" || res.CustomerID != "cus_Abc1" ||
			res.Status != "active" || res.PriceID != "price_sup_m" || res.Reason != "" {
			t.Fatalf("%+v", res)
		}
		if res.PeriodEnd == nil || res.PeriodEnd.Unix() != 1830000000 || !res.CheckedAt.Equal(now()) {
			t.Errorf("period end %v checked %v", res.PeriodEnd, res.CheckedAt)
		}
		if len(r.f.calls) != 2 {
			t.Errorf("calls: %v", r.urls())
		}
	})

	t.Run("a 3-month price is a quarter", func(t *testing.T) {
		r := newReconRig(t)
		r.customers["cus_Abc1"] = `{"id":"cus_Abc1","email":"A@Example.com"}`
		r.subs["cus_Abc1"] = "[" + strings.Replace(sub("sub_q", "active", "price_sup_q", "month", 10), `"interval":"month"`, `"interval":"month","interval_count":3`, 1) + "]"
		res := r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: "cus_Abc1"}, "")
		if res.Outcome != "paid_found" || res.Tier != "supporter" || res.Interval != intervalQuarter {
			t.Fatalf("%+v", res)
		}
		r.subs["cus_Abc1"] = "[" + sub("sub_q", "active", "price_sup_q", "month", 10) + "]" // count absent: the price still decides
		if res := r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: "cus_Abc1"}, ""); res.Interval != intervalQuarter {
			t.Errorf("by price: %+v", res)
		}
	})

	t.Run("an id of another address is not trusted", func(t *testing.T) {
		r := newReconRig(t)
		r.customers["cus_Other1"] = `{"id":"cus_Other1","email":"someone.else@example.com"}`
		r.customers["cus_NoMail1"] = `{"id":"cus_NoMail1"}`
		r.subs["cus_Other1"] = "[" + sub("sub_other", "active", "price_sup_m", "month", 10) + "]"
		r.subs["cus_NoMail1"] = r.subs["cus_Other1"]
		for _, id := range []string{"cus_Other1", "cus_NoMail1"} {
			if res := r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: id}, ""); res.Outcome != "paid_missing" || res.Reason != "not found in Stripe" {
				t.Fatalf("%s: %+v", id, res)
			}
		}
		r.byEmail["a@example.com"] = []string{"cus_Mine1"}
		r.subs["cus_Mine1"] = "[" + sub("sub_mine", "active", "price_sup_m", "month", 10) + "]"
		if res := r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: "cus_Other1"}, ""); res.Outcome != "paid_found" || res.SubID != "sub_mine" || res.CustomerID != "cus_Mine1" {
			t.Fatalf("falls back to the address: %+v", res)
		}
	})

	t.Run("id 404 then search", func(t *testing.T) {
		r := newReconRig(t)
		r.byEmail["a@example.com"] = []string{"cus_Found1"}
		r.subs["cus_Found1"] = "[" + sub("sub_2", "trialing", "price_sup_y", "year", 10) + "]"
		res := r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: "cus_Gone1"}, "")
		if res.Outcome != "paid_found" || res.CustomerID != "cus_Found1" || res.Tier != "supporter" || res.Interval != "year" {
			t.Fatalf("%+v", res)
		}
	})

	t.Run("deleted customer then search", func(t *testing.T) {
		r := newReconRig(t)
		r.customers["cus_Del1"] = `{"id":"cus_Del1","deleted":true}`
		r.byEmail["a@example.com"] = []string{"cus_Found1"}
		r.subs["cus_Found1"] = "[" + sub("sub_2", "active", "price_sup_m", "month", 10) + "]"
		if res := r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: "cus_Del1"}, ""); res.CustomerID != "cus_Found1" {
			t.Fatalf("%+v", res)
		}
	})

	t.Run("search empty then list", func(t *testing.T) {
		r := newReconRig(t)
		r.listOnly["new@example.com"] = []string{"cus_New1"}
		r.subs["cus_New1"] = "[" + sub("sub_3", "active", "price_sup_m", "month", 10) + "]"
		res := r.run(t, stagedRow{Email: "new@example.com"}, "")
		if res.Outcome != "paid_found" || res.CustomerID != "cus_New1" {
			t.Fatalf("%+v", res)
		}
		if got := r.urls(); len(got) != 3 || !strings.Contains(got[0], "/v1/customers/search") || !strings.Contains(got[1], "/v1/customers?") {
			t.Errorf("calls: %v", got)
		}
	})

	t.Run("no customer, no subscription", func(t *testing.T) {
		r := newReconRig(t)
		if res := r.run(t, stagedRow{Email: "none@example.com"}, ""); res.Outcome != "paid_missing" || res.Reason != "not found in Stripe" {
			t.Fatalf("%+v", res)
		}
		r.byEmail["a@example.com"] = []string{"cus_Empty1"}
		r.subs["cus_Empty1"] = "[]"
		if res := r.run(t, stagedRow{Email: "a@example.com"}, ""); res.Outcome != "paid_missing" || res.Reason != "no subscription" {
			t.Fatalf("%+v", res)
		}
	})

	t.Run("second hit holds the subscription", func(t *testing.T) {
		r := newReconRig(t)
		r.byEmail["a@example.com"] = []string{"cus_A1", "cus_B1"}
		r.subs["cus_A1"] = "[]"
		r.subs["cus_B1"] = "[" + sub("sub_b", "active", "price_sup_m", "month", 10) + "]"
		if res := r.run(t, stagedRow{Email: "a@example.com"}, ""); res.CustomerID != "cus_B1" {
			t.Fatalf("%+v", res)
		}
	})

	t.Run("prefers a live subscription, else the newest", func(t *testing.T) {
		r := newReconRig(t)
		r.customers["cus_M1"] = `{"id":"cus_M1","email":"A@Example.com"}`
		r.subs["cus_M1"] = "[" + sub("sub_new_dead", "canceled", "price_sup_m", "month", 300) + "," + sub("sub_live", "past_due", "price_sup_m", "month", 100) + "," +
			sub("sub_live_newer", "active", "price_sup_y", "year", 200) + "]"
		if res := r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: "cus_M1"}, ""); res.SubID != "sub_live_newer" {
			t.Fatalf("live: %+v", res)
		}
		r.subs["cus_M1"] = "[" + sub("sub_old", "canceled", "price_sup_m", "month", 100) + "," + sub("sub_new", "canceled", "price_sup_m", "month", 300) + "]"
		res := r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: "cus_M1"}, "")
		if res.SubID != "sub_new" || res.Outcome != "paid_found" || res.Reason != "stripe state canceled" || res.Status != "canceled" {
			t.Fatalf("newest: %+v", res)
		}
	})

	t.Run("archived tier price and unmapped price", func(t *testing.T) {
		r := newReconRig(t)
		r.customers["cus_P1"] = `{"id":"cus_P1","email":"A@Example.com"}`
		r.subs["cus_P1"] = "[" + sub("sub_a", "active", "price_old_m", "month", 1) + "]"
		if res := r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: "cus_P1"}, ""); res.Tier != "retired" {
			t.Fatalf("archived tier: %+v", res)
		}
		r.subs["cus_P1"] = "[" + sub("sub_a", "active", "price_other", "month", 1) + "]"
		res := r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: "cus_P1"}, "supporter")
		if res.Outcome != "paid_found" || res.Tier != "supporter" || res.Reason != "price not mapped: default tier" {
			t.Fatalf("default tier: %+v", res)
		}
		res = r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: "cus_P1"}, "")
		if res.Outcome != "paid_missing" || res.Reason != "price not mapped" {
			t.Fatalf("no default: %+v", res)
		}
	})

	t.Run("unknown subscription state", func(t *testing.T) {
		r := newReconRig(t)
		r.customers["cus_S1"] = `{"id":"cus_S1","email":"A@Example.com"}`
		r.subs["cus_S1"] = "[" + sub("sub_a", "mystery", "price_sup_m", "month", 1) + "]"
		if res := r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: "cus_S1"}, ""); res.Outcome != "paid_missing" {
			t.Fatalf("%+v", res)
		}
	})

	t.Run("quote in the address", func(t *testing.T) {
		if got := searchQuote(`o'brien\x@example.com`); got != `o\'brien\\x@example.com` {
			t.Fatalf("quoted %q", got)
		}
		r := newReconRig(t)
		r.byEmail["o'brien@example.com"] = []string{"cus_Q1"}
		r.subs["cus_Q1"] = "[" + sub("sub_q", "active", "price_sup_m", "month", 1) + "]"
		if res := r.run(t, stagedRow{Email: "o'brien@example.com"}, ""); res.CustomerID != "cus_Q1" {
			t.Fatalf("%+v", res)
		}
		raw := r.f.calls[0].url
		if !strings.Contains(raw, "query=email%3A%27o%5C%27brien%40example.com%27") {
			t.Errorf("search URL %s", raw)
		}
	})

	t.Run("a bad id never reaches a URL", func(t *testing.T) {
		r := newReconRig(t)
		for _, bad := range []string{"cus_x/../v1/charges", "cus_", "sub_abc", "cus_a b", "cus_x?expand=1"} {
			r.f.calls = nil
			res := r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: bad}, "")
			if res.Outcome != "paid_missing" {
				t.Errorf("%q: %+v", bad, res)
			}
			for _, u := range r.urls() {
				if strings.Contains(u, "cus_x") || strings.Contains(u, "sub_abc") || strings.Contains(u, "cus_a") {
					t.Errorf("%q reached a call: %s", bad, u)
				}
			}
		}
		if cusRe.MatchString("cus_x/../") || stripeIDRe.MatchString("cus_x/../") {
			t.Error("id pattern accepts a path")
		}
	})

	t.Run("only GET without body or write headers, key not leaked", func(t *testing.T) {
		r := newReconRig(t)
		r.customers["cus_G1"] = `{"id":"cus_G1","email":"A@Example.com"}`
		r.subs["cus_G1"] = "[" + sub("sub_g", "active", "price_sup_m", "month", 1) + "]"
		r.run(t, stagedRow{Email: "a@example.com", StripeCustomer: "cus_G1"}, "")
		r.run(t, stagedRow{Email: "nobody@example.com"}, "")
		if len(r.f.calls) == 0 {
			t.Fatal("no call recorded")
		}
		for _, c := range r.f.calls {
			if c.method != "GET" || c.body != "" {
				t.Errorf("%s %s body %q", c.method, c.url, c.body)
			}
			for k := range c.headers {
				if strings.EqualFold(k, "Idempotency-Key") || strings.EqualFold(k, "Content-Type") {
					t.Errorf("header %s sent", k)
				}
			}
			if c.headers["Authorization"] != "Bearer "+testStripeKey || strings.Contains(c.url, testStripeKey) {
				t.Errorf("key placement: %v %s", c.headers, c.url)
			}
		}
	})

	t.Run("provider trouble stops the row without leaking", func(t *testing.T) {
		r := newReconRig(t)
		for name, st := range map[string]string{"down": "503", "limit": "429", "refused": "401"} {
			r.f.answer = func(fetched) ([2]string, bool) { return [2]string{st, `{"error":"` + testStripeKey + `"}`}, true }
			_, err := reconcileRow(withStripe(), stagedRow{Email: "a@example.com"}, reconPrices, "", newDeadline(8*time.Second))
			if err == nil || strings.Contains(err.Error(), testStripeKey) {
				t.Errorf("%s: %v", name, err)
			}
		}
		r.f.answer = nil
		r.f.netErr = errProviderDown
		if _, err := reconcileRow(withStripe(), stagedRow{Email: "a@example.com"}, reconPrices, "", newDeadline(8*time.Second)); err != errProviderDown {
			t.Errorf("network: %v", err)
		}
		if _, err := reconcileRow(withStripe(), stagedRow{Email: "a@example.com"}, reconPrices, "", newDeadline(time.Second)); err != errNoTime {
			t.Errorf("no time: %v", err)
		}
		if _, err := reconcileRow(settings{}, stagedRow{Email: "a@example.com"}, reconPrices, "", newDeadline(8*time.Second)); err != errProviderRefused {
			t.Errorf("no key: %v", err)
		}
	})
}

func TestReconcilePriceTiers(t *testing.T) {
	got := priceTiers([]tier{
		{Slug: "a", MonthlyPriceID: "pm", QuarterlyPriceID: "pq", AnnualPriceID: "py"},
		{Slug: "b", Archived: true, MonthlyPriceID: "bm"},
		{Slug: "c"},
	})
	want := []priceTier{{"a", "pm", "month"}, {"a", "pq", intervalQuarter}, {"a", "py", "year"}, {"b", "bm", "month"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%v, want %v", got, want)
	}
}

// TestImportNoStripeWrite scans the import sources: nothing in them can
// change a Stripe account.
func TestImportNoStripeWrite(t *testing.T) {
	files, err := filepath.Glob("import_*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no import files: %v", err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, banned := range []string{"stripeCall(", `"POST"`, `"DELETE"`, `"PUT"`, `"PATCH"`, "MethodPost", "MethodDelete", "MethodPut", "MethodPatch", "Idempotency"} {
			if strings.Contains(src, banned) {
				t.Errorf("%s holds %s", f, banned)
			}
		}
		calls := strings.Count(src, "fetchJSON(")
		switch {
		case f != "import_stripe.go" && calls > 0:
			t.Errorf("%s calls fetchJSON", f)
		case f == "import_stripe.go" && calls != strings.Count(src, `fetchJSON("GET",`):
			t.Errorf("%s calls fetchJSON with another method", f)
		}
	}
}
