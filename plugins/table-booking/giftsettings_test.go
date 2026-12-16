package main

import (
	"slices"
	"testing"
)

func TestGiftSettingsDefaults(t *testing.T) {
	newFakeHost(t)
	s, err := readGiftSettings()
	if err != nil {
		t.Fatal(err)
	}
	if s.ValidityMonths != 60 || s.Prefix != "GC" || s.Terms != "" || s.RetentionYears != 6 {
		t.Errorf("defaults = %+v", s)
	}
	if !slices.Equal(s.Presets, []int64{2500, 5000, 10000}) {
		t.Errorf("presets = %v", s.Presets)
	}
	if s.Currency != "EUR" || s.Loc == nil {
		t.Errorf("engine settings not carried: %+v", s.engineSettings)
	}
}

func TestGiftSettingsBadValuesFallBack(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"giftcard_validity_months":0,"giftcard_prefix":"gc!","retention_giftcard_years":99}`
	s, err := readGiftSettings()
	if err != nil {
		t.Fatal(err)
	}
	if s.ValidityMonths != 60 || s.Prefix != "GC" || s.RetentionYears != 6 {
		t.Errorf("bad values = %+v", s)
	}
	h.settings = `{"giftcard_validity_months":12,"giftcard_prefix":" marea ","retention_giftcard_years":2,"giftcard_terms":" Valid in the dining room. "}`
	s, _ = readGiftSettings()
	if s.ValidityMonths != 12 || s.Prefix != "MAREA" || s.RetentionYears != 2 || s.Terms != "Valid in the dining room." {
		t.Errorf("good values = %+v", s)
	}
}

func TestGiftTermsTooLongDropped(t *testing.T) {
	h := newFakeHost(t)
	long := make([]byte, 2001)
	for i := range long {
		long[i] = 'a'
	}
	h.settings = `{"giftcard_terms":"` + string(long) + `"}`
	if s, _ := readGiftSettings(); s.Terms != "" {
		t.Errorf("terms of 2001 runes kept (%d)", len(s.Terms))
	}
}

func TestParsePresets(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []int64
	}{
		{"25,50,100", []int64{2500, 5000, 10000}},
		{"100, 25 ,50", []int64{2500, 5000, 10000}},
		{"", nil},
		{"50,50,25", []int64{2500, 5000}},
		{"0,5,100000,x,7.5,-3", []int64{500}},
		{"99999", []int64{9999900}},
		{"1,2,3,4,5,6,7,8,9", []int64{100, 200, 300, 400, 500, 600, 700, 800}},
	} {
		if got := parsePresets(c.in, "EUR"); !slices.Equal(got, c.want) {
			t.Errorf("parsePresets(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestGiftPresetsEmptySettingKept(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"giftcard_presets":""}`
	if s, _ := readGiftSettings(); len(s.Presets) != 0 {
		t.Errorf("an empty presets setting gave %v", s.Presets)
	}
}

func TestUnitsToMinor(t *testing.T) {
	for _, c := range []struct {
		units int64
		cur   string
		want  int64
	}{{50, "EUR", 5000}, {50, "JPY", 50}, {5, "KWD", 5000}} {
		if got := unitsToMinor(c.units, c.cur); got != c.want {
			t.Errorf("unitsToMinor(%d, %s) = %d, want %d", c.units, c.cur, got, c.want)
		}
	}
}

func TestCustomAmountBounds(t *testing.T) {
	for _, c := range []struct {
		in   string
		cur  string
		want int64
		ok   bool
	}{
		{"9", "EUR", 0, false},
		{"10", "EUR", 1000, true},
		{" 75 ", "EUR", 7500, true},
		{"500", "EUR", 50000, true},
		{"501", "EUR", 0, false},
		{"500", "JPY", 500, true},
		{"50.5", "EUR", 0, false},
		{"50,5", "EUR", 0, false},
		{"-20", "EUR", 0, false},
		{"", "EUR", 0, false},
		{"00050", "EUR", 0, false},
		{"1e2", "EUR", 0, false},
	} {
		got, ok := customAmount(c.in, c.cur)
		if got != c.want || ok != c.ok {
			t.Errorf("customAmount(%q, %s) = %d, %v; want %d, %v", c.in, c.cur, got, ok, c.want, c.ok)
		}
	}
}
