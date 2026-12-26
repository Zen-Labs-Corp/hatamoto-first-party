package main

import (
	"strings"
	"testing"
)

func TestPricingNextRenewal(t *testing.T) {
	m, d := 9, 1
	dated := tier{Slug: "club", Name: "Club", Currency: "GBP", Monthly: i64(1000), Annual: i64(18500), RenewsMonth: &m, RenewsDay: &d, InstalmentsEndAtRenewal: true}
	out, _ := pricingPage(t, stripeSettingsJSON, dated, tier{Slug: "plain", Name: "Plain", Currency: "GBP", Monthly: i64(500), Annual: i64(5000)})
	for _, want := range []string{"Next renewal: 1 September 2027", "Or pay monthly: 8 payments, the last before 1 September 2027"} {
		if strings.Count(out, want) != 1 {
			t.Errorf("want %q once in:\n%s", want, out)
		}
	}
	if strings.Count(out, "Next renewal") != 1 {
		t.Errorf("undated tier shows a renewal:\n%s", out)
	}
	// The rendered page runs on the test site's clock (1 January 2027, no stub payment).
	useClock(t, utc(2026, 12, 7, 10))
	if c := tierCard(dated); c["instalments"] != "Or pay monthly: 9 payments, the last before 1 September 2027" {
		t.Errorf("dated card %v", c)
	}
	if c := tierCard(tier{Slug: "plain", Name: "Plain", Monthly: i64(500)}); c["renews"] != nil || c["instalments"] != nil {
		t.Errorf("undated card %v", c)
	}
	m2, d2 := 9, 1
	noFlag := tierCard(tier{Slug: "x", Name: "X", Monthly: i64(500), RenewsMonth: &m2, RenewsDay: &d2})
	if noFlag["renews"] != nil || noFlag["instalments"] != nil {
		t.Errorf("monthly-only card without the flag %v", noFlag)
	}
	// In the free window the member is charged on the date, not a year later.
	useClock(t, utc(2027, 8, 20, 10))
	if c := tierCard(dated); c["renews"] != "Next renewal: 1 September 2027" {
		t.Errorf("window card %v", c["renews"])
	}
	// On the date the new year is the next renewal.
	useClock(t, utc(2027, 9, 1, 10))
	if c := tierCard(dated); c["renews"] != "Next renewal: 1 September 2028" {
		t.Errorf("on-the-date card %v", c["renews"])
	}
}
