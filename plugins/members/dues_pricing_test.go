package main

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// pricingPage renders the /subscribe section from the tier rows and settings
// JSON the way the page filter fills it.
func pricingPage(t *testing.T, settingsJSON string, rows ...tier) (string, map[string]any) {
	t.Helper()
	h, _ := site(t)
	h.settings = settingsJSON
	m := h.useTiers()
	for _, tt := range rows {
		tt.ID = int64(len(m.rows) + 1)
		m.rows = append(m.rows, &tt)
	}
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	c := pricingContent(nil, "/posts/a", s)
	if c == nil {
		t.Fatal("no pricing content")
	}
	return renderSection(t, "members_pricing", c), c
}

const stripeSettingsJSON = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`

func monthlyYearlyTiers() []tier {
	return []tier{
		{Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(900), Annual: i64(9000), TrialDays: 14, Benefits: "Archive\nChat"},
		{Slug: "team", Name: "Team", Currency: "EUR", Monthly: i64(2000), Annual: i64(20000)},
	}
}

// A site on the defaults gets the markup it had before invoices existed.
func TestPricingDefaultsByteIdentical(t *testing.T) {
	for name, settings := range map[string]string{"ready": stripeSettingsJSON, "not ready": `{}`} {
		out, _ := pricingPage(t, settings, monthlyYearlyTiers()...)
		golden := "testdata/pricing_default_" + strings.ReplaceAll(name, " ", "_") + ".html"
		if os.Getenv("WRITE_GOLDEN") != "" {
			if err := os.WriteFile(golden, []byte(out), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(golden)
		if err != nil {
			t.Fatal(err)
		}
		if out != string(want) {
			t.Errorf("%s: the default /subscribe markup changed:\n%s", name, out)
		}
	}
}

func TestPricingAnnualOnly(t *testing.T) {
	out, c := pricingPage(t, stripeSettingsJSON,
		tier{Slug: "full", Name: "Full", Currency: "GBP", Annual: i64(48000)},
		tier{Slug: "assoc", Name: "Associate", Currency: "GBP", Annual: i64(12000)})
	if c["annual_only"] != true {
		t.Fatalf("annual_only %v", c["annual_only"])
	}
	for _, w := range []string{`<input type="hidden" name="interval" value="year">`, "GBP 480 per year", "GBP 120 per year"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
	for _, bad := range []string{`id="hm-int-m"`, `id="hm-int-y"`, "Monthly", "Yearly", "a month", "type=\"radio\" name=\"interval\""} {
		if strings.Contains(out, bad) {
			t.Errorf("annual-only page holds %q: %s", bad, out)
		}
	}
	// One monthly tier brings the toggle back.
	out, c = pricingPage(t, stripeSettingsJSON, tier{Slug: "full", Name: "Full", Currency: "GBP", Annual: i64(48000)}, tier{Slug: "m", Name: "M", Currency: "GBP", Monthly: i64(100)})
	if c["annual_only"] != false || !strings.Contains(out, "hm-int-m") {
		t.Errorf("toggle gone with a monthly tier: %s", out)
	}
}

func TestPricingFreeSignupOff(t *testing.T) {
	out, _ := pricingPage(t, `{"free_signup":false,"stripe_secret_key":"`+testStripeKey+`"}`, monthlyYearlyTiers()...)
	for _, bad := range []string{"Join free", "<strong>Free</strong>", "join=1"} {
		if strings.Contains(out, bad) {
			t.Errorf("free card still there (%q): %s", bad, out)
		}
	}
	if !strings.Contains(out, "<strong>Pro</strong>") || !strings.Contains(out, "Already a subscriber?") {
		t.Errorf("paid cards or sign-in link lost: %s", out)
	}
}

func invoiceTiers() []tier {
	return []tier{
		{Slug: "full", Name: "Full", Currency: "GBP", Annual: i64(48000), AnnualPriceID: "price_y1", AnnualPriceAmount: i64(48000), PriceCurrency: "GBP", InvoiceAllowed: true},
		{Slug: "card", Name: "Card only", Currency: "GBP", Annual: i64(12000), AnnualPriceID: "price_y2", AnnualPriceAmount: i64(12000), PriceCurrency: "GBP"},
	}
}

func TestPricingInvoiceForm(t *testing.T) {
	out, c := pricingPage(t, `{"invoice_days_until_due":45,"stripe_secret_key":"`+testStripeKey+`"}`, invoiceTiers()...)
	noScript(t, out)
	form := c["invoice_form"].(map[string]any)
	if form["days"] != 45 || len(form["countries"].([]map[string]any)) < 200 {
		t.Fatalf("invoice_form %v", form["days"])
	}
	if n := strings.Count(out, "<form"); n != 1 {
		t.Fatalf("%d forms, want the one checkout form", n)
	}
	formEnd := strings.Index(out, "</form>")
	for _, w := range []string{`name="pay" value="card"`, `name="pay" value="invoice"`, `<details class="hm-inv">`, "Send an invoice", `name="company"`, `name="billing_email"`,
		`name="line1"`, `name="line2"`, `name="city"`, `name="postcode"`, `<select name="country"`, `<option value="GB">United Kingdom</option>`, `name="tax_number"`,
		`name="terms" value="1"`, "Invoice issued by Stripe, payable by card or bank transfer within 45 days.", "Invoice available", `name="email"`, `name="tier" value="full"`} {
		i := strings.Index(out, w)
		if i < 0 || i > formEnd {
			t.Errorf("%q is missing or outside the form", w)
		}
	}
	if strings.Count(out, "Invoice available") != 1 {
		t.Error("only the invoice tier is badged")
	}
	for _, in := range regexp.MustCompile(`<(input|select)[^>]*>`).FindAllString(out, -1) {
		if strings.Contains(in, "required") && !strings.Contains(in, `name="email"`) {
			t.Errorf("a field other than the sign-in email is required (the card button must submit): %s", in)
		}
	}
	if strings.Contains(out, "Continue to checkout") {
		t.Error("the single button is still there")
	}
	// No invoice tier: today's single button.
	out, c = pricingPage(t, stripeSettingsJSON, monthlyYearlyTiers()...)
	if c["invoice_form"] != nil || strings.Contains(out, "Send an invoice") || !strings.Contains(out, "Continue to checkout") {
		t.Errorf("invoice form without an invoice tier: %s", out)
	}
	// Payments not set up: no form at all.
	out, c = pricingPage(t, `{}`, invoiceTiers()...)
	if c["invoice_form"] != nil || strings.Contains(out, "Send an invoice") {
		t.Errorf("invoice form without payments: %s", out)
	}
}

func TestPricingInvoiceNotices(t *testing.T) {
	_, c := pricingPage(t, stripeSettingsJSON, invoiceTiers()...)
	nonce := newToken()
	invoiceNotice(c, map[string]string{"e": "vat"}, "")
	out := renderSection(t, "members_pricing", c)
	if !strings.Contains(out, "Check the VAT number") || !strings.Contains(out, `<details class="hm-inv" open>`) {
		t.Errorf("vat state: %s", out)
	}
	for e, want := range map[string]string{"invoice": "could not be sent", "fields": "tick the box", "invoice_tier": "cannot be paid by invoice"} {
		_, c := pricingPage(t, stripeSettingsJSON, invoiceTiers()...)
		invoiceNotice(c, map[string]string{"e": e}, "")
		if out := renderSection(t, "members_pricing", c); !strings.Contains(out, want) {
			t.Errorf("e=%s: missing %q", e, want)
		}
	}
	_, c = pricingPage(t, stripeSettingsJSON, invoiceTiers()...)
	if err := callHost(sdk.FnKVSet, map[string]any{"key": sentKey(nonce), "value": "grace@example.com", "ttl_seconds": 900}, nil); err != nil {
		t.Fatal(err)
	}
	invoiceNotice(c, map[string]string{"sent": "invoice"}, nonce)
	out = renderSection(t, "members_pricing", c)
	if !strings.Contains(out, "Check your email.") || !strings.Contains(out, "grace@example.com") {
		t.Errorf("sent state: %s", out)
	}
	// An unknown e value shows nothing, and a page without the form ignores both.
	_, c = pricingPage(t, stripeSettingsJSON, monthlyYearlyTiers()...)
	invoiceNotice(c, map[string]string{"e": "vat", "sent": "invoice"}, nonce)
	if strings.Contains(renderSection(t, "members_pricing", c), "VAT") {
		t.Error("notice without an invoice form")
	}
}
