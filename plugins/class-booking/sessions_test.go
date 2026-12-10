package main

import (
	"testing"
	"time"
)

func berlin(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func day(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(dayLayout, s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// TestExpandRuleDST: Monday 07:00 in Berlin stays 07:00 local across both
// clock changes of 2026 (A3).
func TestExpandRuleDST(t *testing.T) {
	loc := berlin(t)
	r := rule{ID: 1, Weekday: 1, Start: "07:00", Minutes: 60, ValidFrom: "2026-01-01"}
	for _, w := range []struct{ from, to string }{{"2026-03-16", "2026-04-07"}, {"2026-10-12", "2026-11-03"}} {
		occ := expandRule(r, day(t, w.from), day(t, w.to), loc)
		if len(occ) != 4 {
			t.Fatalf("%s..%s: %d occurrences, want 4", w.from, w.to, len(occ))
		}
		for _, o := range occ {
			l := o.StartsAt.In(loc)
			if l.Weekday() != time.Monday || l.Hour() != 7 || l.Minute() != 0 {
				t.Errorf("%s: local start %v", o.On, l)
			}
			summer := !o.StartsAt.Before(time.Date(2026, 3, 29, 1, 0, 0, 0, time.UTC)) && o.StartsAt.Before(time.Date(2026, 10, 25, 1, 0, 0, 0, time.UTC))
			wantUTC := 6
			if summer {
				wantUTC = 5
			}
			if h := o.StartsAt.UTC().Hour(); h != wantUTC {
				t.Errorf("%s: UTC hour %d, want %d", o.On, h, wantUTC)
			}
			if !o.EndsAt.Equal(o.StartsAt.Add(time.Hour)) {
				t.Errorf("%s: ends %v", o.On, o.EndsAt)
			}
		}
	}
}

func TestExpandRuleValidity(t *testing.T) {
	r := rule{ID: 2, Weekday: 7, Start: "09:30", Minutes: 45, ValidFrom: "2026-06-07", ValidUntil: "2026-06-21"}
	occ := expandRule(r, day(t, "2026-06-01"), day(t, "2026-07-01"), time.UTC)
	var got []string
	for _, o := range occ {
		got = append(got, o.On)
		if o.StartsAt.Weekday() != time.Sunday {
			t.Errorf("%s is not a Sunday", o.On)
		}
	}
	if len(got) != 3 || got[0] != "2026-06-07" || got[2] != "2026-06-21" {
		t.Errorf("occurrences = %v, want the Sundays 06-07, 06-14, 06-21", got)
	}
	// The end of the window is exclusive.
	if n := len(expandRule(r, day(t, "2026-06-07"), day(t, "2026-06-14"), time.UTC)); n != 1 {
		t.Errorf("[06-07, 06-14) gave %d, want 1", n)
	}
	if n := len(expandRule(rule{Weekday: 1, Start: "7am", Minutes: 5, ValidFrom: "2026-01-01"}, day(t, "2026-06-01"), day(t, "2026-06-30"), time.UTC)); n != 0 {
		t.Errorf("a bad start time gave %d occurrences", n)
	}
}

func TestExpandRuleUTCFallback(t *testing.T) {
	r := rule{ID: 3, Weekday: 1, Start: "07:00", Minutes: 60, ValidFrom: "2026-01-01"}
	for _, o := range expandRule(r, day(t, "2026-03-16"), day(t, "2026-04-07"), time.UTC) {
		if o.StartsAt.Hour() != 7 || o.StartsAt.Location() != time.UTC {
			t.Errorf("%s: %v", o.On, o.StartsAt)
		}
	}
}

func TestSessionSQLGuardWords(t *testing.T) {
	for _, q := range []string{activeRulesSQL, insertOccurrencesSQL} {
		assertGuardWords(t, q)
	}
}

// TestGenerateSessionsBudget: a spent budget inserts nothing and is no error.
func TestGenerateSessionsBudget(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == activeRulesSQL {
			return `[{"id":1,"weekday":1,"start_local":"07:00","duration_minutes":60,"valid_from":"2000-01-01","valid_until":""}]`, nil
		}
		return `{"inserted":1}`, nil
	}
	n, err := generateSessions(0, func() bool { return true })
	if err != nil || n != 0 {
		t.Errorf("spent budget: %d, %v", n, err)
	}
	n, err = generateSessions(0, nil)
	if err != nil || n == 0 {
		t.Errorf("open budget: %d, %v", n, err)
	}
}
