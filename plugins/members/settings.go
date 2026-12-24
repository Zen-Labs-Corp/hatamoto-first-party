package main

import (
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

var (
	stripeKeyRe  = regexp.MustCompile(`^(sk|rk)_(test|live)_[A-Za-z0-9]{10,200}$`)
	stripeHookRe = regexp.MustCompile(`^whsec_[A-Za-z0-9]{10,200}$`)
)

// defaultGraceDays is how long a subscriber keeps access after a failed payment.
const defaultGraceDays = 7

// settings are the plugin's own settings (plugin.json settings_schema).
type settings struct {
	SenderName      string `json:"sender_name"`
	SenderEmail     string `json:"sender_email"`
	ReplyTo         string `json:"reply_to"`
	PostalAddress   string `json:"postal_address"`
	WelcomeText     string `json:"welcome_text"`
	DoubleOptIn     *bool  `json:"double_opt_in"`
	RetentionMonths int    `json:"retention_months"`

	StripeSecretKey     string `json:"stripe_secret_key"`
	StripeWebhookSecret string `json:"stripe_webhook_secret"`
	PastDueGraceDays    *int   `json:"past_due_grace_days"`

	ImportDefaultTier string `json:"import_default_tier"`
	ReconcileMode     string `json:"reconcile_mode"`

	CoursesEnabled string `json:"courses_enabled"`
	EUWaiver       *bool  `json:"eu_waiver"`
	StripeTax      bool   `json:"stripe_tax"`

	OrderRetentionYears int `json:"order_retention_years"`
}

func loadSettings() (settings, error) {
	var s settings
	err := callHost(sdk.FnSettingsGet, struct{}{}, &s)
	return s, err
}

// doubleOptIn is on unless the owner switched it off.
func (s settings) doubleOptIn() bool { return s.DoubleOptIn == nil || *s.DoubleOptIn }

// euWaiver is on unless the owner switched it off.
func (s settings) euWaiver() bool { return s.EUWaiver == nil || *s.EUWaiver }

// retention is the number of months an inactive unsubscribed member is kept:
// 1 to 24, 24 when unset.
func (s settings) retention() int {
	switch {
	case s.RetentionMonths < 1:
		return 24
	case s.RetentionMonths > 24:
		return 24
	}
	return s.RetentionMonths
}

// orderYears is how long course orders are kept: 1 to 12 years, 10 when unset.
func (s settings) orderYears() int {
	switch {
	case s.OrderRetentionYears < 1:
		return 10
	case s.OrderRetentionYears > 12:
		return 12
	}
	return s.OrderRetentionYears
}

// stripeKey is the Stripe key, or "" when unset or not shaped like one.
func (s settings) stripeKey() string {
	if stripeKeyRe.MatchString(s.StripeSecretKey) {
		return s.StripeSecretKey
	}
	return ""
}

// hookSecret is the webhook signing secret, or "" when unset or malformed.
func (s settings) hookSecret() string {
	if stripeHookRe.MatchString(s.StripeWebhookSecret) {
		return s.StripeWebhookSecret
	}
	return ""
}

func (s settings) stripeReady() bool { return s.stripeKey() != "" }
func (s settings) hookReady() bool   { return s.hookSecret() != "" }

// stripeMode is "test" or "live" from the key prefix, "" without a key.
func (s settings) stripeMode() string {
	switch k := s.stripeKey(); {
	case strings.Contains(k, "_test_"):
		return "test"
	case k != "":
		return "live"
	}
	return ""
}

// graceDays is the days of access after a failed payment: 0 to 30, 7 when unset.
func (s settings) graceDays() int {
	if s.PastDueGraceDays == nil {
		return defaultGraceDays
	}
	return min(max(*s.PastDueGraceDays, 0), 30)
}

// reconcileMode is "off" when the owner switched the Stripe lookup off during
// an import, "dry" otherwise. Both are read only.
func (s settings) reconcileMode() string {
	if s.ReconcileMode == "off" {
		return "off"
	}
	return "dry"
}

// defaultTier is the tier slug imported paid members fall back to when their
// Stripe price is not mapped, or "" when unset or not a valid slug.
func (s settings) defaultTier() string {
	if tierSlugRe.MatchString(s.ImportDefaultTier) {
		return s.ImportDefaultTier
	}
	return ""
}

// coursesMode is "on" or "off" when the owner forced it, else "auto".
func (s settings) coursesMode() string {
	switch s.CoursesEnabled {
	case "on", "off":
		return s.CoursesEnabled
	}
	return "auto"
}
