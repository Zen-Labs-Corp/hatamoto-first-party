package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestSettingsDefaults(t *testing.T) {
	var s settings
	if err := json.Unmarshal([]byte(`{}`), &s); err != nil {
		t.Fatal(err)
	}
	if s != (settings{GuardianAge: 16}) {
		t.Fatalf("defaults = %+v", s)
	}
}

func TestSettingsKeepValidValues(t *testing.T) {
	var s settings
	raw := `{"notify_email":" desk@example.com ","guardian_age":18,"contact_phone":"+1 555 0100","demo_banner":true}`
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}
	want := settings{NotifyEmail: "desk@example.com", GuardianAge: 18, ContactPhone: "+1 555 0100", DemoBanner: true}
	if s != want {
		t.Fatalf("settings = %+v, want %+v", s, want)
	}
}

func TestSettingsOutOfRangeAge(t *testing.T) {
	for _, age := range []string{"11", "22", "0", "-3", "1000"} {
		var s settings
		if err := json.Unmarshal([]byte(`{"guardian_age":`+age+`}`), &s); err != nil {
			t.Fatal(err)
		}
		if s.GuardianAge != 16 {
			t.Errorf("age %s -> %d, want 16", age, s.GuardianAge)
		}
	}
	for _, age := range []string{"12", "21"} {
		var s settings
		_ = json.Unmarshal([]byte(`{"guardian_age":`+age+`}`), &s)
		if age == "12" && s.GuardianAge != 12 || age == "21" && s.GuardianAge != 21 {
			t.Errorf("age %s -> %d", age, s.GuardianAge)
		}
	}
}

func TestSettingsJunkEmailAndPhone(t *testing.T) {
	for _, e := range []string{"no-at-sign", strings.Repeat("a", 250) + "@example.com", "a@b\\u0000.c"} {
		var s settings
		if err := json.Unmarshal([]byte(`{"notify_email":"`+e+`"}`), &s); err != nil {
			t.Fatal(err)
		}
		if s.NotifyEmail != "" {
			t.Errorf("email %q kept as %q", e, s.NotifyEmail)
		}
	}
	var s settings
	long := strings.Repeat("9", 60)
	_ = json.Unmarshal([]byte(`{"contact_phone":"`+long+`"}`), &s)
	if s.ContactPhone != long[:40] {
		t.Errorf("phone = %q, want 40 digits", s.ContactPhone)
	}
	s = settings{}
	_ = json.Unmarshal([]byte(`{"contact_phone":"12\u000734"}`), &s)
	if s.ContactPhone != "" {
		t.Errorf("phone with control char = %q", s.ContactPhone)
	}
}

func TestSettingsHostError(t *testing.T) {
	callHost = func(fn string, _, _ any) error {
		if fn != "settings.get" {
			t.Fatalf("unexpected host call %q", fn)
		}
		return errors.New("host down")
	}
	if s := loadSettings(); s != defaultSettings() {
		t.Fatalf("settings = %+v, want defaults", s)
	}
}
