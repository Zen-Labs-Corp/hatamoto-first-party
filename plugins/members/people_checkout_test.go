package main

import (
	"net/url"
	"strings"
	"testing"
)

// householdRig is a checkout rig with member 1 signed in and household tiers.
type householdRig struct {
	*dueRig
	cookies map[string]string
}

func newHouseholdRig(t *testing.T) *householdRig {
	t.Helper()
	r := &householdRig{dueRig: newDueRig(t)}
	r.cookies = r.signedIn(t)
	r.tiers["kids"] = tier{ID: 11, Slug: "kids", Name: "Kids", Currency: "EUR", Monthly: i64(500), Annual: i64(5000), Pricing: pricingPerson,
		MaxAge: i64Int(17), InvoiceAllowed: true, MonthlyPriceID: "price_km", MonthlyPriceAmount: i64(500),
		AnnualPriceID: "price_ky", AnnualPriceAmount: i64(5000), PriceCurrency: "EUR"}
	r.tiers["family"] = tier{ID: 12, Slug: "family", Name: "Family", Currency: "EUR", Monthly: i64(900), Pricing: pricingFamily, MaxAdults: i64Int(2),
		MonthlyPriceID: "price_fm", MonthlyPriceAmount: i64(900), PriceCurrency: "EUR"}
	r.tiers["adults"] = tier{ID: 13, Slug: "adults", Name: "Adults", Currency: "EUR", Monthly: i64(800), Pricing: pricingPerson, MinAge: i64Int(18),
		MonthlyPriceID: "price_am", MonthlyPriceAmount: i64(800), PriceCurrency: "EUR"}
	return r
}

func (r *householdRig) people(t *testing.T, tierID int64, dobs ...string) {
	t.Helper()
	for i, d := range dobs {
		dob := d
		id, err := addPerson(1, "P"+string(rune('A'+i)), &dob, ptr64(tierID), false)
		if err != nil {
			t.Fatal(err)
		}
		if d >= "2009" { // under 18 on 2027-01-01
			if err := saveConsent(1, id, "parental", true, 0); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func (r *householdRig) checkout(slug, interval string, cookies map[string]string) (int, url.Values, string) {
	res := post("/checkout", checkoutForm(url.Values{"tier": {slug}, "interval": {interval}}), cookies)
	calls := r.created()
	if len(calls) == 0 {
		return res.Status, nil, res.Body
	}
	return res.Status, calls[len(calls)-1].form(), res.Body
}

func TestHouseholdCheckout(t *testing.T) {
	t.Run("per person: quantity is the people on the membership", func(t *testing.T) {
		r := newHouseholdRig(t)
		r.people(t, 11, "2012-03-04", "2014-05-06", "2016-07-08")
		res := post("/checkout", checkoutForm(url.Values{"tier": {"kids"}, "interval": {"month"}, "quantity": {"99"}, "age": {"3"}, "dob": {"2020-01-01"},
			"line_items[0][quantity]": {"99"}}), r.cookies)
		if res.Status != 200 {
			t.Fatalf("%d %s", res.Status, res.Body)
		}
		f := r.created()[0].form()
		if f.Get("line_items[0][quantity]") != "3" || f.Get("line_items[0][price]") != "price_km" || f.Get("client_reference_id") != "1" {
			t.Errorf("form = %v", f)
		}
		if strings.Contains(r.created()[0].body, "99") {
			t.Errorf("a form value reached Stripe: %s", r.created()[0].body)
		}
	})
	t.Run("family: quantity 1", func(t *testing.T) {
		r := newHouseholdRig(t)
		r.people(t, 12, "1985-01-01", "1987-01-01", "2012-03-04", "2014-05-06")
		_, f, body := r.checkout("family", "month", r.cookies)
		if f.Get("line_items[0][quantity]") != "1" || f.Get("line_items[0][price]") != "price_fm" {
			t.Errorf("form = %v %s", f, body)
		}
	})
	refused := map[string]func(r *householdRig) (string, map[string]string){
		"a person under the tier's minimum age": func(r *householdRig) (string, map[string]string) {
			r.people(t, 13, "1985-01-01", "2016-07-08")
			return "adults", r.cookies
		},
		"a person over the tier's maximum age": func(r *householdRig) (string, map[string]string) {
			r.people(t, 11, "2012-03-04", "1985-01-01")
			return "kids", r.cookies
		},
		"no date of birth on an age-limited tier": func(r *householdRig) (string, map[string]string) {
			_, _ = addPerson(1, "Nodate", nil, ptr64(11), false)
			return "kids", r.cookies
		},
		"more adults than the family allows": func(r *householdRig) (string, map[string]string) {
			r.people(t, 12, "1985-01-01", "1987-01-01", "1990-01-01")
			return "family", r.cookies
		},
		"nobody on the membership": func(r *householdRig) (string, map[string]string) { return "kids", r.cookies },
		"a child without parental consent": func(r *householdRig) (string, map[string]string) {
			_, _ = addPerson(1, "Sam", ptrStr("2016-07-08"), ptr64(11), false)
			return "kids", r.cookies
		},
		"signed out": func(r *householdRig) (string, map[string]string) {
			r.people(t, 11, "2012-03-04")
			return "kids", nil
		},
	}
	for name, setup := range refused {
		t.Run("refused: "+name, func(t *testing.T) {
			r := newHouseholdRig(t)
			slug, cookies := setup(r)
			status, f, body := r.checkout(slug, "month", cookies)
			if status != 422 || f != nil || len(r.st.calls) != 0 {
				t.Errorf("%d, %d Stripe calls, form %v: %s", status, len(r.st.calls), f, body)
			}
		})
	}
	t.Run("a tier that is not a household tier is unchanged", func(t *testing.T) {
		r := newHouseholdRig(t)
		r.people(t, 11, "2012-03-04", "2014-05-06")
		_, f, _ := r.checkout("pro", "month", r.cookies)
		if f.Get("line_items[0][quantity]") != "1" {
			t.Errorf("quantity = %q", f.Get("line_items[0][quantity]"))
		}
	})
	t.Run("the first payment line scales with the people", func(t *testing.T) {
		r := newHouseholdRig(t)
		r.h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `","first_payment":"full"}`
		tr := r.tiers["kids"]
		tr.RenewsMonth, tr.RenewsDay, tr.ProductID = i64Int(9), i64Int(1), "prod_kids"
		r.tiers["kids"] = tr
		r.people(t, 11, "2012-03-04", "2014-05-06", "2016-07-08")
		_, f, body := r.checkout("kids", "year", r.cookies)
		if f.Get("line_items[0][quantity]") != "3" || f.Get("line_items[1][quantity]") != "3" || f.Get("line_items[1][price_data][unit_amount]") != "5000" {
			t.Errorf("form = %v %s", f, body)
		}
	})
}

func TestHouseholdInvoiceJoin(t *testing.T) {
	r := newHouseholdRig(t)
	r.people(t, 11, "2012-03-04", "2014-05-06", "2016-07-08")
	res := post("/checkout", invoiceForm(url.Values{"tier": {"kids"}, "quantity": {"99"}}), r.cookies)
	if loc(res) != "/welcome?sent=invoice&from=%2Fposts%2Fmargins" {
		t.Fatalf("%d %q", res.Status, loc(res))
	}
	var sub url.Values
	for _, c := range r.st.calls {
		if strings.HasSuffix(c.url, "/v1/subscriptions") {
			sub = c.form()
		}
	}
	if sub.Get("items[0][price]") != "price_ky" || sub.Get("items[0][quantity]") != "3" {
		t.Errorf("subscription = %v", sub)
	}
}

func TestHouseholdInvoiceJoinRefusesBadPeople(t *testing.T) {
	r := newHouseholdRig(t)
	res := post("/checkout", invoiceForm(url.Values{"tier": {"kids"}}), r.cookies)
	if loc(res) != "/subscribe?e=invoice_people" || len(r.st.calls) != 0 || len(r.prepared) != 0 {
		t.Errorf("%q, %d Stripe calls, %d prepared", loc(res), len(r.st.calls), len(r.prepared))
	}
}
