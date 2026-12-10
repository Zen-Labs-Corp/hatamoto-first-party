package main

import (
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// flow is the catalogue settings plus what only checkout, payment and the
// order emails read. StripeKey and HookSecret are secrets: never render, log
// or return them.
type flow struct {
	settings
	ShopName, Country, StripeKey, HookSecret string
	OrderPrefix, Sender, Confirmation        string
	OwnerEmail, TermsPath                    string
	InclTax, AutoTax, Promo, Invoice, Phone  bool
	TaxRate                                  float64
	HoldMinutes                              int
}

var (
	countryRe     = regexp.MustCompile(`^[A-Z]{2}$`)
	stripeKeyRe   = regexp.MustCompile(`^(sk|rk)_(test|live)_[A-Za-z0-9]{10,200}$`)
	stripeHookRe  = regexp.MustCompile(`^whsec_[A-Za-z0-9]{10,200}$`)
	orderPrefixRe = regexp.MustCompile(`^[A-Z0-9-]{0,8}$`)
)

const (
	maxShopName     = 80
	maxConfirmation = 1000
	minHoldMinutes  = 30
	maxHoldMinutes  = 60
)

// readFlow reads the settings with the contract defaults for a missing or
// malformed value. It fails only when the host does.
func readFlow() (flow, error) {
	base, err := readSettings()
	f := flow{
		settings: base, Country: "GB", InclTax: true, TermsPath: "/terms-of-sale", HoldMinutes: minHoldMinutes,
	}
	if err != nil {
		return f, err
	}
	var raw map[string]any
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return f, err
	}
	str := func(k string) string { s, _ := raw[k].(string); return s }
	flag := func(k string, def bool) bool {
		if b, ok := raw[k].(bool); ok {
			return b
		}
		return def
	}
	if c := str(sShopCountry); countryRe.MatchString(c) {
		f.Country = c
	}
	f.InclTax = flag(sPricesInclTax, true)
	if r, ok := raw[sTaxRate].(float64); ok && r >= 0 && r <= 100 {
		f.TaxRate = r
	}
	f.AutoTax = flag(sAutoTax, false)
	f.Promo = flag(sPromoCodes, false)
	f.Invoice = flag(sInvoice, false)
	f.Phone = flag(sCollectPhone, false)
	if k := str(sStripeKey); stripeKeyRe.MatchString(k) {
		f.StripeKey = k
	}
	if h := str(sStripeHook); stripeHookRe.MatchString(h) {
		f.HookSecret = h
	}
	if p := str(sOrderPrefix); orderPrefixRe.MatchString(p) {
		f.OrderPrefix = p
	}
	f.ShopName = capRunes(str(sShopName), maxShopName)
	f.Sender = capRunes(str(sSenderName), maxShopName)
	f.Confirmation = capRunes(str(sConfirmText), maxConfirmation)
	if e := str(sOwnerEmail); len(e) <= 254 {
		if a, err := mail.ParseAddress(e); err == nil && a.Address == e {
			f.OwnerEmail = e
		}
	}
	if p := str(sTermsPath); strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") {
		f.TermsPath = p
	}
	if m, ok := raw[sHoldMinutes].(float64); ok && m == float64(int(m)) {
		f.HoldMinutes = min(max(int(m), minHoldMinutes), maxHoldMinutes)
	}
	return f, nil
}

// testMode reports a Stripe test key (secret or restricted).
func (f flow) testMode() bool {
	return strings.HasPrefix(f.StripeKey, "sk_test_") || strings.HasPrefix(f.StripeKey, "rk_test_")
}

// ready reports that payments can be taken: both Stripe secrets are valid.
func (f flow) ready() bool { return f.StripeKey != "" && f.HookSecret != "" }

// String keeps the secrets out of any formatted output.
func (f flow) String() string { return "flow settings" }

// GoString keeps the secrets out of %#v output.
func (f flow) GoString() string { return "flow settings" }

// capRunes cuts s to at most n runes.
func capRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
