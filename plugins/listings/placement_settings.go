package main

import (
	"regexp"
	"strings"
)

const (
	defaultHoldMinutes  = 30 // Stripe Checkout sessions live at least 30 minutes
	defaultReminderDays = 7
	defaultFeaturedCap  = 3
)

var (
	stripeKeyRe = regexp.MustCompile(`^(sk|rk)_(test|live)_[A-Za-z0-9]{10,200}$`)
	whsecRe     = regexp.MustCompile(`^whsec_[A-Za-z0-9]{10,200}$`)
)

// placeSettings are the paid placement settings. The keys are never logged
// or returned.
type placeSettings struct {
	StripeKey     string // stripe_secret_key, writeOnly
	WebhookSecret string // stripe_webhook_secret, writeOnly
	HoldMinutes   int    // placement_hold_minutes, 30..120
	ReminderDays  int    // reminder_days, 1..30
	FeaturedCap   int    // featured_cap, 1..6
	TestModeNote  bool   // test_mode_note
}

func defaultPlaceSettings() placeSettings {
	return placeSettings{
		HoldMinutes: defaultHoldMinutes, ReminderDays: defaultReminderDays,
		FeaturedCap: defaultFeaturedCap, TestModeNote: true,
	}
}

// readPlaceSettings parses the six keys from the raw settings map; a missing
// or invalid value keeps its default.
func readPlaceSettings(raw map[string]any) placeSettings {
	p := defaultPlaceSettings()
	text := func(key string) string {
		v, _ := raw[key].(string)
		return strings.TrimSpace(v)
	}
	if v := text("stripe_secret_key"); stripeKeyRe.MatchString(v) {
		p.StripeKey = v
	}
	if v := text("stripe_webhook_secret"); whsecRe.MatchString(v) {
		p.WebhookSecret = v
	}
	if n, ok := intInRange(raw["placement_hold_minutes"], 30, 120); ok {
		p.HoldMinutes = n
	}
	if n, ok := intInRange(raw["reminder_days"], 1, 30); ok {
		p.ReminderDays = n
	}
	if n, ok := intInRange(raw["featured_cap"], 1, 6); ok {
		p.FeaturedCap = n
	}
	if v, ok := raw["test_mode_note"].(bool); ok {
		p.TestModeNote = v
	}
	return p
}

// stripeReady is true when both Stripe secrets are set.
func (p placeSettings) stripeReady() bool { return p.StripeKey != "" && p.WebhookSecret != "" }

// testMode is true for a Stripe test key; only this boolean leaves Go.
func (p placeSettings) testMode() bool {
	return strings.HasPrefix(p.StripeKey, "sk_test_") || strings.HasPrefix(p.StripeKey, "rk_test_")
}
