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
	TaxMode                                  string
	TaxIDs                                   bool
	HoldMinutes                              int

	WithdrawalMode, ReturnAddress                         string
	WithdrawalDays, GraceDays, ReturnDays, RetentionYears int
	FeedEnabled                                           bool
	DiscountCodes                                         bool
	DownloadLimit, DownloadDays                           int
	GiftExpiryMonths                                      int
	RemindAfterMinutes                                    int
	ReviewRequests                                        string
	ReviewAfterDays                                       int
	NewsletterTick                                        bool
	StripeCustomer                                        bool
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

	defRemindMinutes = 60
	defReviewDays    = 7
	defDownloadLimit = 5
	defDownloadDays  = 30
	maxDownloadLimit = 100
	maxDownloadDays  = 3650
)

// readFlow reads the settings with the contract defaults for a missing or
// malformed value. It fails only when the host does.
func readFlow() (flow, error) {
	base, err := readSettings()
	f := flow{
		settings: base, Country: "GB", InclTax: true, TermsPath: "/terms-of-sale", HoldMinutes: minHoldMinutes,
		TaxMode: taxFlat, WithdrawalMode: "auto", WithdrawalDays: 14, GraceDays: 7, ReturnDays: 14, RetentionYears: 6, FeedEnabled: true, DiscountCodes: true,
		DownloadLimit: defDownloadLimit, DownloadDays: defDownloadDays, RemindAfterMinutes: defRemindMinutes,
		ReviewRequests: "off", ReviewAfterDays: defReviewDays,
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
	if m := str(sTaxMode); m == taxFlat || m == taxTable || m == taxStripe {
		f.TaxMode = m
	}
	f.TaxIDs = flag(sTaxIDs, false)
	f.Promo = flag(sPromoCodes, false)
	f.DiscountCodes = flag(sDiscountCodes, true)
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
	if m := str(sWithdrawal); m == "on" || m == "off" {
		f.WithdrawalMode = m
	}
	whole := func(k string, lo, hi int, dst *int) {
		if v, ok := raw[k].(float64); ok && v == float64(int(v)) {
			*dst = min(max(int(v), lo), hi)
		}
	}
	whole(sWithdrawalDays, 14, 365, &f.WithdrawalDays)
	whole(sGraceDays, 0, 60, &f.GraceDays)
	whole(sReturnDays, 0, 365, &f.ReturnDays)
	whole(sRetentionYears, 1, 12, &f.RetentionYears)
	whole(sDownloadLimit, 1, maxDownloadLimit, &f.DownloadLimit)
	whole(sDownloadDays, 1, maxDownloadDays, &f.DownloadDays)
	whole(sGiftExpiry, 0, 120, &f.GiftExpiryMonths)
	whole(sRemindAfter, 30, 1440, &f.RemindAfterMinutes)
	whole(sReviewDays, 1, 60, &f.ReviewAfterDays)
	if str(sReviewRequests) == "opt_in" {
		f.ReviewRequests = "opt_in"
	}
	f.NewsletterTick = flag(sNewsletterTick, false)
	f.StripeCustomer = flag(sStripeCustomer, false)
	f.ReturnAddress = capRunes(plainText(str(sReturnAddress), false), 300)
	f.FeedEnabled = flag(sFeedEnabled, true)
	return f, nil
}

// euCountries are the 27 EU member states: the right of withdrawal in "auto".
var euCountries = map[string]bool{
	"AT": true, "BE": true, "BG": true, "HR": true, "CY": true, "CZ": true, "DK": true, "EE": true, "FI": true,
	"FR": true, "DE": true, "GR": true, "HU": true, "IE": true, "IT": true, "LV": true, "LT": true, "LU": true, "MT": true,
	"NL": true, "PL": true, "PT": true, "RO": true, "SK": true, "SI": true, "ES": true, "SE": true,
}

// taxMode is the effective mode: stripe_automatic_tax true keeps its 0.1
// meaning and wins.
func (f flow) taxMode() string {
	if f.AutoTax {
		return taxStripe
	}
	return f.TaxMode
}

// withdrawalOn reports that the order page offers the right of withdrawal.
func (f flow) withdrawalOn() bool {
	return f.WithdrawalMode == "on" || f.WithdrawalMode == "auto" && euCountries[f.Country]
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
