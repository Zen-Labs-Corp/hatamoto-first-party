package main

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"
)

// withSettings installs a fake host that answers settings.get.
func withSettings(t *testing.T, raw string, hostErr error) {
	t.Helper()
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, _, out any) error {
		if fn != "settings.get" {
			t.Fatalf("unexpected host call %q", fn)
		}
		if hostErr != nil {
			return hostErr
		}
		return json.Unmarshal([]byte(raw), out)
	}
}

// TestSettingsDefaultsMatchManifest compares the Go defaults with plugin.json.
func TestSettingsDefaultsMatchManifest(t *testing.T) {
	b, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Schema struct {
			Properties map[string]struct {
				Default json.RawMessage `json:"default"`
			} `json:"properties"`
		} `json:"settings_schema"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	want := map[string]json.RawMessage{}
	for k, p := range m.Schema.Properties {
		want[k] = p.Default
	}
	raw, _ := json.Marshal(defaultSettings())
	var got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("keys: got %d, manifest %d", len(got), len(want))
	}
	for k, w := range want {
		var a, b any
		_ = json.Unmarshal(got[k], &a)
		_ = json.Unmarshal(w, &b)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s: default %s, manifest %s", k, got[k], w)
		}
	}
}

// TestSettingsClampToDefaults checks bad values fall back per key.
func TestSettingsClampToDefaults(t *testing.T) {
	withSettings(t, `{"default_access":"x","default_pin_full":false,"default_close_months":99,"default_pick_limit":-1,
"retention_months":0,"reminder_days":[7,0],"downloads_per_day":51,"owner_email":"nope"}`, nil)
	want := defaultSettings()
	want.DefaultPinFull = false
	if got := loadSettings(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// TestSettingsValuesKept checks valid values are read, cleaned and a wrong type is ignored.
func TestSettingsValuesKept(t *testing.T) {
	withSettings(t, `{"default_access":"link","default_close_months":0,"reminder_days":[1,7,7,3],"owner_email":" a@example.com ","downloads_per_day":"many"}`, nil)
	got := loadSettings()
	if got.DefaultAccess != "link" || got.DefaultCloseMonths != 0 || got.OwnerEmail != "a@example.com" || got.DownloadsPerDay != 5 {
		t.Fatalf("got %+v", got)
	}
	if !reflect.DeepEqual(got.ReminderDays, []int{7, 3, 1}) {
		t.Fatalf("reminders = %v", got.ReminderDays)
	}
}

// TestSettingsHostErrorGivesDefaults checks the loader fails open.
func TestSettingsHostErrorGivesDefaults(t *testing.T) {
	withSettings(t, "", errors.New("host down"))
	if got := loadSettings(); !reflect.DeepEqual(got, defaultSettings()) {
		t.Fatalf("got %+v", got)
	}
}

// TestSettingsClosesOn checks the closing date arithmetic.
func TestSettingsClosesOn(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	if got := closesOn(day(2026, 6, 14), 12); got == nil || !got.Equal(day(2027, 6, 14)) {
		t.Errorf("12 months: %v", got)
	}
	if got := closesOn(day(2026, 6, 14), 0); got != nil {
		t.Errorf("0 months: %v", got)
	}
	if got := closesOn(day(2026, 1, 31), 1); got == nil || !got.Equal(day(2026, 2, 28)) {
		t.Errorf("month end: %v", got)
	}
	if got := closesOn(day(2026, 11, 30), 3); got == nil || !got.Equal(day(2027, 2, 28)) {
		t.Errorf("year wrap: %v", got)
	}
}
