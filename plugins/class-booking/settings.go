package main

import (
	"encoding/json"
	"time"
	_ "time/tzdata" // the wasm module has no zoneinfo files

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/class-booking/slots"
	"hatamoto.dev/sdk"
)

// settings is what the plugin reads from the settings document (CONTRACT.md
// section 9). The Stripe secrets are not here: only the payment code reads
// them (stripeConfig).
type settings struct {
	StudioName       string `json:"studio_name"`
	Currency         string `json:"currency"`
	Timezone         string `json:"timezone"`
	BookingOpensDays int    `json:"booking_opens_days"`
	MailFromName     string `json:"mail_from_name"`
	LabelCustomer    string `json:"label_customer"`

	// Online booking (CONTRACT.md section 9).
	CancelWindowHours     int    `json:"cancel_window_hours"`
	LateCancelRule        string `json:"late_cancel_rule"` // "forfeit" or "free"
	WaitlistCutoffMinutes int    `json:"waitlist_cutoff_minutes"`
	WaitlistMax           int    `json:"waitlist_max"`
	// MaxAttendees is the most attendees one booking holds; 1 = one place per
	// booking, no attendee picker.
	MaxAttendees int `json:"max_attendees"`
	// RegisterLinkHoursBefore is how long before a session its instructor gets the register link.
	RegisterLinkHoursBefore int    `json:"register_link_hours_before"`
	SigninLinkMinutes       int    `json:"signin_link_minutes"`
	SigninLinksPerHour      int    `json:"signin_links_per_hour"`
	PayAtDesk               bool   `json:"pay_at_desk"`
	TermsPath               string `json:"terms_path"`
	TermsVersion            int    `json:"terms_version"`
	HoldMinutes             int    `json:"hold_minutes"`
	// DayStripDays is how many days the desk-day strip shows.
	DayStripDays int `json:"day_strip_days"`
	// ArrivalDefault is the arrival info of a desk-day buyer when the room has
	// none; it is never rendered on a public page.
	ArrivalDefault string `json:"arrival_default"`
	// Hourly rooms: the free-cancel window of a room without its own, the
	// start step of a room without its own, and the desk grid's day span.
	RoomCancelWindowHours  int    `json:"room_cancel_window_hours"`
	RoomStepMinutesDefault int    `json:"room_step_minutes_default"` // 15, 30 or 60
	RoomsGridFrom          string `json:"rooms_grid_from"`           // "HH:MM"
	RoomsGridTo            string `json:"rooms_grid_to"`             // "HH:MM", after RoomsGridFrom
	RetentionMonths        int    `json:"retention_months"`
	SigninMode             string `json:"signin_mode"` // "own" or "site"

	// Allowances: the event code only customers with an active plan see on My
	// account, and the two optional Checkout fields.
	MemberEventCode  string `json:"member_event_code"`
	CheckoutBusiness bool   `json:"checkout_business_fields"`
	CheckoutPromo    bool   `json:"checkout_promo_codes"`

	// Loc is Timezone resolved; UTC when the name is empty or unknown.
	Loc *time.Location `json:"-"`
}

func defaultSettings() settings {
	return settings{
		Currency: "EUR", Timezone: "UTC", BookingOpensDays: 14, LabelCustomer: "Client", Loc: time.UTC,
		CancelWindowHours: 12, LateCancelRule: "forfeit", WaitlistCutoffMinutes: 120, WaitlistMax: 10, MaxAttendees: 4, RegisterLinkHoursBefore: 2,
		SigninLinkMinutes: 30, SigninLinksPerHour: 3, PayAtDesk: true, TermsPath: "/waiver", TermsVersion: 1, HoldMinutes: 30, DayStripDays: 14, RetentionMonths: 24, SigninMode: "own",
		RoomCancelWindowHours: 24, RoomStepMinutesDefault: 30, RoomsGridFrom: "08:00", RoomsGridTo: "20:00",
		CheckoutBusiness: true, CheckoutPromo: true,
	}
}

// siteSignin reports whether customers are identified by the site's sign-in.
func (s settings) siteSignin() bool { return s.SigninMode == "site" }

// clampInt returns v, or def when v lies outside min..max (the bounds of
// plugin.json settings_schema).
func clampInt(v, lo, hi, def int) int {
	if v < lo || v > hi {
		return def
	}
	return v
}

// validTermsPath accepts a local path: one leading "/", no backslash, query,
// fragment or control character, at most 200 bytes.
func validTermsPath(p string) bool {
	if len(p) == 0 || len(p) > 200 || p[0] != '/' || (len(p) > 1 && p[1] == '/') {
		return false
	}
	for i := 0; i < len(p); i++ {
		if c := p[i]; c < 0x20 || c == 0x7f || c == '\\' || c == '?' || c == '#' {
			return false
		}
	}
	return true
}

// loadSettings reads the settings with one host call. A bad or missing value
// falls back to the contract default, so the admin page keeps working; the
// error is the host's, for callers that care.
func loadSettings() (settings, error) {
	s := defaultSettings()
	var raw json.RawMessage
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return s, err
	}
	if json.Unmarshal(raw, &s) != nil {
		s = defaultSettings()
	}
	d := defaultSettings()
	s.BookingOpensDays = clampInt(s.BookingOpensDays, 1, 90, d.BookingOpensDays)
	s.CancelWindowHours = clampInt(s.CancelWindowHours, 0, 168, d.CancelWindowHours)
	s.WaitlistCutoffMinutes = clampInt(s.WaitlistCutoffMinutes, 0, 1440, d.WaitlistCutoffMinutes)
	s.WaitlistMax = clampInt(s.WaitlistMax, 0, 100, d.WaitlistMax)
	s.MaxAttendees = clampInt(s.MaxAttendees, 1, 10, d.MaxAttendees)
	s.RegisterLinkHoursBefore = clampInt(s.RegisterLinkHoursBefore, 1, 24, d.RegisterLinkHoursBefore)
	s.SigninLinkMinutes = clampInt(s.SigninLinkMinutes, 5, 1440, d.SigninLinkMinutes)
	s.SigninLinksPerHour = clampInt(s.SigninLinksPerHour, 1, 10, d.SigninLinksPerHour)
	s.TermsVersion = clampInt(s.TermsVersion, 1, 1000, d.TermsVersion)
	s.HoldMinutes = clampInt(s.HoldMinutes, 30, 120, d.HoldMinutes)
	s.RetentionMonths = clampInt(s.RetentionMonths, 6, 120, d.RetentionMonths)
	s.DayStripDays = clampInt(s.DayStripDays, 1, 60, d.DayStripDays)
	s.RoomCancelWindowHours = clampInt(s.RoomCancelWindowHours, 0, 168, d.RoomCancelWindowHours)
	if s.RoomStepMinutesDefault != 15 && s.RoomStepMinutesDefault != 30 && s.RoomStepMinutesDefault != 60 {
		s.RoomStepMinutesDefault = d.RoomStepMinutesDefault
	}
	fh, fm, okFrom := slots.ParseHM(s.RoomsGridFrom)
	th, tm, okTo := slots.ParseHM(s.RoomsGridTo)
	if !okFrom || !okTo || th*60+tm <= fh*60+fm {
		s.RoomsGridFrom, s.RoomsGridTo = d.RoomsGridFrom, d.RoomsGridTo
	}
	s.MemberEventCode = capText(plainText(s.MemberEventCode, false), 64)
	s.ArrivalDefault = capText(plainText(s.ArrivalDefault, true), 1000)
	if s.LateCancelRule != "forfeit" && s.LateCancelRule != "free" {
		s.LateCancelRule = d.LateCancelRule
	}
	if s.SigninMode != "site" {
		s.SigninMode = d.SigninMode
	}
	if !validTermsPath(s.TermsPath) {
		s.TermsPath = d.TermsPath
	}
	s.Loc = time.UTC
	if s.Timezone != "" {
		if loc, err := time.LoadLocation(s.Timezone); err == nil {
			s.Loc = loc
		}
	}
	return s, nil
}

// horizonDays is how many days ahead sessions are generated.
func (s settings) horizonDays() int { return s.BookingOpensDays + 7 }

// maxWeek is the last schedule week (0 is this one) that is ever offered.
const maxWeek = 12

// lastWeek is the last schedule week (0 is this one) the generator fills.
func (s settings) lastWeek() int { return (s.horizonDays() - 1) / 7 }

// pagedWeek is the last schedule week to offer: the generated weeks, or the
// week of the latest scheduled session when a one-off or moved class lies
// further ahead, never beyond maxWeek. today is local midnight.
func (s settings) pagedWeek(latest *time.Time, today time.Time) int {
	last := s.lastWeek()
	if latest != nil {
		if w := calendarDays(today, latest.In(today.Location())) / 7; w > last {
			last = w
		}
	}
	return min(last, maxWeek)
}

// tzIsDefault reports that the zone in use is UTC because the owner has not
// set one (or set one that does not exist).
func (s settings) tzIsDefault() bool { return s.Loc == time.UTC }

// signName is the signature of every mail: the owner's name, else the studio's.
func (s settings) signName() string {
	if s.MailFromName != "" {
		return s.MailFromName
	}
	return s.StudioName
}

// cancelWindow is how long before a class a cancel is still free.
func (s settings) cancelWindow() time.Duration {
	return time.Duration(s.CancelWindowHours) * time.Hour
}
