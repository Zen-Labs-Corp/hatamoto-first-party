package main

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"hatamoto.dev/sdk"
)

// fieldMap names the form field that holds each part of a request. An empty
// role is not mapped.
type fieldMap struct {
	Name     string   `json:"name"`
	Email    string   `json:"email"`
	Phone    string   `json:"phone"`
	Postcode string   `json:"postcode"`
	Service  string   `json:"service"`
	Message  string   `json:"message"`
	Urgency  string   `json:"urgency"`
	Consent  string   `json:"consent"`
	Date     string   `json:"date"`
	Units    string   `json:"units"`
	Resource string   `json:"resource"`
	Budget   string   `json:"budget"`
	Photos   []string `json:"photos"`
}

// requestForm is one watched form and its field mapping.
type requestForm struct {
	Form string   `json:"form"`
	Map  fieldMap `json:"map"`
}

// settings is the saved configuration of this part.
type settings struct {
	RequestForms           []requestForm
	NotifyEmail            string
	RetentionOpenMonths    int
	RetentionAcceptedYears int

	// Quote builder settings, always valid after loadSettings.
	Currency           string
	TaxRateBP          int
	PricesIncludeTax   bool
	DepositRule        string
	DepositPercent     int
	DepositFixedMinor  int64
	ValidDays          int
	QuotePrefix        string
	QuoteTerms         string
	CancellationNotice string

	// Client settings: follow-ups, the early start tick and the Stripe keys.
	FollowUpDays      []int
	EarlyStartRequest bool
	EarlyStartText    string
	StripeKey         string
	StripeHook        string

	// Coverage check settings.
	NoMatchURL string

	// Aftercare settings.
	ReviewRequest bool
	ReviewLink    string

	// Dates holds the dated-resources settings; off while ResourceType is empty.
	Dates datesSettings
}

var (
	currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)
	stripeKeyRe  = regexp.MustCompile(`^(sk|rk)_(test|live)_[A-Za-z0-9]{10,200}$`)
	stripeHookRe = regexp.MustCompile(`^whsec_[A-Za-z0-9]{10,200}$`)
)

// defaultFollowUpDays and defaultEarlyStartText equal the manifest defaults.
var defaultFollowUpDays = []int{3, 7}

const defaultNoMatchURL = "/contact"

const defaultEarlyStartText = "Please start the work within the cancellation period. I understand I pay for work done if I cancel in that period."

// stripeReady reports whether both Stripe values are set.
func (s settings) stripeReady() bool { return s.StripeKey != "" && s.StripeHook != "" }

// sameSitePath reports whether v is a path on this site: it starts with one
// slash, has no scheme, backslash or control character and is short.
func sameSitePath(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" || len(v) > 200 || v[0] != '/' || strings.HasPrefix(v, "//") {
		return false
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f || r == '\\' || r == ':' {
			return false
		}
	}
	return true
}

// cleanFollowUpDays keeps the days from 1 to 60, once each, ascending, at most five.
func cleanFollowUpDays(in []int) []int {
	days := []int{}
	seen := map[int]bool{}
	for _, d := range in {
		if d >= 1 && d <= 60 && !seen[d] {
			seen[d] = true
			days = append(days, d)
		}
	}
	sort.Ints(days)
	if len(days) > 5 {
		days = days[:5]
	}
	return days
}

// defaultRequestForms is the fallback of the request_forms setting; it equals
// the manifest default (the kit's form ids equal the roles).
var defaultRequestForms = []requestForm{
	{Form: "quote-request", Map: fieldMap{
		Name: "name", Email: "email", Phone: "phone", Postcode: "postcode",
		Service: "service", Message: "message", Urgency: "urgency", Consent: "consent",
		Photos: []string{"photo_1", "photo_2", "photo_3"},
	}},
	{Form: "callback", Map: fieldMap{Name: "name", Phone: "phone", Postcode: "postcode", Consent: "consent"}},
	{Form: "enquiry", Map: fieldMap{
		Name: "name", Email: "email", Phone: "phone", Message: "message", Consent: "consent",
		Date: "date", Units: "units", Resource: "resource", Budget: "budget",
	}},
}

// loadSettings reads the settings. request_forms that is missing, null or not
// a list of objects falls back to the defaults; an explicit empty list turns
// intake off.
func loadSettings() (settings, error) {
	var raw struct {
		RequestForms           json.RawMessage `json:"request_forms"`
		NotifyEmail            string          `json:"notify_email"`
		RetentionOpenMonths    int             `json:"retention_open_months"`
		RetentionAcceptedYears int             `json:"retention_accepted_years"`

		Currency           string  `json:"currency"`
		TaxRateBP          int     `json:"tax_rate_bp"`
		PricesIncludeTax   bool    `json:"prices_include_tax"`
		DepositRule        string  `json:"deposit_rule"`
		DepositPercent     *int    `json:"deposit_percent"`
		DepositFixedMinor  int64   `json:"deposit_fixed_minor"`
		ValidDays          *int    `json:"valid_days"`
		QuotePrefix        *string `json:"quote_prefix"`
		QuoteTerms         string  `json:"quote_terms"`
		CancellationNotice string  `json:"cancellation_notice"`

		FollowUpDays      *[]int  `json:"follow_up_days"`
		EarlyStartRequest bool    `json:"early_start_request"`
		EarlyStartText    *string `json:"early_start_text"`
		StripeKey         string  `json:"stripe_secret_key"`
		StripeHook        string  `json:"stripe_webhook_secret"`

		NoMatchURL *string `json:"no_match_url"`

		ReviewRequest *bool  `json:"review_request"`
		ReviewLink    string `json:"review_link"`

		rawDates
	}
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return settings{}, err
	}
	s := settings{
		RequestForms:           decodeRequestForms(raw.RequestForms),
		NotifyEmail:            raw.NotifyEmail,
		RetentionOpenMonths:    raw.RetentionOpenMonths,
		RetentionAcceptedYears: raw.RetentionAcceptedYears,

		Currency:           raw.Currency,
		TaxRateBP:          raw.TaxRateBP,
		PricesIncludeTax:   raw.PricesIncludeTax,
		DepositRule:        raw.DepositRule,
		DepositPercent:     20,
		DepositFixedMinor:  raw.DepositFixedMinor,
		ValidDays:          30,
		QuotePrefix:        "Q-",
		QuoteTerms:         capRunes(raw.QuoteTerms, 4000),
		CancellationNotice: capRunes(raw.CancellationNotice, 1000),

		FollowUpDays:      defaultFollowUpDays,
		EarlyStartRequest: raw.EarlyStartRequest,
		EarlyStartText:    defaultEarlyStartText,

		NoMatchURL: defaultNoMatchURL,

		ReviewRequest: raw.ReviewRequest == nil || *raw.ReviewRequest,
		ReviewLink:    reviewLink(raw.ReviewLink),

		Dates: cleanDates(raw.rawDates),
	}
	if raw.NoMatchURL != nil && sameSitePath(*raw.NoMatchURL) {
		s.NoMatchURL = strings.TrimSpace(*raw.NoMatchURL)
	}
	if raw.FollowUpDays != nil {
		s.FollowUpDays = cleanFollowUpDays(*raw.FollowUpDays)
	}
	if raw.EarlyStartText != nil && strings.TrimSpace(*raw.EarlyStartText) != "" {
		s.EarlyStartText = capRunes(*raw.EarlyStartText, 300)
	}
	if stripeKeyRe.MatchString(raw.StripeKey) {
		s.StripeKey = raw.StripeKey
	}
	if stripeHookRe.MatchString(raw.StripeHook) {
		s.StripeHook = raw.StripeHook
	}
	if raw.DepositPercent != nil && *raw.DepositPercent >= 0 && *raw.DepositPercent <= 100 {
		s.DepositPercent = *raw.DepositPercent
	}
	if raw.ValidDays != nil && *raw.ValidDays >= 1 && *raw.ValidDays <= 365 {
		s.ValidDays = *raw.ValidDays
	}
	if raw.QuotePrefix != nil {
		s.QuotePrefix = capRunes(*raw.QuotePrefix, 16)
	}
	if !currencyCode.MatchString(s.Currency) {
		s.Currency = "EUR"
	}
	if s.TaxRateBP < 0 || s.TaxRateBP > 10000 {
		s.TaxRateBP = 0
	}
	switch s.DepositRule {
	case "none", "fixed", "percent":
	default:
		s.DepositRule = "percent"
	}
	if s.DepositFixedMinor < 0 || s.DepositFixedMinor > maxAmountMinor {
		s.DepositFixedMinor = 0
	}
	if s.RetentionOpenMonths <= 0 {
		s.RetentionOpenMonths = 12
	}
	if s.RetentionAcceptedYears <= 0 {
		s.RetentionAcceptedYears = 6
	}
	return s, nil
}

// reviewLink is the owner's review page when it is an http(s) URL with a host,
// at most 500 characters and without spaces or control characters; "" otherwise.
func reviewLink(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || len(v) > 500 || strings.IndexFunc(v, func(r rune) bool { return r <= ' ' || r == 0x7f }) >= 0 {
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return v
}

func decodeRequestForms(raw json.RawMessage) []requestForm {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return defaultRequestForms
	}
	var items []map[string]json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return defaultRequestForms
	}
	forms := make([]requestForm, 0, len(items))
	for _, it := range items {
		if it == nil {
			return defaultRequestForms
		}
		var f requestForm
		b, _ := json.Marshal(it)
		if json.Unmarshal(b, &f) != nil {
			return defaultRequestForms
		}
		forms = append(forms, f)
	}
	return forms
}

// formFor returns the watched form with this slug; the first match wins.
func (s settings) formFor(slug string) (requestForm, bool) {
	for _, f := range s.RequestForms {
		if f.Form == slug && slug != "" {
			return f, true
		}
	}
	return requestForm{}, false
}

// mapped is the set of every field id a role uses, photos included.
func (m fieldMap) mapped() map[string]bool {
	set := map[string]bool{}
	for _, id := range append([]string{m.Name, m.Email, m.Phone, m.Postcode, m.Service, m.Message, m.Urgency, m.Consent, m.Date, m.Units, m.Resource, m.Budget}, m.Photos...) {
		if id != "" {
			set[id] = true
		}
	}
	return set
}
