package main

import (
	"strings"
	"testing"
)

func withCreditStub(t *testing.T, m map[string]string, statement string) {
	t.Helper()
	creditStub, creditStatementStub = m, statement
	t.Cleanup(func() { creditStub, creditStatementStub, creditFail, statementCalls = nil, "", nil, 0 })
}

func sampleCredit() map[string]string {
	return map[string]string{
		"credit_show": "1", "credit_price": "£12,995.00", "credit_deposit": "£1,500.00", "credit_amount": "£11,495.00",
		"credit_monthly": "£288.67", "credit_last": "£288.47", "credit_final": "£1,000.00", "credit_fees": "£10.00",
		"credit_total": "£15,355.96", "credit_months": "48", "credit_count": "47", "credit_rate": "5%", "credit_apr": "9.9%",
		"credit_deposit_input": "1500", "credit_deposit_min": "1300", "credit_deposit_max": "9000", "credit_price_input": "10000",
		"credit_term": "",
	}
}

func TestSectionPaymentCreditFull(t *testing.T) {
	withCreditStub(t, sampleCredit(), "Credit is subject to status.")
	out := renderSection(t, "payment_estimate", map[string]any{"entry": "e1", "disclosure": "full"})
	for _, want := range []string{
		"Cash price", "Deposit", "Total amount of credit", "Duration", "47 monthly payments of", "Last monthly payment",
		"Optional final payment", "Other charges", "Total amount payable", "Fixed rate of interest", "Representative APR",
		"£12,995.00", "£1,500.00", "£11,495.00", "48 months", "£288.67", "£288.47", "£1,000.00", "£10.00", "£15,355.96", "5% a year", "9.9%",
		`name="disclosure" value="full"`, `<input type="hidden" name="entry" value="e1">`, `min="1300"`, `max="9000"`, `value="1500"`,
		`<p class="lst-credit-item lst-credit-statement">Credit is subject to status.</p>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	for _, bad := range []string{"<strong", "<b>", "<h3", `name="price"`} {
		if strings.Contains(out, bad) {
			t.Errorf("output has %q", bad)
		}
	}
	if !strings.Contains(out, "</section>") || strings.Index(out, "subject to status") > strings.Index(out, "</section>") {
		t.Error("statement is outside the section")
	}
	// Every figure sits in an element with the shared item class.
	for _, fig := range []string{"£12,995.00", "£1,500.00", "£11,495.00", "£288.67", "£288.47", "£1,000.00", "£10.00", "£15,355.96", "9.9%"} {
		ok := false
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, fig) && (strings.HasPrefix(line, `<div class="lst-credit-item">`) || strings.HasPrefix(line, `<p class="lst-credit-item`)) {
				ok = true
			}
		}
		if !ok {
			t.Errorf("figure %s is outside a lst-credit-item element", fig)
		}
	}
}

func TestSectionPaymentCreditTerms(t *testing.T) {
	// The stub answers one term for every index; the select lists every index
	// that answers, and the chosen one is marked.
	m := sampleCredit()
	m["credit_term"] = "48"
	withCreditStub(t, m, "")
	out := renderSection(t, "payment_estimate", map[string]any{"entry": "e1", "disclosure": "full"})
	if !strings.Contains(out, `<option value="48" selected>48 months</option>`) {
		t.Errorf("no selected 48 option: %s", out)
	}
	if strings.Contains(out, "lst-credit-statement") {
		t.Error("an empty statement must print nothing")
	}
}

func TestSectionPaymentCreditPriceOnly(t *testing.T) {
	withCreditStub(t, sampleCredit(), "")
	out := renderSection(t, "payment_estimate", map[string]any{"price": 10000, "disclosure": "full"})
	if !strings.Contains(out, `<input type="hidden" name="price" value="10000">`) || strings.Contains(out, `name="entry"`) {
		t.Errorf("want a hidden price and no entry: %s", out)
	}
}

func TestSectionPaymentCreditHiddenWhenUnset(t *testing.T) {
	if out := renderSection(t, "payment_estimate", map[string]any{"entry": "e1", "disclosure": "full"}); strings.TrimSpace(out) != "" {
		t.Errorf("full mode without APR must print nothing: %q", out)
	}
}

func TestSectionPaymentCreditFromSettingsAlone(t *testing.T) {
	withCreditStub(t, sampleCredit(), "")
	out := renderSection(t, "payment_estimate", map[string]any{"entry": "e1"})
	if !strings.Contains(out, "Representative example") || strings.Contains(out, "lst-pay-result") {
		t.Errorf("APR set without disclosure must show the full block: %s", out)
	}
}

func TestSectionPaymentCreditUnavailable(t *testing.T) {
	withCreditStub(t, map[string]string{"credit_state": "unavailable"}, "Credit is subject to status.")
	out := renderSection(t, "payment_estimate", map[string]any{"entry": "e1", "disclosure": "full"})
	for _, want := range []string{"lst-credit-unavailable", "Finance details are temporarily unavailable, please call us"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	for _, bad := range []string{"Cash price", "Representative APR", "lst-credit-statement", "Credit is subject to status.", "lst-pay-form", "<strong", "<b>", "<h3"} {
		if strings.Contains(out, bad) {
			t.Errorf("output has %q", bad)
		}
	}
}

func TestSectionPaymentCreditUnavailableWithoutStatement(t *testing.T) {
	withCreditStub(t, map[string]string{"credit_state": "unavailable"}, "")
	out := renderSection(t, "payment_estimate", map[string]any{"entry": "e1", "disclosure": "full"})
	if !strings.Contains(out, "lst-credit-unavailable") {
		t.Error("the fallback line is missing")
	}
	if strings.Contains(out, "lst-credit-statement") {
		t.Error("an empty statement is rendered")
	}
}
