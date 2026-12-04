package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestFlowSettingsDefaults(t *testing.T) {
	newFakeHost(t)
	f := loadFlowSettings()
	if f.Base != defaultSettings() {
		t.Errorf("Base = %+v", f.Base)
	}
	if f.Loc.String() != "UTC" || f.stripeReady() {
		t.Errorf("loc %v ready %v", f.Loc, f.stripeReady())
	}
	b := f.Base
	if b.RetentionBookingDays != 1095 || b.ChildFreeUnderAge != 4 || b.CityTaxCollect != "hotel" ||
		b.CheckinFrom != "15:00" || b.CheckoutBy != "11:00" || b.HoldMinutes != 30 {
		t.Errorf("defaults = %+v", b)
	}
}

func TestFlowSettingsReadsScaffoldAndFlowKeys(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"hotel_name":"Casa Albero","city_tax_collect":"online","hold_minutes":45,
		"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12",
		"contact_email":"desk@example.com","phone":"+39 055 1","address":"Via Roma 1","timezone":"Europe/Rome",
		"child_free_age":9,"keep_bookings_years":9,"pay_at_hotel":true}`
	f := loadFlowSettings()
	if f.Base.HotelName != "Casa Albero" || f.Base.CityTaxCollect != "online" || f.Base.HoldMinutes != 45 {
		t.Errorf("Base = %+v", f.Base)
	}
	if f.Base.ChildFreeUnderAge != 4 || f.Base.RetentionBookingDays != 1095 || f.Base.AllowPayAtHotel {
		t.Errorf("old key names were read: %+v", f.Base)
	}
	if !f.stripeReady() || f.ContactEmail != "desk@example.com" || f.Phone != "+39 055 1" ||
		f.Address != "Via Roma 1" || f.Loc.String() != "Europe/Rome" {
		t.Errorf("flow keys = %+v", f)
	}
	if n := len(h.calls) + len(h.entityCalls); n != 0 {
		t.Errorf("unexpected host calls: %d", n)
	}
}

func TestFlowSettingsBadValuesFallBack(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"stripe_secret_key":"nope","stripe_webhook_secret":"whsec_x","contact_email":"not an email",
		"timezone":"Mars/Base","phone":"` + strings.Repeat("9", 100) + `"}`
	f := loadFlowSettings()
	if f.StripeKey != "" || f.StripeHook != "" || f.ContactEmail != "" || f.Loc.String() != "UTC" {
		t.Errorf("bad values kept: %+v", f)
	}
	if len([]rune(f.Phone)) != maxPhone {
		t.Errorf("phone length %d", len(f.Phone))
	}
}

func TestStripeReadyNeedsBoth(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"stripe_secret_key":"sk_test_abcdefghij12"}`
	if loadFlowSettings().stripeReady() {
		t.Error("ready with only the secret key")
	}
	h.settings = `{"stripe_webhook_secret":"whsec_abcdefghij12"}`
	if loadFlowSettings().stripeReady() {
		t.Error("ready with only the webhook secret")
	}
}

func TestFlowSettingsHostErrorFallsBack(t *testing.T) {
	newFakeHost(t)
	callHost = func(fn string, _, _ any) error {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}
	f := loadFlowSettings()
	if f.Base != defaultSettings() || f.stripeReady() || f.Loc.String() != "UTC" {
		t.Errorf("fallback = %+v", f)
	}
}

func TestContractListsFlowAdditions(t *testing.T) {
	c := readFile(t, "CONTRACT.md")
	i := strings.Index(c, "## 19. booking-flow additions")
	if i < 0 {
		t.Fatal("CONTRACT.md has no section 19")
	}
	if a := strings.Index(c, "## Appendix"); a < i {
		t.Error("section 19 must come before the appendices")
	}
	sec := c[i:strings.Index(c, "## Appendix")]
	for _, w := range []string{"`" + setContactEmail + "`", "`" + setPhone + "`", "`" + setAddress + "`",
		"`" + setTimezone + "`", "`search_date`", "`stay_meta`", "cancel_days_before"} {
		if !strings.Contains(sec, w) {
			t.Errorf("section 19 lacks %s", w)
		}
	}
}

func TestPlanSellable(t *testing.T) {
	keys := flowSettings{StripeKey: "sk", StripeHook: "wh"}
	for _, c := range []struct {
		name  string
		s     flowSettings
		mode  string
		allow bool
		want  bool
	}{
		{"keys, full", keys, "full", false, true},
		{"keys, deposit", keys, "deposit", false, true},
		{"keys, hotel", keys, "pay_at_hotel", false, true},
		{"no keys, full, allowed", flowSettings{}, "full", true, false},
		{"no keys, deposit, allowed", flowSettings{}, "deposit", true, false},
		{"no keys, hotel, allowed", flowSettings{}, "pay_at_hotel", true, true},
		{"no keys, hotel, not allowed", flowSettings{}, "pay_at_hotel", false, false},
	} {
		c.s.Base.AllowPayAtHotel = c.allow
		if got := c.s.planSellable(c.mode); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	open := flowSettings{}
	open.Base.AllowPayAtHotel = true
	if !open.keylessOpen() || keys.keylessOpen() || (flowSettings{}).keylessOpen() {
		t.Error("keylessOpen")
	}
}
