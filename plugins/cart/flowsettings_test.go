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
	if !f.DiscountCodes {
		t.Errorf("discount_codes must default on: %+v", f)
	}
	if f.AutoTax || f.Promo || f.Invoice || f.Phone || f.ready() || f.testMode() {
		t.Errorf("flags must default off: %+v", f)
	}
	if f.ShopName != "" || f.OrderPrefix != "" || f.Sender != "" || f.Confirmation != "" || f.OwnerEmail != "" {
		t.Errorf("text defaults must be empty: %+v", f)
	}
}

func TestFlowReviewSettings(t *testing.T) {
	f := readFlowFrom(t, `{}`)
	if f.ReviewRequests != "off" || f.ReviewAfterDays != 7 || f.NewsletterTick || f.StripeCustomer {
		t.Errorf("defaults = %+v", f)
	}
	f = readFlowFrom(t, `{"review_requests":"opt_in","review_after_days":90,"newsletter_tick":true,"stripe_customer":true}`)
	if f.ReviewRequests != "opt_in" || f.ReviewAfterDays != 60 || !f.NewsletterTick || !f.StripeCustomer {
		t.Errorf("values = %+v", f)
	}
	if f = readFlowFrom(t, `{"review_requests":"always","review_after_days":0}`); f.ReviewRequests != "off" || f.ReviewAfterDays != 1 {
		t.Errorf("bad values = %+v", f)
	}
}

func TestFlowReadsValues(t *testing.T) {
	f := readFlowFrom(t, `{"shop_name":"Acme","shop_country":"DE","prices_include_tax":false,"tax_rate_percent":19,
		"stripe_automatic_tax":true,"allow_promotion_codes":true,"invoice_creation":true,"collect_phone":true,
		"stripe_secret_key":"`+testKey+`","stripe_webhook_secret":"`+testHook+`","order_prefix":"HL-",
		"sender_name":"Acme Ltd","confirmation_text":"Thanks","owner_email":"owner@example.com",
		"terms_path":"/terms","hold_minutes":45,"discount_codes":false}`)
	if f.DiscountCodes {
		t.Errorf("discount_codes false not honoured: %+v", f)
	}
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

func TestFlowDiscoveryDefaults(t *testing.T) {
	f := readFlowFrom(t, `{}`)
	if f.WithdrawalMode != "auto" || f.WithdrawalDays != 14 || f.GraceDays != 7 || f.ReturnAddress != "" ||
		f.ReturnDays != 14 || f.RetentionYears != 6 || !f.FeedEnabled || f.DownloadLimit != 5 || f.DownloadDays != 30 {
		t.Errorf("got %+v", f)
	}
}

func TestFlowDiscoveryClamps(t *testing.T) {
	cases := []struct {
		json string
		get  func(flow) any
		want any
	}{
		{`{"retention_years":0}`, func(f flow) any { return f.RetentionYears }, 1},
		{`{"retention_years":40}`, func(f flow) any { return f.RetentionYears }, 12},
		{`{"withdrawal_days":3}`, func(f flow) any { return f.WithdrawalDays }, 14},
		{`{"withdrawal_grace_days":99}`, func(f flow) any { return f.GraceDays }, 60},
		{`{"return_days":0}`, func(f flow) any { return f.ReturnDays }, 0},
		{`{"download_limit":0}`, func(f flow) any { return f.DownloadLimit }, 1},
		{`{"download_limit":500}`, func(f flow) any { return f.DownloadLimit }, 100},
		{`{"download_limit":"x"}`, func(f flow) any { return f.DownloadLimit }, 5},
		{`{"download_limit":7}`, func(f flow) any { return f.DownloadLimit }, 7},
		{`{"download_days":0}`, func(f flow) any { return f.DownloadDays }, 1},
		{`{"download_days":9999}`, func(f flow) any { return f.DownloadDays }, 3650},
		{`{"download_days":1.5}`, func(f flow) any { return f.DownloadDays }, 30},
		{`{"download_days":90}`, func(f flow) any { return f.DownloadDays }, 90},
		{`{}`, func(f flow) any { return f.GiftExpiryMonths }, 0},
		{`{"gift_card_expiry_months":3}`, func(f flow) any { return f.GiftExpiryMonths }, 3},
		{`{"gift_card_expiry_months":-1}`, func(f flow) any { return f.GiftExpiryMonths }, 0},
		{`{"gift_card_expiry_months":121}`, func(f flow) any { return f.GiftExpiryMonths }, 120},
		{`{"gift_card_expiry_months":"x"}`, func(f flow) any { return f.GiftExpiryMonths }, 0},
		{`{}`, func(f flow) any { return f.RemindAfterMinutes }, 60},
		{`{"remind_after_minutes":10}`, func(f flow) any { return f.RemindAfterMinutes }, 30},
		{`{"remind_after_minutes":5000}`, func(f flow) any { return f.RemindAfterMinutes }, 1440},
		{`{"remind_after_minutes":"x"}`, func(f flow) any { return f.RemindAfterMinutes }, 60},
		{`{"remind_after_minutes":120}`, func(f flow) any { return f.RemindAfterMinutes }, 120},
		{`{"withdrawal":"x"}`, func(f flow) any { return f.WithdrawalMode }, "auto"},
		{`{"withdrawal":"off"}`, func(f flow) any { return f.WithdrawalMode }, "off"},
		{`{"feed_enabled":false}`, func(f flow) any { return f.FeedEnabled }, false},
		{`{"return_address":" Unit 1\nRoad "}`, func(f flow) any { return f.ReturnAddress }, "Unit 1 Road"},
	}
	for _, c := range cases {
		if got := c.get(readFlowFrom(t, c.json)); got != c.want {
			t.Errorf("%s: got %v, want %v", c.json, got, c.want)
		}
	}
}

func TestFlowWithdrawalOn(t *testing.T) {
	for _, c := range []struct {
		json string
		want bool
	}{
		{`{"shop_country":"DE"}`, true},
		{`{}`, false},
		{`{"withdrawal":"on"}`, true},
		{`{"withdrawal":"off","shop_country":"DE"}`, false},
	} {
		if got := readFlowFrom(t, c.json).withdrawalOn(); got != c.want {
			t.Errorf("%s: got %v, want %v", c.json, got, c.want)
		}
	}
	if len(euCountries) != 27 {
		t.Errorf("euCountries = %d", len(euCountries))
	}
}

func TestFlowTaxMode(t *testing.T) {
	f := readFlowFrom(t, `{}`)
	if f.TaxMode != "flat" || f.taxMode() != "flat" || f.TaxIDs {
		t.Errorf("defaults: mode %q effective %q ids %v", f.TaxMode, f.taxMode(), f.TaxIDs)
	}
	f = readFlowFrom(t, `{"tax_mode":"table","tax_id_collection":true}`)
	if f.taxMode() != "table" || !f.TaxIDs {
		t.Errorf("table: mode %q ids %v", f.taxMode(), f.TaxIDs)
	}
	if f = readFlowFrom(t, `{"tax_mode":"bogus"}`); f.taxMode() != "flat" {
		t.Errorf("bad value = %q, want flat", f.taxMode())
	}
	if f = readFlowFrom(t, `{"tax_mode":"table","stripe_automatic_tax":true}`); f.taxMode() != "stripe" {
		t.Errorf("auto tax must win, got %q", f.taxMode())
	}
}
