package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// tickKinds names the statement of each call by its start.
func tickKinds(h *fakeHost) []string {
	var out []string
	for _, c := range h.calls {
		for kind, marker := range map[string]string{
			"holds": "status = 'held' AND hold_expires_at <= now()", "return": "cb_credits r WHERE r.booking_id", "due": "jsonb_agg(d.id", "tokens": "DELETE FROM cb_signin_tokens",
			"sessions": "DELETE FROM cb_auth_sessions", "counters": "DELETE FROM cb_rate_counters", "waitlists": "DELETE FROM cb_waitlist WHERE id IN",
			"strangers": "DELETE FROM cb_customers",
		} {
			if strings.Contains(c.sql, marker) {
				out = append(out, kind)
			}
		}
	}
	return out
}

func TestTickOrder(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "jsonb_agg(d.id") {
			return "[]", nil
		}
		return "null", nil
	}
	tick(time.Minute)
	got := strings.Join(tickKinds(h), " ")
	if want := "holds return due tokens sessions counters waitlists strangers"; got != want {
		t.Errorf("statements: %s, want %s", got, want)
	}
	if len(h.logs) != 0 {
		t.Errorf("logs %v", h.logs)
	}
	if h.calls[2].args[0] != 120 {
		t.Errorf("the due query got cutoff %v, want the setting's 120", h.calls[1].args[0])
	}
}

func TestTickSwallowsErrors(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom ann@example.com"}
	}
	tick(time.Minute)
	if got := len(tickKinds(h)); got != 8 {
		t.Errorf("%d statements ran, want every step tried (8)", got)
	}
	if len(h.logs) != 8 {
		t.Fatalf("%d log lines, want 8: %v", len(h.logs), h.logs)
	}
	for _, l := range h.logs {
		if !(strings.HasPrefix(l, "class-booking tick ") || strings.HasPrefix(l, "class-booking allowance return ")) || !strings.HasSuffix(l, " failed: unavailable") || strings.Contains(l, "boom") || strings.Contains(l, "example.com") {
			t.Errorf("log %q", l)
		}
	}
}

func TestTickBudget(t *testing.T) {
	h := newFakeHost(t)
	orig := now
	t.Cleanup(func() { now = orig })
	base := orig()
	now = func() time.Time {
		if len(h.calls) > 0 {
			return base.Add(time.Hour)
		}
		return base
	}
	tick(time.Minute)
	if got := strings.Join(tickKinds(h), " "); got != "holds" {
		t.Errorf("statements after the budget ran out: %s", got)
	}
	h.calls = nil
	now = func() time.Time { return base }
	tick(-time.Second)
	if len(h.calls) != 0 {
		t.Errorf("%d calls with no budget", len(h.calls))
	}
}

func TestTickPromotesEachDueSession(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "jsonb_agg(d.id"):
			return "[4,9]", nil
		case strings.Contains(c.sql, "'waiters'"):
			return `{"class_id":"c1","waiters":[]}`, nil
		}
		return "null", nil
	}
	tick(time.Minute)
	waiters := 0
	for _, c := range h.calls {
		if strings.Contains(c.sql, "'waiters'") {
			waiters++
		}
	}
	if waiters != 2 {
		t.Errorf("%d sessions promoted, want 2", waiters)
	}
}

func TestTickSkipsPromotionWhenSettingsFail(t *testing.T) {
	h := newFakeHost(t)
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	tick(time.Minute)
	got := strings.Join(tickKinds(h), " ")
	if want := "holds return tokens sessions counters waitlists strangers"; got != want {
		t.Errorf("statements: %s, want %s (no due query, housekeeping kept)", got, want)
	}
	if len(h.logs) != 1 || h.logs[0] != "class-booking tick settings failed: unavailable" {
		t.Errorf("logs %v", h.logs)
	}
}

func TestTickBudgetStopsPromotionBetweenWaiters(t *testing.T) {
	h := newFakeHost(t)
	orig := now
	t.Cleanup(func() { now = orig })
	base := orig()
	seats := 0
	now = func() time.Time {
		if seats > 0 {
			return base.Add(time.Hour)
		}
		return base
	}
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "jsonb_agg(d.id"):
			return "[4]", nil
		case strings.Contains(c.sql, "'waiters'"):
			return `{"class_id":"c1","waiters":[{"id":1,"customer_id":11},{"id":2,"customer_id":12},{"id":3,"customer_id":13}]}`, nil
		case strings.Contains(c.sql, "claim_seq"):
			seats++
			return `{"reason":"no_payment"}`, nil
		}
		return "null", nil
	}
	tick(time.Minute)
	if seats != 1 {
		t.Errorf("%d waiters tried after the budget ran out, want 1", seats)
	}
}
