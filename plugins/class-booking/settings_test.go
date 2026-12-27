package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestSettingsDefaults(t *testing.T) {
	h := newFakeHost(t)
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if s.Timezone != "UTC" || s.Loc != time.UTC || !s.tzIsDefault() || s.BookingOpensDays != 14 ||
		s.Currency != "EUR" || s.LabelCustomer != "Client" || s.horizonDays() != 21 {
		t.Errorf("defaults = %+v", s)
	}
	h.settings = `{"studio_name":"Flow","booking_opens_days":30,"label_customer":"Member"}`
	s, _ = loadSettings()
	if s.StudioName != "Flow" || s.BookingOpensDays != 30 || s.LabelCustomer != "Member" || s.horizonDays() != 37 {
		t.Errorf("settings = %+v", s)
	}
}

func TestSettingsBadValuesFallBack(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"booking_opens_days":"many"}`
	if s, _ := loadSettings(); s.BookingOpensDays != 14 {
		t.Errorf("wrong type: days = %d", s.BookingOpensDays)
	}
	h.settings = `{"booking_opens_days":500}`
	if s, _ := loadSettings(); s.BookingOpensDays != 14 {
		t.Errorf("out of range: days = %d", s.BookingOpensDays)
	}
}

func TestSettingsTimezone(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Berlin"}`
	s, _ := loadSettings()
	if s.Loc.String() != "Europe/Berlin" || s.tzIsDefault() {
		t.Errorf("Europe/Berlin: loc %v default %v", s.Loc, s.tzIsDefault())
	}
	for _, tz := range []string{"", "Mars/Base", "UTC"} {
		h.settings = `{"timezone":"` + tz + `"}`
		s, _ := loadSettings()
		if s.Loc != time.UTC || !s.tzIsDefault() {
			t.Errorf("timezone %q: loc %v default %v, want UTC and default", tz, s.Loc, s.tzIsDefault())
		}
	}
}

// TestTZDataEmbedded: the wasm module has no zoneinfo files, so the build must
// embed them.
func TestTZDataEmbedded(t *testing.T) {
	raw, err := os.ReadFile("settings.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `_ "time/tzdata"`) {
		t.Error(`settings.go must import _ "time/tzdata"`)
	}
}

func TestSettingsBookDefaults(t *testing.T) {
	newFakeHost(t)
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if s.CancelWindowHours != 12 || s.LateCancelRule != "forfeit" || s.WaitlistCutoffMinutes != 120 ||
		s.WaitlistMax != 10 || s.MaxAttendees != 4 || s.SigninLinkMinutes != 30 || s.SigninLinksPerHour != 3 || !s.PayAtDesk ||
		s.TermsPath != "/waiver" || s.TermsVersion != 1 || s.HoldMinutes != 30 {
		t.Errorf("defaults = %+v", s)
	}
	if s.cancelWindow() != 12*time.Hour {
		t.Errorf("cancelWindow = %v", s.cancelWindow())
	}
	if s.signName() != "" {
		t.Errorf("signName = %q", s.signName())
	}
	s.StudioName = "Studio"
	if s.signName() != "Studio" {
		t.Errorf("signName = %q, want the studio name", s.signName())
	}
	s.MailFromName = "Team"
	if s.signName() != "Team" {
		t.Errorf("signName = %q, want the mail name", s.signName())
	}
}

func TestSettingsBookClamp(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"cancel_window_hours":999,"late_cancel_rule":"sometimes","waitlist_cutoff_minutes":-5,
		"waitlist_max":101,"max_attendees":11,"register_link_hours_before":25,"signin_link_minutes":1,"signin_links_per_hour":0,"terms_path":"//evil.example","terms_version":0}`
	s, _ := loadSettings()
	if s.CancelWindowHours != 12 || s.LateCancelRule != "forfeit" || s.WaitlistCutoffMinutes != 120 ||
		s.WaitlistMax != 10 || s.RegisterLinkHoursBefore != 2 || s.SigninLinkMinutes != 30 || s.SigninLinksPerHour != 3 ||
		s.TermsPath != "/waiver" || s.TermsVersion != 1 || s.HoldMinutes != 30 {
		t.Errorf("clamped = %+v", s)
	}
	h.settings = `{"late_cancel_rule":"free","cancel_window_hours":0,"waitlist_max":0,"max_attendees":1,"terms_path":"/terms/studio","terms_version":4}`
	s, _ = loadSettings()
	if s.LateCancelRule != "free" || s.CancelWindowHours != 0 || s.WaitlistMax != 0 || s.MaxAttendees != 1 || s.TermsPath != "/terms/studio" || s.TermsVersion != 4 {
		t.Errorf("valid values changed: %+v", s)
	}
	for _, p := range []string{"", "terms", "https://x.example", "/a\\b", "/a?b=1", "/a#b", "/a\nb", "/" + strings.Repeat("a", 200)} {
		if validTermsPath(p) {
			t.Errorf("terms path %q accepted", p)
		}
	}
}

func TestSettingsPayAtDeskFalse(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"pay_at_desk":false}`
	if s, _ := loadSettings(); s.PayAtDesk {
		t.Error("pay_at_desk false was turned back on")
	}
	h.settings = `{"studio_name":"Flow"}`
	if s, _ := loadSettings(); !s.PayAtDesk {
		t.Error("a missing pay_at_desk must keep the default true")
	}
}

// TestSettingsBoundsMatchSchema: the clamps use the bounds of plugin.json.
func TestSettingsBoundsMatchSchema(t *testing.T) {
	h := newFakeHost(t)
	m := loadManifest(t)
	for _, key := range []string{"cancel_window_hours", "waitlist_cutoff_minutes", "waitlist_max", "max_attendees", "register_link_hours_before",
		"signin_link_minutes", "signin_links_per_hour", "terms_version", "hold_minutes", "retention_months", "day_strip_days", "room_cancel_window_hours"} {
		p, ok := m.Settings.Properties[key]
		if !ok || p.Minimum == nil || p.Maximum == nil {
			t.Fatalf("%s: no bounds in plugin.json", key)
		}
		lo, hi := int(*p.Minimum), int(*p.Maximum)
		get := func(v int) int {
			h.settings = fmt.Sprintf(`{%q:%d}`, key, v)
			s, _ := loadSettings()
			return map[string]int{
				"cancel_window_hours": s.CancelWindowHours, "waitlist_cutoff_minutes": s.WaitlistCutoffMinutes,
				"waitlist_max": s.WaitlistMax, "max_attendees": s.MaxAttendees, "register_link_hours_before": s.RegisterLinkHoursBefore, "signin_link_minutes": s.SigninLinkMinutes,
				"signin_links_per_hour": s.SigninLinksPerHour, "terms_version": s.TermsVersion,
				"hold_minutes": s.HoldMinutes, "retention_months": s.RetentionMonths, "day_strip_days": s.DayStripDays, "room_cancel_window_hours": s.RoomCancelWindowHours,
			}[key]
		}
		def := int(p.Default.(float64))
		if got := get(lo); got != lo {
			t.Errorf("%s: min %d became %d", key, lo, got)
		}
		if got := get(hi); got != hi {
			t.Errorf("%s: max %d became %d", key, hi, got)
		}
		if got := get(lo - 1); got != def {
			t.Errorf("%s: %d became %d, want default %d", key, lo-1, got, def)
		}
		if got := get(hi + 1); got != def {
			t.Errorf("%s: %d became %d, want default %d", key, hi+1, got, def)
		}
	}
}

func TestSettingsRetentionMonths(t *testing.T) {
	h := newFakeHost(t)
	for in, want := range map[string]int{`{}`: 24, `{"retention_months":5}`: 24, `{"retention_months":121}`: 24, `{"retention_months":36}`: 36} {
		h.settings = in
		if s, _ := loadSettings(); s.RetentionMonths != want {
			t.Errorf("%s: RetentionMonths %d, want %d", in, s.RetentionMonths, want)
		}
	}
}

func TestSettingsSigninMode(t *testing.T) {
	h := newFakeHost(t)
	for raw, want := range map[string]bool{`{}`: false, `{"signin_mode":"own"}`: false, `{"signin_mode":"site"}`: true, `{"signin_mode":"other"}`: false, `{"signin_mode":7}`: false} {
		h.settings = raw
		if s, _ := loadSettings(); s.siteSignin() != want {
			t.Errorf("%s: siteSignin = %v, want %v", raw, s.siteSignin(), want)
		}
	}
}

func TestSettingsDays(t *testing.T) {
	h := newFakeHost(t)
	for in, want := range map[string]int{`{}`: 14, `{"day_strip_days":0}`: 14, `{"day_strip_days":61}`: 14, `{"day_strip_days":60}`: 60} {
		h.settings = in
		if s, _ := loadSettings(); s.DayStripDays != want {
			t.Errorf("%s: DayStripDays %d, want %d", in, s.DayStripDays, want)
		}
	}
	h.settings = `{"arrival_default":"` + strings.Repeat("a", 1001) + `"}`
	if s, _ := loadSettings(); utf8.RuneCountInString(s.ArrivalDefault) != 1000 {
		t.Errorf("arrival_default has %d runes, want 1000", utf8.RuneCountInString(s.ArrivalDefault))
	}
	h.settings = `{"arrival_default":" Door code 1234.\nSecond floor "}`
	if s, _ := loadSettings(); s.ArrivalDefault != "Door code 1234.\nSecond floor" {
		t.Errorf("arrival_default %q: lines or text lost", s.ArrivalDefault)
	}
}

func TestSettingsRooms(t *testing.T) {
	h := newFakeHost(t)
	for _, c := range []struct {
		in         string
		cancel     int
		step       int
		from, till string
	}{
		{`{}`, 24, 30, "08:00", "20:00"},
		{`{"room_cancel_window_hours":169,"room_step_minutes_default":45}`, 24, 30, "08:00", "20:00"},
		{`{"room_cancel_window_hours":0,"room_step_minutes_default":15}`, 0, 15, "08:00", "20:00"},
		{`{"room_step_minutes_default":60,"rooms_grid_from":"06:30","rooms_grid_to":"22:00"}`, 24, 60, "06:30", "22:00"},
		{`{"rooms_grid_from":"25:00"}`, 24, 30, "08:00", "20:00"},
		{`{"rooms_grid_from":"20:00","rooms_grid_to":"08:00"}`, 24, 30, "08:00", "20:00"},
		{`{"rooms_grid_from":"09:00","rooms_grid_to":"09:00"}`, 24, 30, "08:00", "20:00"},
		{`{"rooms_grid_from":7}`, 24, 30, "08:00", "20:00"},
	} {
		h.settings = c.in
		s, _ := loadSettings()
		if s.RoomCancelWindowHours != c.cancel || s.RoomStepMinutesDefault != c.step || s.RoomsGridFrom != c.from || s.RoomsGridTo != c.till {
			t.Errorf("%s: got %d %d %s %s, want %d %d %s %s", c.in, s.RoomCancelWindowHours, s.RoomStepMinutesDefault, s.RoomsGridFrom, s.RoomsGridTo, c.cancel, c.step, c.from, c.till)
		}
	}
}

func TestSettingsAllowanceKeys(t *testing.T) {
	h := newFakeHost(t)
	s, _ := loadSettings()
	if s.MemberEventCode != "" || !s.CheckoutBusiness || !s.CheckoutPromo {
		t.Errorf("defaults = %q %v %v", s.MemberEventCode, s.CheckoutBusiness, s.CheckoutPromo)
	}
	h.settings = `{"member_event_code":"  tuesday-42 ","checkout_business_fields":false,"checkout_promo_codes":false}`
	s, _ = loadSettings()
	if s.MemberEventCode != "tuesday-42" || s.CheckoutBusiness || s.CheckoutPromo {
		t.Errorf("read back = %q %v %v", s.MemberEventCode, s.CheckoutBusiness, s.CheckoutPromo)
	}
	h.settings = `{"member_event_code":"` + strings.Repeat("x", 100) + `"}`
	if s, _ = loadSettings(); len(s.MemberEventCode) != 64 {
		t.Errorf("code length = %d, want 64", len(s.MemberEventCode))
	}
}
