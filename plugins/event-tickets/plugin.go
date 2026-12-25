// Command event-tickets is a Hatamoto plugin. Free and paid tickets
// (Stripe, PayPal), RSVP, coupons, attendees and event emails for the
// event-calendar plugin.
//
// The logic lives in plain Go files and the //go:wasmexport lines in
// exports_wasip1.go, so everything but the exports builds and tests on the
// host. Host calls go through the callHost seam.
package main

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"hatamoto.dev/sdk"
)

const (
	legacySchemaSlug = "event"
	defaultNewSlug   = "calendar-event"

	defaultCapacity = 50
	defaultCurrency = "USD"
	defaultRetain   = 24
)

var (
	slugRe     = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
	siteURLRe  = regexp.MustCompile(`^https?://[^\s/]+$`)

	stripeKeyRe     = regexp.MustCompile(`^(sk|rk)_(test|live)_[A-Za-z0-9]{10,200}$`)
	stripeWebhookRe = regexp.MustCompile(`^whsec_[A-Za-z0-9]{10,200}$`)
	paypalHookRe    = regexp.MustCompile(`^[A-Z0-9]{8,40}$`)

	cancelHoursRe = regexp.MustCompile(`^[0-9]{1,3}$`)
)

// now is the clock seam of tests.
var now = time.Now

// settings are the plugin's own settings, always usable: every field falls
// back to its default. An empty SchemaSlug is auto mode: the calendar event
// type and the older event type are both read.
type settings struct {
	Currency         string
	SenderName       string
	ConfirmationText string
	DefaultCapacity  int
	RetentionMonths  int
	SiteURL          string
	SchemaSlug       string

	// Payments. Secrets are only ever read here, never answered or logged.
	StripeKey           string
	StripeWebhookSecret string
	PayPalClientID      string
	PayPalSecret        string
	PayPalWebhookID     string
	PayPalSandbox       bool
	InvoiceDetails      bool  // checkout asks for company, address and tax ID
	FeeFixed            int64 // minor units, per order or per priced ticket
	FeeBP               int   // hundredths of a percent
	FeePerTicket        bool  // fee_per = ticket
	FeeAbsorbed         bool  // fee_payer = organizer

	// Timed slots. Declared in settings_schema.
	SlotWindowDays int    // 0 = default (180); how far ahead times are made and sold
	HoldMinutes    int    // 0 = default (5); how long a checkout holds places
	AlertEmail     string // empty = no min_guests mail
	ReviewURL      string // review link of the thank-you mail; empty = none

	// Open unpaid holds of times per connection (client.key). 0 = default.
	ClientHolds, ClientHoldPlaces, NetworkHolds, NetworkHoldPlaces int

	// Open unpaid holds of times without visitor keys (no client.key). 0 = default.
	SlotHolds, SiteHolds int

	// Guest manage link. Declared in settings_schema.
	CancelOn     bool   // cancel_hours is set: guests may cancel or move online
	CancelHours  int    // 0 to 999; the window closes this many hours before the start
	CancelRefund string // "full" (default) or "none"
	ContactLine  string // shown on the manage page; empty = no contact line
}

const (
	defaultSlotWindow  = 180
	defaultHoldMinutes = 5

	defaultClientHolds       = 2
	defaultClientHoldPlaces  = 8
	defaultNetworkHolds      = 6
	defaultNetworkHoldPlaces = 24

	defaultSlotHolds = 2
	defaultSiteHolds = 12
)

func orDefault(v, d int) int {
	if v == 0 {
		return d
	}
	return v
}

// clientHolds and the three after it are the limits on open unpaid holds of
// times for one visitor connection and for one network.
func (s settings) clientHolds() int { return orDefault(s.ClientHolds, defaultClientHolds) }
func (s settings) clientHoldPlaces() int {
	return orDefault(s.ClientHoldPlaces, defaultClientHoldPlaces)
}
func (s settings) networkHolds() int { return orDefault(s.NetworkHolds, defaultNetworkHolds) }
func (s settings) networkHoldPlaces() int {
	return orDefault(s.NetworkHoldPlaces, defaultNetworkHoldPlaces)
}

// slotHolds and siteHolds are the coarse limits on open unpaid holds of times
// per time and site-wide, used while visitors carry no keys.
func (s settings) slotHolds() int { return orDefault(s.SlotHolds, defaultSlotHolds) }
func (s settings) siteHolds() int { return orDefault(s.SiteHolds, defaultSiteHolds) }

// holdMinutes is how long a checkout holds places while the guest pays.
func (s settings) holdMinutes() int {
	if s.HoldMinutes == 0 {
		return defaultHoldMinutes
	}
	return s.HoldMinutes
}

// slotWindow is how many days ahead slots are made and sold.
func (s settings) slotWindow() int {
	if s.SlotWindowDays == 0 {
		return defaultSlotWindow
	}
	return s.SlotWindowDays
}

func defaultSettings() settings {
	return settings{Currency: defaultCurrency, DefaultCapacity: defaultCapacity, RetentionMonths: defaultRetain, CancelRefund: "full"}
}

// stripeReady reports whether Stripe checkout can be offered: it needs the key
// to create sessions and the webhook secret to trust their completion.
func (s settings) stripeReady() bool { return s.StripeKey != "" && s.StripeWebhookSecret != "" }

// paypalReady reports whether PayPal can be offered. The webhook id is
// optional: without it a payment is completed when the buyer returns.
func (s settings) paypalReady() bool { return s.PayPalClientID != "" && s.PayPalSecret != "" }

// slugs are the content types events are read from.
func (s settings) slugs() []string {
	if s.SchemaSlug != "" {
		return []string{s.SchemaSlug}
	}
	return []string{defaultNewSlug, legacySchemaSlug}
}

// accepts reports whether entities of the given content type are events.
func (s settings) accepts(slug string) bool { return slices.Contains(s.slugs(), slug) }

// loadSettings never fails: an unreadable or out-of-range setting yields its default.
func loadSettings() settings {
	s, _ := loadSettingsErr()
	return s
}

// loadSettingsErr is loadSettings that also reports a failed host read. The
// settings are then the defaults.
func loadSettingsErr() (settings, error) {
	s := defaultSettings()
	var raw struct {
		Currency         string `json:"currency"`
		SenderName       string `json:"sender_name"`
		ConfirmationText string `json:"confirmation_text"`
		DefaultCapacity  int    `json:"default_capacity"`
		RetentionMonths  int    `json:"retention_months"`
		SiteURL          string `json:"site_url"`
		SchemaSlug       string `json:"schema_slug"`

		StripeKey           string `json:"stripe_secret_key"`
		StripeWebhookSecret string `json:"stripe_webhook_secret"`
		PayPalClientID      string `json:"paypal_client_id"`
		PayPalSecret        string `json:"paypal_secret"`
		PayPalWebhookID     string `json:"paypal_webhook_id"`
		PayPalSandbox       bool   `json:"paypal_sandbox"`
		InvoiceDetails      bool   `json:"invoice_details"`
		FeeFixed            int64  `json:"fee_fixed_cents"`
		FeeBP               int    `json:"fee_percent_bp"`
		FeePer              string `json:"fee_per"`
		FeePayer            string `json:"fee_payer"`
		SlotWindowDays      int    `json:"slot_window_days"`
		HoldMinutes         int    `json:"hold_minutes"`
		ClientHolds         int    `json:"client_holds"`
		ClientHoldPlaces    int    `json:"client_hold_places"`
		NetworkHolds        int    `json:"network_holds"`
		NetworkHoldPlaces   int    `json:"network_hold_places"`
		SlotHolds           int    `json:"slot_holds"`
		SiteHolds           int    `json:"site_holds"`
		AlertEmail          string `json:"alert_email"`
		ReviewURL           string `json:"review_url"`

		// A raw value, so a JSON number cannot fail the whole settings read.
		CancelHours  json.RawMessage `json:"cancel_hours"`
		CancelRefund string          `json:"cancel_refund"`
		ContactLine  string          `json:"contact_line"`
	}
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return s, err
	}
	if currencyRe.MatchString(raw.Currency) {
		s.Currency = raw.Currency
	}
	if n := len([]rune(strings.TrimSpace(raw.SenderName))); n <= 80 {
		s.SenderName = strings.TrimSpace(raw.SenderName)
	}
	if len([]rune(raw.ConfirmationText)) <= 2000 {
		s.ConfirmationText = strings.TrimSpace(raw.ConfirmationText)
	}
	if raw.DefaultCapacity >= 1 && raw.DefaultCapacity <= 100000 {
		s.DefaultCapacity = raw.DefaultCapacity
	}
	if raw.RetentionMonths >= 1 && raw.RetentionMonths <= 120 {
		s.RetentionMonths = raw.RetentionMonths
	}
	if u := strings.TrimSpace(raw.SiteURL); len(u) <= 200 && siteURLRe.MatchString(u) {
		s.SiteURL = u
	}
	if slug := strings.TrimSpace(raw.SchemaSlug); slugRe.MatchString(slug) {
		s.SchemaSlug = slug
	}
	if k := strings.TrimSpace(raw.StripeKey); stripeKeyRe.MatchString(k) {
		s.StripeKey = k
	}
	if k := strings.TrimSpace(raw.StripeWebhookSecret); stripeWebhookRe.MatchString(k) {
		s.StripeWebhookSecret = k
	}
	if id := strings.TrimSpace(raw.PayPalClientID); len(id) <= 200 {
		s.PayPalClientID = id
	}
	if k := strings.TrimSpace(raw.PayPalSecret); len(k) <= 200 {
		s.PayPalSecret = k
	}
	if id := strings.TrimSpace(raw.PayPalWebhookID); paypalHookRe.MatchString(id) {
		s.PayPalWebhookID = id
	}
	s.PayPalSandbox = raw.PayPalSandbox
	s.InvoiceDetails = raw.InvoiceDetails
	if raw.FeeFixed >= 0 && raw.FeeFixed <= 100000 {
		s.FeeFixed = raw.FeeFixed
	}
	if raw.FeeBP >= 0 && raw.FeeBP <= 5000 {
		s.FeeBP = raw.FeeBP
	}
	s.FeePerTicket = raw.FeePer == "ticket"
	s.FeeAbsorbed = raw.FeePayer == "organizer"
	if raw.SlotWindowDays >= 1 && raw.SlotWindowDays <= 366 {
		s.SlotWindowDays = raw.SlotWindowDays
	}
	if raw.HoldMinutes >= 1 && raw.HoldMinutes <= 30 {
		s.HoldMinutes = raw.HoldMinutes
	}
	if raw.ClientHolds >= 1 && raw.ClientHolds <= 20 {
		s.ClientHolds = raw.ClientHolds
	}
	if raw.ClientHoldPlaces >= 1 && raw.ClientHoldPlaces <= 1000 {
		s.ClientHoldPlaces = raw.ClientHoldPlaces
	}
	if raw.NetworkHolds >= 1 && raw.NetworkHolds <= 100 {
		s.NetworkHolds = raw.NetworkHolds
	}
	if raw.NetworkHoldPlaces >= 1 && raw.NetworkHoldPlaces <= 10000 {
		s.NetworkHoldPlaces = raw.NetworkHoldPlaces
	}
	if raw.SlotHolds >= 1 && raw.SlotHolds <= 50 {
		s.SlotHolds = raw.SlotHolds
	}
	if raw.SiteHolds >= 1 && raw.SiteHolds <= 1000 {
		s.SiteHolds = raw.SiteHolds
	}
	if e := strings.TrimSpace(raw.AlertEmail); validAlertEmail(e) {
		s.AlertEmail = e
	}
	if u := strings.TrimSpace(raw.ReviewURL); validReviewURL(u) {
		s.ReviewURL = u
	}
	if n, ok := cancelHours(raw.CancelHours); ok {
		s.CancelOn, s.CancelHours = true, n
	}
	if raw.CancelRefund == "none" {
		s.CancelRefund = "none"
	}
	if c := strings.TrimSpace(raw.ContactLine); len([]rune(c)) <= 200 && !strings.ContainsAny(c, "\r\n") {
		s.ContactLine = c
	}
	return s, nil
}

// validReviewURL accepts an https address of at most 300 bytes with a host and
// no space or control character.
// cancelHours reads cancel_hours stored as a JSON string ("24") or a JSON
// number (24): a whole number 0 to 999. ok is false for anything else.
func cancelHours(raw json.RawMessage) (int, bool) {
	s := strings.TrimSpace(string(raw))
	if strings.HasPrefix(s, "\"") && json.Unmarshal(raw, &s) != nil {
		return 0, false
	}
	if !cancelHoursRe.MatchString(s) { // rejects 1.5, 24.0, 1e2, -1, null, ""
		return 0, false
	}
	n, _ := strconv.Atoi(s)
	return n, true
}

func validReviewURL(v string) bool {
	if !strings.HasPrefix(v, "https://") || len(v) > 300 || strings.ContainsFunc(v, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return false
	}
	u, err := url.Parse(v)
	return err == nil && u.Host != ""
}

// validAlertEmail accepts at most 254 bytes with one @, text on both sides and no space.
func validAlertEmail(e string) bool {
	local, domain, ok := strings.Cut(e, "@")
	return ok && len(e) <= 254 && local != "" && domain != "" && !strings.ContainsAny(e, " \t\r\n") && !strings.Contains(domain, "@")
}
