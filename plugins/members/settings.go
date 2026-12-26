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
	FreeSignup          *bool  `json:"free_signup"`
	InvoiceDaysUntilDue *int   `json:"invoice_days_until_due"`
	InvoiceFirstAccess  string `json:"invoice_first_access"`
	FirstPayment        string `json:"first_payment"`
	RenewalReminderDays *int   `json:"renewal_reminder_days"`
	RenewalReminderCard bool   `json:"renewal_reminder_card"`

	ImportDefaultTier string `json:"import_default_tier"`
	ReconcileMode     string `json:"reconcile_mode"`

	CoursesEnabled string `json:"courses_enabled"`
	EUWaiver       *bool  `json:"eu_waiver"`
	StripeTax      bool   `json:"stripe_tax"`

	OrderRetentionYears int `json:"order_retention_years"`

	DirectoryEnabled        bool             `json:"directory_enabled"`
	DirectoryMode           string           `json:"directory_mode"`
	DirectoryApproval       *bool            `json:"directory_approval"`
	DirectoryIntro          string           `json:"directory_intro"`
	DirectoryConsentText    string           `json:"directory_consent_text"`
	DirectoryConsentVersion int              `json:"directory_consent_version"`
	DirectoryFields         []directoryField `json:"directory_fields"`
	DirectoryPageSize       int              `json:"directory_page_size"`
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

// freeSignup is on unless the owner switched the Free plan off.
func (s settings) freeSignup() bool { return s.FreeSignup == nil || *s.FreeSignup }

// invoiceDays is the days an invoice stays payable: 7 to 90, 30 when unset or out of range.
func (s settings) invoiceDays() int {
	if s.InvoiceDaysUntilDue == nil || *s.InvoiceDaysUntilDue < 7 || *s.InvoiceDaysUntilDue > 90 {
		return 30
	}
	return *s.InvoiceDaysUntilDue
}

// firstAccess is "none" when a first invoice grants nothing until it is paid,
// "until_due" (the default) while it is open and not yet overdue.
func (s settings) firstAccess() string {
	if s.InvoiceFirstAccess == "none" {
		return "none"
	}
	return "until_due"
}

// firstPayment is "full" when a new subscription on a tier with a renewal date
// pays the full yearly price at once; otherwise "prorate" (the default).
func (s settings) firstPayment() string {
	if s.FirstPayment == "full" {
		return "full"
	}
	return "prorate"
}

// reminderDays is the days before the period end a renewal reminder goes out:
// 0 (off) to 90, 30 when unset or out of range.
func (s settings) reminderDays() int {
	if s.RenewalReminderDays == nil || *s.RenewalReminderDays < 0 || *s.RenewalReminderDays > 90 {
		return 30
	}
	return *s.RenewalReminderDays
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

// defaultDirConsent is the consent sentence when the owner wrote none.
const defaultDirConsent = "Show my listing name and the details I choose in the public directory."

// dirMode is "members" when the directory is for members on a current plan,
// "public" otherwise.
func (s settings) dirMode() string {
	if s.DirectoryMode == "members" {
		return "members"
	}
	return "public"
}

// dirApproval is on unless the owner switched it off: a first listing waits for the office.
func (s settings) dirApproval() bool { return s.DirectoryApproval == nil || *s.DirectoryApproval }

// dirConsentVersion is the wording version, at least 1.
func (s settings) dirConsentVersion() int { return max(s.DirectoryConsentVersion, 1) }

// dirPageSize is the listings per page: 1 to 48, 24 when unset.
func (s settings) dirPageSize() int {
	if s.DirectoryPageSize < 1 {
		return 24
	}
	return min(s.DirectoryPageSize, 48)
}

// dirConsentText is the owner's consent wording, or the neutral default.
func (s settings) dirConsentText() string {
	if t := strings.TrimSpace(s.DirectoryConsentText); t != "" {
		return t
	}
	return defaultDirConsent
}
