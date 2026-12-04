package main

import (
	"encoding/json"
	"net/mail"
	"regexp"
	"time"
	_ "time/tzdata" // the wasm module has no zoneinfo files

	"hatamoto.dev/sdk"
)

// flowSettings is the scaffold settings plus what only the booking flow reads.
// Base is a named field: embedding settings would promote its UnmarshalJSON
// and swallow the flow keys.
type flowSettings struct {
	Base         settings
	StripeKey    string
	StripeHook   string
	ContactEmail string
	Phone        string
	Address      string
	Loc          *time.Location
}

var (
	stripeKeyRe  = regexp.MustCompile(`^(sk|rk)_(test|live)_[A-Za-z0-9]{10,200}$`)
	stripeHookRe = regexp.MustCompile(`^whsec_[A-Za-z0-9]{10,200}$`)
)

const (
	maxPhone   = 40
	maxAddress = 300
)

// flowOnly is the part of the settings document the scaffold struct ignores.
type flowOnly struct {
	StripeKey    string `json:"stripe_secret_key"`
	StripeHook   string `json:"stripe_webhook_secret"`
	ContactEmail string `json:"contact_email"`
	Phone        string `json:"phone"`
	Address      string `json:"address"`
	Timezone     string `json:"timezone"`
}

// loadFlowSettings reads the settings with one host call. It never fails: a
// host error or a bad value falls back to the defaults, so pages and hooks
// keep working.
func loadFlowSettings() flowSettings {
	f, _ := readFlowSettings()
	return f
}

// readFlowSettings is loadFlowSettings that also tells whether the host
// answered, for hooks that leave the page alone when it did not.
func readFlowSettings() (flowSettings, bool) {
	f := flowSettings{Base: defaultSettings(), Loc: time.UTC}
	var raw json.RawMessage
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return f, false
	}
	if json.Unmarshal(raw, &f.Base) != nil {
		f.Base = defaultSettings()
	}
	var o flowOnly
	if json.Unmarshal(raw, &o) != nil {
		return f, true
	}
	if stripeKeyRe.MatchString(o.StripeKey) {
		f.StripeKey = o.StripeKey
	}
	if stripeHookRe.MatchString(o.StripeHook) {
		f.StripeHook = o.StripeHook
	}
	if a, err := mail.ParseAddress(o.ContactEmail); err == nil && a.Address == o.ContactEmail && len(o.ContactEmail) <= 254 {
		f.ContactEmail = o.ContactEmail
	}
	f.Phone = capRunes(o.Phone, maxPhone)
	f.Address = capRunes(o.Address, maxAddress)
	if loc, err := time.LoadLocation(o.Timezone); err == nil && o.Timezone != "" {
		f.Loc = loc
	}
	return f, true
}

// stripeReady reports whether both Stripe keys are present and well formed.
func (s flowSettings) stripeReady() bool {
	return s.StripeKey != "" && s.StripeHook != ""
}

// planSellable: with keys every plan; without keys only pay at hotel plans, and
// only when the owner allows pay at hotel.
func (s flowSettings) planSellable(payMode string) bool {
	return s.stripeReady() || payMode == "pay_at_hotel" && s.Base.AllowPayAtHotel
}

// keylessOpen: no Stripe keys, but pay at hotel bookings can be taken.
func (s flowSettings) keylessOpen() bool { return !s.stripeReady() && s.Base.AllowPayAtHotel }

func capRunes(v string, n int) string {
	r := []rune(v)
	if len(r) > n {
		return string(r[:n])
	}
	return v
}
