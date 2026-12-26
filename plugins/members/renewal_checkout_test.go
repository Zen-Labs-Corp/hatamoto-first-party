package main

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// datedRig is a checkout rig with a tier renewing on 1 September, now 7 December 2026.
func datedRig(t *testing.T, at time.Time, edit func(*tier)) *checkoutRig {
	t.Helper()
	r := newCheckoutRig(t)
	useClock(t, at)
	m, d := 9, 1
	club := tier{ID: 4, Slug: "club", Name: "Club", Currency: "GBP", Monthly: i64(1000), Annual: i64(18500), RenewsMonth: &m, RenewsDay: &d,
		ProductID: "prod_club", MonthlyPriceID: "price_cm", MonthlyPriceAmount: i64(1000), AnnualPriceID: "price_cy", AnnualPriceAmount: i64(18500), PriceCurrency: "GBP"}
	if edit != nil {
		edit(&club)
	}
	r.tiers["club"] = club
	return r
}

func unixOf(y, m, d int) string { return strconv.FormatInt(utc(y, m, d, 0).Unix(), 10) }

func clubForm(interval string) url.Values {
	return checkoutForm(url.Values{"tier": {"club"}, "interval": {interval}})
}

func (r *checkoutRig) onlyForm(t *testing.T) url.Values {
	t.Helper()
	calls := r.created()
	if len(calls) != 1 {
		t.Fatalf("%d session calls", len(calls))
	}
	return calls[0].form()
}

func checkKeys(t *testing.T, f url.Values, want map[string]string, absent ...string) {
	t.Helper()
	for k, v := range want {
		if f.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, f.Get(k), v)
		}
	}
	for _, k := range absent {
		if _, ok := f[k]; ok {
			t.Errorf("%s is set: %v", k, f[k])
		}
	}
}

func TestCheckoutRenewalDateProrate(t *testing.T) {
	for _, setting := range []string{"", `,"first_payment":"prorate"`} {
		r := datedRig(t, utc(2026, 12, 7, 10), nil)
		r.h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"` + setting + `}`
		post("/checkout", clubForm("year"), nil)
		checkKeys(t, r.onlyForm(t), map[string]string{
			"line_items[0][price]":                    "price_cy",
			"subscription_data[billing_cycle_anchor]": unixOf(2027, 9, 1),
			"subscription_data[proration_behavior]":   "create_prorations",
		}, "line_items[1][quantity]", "subscription_data[trial_period_days]")
	}
}

func TestCheckoutRenewalDateFull(t *testing.T) {
	r := datedRig(t, utc(2026, 12, 7, 10), nil)
	r.h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `","first_payment":"full"}`
	post("/checkout", clubForm("year"), nil)
	checkKeys(t, r.onlyForm(t), map[string]string{
		"subscription_data[billing_cycle_anchor]": unixOf(2027, 9, 1),
		"subscription_data[proration_behavior]":   "none",
		"line_items[1][price_data][currency]":     "gbp",
		"line_items[1][price_data][product]":      "prod_club",
		"line_items[1][price_data][unit_amount]":  "18500",
		"line_items[1][quantity]":                 "1",
	})
}

func TestCheckoutRenewalDateWindow(t *testing.T) {
	r := datedRig(t, utc(2027, 8, 20, 9), nil)
	r.h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `","first_payment":"full"}`
	post("/checkout", clubForm("year"), nil)
	checkKeys(t, r.onlyForm(t), map[string]string{
		"subscription_data[billing_cycle_anchor]": unixOf(2027, 9, 1),
		"subscription_data[proration_behavior]":   "none",
	}, "line_items[1][quantity]", "line_items[1][price_data][unit_amount]")
}

func TestCheckoutRenewalDateOnTheDay(t *testing.T) {
	r := datedRig(t, utc(2027, 9, 1, 15), nil)
	post("/checkout", clubForm("year"), nil)
	checkKeys(t, r.onlyForm(t), nil, "subscription_data[billing_cycle_anchor]", "subscription_data[proration_behavior]", "line_items[1][quantity]", "metadata[hm_cancel_at]")
}

func TestCheckoutRenewalMonthlyInstalments(t *testing.T) {
	r := datedRig(t, utc(2026, 12, 7, 10), func(t *tier) { t.InstalmentsEndAtRenewal = true })
	post("/checkout", clubForm("month"), nil)
	checkKeys(t, r.onlyForm(t), map[string]string{
		"line_items[0][price]":                    "price_cm",
		"subscription_data[billing_cycle_anchor]": unixOf(2027, 1, 1),
		"subscription_data[proration_behavior]":   "create_prorations",
		"metadata[hm_cancel_at]":                  unixOf(2027, 9, 1),
	})

	// On the renewal day of the month there is no stub, but the end still travels.
	r = datedRig(t, utc(2026, 12, 1, 10), func(t *tier) { t.InstalmentsEndAtRenewal = true })
	post("/checkout", clubForm("month"), nil)
	checkKeys(t, r.onlyForm(t), map[string]string{"metadata[hm_cancel_at]": unixOf(2027, 9, 1)},
		"subscription_data[billing_cycle_anchor]", "subscription_data[proration_behavior]")

	// Without the flag a dated tier bills monthly as today.
	r = datedRig(t, utc(2026, 12, 7, 10), nil)
	post("/checkout", clubForm("month"), nil)
	checkKeys(t, r.onlyForm(t), nil, "subscription_data[billing_cycle_anchor]", "metadata[hm_cancel_at]")
}

func TestCheckoutUndatedUnchanged(t *testing.T) {
	r := newCheckoutRig(t)
	useClock(t, utc(2026, 12, 7, 10))
	post("/checkout", checkoutForm(nil), nil)
	calls := r.created()
	if len(calls) != 1 {
		t.Fatalf("%d session calls", len(calls))
	}
	f := calls[0].form()
	for k := range f {
		if strings.Contains(k, "anchor") || strings.Contains(k, "proration") || strings.Contains(k, "cancel_at") || strings.HasPrefix(k, "line_items[1]") {
			t.Errorf("undated form has %s", k)
		}
	}
	want := url.Values{
		"mode": {"subscription"}, "line_items[0][price]": {"price_m1"}, "line_items[0][quantity]": {"1"}, "allow_promotion_codes": {"true"},
		"metadata[hm_tier]": {"pro"}, "metadata[hm_interval]": {"month"}, "subscription_data[metadata][hm_tier]": {"pro"},
		"success_url":                          {"https://site.example.com/welcome?session_id={CHECKOUT_SESSION_ID}&from=%2Fposts%2Fmargins"},
		"cancel_url":                           {"https://site.example.com/subscribe?from=%2Fposts%2Fmargins"},
		"customer_email":                       {"ada@example.com"},
		"subscription_data[trial_period_days]": {"14"},
	}
	if got, exp := calls[0].headers["Idempotency-Key"], idemKey("co", attemptHash(want)); got != exp {
		t.Errorf("idempotency key %q, want %q (form %v)", got, exp, f)
	}
}

func TestCheckoutIgnoresClientAmount(t *testing.T) {
	odd := url.Values{
		"amount": {"1"}, "billing_cycle_anchor": {"1"}, "anchor": {"1"}, "proration_behavior": {"attacker"},
		"cancel_at": {"1"}, "hm_cancel_at": {"1"}, "first_payment": {"attacker"}, "unit_amount": {"1"},
	}
	check := func(t *testing.T, r *checkoutRig) url.Values {
		t.Helper()
		f := r.onlyForm(t)
		if body := r.created()[0].body; strings.Contains(body, "attacker") {
			t.Errorf("body carries a client value: %s", body)
		}
		for _, k := range []string{"amount", "anchor", "cancel_at", "hm_cancel_at", "first_payment", "unit_amount"} {
			if _, ok := f[k]; ok {
				t.Errorf("client key %s reached Stripe", k)
			}
		}
		return f
	}
	t.Run("dated", func(t *testing.T) {
		r := datedRig(t, utc(2026, 12, 7, 10), nil)
		form := clubForm("year")
		for k, v := range odd {
			form[k] = v
		}
		post("/checkout", form, nil)
		f := check(t, r)
		checkKeys(t, f, map[string]string{
			"subscription_data[billing_cycle_anchor]": unixOf(2027, 9, 1),
			"subscription_data[proration_behavior]":   "create_prorations",
		}, "line_items[1][quantity]")
	})
	t.Run("dated monthly", func(t *testing.T) {
		r := datedRig(t, utc(2026, 12, 7, 10), func(t *tier) { t.InstalmentsEndAtRenewal = true })
		form := clubForm("month")
		for k, v := range odd {
			form[k] = v
		}
		post("/checkout", form, nil)
		f := check(t, r)
		checkKeys(t, f, map[string]string{"metadata[hm_cancel_at]": unixOf(2027, 9, 1), "subscription_data[billing_cycle_anchor]": unixOf(2027, 1, 1)})
	})
	t.Run("undated", func(t *testing.T) {
		r := newCheckoutRig(t)
		form := checkoutForm(nil)
		for k, v := range odd {
			form[k] = v
		}
		post("/checkout", form, nil)
		f := check(t, r)
		checkKeys(t, f, nil, "subscription_data[billing_cycle_anchor]", "subscription_data[proration_behavior]", "metadata[hm_cancel_at]")
	})
}
