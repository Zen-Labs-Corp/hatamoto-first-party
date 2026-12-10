package main

import (
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	testKey  = "sk_test_abcdefghij1234"
	testHook = "whsec_abcdefghij1234"
)

func readFlowFrom(t *testing.T, settingsJSON string) flow {
	t.Helper()
	h := newFakeHost(t)
	h.settings = settingsJSON
	f, err := readFlow()
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestFlowDefaults(t *testing.T) {
	f := readFlowFrom(t, `{}`)
	if f.Currency != "GBP" || f.NewStock != "sold_out" || f.Country != "GB" || !f.InclTax || f.TaxRate != 0 {
		t.Errorf("catalogue defaults = %+v", f)
	}
	if f.TermsPath != "/terms-of-sale" || f.HoldMinutes != 30 {
		t.Errorf("terms %q hold %d", f.TermsPath, f.HoldMinutes)
	}
	if f.AutoTax || f.Promo || f.Invoice || f.Phone || f.ready() || f.testMode() {
		t.Errorf("flags must default off: %+v", f)
	}
	if f.ShopName != "" || f.OrderPrefix != "" || f.Sender != "" || f.Confirmation != "" || f.OwnerEmail != "" {
		t.Errorf("text defaults must be empty: %+v", f)
	}
}

func TestFlowReadsValues(t *testing.T) {
	f := readFlowFrom(t, `{"shop_name":"Acme","shop_country":"DE","prices_include_tax":false,"tax_rate_percent":19,
		"stripe_automatic_tax":true,"allow_promotion_codes":true,"invoice_creation":true,"collect_phone":true,
		"stripe_secret_key":"`+testKey+`","stripe_webhook_secret":"`+testHook+`","order_prefix":"HL-",
		"sender_name":"Acme Ltd","confirmation_text":"Thanks","owner_email":"owner@example.com",
		"terms_path":"/terms","hold_minutes":45}`)
	if f.ShopName != "Acme" || f.Country != "DE" || f.InclTax || f.TaxRate != 19 {
		t.Errorf("got %+v", f)
	}
	if !f.AutoTax || !f.Promo || !f.Invoice || !f.Phone || !f.ready() || !f.testMode() {
		t.Errorf("flags: %+v", f)
	}
	if f.OrderPrefix != "HL-" || f.Sender != "Acme Ltd" || f.Confirmation != "Thanks" ||
		f.OwnerEmail != "owner@example.com" || f.TermsPath != "/terms" || f.HoldMinutes != 45 {
		t.Errorf("got %+v", f)
	}
}

func TestFlowBadValuesFallBack(t *testing.T) {
	f := readFlowFrom(t, `{"shop_country":"gb","tax_rate_percent":500,"stripe_secret_key":"pk_test_abcdefghij1234",
		"stripe_webhook_secret":"nope","order_prefix":"toolongprefix1","owner_email":"not an email",
		"terms_path":"//evil.example","hold_minutes":"soon","prices_include_tax":"yes"}`)
	if f.Country != "GB" || f.TaxRate != 0 || f.StripeKey != "" || f.HookSecret != "" || f.ready() {
		t.Errorf("got %+v", f)
	}
	if f.OrderPrefix != "" || f.OwnerEmail != "" || f.TermsPath != "/terms-of-sale" || f.HoldMinutes != 30 || !f.InclTax {
		t.Errorf("got %+v", f)
	}
	if g := readFlowFrom(t, `{"terms_path":"terms"}`); g.TermsPath != "/terms-of-sale" {
		t.Errorf("relative terms path kept: %q", g.TermsPath)
	}
}

func TestFlowHoldMinutesClamp(t *testing.T) {
	for in, want := range map[string]int{"5": 30, "30": 30, "60": 60, "90": 60, "45.5": 30} {
		if f := readFlowFrom(t, `{"hold_minutes":`+in+`}`); f.HoldMinutes != want {
			t.Errorf("hold_minutes %s = %d, want %d", in, f.HoldMinutes, want)
		}
	}
}

func TestFlowTestMode(t *testing.T) {
	for key, want := range map[string]bool{
		"sk_test_abcdefghij1234": true, "rk_test_abcdefghij1234": true,
		"sk_live_abcdefghij1234": false, "rk_live_abcdefghij1234": false, "": false,
	} {
		if got := (flow{StripeKey: key}).testMode(); got != want {
			t.Errorf("testMode(%q) = %v, want %v", key, got, want)
		}
	}
}

func TestFlowReadyNeedsBothSecrets(t *testing.T) {
	if (flow{StripeKey: testKey}).ready() || (flow{HookSecret: testHook}).ready() {
		t.Error("ready with one secret")
	}
}

func TestFlowHostFailure(t *testing.T) {
	newFakeHost(t) // restores callHost when the test ends
	callHost = func(string, any, any) error {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
	}
	if _, err := readFlow(); err == nil {
		t.Error("readFlow must fail when the host does")
	}
}

func TestFlowNeverFormatsSecrets(t *testing.T) {
	f := flow{StripeKey: testKey, HookSecret: testHook}
	for _, out := range []string{fmt.Sprint(f), fmt.Sprintf("%v", f), fmt.Sprintf("%+v", f), fmt.Sprintf("%#v", f), fmt.Sprintf("%s", f)} {
		if strings.Contains(out, "abcdefghij") {
			t.Errorf("formatted flow leaks a secret: %q", out)
		}
	}
}
