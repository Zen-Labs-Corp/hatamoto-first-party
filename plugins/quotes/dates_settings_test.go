package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

func datesFrom(t *testing.T, raw string) settings {
	t.Helper()
	newFakeHost(t).settings = raw
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDatesDefaultsOff(t *testing.T) {
	s := datesFrom(t, `{}`)
	if datesOn(s) {
		t.Fatal("dates are on with no resource_type")
	}
	d := s.Dates
	if d.CapacityField != "seated" || d.ExclusiveField != "exclusive" || d.HoldDays != 7 || d.HoldReminderDays != 2 ||
		d.HoldExpiry != "release" || !d.Queue || d.ShowHeld != "held" || !d.ShowPrices || !d.HoldOnSend ||
		d.WindowMonths != 36 || d.EnquirePath != "/enquire" || d.UnitsLabel != "People" || d.TourPage != "" || len(d.Covers) != 0 {
		t.Errorf("defaults = %+v", d)
	}
	if len(d.DayGroups) != 4 || d.DayGroups[0].Key != "mon-tue-wed" || d.DayGroups[1].Key != "thu-sun" {
		t.Errorf("day groups = %+v", d.DayGroups)
	}
}

func TestDatesOnWithType(t *testing.T) {
	if !datesOn(datesFrom(t, `{"resource_type":"room"}`)) {
		t.Error("resource_type room did not turn dates on")
	}
	for _, bad := range []string{`"Room"`, `"a b"`, `"-x"`} {
		if datesOn(datesFrom(t, `{"resource_type":`+bad+`}`)) {
			t.Errorf("resource_type %s turned dates on", bad)
		}
	}
}

func TestDatesMalformedFallBack(t *testing.T) {
	s := datesFrom(t, `{"resource_type":"room","resource_capacity_field":"Bad Name","hold_days":500,"hold_reminder_days":9,
		"hold_expiry":"never","show_held":"x","date_window_months":0,"enquire_path":"https://x.example/","units_label":"  ",
		"tour_page":"visit","covers":"nope","day_groups":"nope"}`)
	d := s.Dates
	if d.CapacityField != "seated" || d.HoldDays != 7 || d.HoldReminderDays != 2 || d.HoldExpiry != "release" ||
		d.ShowHeld != "held" || d.WindowMonths != 36 || d.EnquirePath != "/enquire" || d.UnitsLabel != "People" ||
		d.TourPage != "" || len(d.Covers) != 0 || len(d.DayGroups) != 4 {
		t.Errorf("malformed values not defaulted: %+v", d)
	}
}

func TestDatesReminderBelowHold(t *testing.T) {
	d := datesFrom(t, `{"hold_days":2,"hold_reminder_days":5}`).Dates
	if d.HoldDays != 2 || d.HoldReminderDays != 1 {
		t.Errorf("hold %d reminder %d, want 2 and 1", d.HoldDays, d.HoldReminderDays)
	}
	d = datesFrom(t, `{"hold_days":10,"hold_reminder_days":0}`).Dates
	if d.HoldReminderDays != 0 {
		t.Errorf("reminder 0 became %d", d.HoldReminderDays)
	}
}

func TestDatesCoversMap(t *testing.T) {
	d := datesFrom(t, `{"covers":{"hall":["hall","bar","bar","Bad Slug","lawn"],"Bad Key":["x"],"bar":[]}}`).Dates
	want := map[string][]string{"hall": {"bar", "lawn"}, "bar": {}}
	if !reflect.DeepEqual(d.Covers, want) {
		t.Errorf("covers = %v, want %v", d.Covers, want)
	}
}

func TestDatesDayGroupKeys(t *testing.T) {
	d := datesFrom(t, `{"day_groups":[{"label":"Weekend","days":["sun","SAT"]},{"label":"All","days":["sat","mon","fri"]},
		{"label":"","days":["tue"]},{"label":"None","days":["xyz"]}]}`).Dates
	if len(d.DayGroups) != 2 || d.DayGroups[0].Key != "sat-sun" || d.DayGroups[1].Key != "mon-fri" {
		t.Errorf("day groups = %+v", d.DayGroups)
	}
}

// The Go defaults equal the manifest defaults.
func TestDatesDefaultsMatchManifest(t *testing.T) {
	var m struct {
		Settings struct {
			Properties map[string]struct {
				Default any `json:"default"`
			} `json:"properties"`
		} `json:"settings_schema"`
	}
	if err := json.Unmarshal([]byte(readFile(t, "plugin.json")), &m); err != nil {
		t.Fatal(err)
	}
	d := datesFrom(t, `{}`).Dates
	groups, _ := json.Marshal(d.DayGroups)
	var gotGroups []map[string]any
	_ = json.Unmarshal(groups, &gotGroups)
	for _, g := range gotGroups {
		delete(g, "key")
	}
	for k, want := range map[string]any{
		"resource_type": "", "resource_capacity_field": d.CapacityField, "resource_exclusive_field": d.ExclusiveField,
		"covers": map[string]any{}, "hold_days": float64(d.HoldDays), "hold_reminder_days": float64(d.HoldReminderDays),
		"hold_expiry": d.HoldExpiry, "queue": d.Queue, "show_held": d.ShowHeld, "show_prices": d.ShowPrices,
		"date_window_months": float64(d.WindowMonths), "enquire_path": d.EnquirePath, "units_label": d.UnitsLabel,
		"tour_page": d.TourPage, "hold_on_send": d.HoldOnSend,
	} {
		p, ok := m.Settings.Properties[k]
		if !ok || !reflect.DeepEqual(p.Default, want) {
			t.Errorf("manifest default of %s = %v (present %v), Go default %v", k, p.Default, ok, want)
		}
	}
	var gotAny, wantAny any
	b, _ := json.Marshal(gotGroups)
	_ = json.Unmarshal(b, &gotAny)
	wantAny = m.Settings.Properties["day_groups"].Default
	if !reflect.DeepEqual(gotAny, wantAny) {
		t.Errorf("day_groups: Go %v, manifest %v", gotAny, wantAny)
	}
}

// Every settings key of the shared dates contract is in the schema.
func TestDatesContractKeysInSchema(t *testing.T) {
	m := loadManifest(t)
	for _, k := range []string{"resource_type", "resource_capacity_field", "resource_exclusive_field", "covers", "day_groups",
		"hold_days", "hold_reminder_days", "hold_expiry", "queue", "show_held", "show_prices", "date_window_months",
		"enquire_path", "units_label", "hold_on_send", "tour_page"} {
		if _, ok := m.Settings.Properties[k]; !ok {
			t.Errorf("settings_schema lacks %q", k)
		}
	}
}
