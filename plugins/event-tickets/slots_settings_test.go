package main

import (
	"strings"
	"testing"
)

func TestSlotWindowSetting(t *testing.T) {
	for name, c := range map[string]struct {
		raw  string
		want int
	}{
		"unset": {`{}`, 180},
		"30":    {`{"slot_window_days":30}`, 30},
		"1":     {`{"slot_window_days":1}`, 1},
		"366":   {`{"slot_window_days":366}`, 366},
		"0":     {`{"slot_window_days":0}`, 180},
		"367":   {`{"slot_window_days":367}`, 180},
		"-1":    {`{"slot_window_days":-1}`, 180},
	} {
		fakeSettings(t, c.raw, nil)
		if got := loadSettings().slotWindow(); got != c.want {
			t.Errorf("%s: window %d, want %d", name, got, c.want)
		}
	}
}

func TestAlertEmailSetting(t *testing.T) {
	long := strings.Repeat("a", 250) + "@b.cd"
	for name, c := range map[string]struct{ raw, want string }{
		"unset":    {`{}`, ""},
		"valid":    {`{"alert_email":"owner@example.org"}`, "owner@example.org"},
		"trimmed":  {`{"alert_email":" owner@example.org "}`, "owner@example.org"},
		"no at":    {`{"alert_email":"nope"}`, ""},
		"no local": {`{"alert_email":"@example.org"}`, ""},
		"no host":  {`{"alert_email":"owner@"}`, ""},
		"space":    {`{"alert_email":"own er@example.org"}`, ""},
		"two ats":  {`{"alert_email":"a@b@example.org"}`, ""},
		"255":      {`{"alert_email":"` + long + `"}`, ""},
	} {
		fakeSettings(t, c.raw, nil)
		if got := loadSettings().AlertEmail; got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if len(long) != 255 {
		t.Fatalf("long is %d bytes", len(long))
	}
	fakeSettings(t, `{"alert_email":"`+strings.Repeat("a", 249)+`@b.cd"}`, nil)
	if loadSettings().AlertEmail == "" {
		t.Error("254 bytes must be kept")
	}
}
