package main

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

const ledgerSessionURL = "POST https://api.stripe.com/v1/checkout/sessions"

func testLedgerSession() ledgerSessionIn {
	return ledgerSessionIn{
		CreditID: 12, Currency: "GBP",
		Lines:      []ledgerLine{{"Five entries", 9900}},
		SuccessURL: "https://example.test/post-a-job?s=cs_x", CancelURL: "https://example.test/post-a-job",
		ExpiresAt: time.Date(2027, 1, 1, 13, 0, 0, 0, time.UTC),
	}
}

func TestStripeCreateLedgerSession(t *testing.T) {
	_, f := stripeHost(t)
	f.answers[ledgerSessionURL] = [2]string{"200", `{"id":"cs_test_abc123","url":"https://checkout.stripe.com/c/pay/cs_test_abc123"}`}
	in := testLedgerSession()
	in.Lines = append(in.Lines, ledgerLine{"Featured week", 1500})
	in.Email = "buyer@example.test"
	id, page, err := stripeCreateLedgerSession(testStripeKey, in, stripeDeadline{})
	if err != nil || id != "cs_test_abc123" || page != "https://checkout.stripe.com/c/pay/cs_test_abc123" {
		t.Fatalf("got %q %q %v", id, page, err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("%d calls", len(f.calls))
	}
	c := f.calls[0]
	form := c.form()
	for k, want := range map[string]string{
		"mode": "payment", "allow_promotion_codes": "true", "adaptive_pricing[enabled]": "false",
		"line_items[0][quantity]": "1", "line_items[0][price_data][currency]": "gbp", "line_items[0][price_data][unit_amount]": "9900",
		"line_items[0][price_data][product_data][name]": "Five entries",
		"line_items[1][quantity]":                       "1", "line_items[1][price_data][unit_amount]": "1500",
		"line_items[1][price_data][product_data][name]": "Featured week",
		"client_reference_id":                           "lcr-12", "metadata[credit_id]": "12", "customer_email": "buyer@example.test",
		"expires_at": strconv.FormatInt(in.ExpiresAt.Unix(), 10),
	} {
		if form.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, form.Get(k), want)
		}
	}
	for k := range form {
		if strings.Contains(k, "placement") || strings.Contains(k, "card") || strings.Contains(k, "payment_method") {
			t.Errorf("unexpected field %s", k)
		}
	}
	if form.Has("automatic_tax[enabled]") || form.Has("invoice_creation[enabled]") {
		t.Error("tax or invoice set while off")
	}
	if form.Has("line_items[2][quantity]") {
		t.Error("a third line")
	}
	if c.headers["Authorization"] != "Bearer "+testStripeKey || !strings.HasPrefix(c.headers["Idempotency-Key"], "lst-credit-12-") {
		t.Errorf("headers = %v", c.headers)
	}
}

func TestStripeCreateLedgerSessionTaxAndInvoice(t *testing.T) {
	_, f := stripeHost(t)
	f.answers[ledgerSessionURL] = [2]string{"200", `{"id":"cs_test_abc123","url":"https://checkout.stripe.com/c/pay/cs_test_abc123"}`}
	in := testLedgerSession()
	in.Tax, in.Invoice = true, true
	if _, _, err := stripeCreateLedgerSession(testStripeKey, in, stripeDeadline{}); err != nil {
		t.Fatal(err)
	}
	form := f.calls[0].form()
	if form.Get("automatic_tax[enabled]") != "true" || form.Get("invoice_creation[enabled]") != "true" {
		t.Errorf("tax %q invoice %q", form.Get("automatic_tax[enabled]"), form.Get("invoice_creation[enabled]"))
	}
	if form.Has("customer_email") {
		t.Error("an empty email was sent")
	}
}

func TestStripeCreateLedgerSessionRefusals(t *testing.T) {
	_, f := stripeHost(t)
	bad := map[string]func(*ledgerSessionIn){
		"no lines":     func(in *ledgerSessionIn) { in.Lines = nil },
		"three lines":  func(in *ledgerSessionIn) { in.Lines = append(in.Lines, in.Lines[0], in.Lines[0]) },
		"amount 0":     func(in *ledgerSessionIn) { in.Lines[0].AmountMinor = 0 },
		"amount big":   func(in *ledgerSessionIn) { in.Lines[0].AmountMinor = stripeMaxMinor + 1 },
		"currency":     func(in *ledgerSessionIn) { in.Currency = "gbp" },
		"no credit id": func(in *ledgerSessionIn) { in.CreditID = 0 },
	}
	for name, edit := range bad {
		in := testLedgerSession()
		edit(&in)
		if _, _, err := stripeCreateLedgerSession(testStripeKey, in, stripeDeadline{}); !errors.Is(err, errStripeRefused) {
			t.Errorf("%s: err = %v, want errStripeRefused", name, err)
		}
	}
	if _, _, err := stripeCreateLedgerSession("", testLedgerSession(), stripeDeadline{}); !errors.Is(err, errStripeRefused) {
		t.Errorf("no key: %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("%d calls made", len(f.calls))
	}
}

func TestStripeCreateLedgerSessionErrors(t *testing.T) {
	for _, tc := range []struct {
		name, status, body string
		want               error
	}{
		{"5xx", "503", `{}`, errStripeDown},
		{"400", "400", `{"error":"x"}`, errStripeRefused},
		{"bad json", "200", `nope`, errStripeAnswer},
		{"bad host", "200", `{"id":"cs_test_abc123","url":"https://evil.test/pay"}`, errStripeAnswer},
		{"bad id", "200", `{"id":"a/b","url":"https://checkout.stripe.com/x"}`, errStripeAnswer},
	} {
		_, f := stripeHost(t)
		f.answers[ledgerSessionURL] = [2]string{tc.status, tc.body}
		_, _, err := stripeCreateLedgerSession(testStripeKey, testLedgerSession(), stripeDeadline{})
		if err != tc.want {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
		if err != nil && strings.Contains(err.Error(), testStripeKey) {
			t.Errorf("%s: error holds the key", tc.name)
		}
	}
}
