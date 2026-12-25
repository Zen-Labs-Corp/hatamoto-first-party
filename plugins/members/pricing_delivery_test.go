package main

import (
	"strings"
	"testing"
)

func TestPricingQuarterOnlyTier(t *testing.T) {
	out, c := pricingPage(t, stripeSettingsJSON, tier{Slug: "box", Name: "Box", Currency: "EUR", Quarterly: i64(9900)})
	if c["annual_only"] == true {
		t.Fatal("a quarter-only site is not annual only")
	}
	if !strings.Contains(out, `name="interval" value="quarter"`) || strings.Contains(out, "Yearly") || strings.Contains(out, "Monthly") {
		t.Fatalf("toggle: %s", out)
	}
	if !strings.Contains(out, "every 3 months") {
		t.Fatalf("no 3-month price: %s", out)
	}
}

func TestPricingQuarterToggle(t *testing.T) {
	t.Run("month and quarter list exactly those radios", func(t *testing.T) {
		out, _ := pricingPage(t, stripeSettingsJSON,
			tier{Slug: "box", Name: "Box", Currency: "EUR", Quarterly: i64(9900)},
			tier{Slug: "std", Name: "Std", Currency: "EUR", Monthly: i64(900)})
		for _, want := range []string{`value="month" id="hm-int-m"`, `value="quarter" id="hm-int-q" checked`, `class="hm-q">EUR 99 every 3 months`} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in %s", want, out)
			}
		}
		if strings.Contains(out, `value="year"`) || strings.Contains(out, "Yearly") {
			t.Errorf("a period nobody sells is offered: %s", out)
		}
	})
	t.Run("a tier without the chosen period shows its own", func(t *testing.T) {
		_, c := pricingPage(t, stripeSettingsJSON,
			tier{Slug: "box", Name: "Box", Currency: "EUR", Quarterly: i64(9900)},
			tier{Slug: "std", Name: "Std", Currency: "EUR", Monthly: i64(900), Annual: i64(9000)})
		cards := c["tiers"].([]map[string]any)
		if cards[0]["monthly"] != cards[0]["quarterly"] || cards[0]["annual"] != cards[0]["quarterly"] {
			t.Errorf("quarter-only card %v", cards[0])
		}
		if cards[1]["quarterly"] != cards[1]["monthly"] {
			t.Errorf("month and year card %v", cards[1])
		}
	})
}

func TestPricingFulfilmentMarkup(t *testing.T) {
	out, _ := pricingPage(t, stripeSettingsJSON, tier{Slug: "box", Name: "Box", Currency: "EUR", Quarterly: i64(9900),
		IncludesDelivery: true, PickupAllowed: true, DeliveryCountries: []string{"GB"}, PickupText: "At the desk",
		ConfirmText: "I am over 18", PerksText: "Free gift", PerksCode: "PERK-CODE-1"})
	for _, want := range []string{`class="hm-fs hm-fulfil"`, `name="fulfil_box" value="delivery"`, `name="fulfil_box" value="pickup"`,
		`class="hm-confirm"`, `name="confirm_box" value="1"`, "At the desk", "United Kingdom"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	for _, bad := range []string{"PERK-CODE-1", "Free gift", "hm-perks"} {
		if strings.Contains(out, bad) {
			t.Errorf("pricing holds %q", bad)
		}
	}
	plain, _ := pricingPage(t, stripeSettingsJSON, monthlyYearlyTiers()...)
	if strings.Contains(plain, "hm-fulfil") || strings.Contains(plain, "hm-confirm") || strings.Contains(plain, "hm-q") {
		t.Error("tiers without the new fields get the new markup")
	}
}

func TestPricingFulfilmentPerTier(t *testing.T) {
	out, _ := pricingPage(t, stripeSettingsJSON,
		tier{Slug: "box", Name: "Box", Currency: "EUR", Quarterly: i64(9900), IncludesDelivery: true, PickupAllowed: true},
		tier{Slug: "post", Name: "Post", Currency: "EUR", Quarterly: i64(5400), IncludesDelivery: true, DeliveryCountries: []string{"GB"}},
		tier{Slug: "desk", Name: "Desk", Currency: "EUR", Quarterly: i64(3000), PickupAllowed: true})
	for _, want := range []string{`data-tier="box"`, `data-tier="post"`, `data-tier="desk"`, "<legend>Delivery for Box</legend>",
		`data-n="1"`, `label.hm-tier:nth-of-type(2) input:checked`, `name="fulfil_post" value="delivery" checked`, `name="fulfil_desk" value="pickup" checked`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Contains(out, `name="fulfil_box" value="delivery" checked`) || strings.Contains(out, `name="fulfil_box" value="pickup" checked`) {
		t.Error("a tier with both methods preselects one")
	}
}
