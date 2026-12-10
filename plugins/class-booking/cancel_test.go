package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestCancelIsLate(t *testing.T) {
	start := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	s := defaultSettings() // 12 hours
	for _, tc := range []struct {
		name   string
		window int
		at     time.Time
		late   bool
	}{
		{"just before the window", 12, start.Add(-12*time.Hour - time.Minute), false},
		{"at the window", 12, start.Add(-12 * time.Hour), true},
		{"inside the window", 12, start.Add(-time.Hour), true},
		{"window 0 before the start", 0, start.Add(-time.Second), false},
		{"window 0 at the start", 0, start, true},
		{"after the start", 12, start.Add(time.Minute), true},
	} {
		s.CancelWindowHours = tc.window
		if got := cancelIsLate(start, tc.at, s); got != tc.late {
			t.Errorf("%s: late %v, want %v", tc.name, got, tc.late)
		}
	}
}

func TestCancelText(t *testing.T) {
	s := defaultSettings()
	s.Loc = berlin(t)
	start := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC) // Monday 19:00 in Berlin
	for _, tc := range []struct {
		name      string
		late      bool
		source    string
		unlimited bool
		rule      string
		want      string
	}{
		{"free", false, "credit", false, "forfeit", "You can cancel free of charge until Mon 07:00."},
		{"limited membership", true, "membership", false, "forfeit", "It's less than 12 hours before class, so this counts as a late cancel and uses one class from your membership."},
		{"unlimited membership", true, "membership", true, "forfeit", "It's less than 12 hours before class, so this counts as a late cancel. Nothing is charged."},
		{"credit", true, "credit", false, "forfeit", "It's less than 12 hours before class, so this counts as a late cancel and your credit is not returned."},
		{"desk", true, "desk", false, "forfeit", "It's less than 12 hours before class, so this counts as a late cancel."},
		{"late but free", true, "credit", false, "free", "It's less than 12 hours before class, but late cancels are free here."},
	} {
		s.LateCancelRule = tc.rule
		if got := cancelText(tc.late, tc.source, tc.unlimited, s, start); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
	s.CancelWindowHours = 1
	if got := cancelText(true, "desk", false, s, start); !strings.Contains(got, "less than 1 hour before") {
		t.Errorf("one hour: %q", got)
	}
}

// TestCancelStaleLate: the screen said "free", the window has begun since.
// Nothing changes and the screen is shown again.
func TestCancelStaleLate(t *testing.T) {
	r := newBookRig(t)
	base := r.answer
	r.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "late_cancelled") {
			return `{"found":true,"done":false,"late_now":true}`, nil
		}
		return base(c)
	}
	res := r.post("/cancel", url.Values{"session": {"7"}, "late": {"0"}})
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/book?session=7&step=cancel" {
		t.Errorf("answer %d %q", res.Status, res.Headers["Location"])
	}
	if n := r.writes("late_cancelled"); n != 1 {
		t.Errorf("%d cancel statements, want 1", n)
	}
	for _, c := range r.calls {
		if strings.Contains(c.sql, "late_cancelled") && c.args[2] != false {
			t.Errorf("late argument %#v, want false", c.args[2])
		}
	}
}

func TestCancelRoutes(t *testing.T) {
	r := newBookRig(t)
	base := r.answer
	answer := `{"found":false,"done":false,"late_now":false}`
	r.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "late_cancelled") {
			return answer, nil
		}
		return base(c)
	}
	if res := r.post("/cancel", url.Values{"session": {"7"}}); res.Headers["Location"] != "/account" {
		t.Errorf("not found: %q", res.Headers["Location"])
	}
	answer = `{"found":true,"done":true,"late_now":false}`
	if res := r.post("/cancel", url.Values{"session": {"7"}}); res.Headers["Location"] != "/account" {
		t.Errorf("done: %q", res.Headers["Location"])
	}
	if res := r.post("/cancel", url.Values{"session": {"7"}, "csrf": {"bad"}}); res.Status != http.StatusForbidden {
		t.Errorf("bad csrf: %d", res.Status)
	}
}
