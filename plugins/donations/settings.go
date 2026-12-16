package main

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	fundDefault      = "where_most_needed"
	fundDefaultLabel = "Where most needed"
	maxPresets       = 6
	maxFunds         = 20
	defaultStatement = "No goods or services were provided in return for this gift."
)

var (
	stripeKeyRe  = regexp.MustCompile(`^(sk|rk)_(test|live)_[A-Za-z0-9]{10,200}$`)
	stripeHookRe = regexp.MustCompile(`^whsec_[A-Za-z0-9]{10,200}$`)
	currencyRe   = regexp.MustCompile(`^[A-Z]{3}$`)
	fundSlugRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	typeSlugRe   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)
	notifyMailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	statusRe     = regexp.MustCompile(`^([A-Za-z0-9]{2,64})?$`)
	allFrequency = []string{"one_off", "monthly", "yearly", "weekly"}
)

// preset is one amount button, in whole currency units.
type preset struct {
	Amount int64  `json:"amount"`
	Label  string `json:"label"`
}

// fund is one fund a gift can be designated to.
type fund struct {
	Slug  string `json:"slug"`
	Label string `json:"label"`
}

// settings is the normalised settings document. Key names are the contract's.
type settings struct {
	Currency         string
	PresetsOneOff    []preset
	PresetsMonthly   []preset
	Frequencies      []string
	Min, Max         int64 // whole units
	settingsFunds    []fund
	DesignationTypes []string
	StripeKey        string
	StripeHook       string
	RegisteredNumber string
	NonprofitStatus  string
	ReceiptSender    string
	StatementText    string
	NotifyMode       string
	NotifyEmail      string
	RetentionYears   int
	MaxSessions      int
}

func defaultSettings() settings {
	return settings{
		Currency:       "GBP",
		PresetsOneOff:  []preset{{10, ""}, {25, ""}, {50, ""}},
		PresetsMonthly: []preset{{5, ""}, {10, ""}, {25, ""}},
		Frequencies:    []string{"monthly", "one_off"},
		Min:            1, Max: 10000,
		StatementText:  defaultStatement,
		NotifyMode:     "daily",
		RetentionYears: 7,
		MaxSessions:    20,
	}
}

// loadSettings reads the settings with one host call. A malformed value falls
// back to its default; the bool is false only when the host call failed, for
// hooks that leave the page alone then.
func loadSettings() (settings, bool) {
	s := defaultSettings()
	var doc json.RawMessage
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &doc); err != nil {
		return s, false
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(doc, &raw) != nil {
		return s, true
	}
	// get decodes one key into v and reports whether it held a valid value.
	get := func(key string, v any) bool {
		r, ok := raw[key]
		return ok && json.Unmarshal(r, v) == nil
	}
	var cur string
	if get("currency", &cur) && currencyRe.MatchString(cur) {
		s.Currency = cur
	}
	if get("min_amount", &s.Min); s.Min < 1 {
		s.Min = 1
	}
	if !get("max_amount", &s.Max) {
		s.Max = 10000
	}
	s.Max = max(s.Max, s.Min)
	var pr struct {
		OneOff  []preset `json:"one_off"`
		Monthly []preset `json:"monthly"`
	}
	if get("presets", &pr) {
		if pr.OneOff != nil {
			s.PresetsOneOff = pr.OneOff
		}
		if pr.Monthly != nil {
			s.PresetsMonthly = pr.Monthly
		}
	}
	s.PresetsOneOff = s.cleanPresets(s.PresetsOneOff)
	s.PresetsMonthly = s.cleanPresets(s.PresetsMonthly)
	var freqs []string
	if get("frequencies", &freqs) {
		var ok []string
		for _, f := range freqs {
			if slices.Contains(allFrequency, f) && !slices.Contains(ok, f) {
				ok = append(ok, f)
			}
		}
		if len(ok) > 0 {
			s.Frequencies = ok
		}
	}
	var funds []fund
	if get("funds", &funds) {
		for _, f := range funds {
			f.Label = capRunes(strings.TrimSpace(f.Label), 120)
			if fundSlugRe.MatchString(f.Slug) && f.Label != "" && f.Slug != fundDefault &&
				!slices.ContainsFunc(s.settingsFunds, func(o fund) bool { return o.Slug == f.Slug }) &&
				len(s.settingsFunds) < maxFunds {
				s.settingsFunds = append(s.settingsFunds, f)
			}
		}
	}
	var types []string
	if get("designation_types", &types) {
		for _, ty := range types {
			if typeSlugRe.MatchString(ty) && !slices.Contains(s.DesignationTypes, ty) {
				s.DesignationTypes = append(s.DesignationTypes, ty)
			}
		}
	}
	var key, hook string
	if get("stripe_secret_key", &key) && stripeKeyRe.MatchString(key) {
		s.StripeKey = key
	}
	if get("stripe_webhook_secret", &hook) && stripeHookRe.MatchString(hook) {
		s.StripeHook = hook
	}
	var str string
	if get("registered_number", &str) {
		s.RegisteredNumber = capRunes(strings.TrimSpace(str), 40)
	}
	if get("nonprofit_status", &str) && statusRe.MatchString(str) {
		s.NonprofitStatus = str
	}
	if get("receipt_sender_name", &str) {
		s.ReceiptSender = capRunes(strings.TrimSpace(str), 120)
	}
	if get("statement_text", &str) {
		s.StatementText = capRunes(strings.TrimSpace(str), 500)
	}
	if get("notify_mode", &str) && slices.Contains([]string{"each", "daily", "off"}, str) {
		s.NotifyMode = str
	}
	if get("notify_email", &str) && len(str) <= 254 && notifyMailRe.MatchString(str) {
		s.NotifyEmail = str
	}
	var n int
	if get("retention_years", &n) && n >= 1 && n <= 10 {
		s.RetentionYears = n
	}
	if get("max_sessions_per_minute", &n) && n >= 1 && n <= 1000 {
		s.MaxSessions = n
	}
	return s, true
}

// cleanPresets keeps the presets inside min..max, at most six.
func (s settings) cleanPresets(in []preset) []preset {
	out := []preset{}
	for _, p := range in {
		if p.Amount >= s.Min && p.Amount <= s.Max && len(out) < maxPresets {
			p.Label = capRunes(strings.TrimSpace(p.Label), 120)
			out = append(out, p)
		}
	}
	return out
}

// funds is every fund a gift can go to: where most needed first, then the
// owner's funds.
func (s settings) funds() []fund {
	return append([]fund{{fundDefault, fundDefaultLabel}}, s.settingsFunds...)
}

// stripeReady reports whether both Stripe keys are present and well formed.
func (s settings) stripeReady() bool { return s.StripeKey != "" && s.StripeHook != "" }

func capRunes(v string, n int) string {
	r := []rune(v)
	if len(r) > n {
		return string(r[:n])
	}
	return v
}
