package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // wasm has no zoneinfo
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// settings is the subset of the plugin settings this part reads. The Stripe
// keys are never read here and never logged.
type settings struct {
	Timezone              string `json:"timezone"`
	Currency              string `json:"currency"`
	TestLeadHours         int64  `json:"test_lead_hours"`
	TestValidDays         int64  `json:"test_valid_days"`
	DepositPercentDefault int64  `json:"deposit_percent_default"`

	SlotStepMinutes   int64  `json:"slot_step_minutes"`   // 5-60, a multiple of 5
	HorizonDays       int64  `json:"horizon_days"`        // 7-365
	MinNoticeMinutes  int64  `json:"min_notice_minutes"`  // 0-525600
	HoldMinutes       int64  `json:"hold_minutes"`        // 5-30
	CancelWindowHours int64  `json:"cancel_window_hours"` // 0-336
	ReminderHours     int64  `json:"reminder_hours"`      // 2-72
	AnyoneRule        string `json:"anyone_rule"`         // only "first_free"
	ContactEmail      string `json:"contact_email"`       // one plain address or ""
	Phone             string `json:"phone"`               // up to 40 runes
	Address           string `json:"address"`             // up to 300 runes

	RetentionClientMonths int64  `json:"retention_client_months"` // 6-120
	RetentionTestMonths   int64  `json:"retention_test_months"`   // 6-120
	VoucherValidityMonths int64  `json:"voucher_validity_months"` // 1-120, months
	VoucherAmounts        string `json:"voucher_amounts"`         // whole units, comma separated
	VoucherMin            int64  `json:"voucher_min"`             // whole units, 1-10000
	VoucherMax            int64  `json:"voucher_max"`             // whole units, 1-10000
	VoucherPrefix         string `json:"voucher_prefix"`          // up to four capitals
	RetentionVoucherYears int64  `json:"retention_voucher_years"` // 1-10

	AreaType        string `json:"area_type"`         // content type slug of the areas
	TravelMinutes   int64  `json:"travel_minutes"`    // 0-240, a multiple of 5
	AfterVisitEmail bool   `json:"after_visit_email"` // default off
	ReviewURL       string `json:"review_url"`        // https only, up to 500; "" = none

	DiscreetMessages bool   `json:"discreet_messages"` // default off
	AskBirthDate     string `json:"ask_birth_date"`    // off, optional or required
	IntakeLinkKey    string `json:"intake_link_key"`   // pik1_ key; never logged, never returned
	AcceptingNew     bool   `json:"accepting_new"`     // default on

	// Loc is Timezone loaded; UTC when the name is unknown.
	Loc *time.Location `json:"-"`
	// BadTimezone is the configured name that did not load ("" when fine).
	BadTimezone string `json:"-"`
}

func defaultSettings() settings {
	return settings{
		Timezone: "UTC", Currency: "EUR", TestLeadHours: 48, TestValidDays: 183,
		DepositPercentDefault: 25, Loc: time.UTC,
		SlotStepMinutes: 15, HorizonDays: 90, MinNoticeMinutes: 120, HoldMinutes: 10,
		CancelWindowHours: 48, ReminderHours: 24, AnyoneRule: "first_free",
		RetentionClientMonths: 24, RetentionTestMonths: 24,
		VoucherValidityMonths: 60, VoucherAmounts: "25,50,100", VoucherMin: 10, VoucherMax: 500,
		RetentionVoucherYears: 6,
		AreaType:              "service-area", TravelMinutes: 30,
		AskBirthDate: "off", AcceptingNew: true,
	}
}

// UnmarshalJSON starts from the defaults so a missing key keeps its default,
// then normalizes what was read.
func (s *settings) UnmarshalJSON(b []byte) error {
	type plain settings
	p := plain(defaultSettings())
	err := json.Unmarshal(b, &p)
	*s = settings(p)
	s.normalize()
	return err
}

// normalize replaces an out-of-range or malformed value by its default. It
// never fails.
func (s *settings) normalize() {
	d := defaultSettings()
	if len(s.Currency) != 3 || !isUpperASCII(s.Currency) {
		s.Currency = d.Currency
	}
	s.Loc, s.BadTimezone = time.UTC, ""
	if loc, err := time.LoadLocation(s.Timezone); err == nil && s.Timezone != "" {
		s.Loc = loc
	} else {
		if s.Timezone != "" {
			s.BadTimezone = s.Timezone
		}
		s.Timezone = d.Timezone
	}
	s.TestLeadHours = clamp(s.TestLeadHours, 0, 720, d.TestLeadHours)
	s.TestValidDays = clamp(s.TestValidDays, 1, 730, d.TestValidDays)
	s.DepositPercentDefault = clamp(s.DepositPercentDefault, 0, 100, d.DepositPercentDefault)
	s.SlotStepMinutes = clamp(s.SlotStepMinutes, 5, 60, d.SlotStepMinutes)
	if s.SlotStepMinutes%5 != 0 {
		s.SlotStepMinutes = d.SlotStepMinutes
	}
	s.HorizonDays = clamp(s.HorizonDays, 7, 365, d.HorizonDays)
	s.MinNoticeMinutes = clamp(s.MinNoticeMinutes, 0, 525600, d.MinNoticeMinutes)
	s.HoldMinutes = clamp(s.HoldMinutes, 5, 30, d.HoldMinutes)
	s.CancelWindowHours = clamp(s.CancelWindowHours, 0, 336, d.CancelWindowHours)
	s.ReminderHours = clamp(s.ReminderHours, 2, 72, d.ReminderHours)
	s.RetentionClientMonths = clamp(s.RetentionClientMonths, 6, 120, d.RetentionClientMonths)
	s.RetentionTestMonths = clamp(s.RetentionTestMonths, 6, 120, d.RetentionTestMonths)
	if s.AnyoneRule != "first_free" {
		s.AnyoneRule = d.AnyoneRule
	}
	if !validEmail(s.ContactEmail) {
		s.ContactEmail = ""
	}
	if !plainText(s.Phone, 40) {
		s.Phone = ""
	}
	if !plainText(s.Address, 300) {
		s.Address = ""
	}
	s.VoucherValidityMonths = clamp(s.VoucherValidityMonths, 1, 120, d.VoucherValidityMonths)
	s.VoucherMin = clamp(s.VoucherMin, 1, 10000, d.VoucherMin)
	s.VoucherMax = clamp(s.VoucherMax, 1, 10000, d.VoucherMax)
	if s.VoucherMax < s.VoucherMin {
		s.VoucherMin, s.VoucherMax = d.VoucherMin, d.VoucherMax
	}
	if !voucherPrefixRe.MatchString(s.VoucherPrefix) {
		s.VoucherPrefix = ""
	}
	s.RetentionVoucherYears = clamp(s.RetentionVoucherYears, 1, 10, d.RetentionVoucherYears)
	if !voucherAmountsRe.MatchString(s.VoucherAmounts) {
		s.VoucherAmounts = d.VoucherAmounts
	}
	if !areaTypeRe.MatchString(s.AreaType) {
		s.AreaType = d.AreaType
	}
	s.TravelMinutes = clamp(s.TravelMinutes, 0, 240, d.TravelMinutes)
	s.TravelMinutes -= s.TravelMinutes % 5
	if !httpsURL(s.ReviewURL) {
		s.ReviewURL = ""
	}
	if s.AskBirthDate != "off" && s.AskBirthDate != "optional" && s.AskBirthDate != "required" {
		s.AskBirthDate = d.AskBirthDate
	}
	if !intakeKeyRe.MatchString(s.IntakeLinkKey) {
		s.IntakeLinkKey = ""
	}
}

// httpsURL reports an absolute https URL of up to 500 bytes with a host.
func httpsURL(v string) bool {
	if v == "" || len(v) > 500 || !plainText(v, 500) || strings.ContainsAny(v, " \"'<>\\") {
		return false
	}
	u, err := url.Parse(v)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.Opaque == ""
}

var (
	voucherPrefixRe  = regexp.MustCompile(`^[A-Z]{0,4}$`)
	areaTypeRe       = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	intakeKeyRe      = regexp.MustCompile(`^$|^pik1_[A-Za-z0-9_-]{43}$`)
	voucherAmountsRe = regexp.MustCompile(`^[0-9]{1,5}(,[0-9]{1,5}){0,7}$`)
)

// voucherAmountsMinor is the offered amounts in minor units, in the order
// listed; zero and repeated amounts are dropped.
func (s settings) voucherAmountsMinor() []int64 {
	unit := pow10(currencyExp(s.Currency))
	seen := map[int64]bool{}
	var out []int64
	for _, f := range strings.Split(s.VoucherAmounts, ",") {
		n, err := strconv.ParseInt(f, 10, 64)
		if err != nil || n <= 0 || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n*unit)
	}
	return out
}

// voucherBoundsMinor is the smallest and largest custom amount in minor units.
func (s settings) voucherBoundsMinor() (min, max int64) {
	unit := pow10(currencyExp(s.Currency))
	return s.VoucherMin * unit, s.VoucherMax * unit
}

func pow10(exp int) int64 {
	n := int64(1)
	for ; exp > 0; exp-- {
		n *= 10
	}
	return n
}

// loadSettings is for admin routes: a host error gives the defaults (fail
// open) and nothing is logged.
func loadSettings() settings {
	s := defaultSettings()
	if err := callHost("settings.get", struct{}{}, &s); err != nil {
		return defaultSettings()
	}
	return s
}

// loadSettingsStrict is for writes that depend on a setting (the currency
// scale of stored prices): a host error is returned, never defaulted.
func loadSettingsStrict() (settings, error) {
	s := defaultSettings()
	err := callHost("settings.get", struct{}{}, &s)
	return s, err
}

// loadWriteSettings is for routes that turn local time into stored time: a
// host error or a time zone that does not load refuses the request, so
// nothing is ever stored at UTC by mistake.
func loadWriteSettings() (settings, *sdk.HTTPResponse) {
	s := defaultSettings()
	if err := callHost("settings.get", struct{}{}, &s); err != nil {
		r := unavailable()
		return s, &r
	}
	if s.BadTimezone != "" {
		r := failReply(http.StatusBadRequest, "the time zone setting is not a valid time zone name; fix it in the plugin settings")
		return s, &r
	}
	return s, nil
}

// clamp returns def when v is outside lo..hi.
func clamp(v, lo, hi, def int64) int64 {
	if v < lo || v > hi {
		return def
	}
	return v
}

// plainText is valid UTF-8 of at most max runes with no control character.
func plainText(v string, max int) bool {
	return utf8.ValidString(v) && utf8.RuneCountInString(v) <= max && !hasControl(v)
}

func isUpperASCII(v string) bool {
	for _, r := range v {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}
