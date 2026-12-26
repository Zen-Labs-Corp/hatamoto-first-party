package main

import (
	"testing"
	"time"
)

func TestSeasonCutoff(t *testing.T) {
	for _, c := range []struct {
		month, day int
		at, want   time.Time
	}{
		{9, 1, utcDate(2026, 8, 31), utcDate(2025, 9, 1)},
		{9, 1, utcDate(2026, 9, 1), utcDate(2026, 9, 1)},
		{9, 1, time.Date(2026, 9, 1, 23, 59, 0, 0, time.UTC), utcDate(2026, 9, 1)},
		{9, 1, utcDate(2026, 12, 31), utcDate(2026, 9, 1)},
		{2, 31, utcDate(2027, 3, 1), utcDate(2027, 2, 28)},
		{2, 31, utcDate(2028, 2, 28), utcDate(2027, 2, 28)},
		{2, 31, utcDate(2028, 2, 29), utcDate(2028, 2, 29)},
		{1, 1, utcDate(2026, 1, 1), utcDate(2026, 1, 1)},
	} {
		if got := seasonCutoff(c.month, c.day, c.at); !got.Equal(c.want) {
			t.Errorf("seasonCutoff(%d, %d, %s) = %s, want %s", c.month, c.day, c.at.Format("2006-01-02"), got.Format("2006-01-02"), c.want.Format("2006-01-02"))
		}
	}
}

func TestAgeOn(t *testing.T) {
	for _, c := range []struct {
		dob, at time.Time
		want    int
	}{
		{utcDate(2015, 9, 1), utcDate(2025, 9, 1), 10},
		{utcDate(2015, 9, 2), utcDate(2025, 9, 1), 9},
		{utcDate(2015, 8, 31), utcDate(2025, 9, 1), 10},
		{utcDate(2020, 2, 29), utcDate(2025, 2, 28), 4},
		{utcDate(2020, 2, 29), utcDate(2025, 3, 1), 5},
		{utcDate(2020, 2, 29), utcDate(2028, 2, 29), 8},
		{utcDate(2025, 9, 1), utcDate(2025, 9, 1), 0},
	} {
		if got := ageOn(c.dob, c.at); got != c.want {
			t.Errorf("ageOn(%s, %s) = %d, want %d", c.dob.Format("2006-01-02"), c.at.Format("2006-01-02"), got, c.want)
		}
	}
}

func TestAgeGroupOf(t *testing.T) {
	g := defaultAgeGroups()
	for age, want := range map[int]string{0: "U7", 6: "U7", 7: "U8", 17: "U18", 18: "Senior", 34: "Senior", 35: "Masters", 120: "Masters", 121: "", -1: ""} {
		if got := ageGroupOf(g, age); got != want {
			t.Errorf("age %d: %q, want %q", age, got, want)
		}
	}
	if got := ageGroupOf([]ageGroup{{"A", 5, 9}, {"B", 8, 12}}, 8); got != "A" {
		t.Errorf("first group wins: %q", got)
	}
	if ageGroupOf(nil, 5) != "" {
		t.Error("no groups, no name")
	}
}

func TestAdult(t *testing.T) {
	dob := utcDate(2008, 6, 15)
	if adult(dob, utcDate(2026, 6, 14)) {
		t.Error("17y364d is not an adult")
	}
	if !adult(dob, utcDate(2026, 6, 15)) {
		t.Error("18 is an adult")
	}
}

func TestEligibleAge(t *testing.T) {
	ip := func(n int) *int { return &n }
	dp := func(y, m, d int) *time.Time { v := utcDate(y, m, d); return &v }
	cutoff := utcDate(2025, 9, 1)
	for _, c := range []struct {
		name     string
		min, max *int
		dob      *time.Time
		ok       bool
	}{
		{"no limits, no dob", nil, nil, nil, true},
		{"limit, no dob", ip(5), nil, nil, false},
		{"max only, no dob", nil, ip(5), nil, false},
		{"at min", ip(10), ip(12), dp(2015, 9, 1), true},
		{"below min", ip(10), ip(12), dp(2015, 9, 2), false},
		{"at max", ip(10), ip(12), dp(2012, 9, 2), true},
		{"above max", ip(10), ip(12), dp(2012, 9, 1), false},
	} {
		ok, reason := eligibleAge(c.min, c.max, c.dob, cutoff)
		if ok != c.ok || ok == (reason != "") {
			t.Errorf("%s: ok %v reason %q, want ok %v", c.name, ok, reason, c.ok)
		}
	}
}

func TestEligibleTier(t *testing.T) {
	lo, hi := 7, 9
	tr := tier{MinAge: &lo, MaxAge: &hi}
	dob := utcDate(2017, 1, 1)
	if ok, _ := eligible(tr, &dob, utcDate(2025, 9, 1)); !ok {
		t.Error("8 years old refused")
	}
	if ok, _ := eligible(tr, nil, utcDate(2025, 9, 1)); ok {
		t.Error("no date of birth accepted")
	}
	if ok, _ := eligible(tier{}, nil, utcDate(2025, 9, 1)); !ok {
		t.Error("tier without limits refused")
	}
}
