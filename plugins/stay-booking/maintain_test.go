package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestReleaseLapsedIsOneStatement(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"released":2,"nights":6}`, nil }
	n, err := releaseLapsed(50)
	if err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
	calls := h.dbCalls()
	if len(calls) != 1 || calls[0].fn != sdk.FnDBQuery {
		t.Fatalf("%d calls, want one db.query: %+v", len(calls), calls)
	}
	sql := calls[0].sql
	for _, want := range []string{"DELETE FROM stay_holds", "DELETE FROM stay_nights", "SKIP LOCKED", "booking_id IS NULL", "expires_at <= now()"} {
		if !strings.Contains(sql, want) {
			t.Errorf("the statement lacks %q", want)
		}
	}
	if strings.Contains(sql, ";") || len(calls[0].args) != 1 || calls[0].args[0] != 50 {
		t.Errorf("one statement, the limit as its argument: %v", calls[0].args)
	}
	assertGuardWords(t, sql)
}

func TestExpireStepBounded(t *testing.T) {
	never := func() bool { return false }
	cases := []struct {
		name   string
		cell   string
		err    error
		wantDB int
	}{
		{"full batches stop at the cap", `{"released":50}`, nil, expireBatches},
		{"short batch stops", `{"released":3}`, nil, 1},
		{"host error stops", "", &sdk.HostError{Code: sdk.ErrTimeout, Message: "timeout"}, 1},
	}
	for _, c := range cases {
		h := newFakeHost(t)
		h.answer = func(call) (string, error) { return c.cell, c.err }
		expireStep(never)
		if got := len(h.dbCalls()); got != c.wantDB {
			t.Errorf("%s: %d calls, want %d", c.name, got, c.wantDB)
		}
	}
}

func TestMaintainSwallowsHostErrors(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrTimeout, Message: "timeout"} }
	maintain(time.Second)      // returns nothing and must not panic
	if len(h.dbCalls()) != 5 { // held, expire, prune, the check-in retention and the balance alert each fail once
		t.Errorf("%d calls, want 5", len(h.dbCalls()))
	}
}

// flowAnswer is the cell of a flow step's statement, else other.
func flowAnswer(c call, other string) string {
	switch {
	case strings.Contains(c.sql, "UPDATE stay_bookings SET status = 'expired'"):
		return `[]`
	case strings.Contains(c.sql, "DELETE FROM stay_bookings"):
		return `0`
	}
	return other
}

func TestExpireStepBudget(t *testing.T) {
	h := newFakeHost(t)
	orig := now
	t.Cleanup(func() { now = orig })
	at := time.Date(2027, 5, 1, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return at }
	// the clock moves past the budget after the held step and two batches
	h.answer = func(c call) (string, error) {
		if len(h.dbCalls()) == 3 {
			at = at.Add(time.Minute)
		}
		return flowAnswer(c, `{"released":50}`), nil
	}
	maintain(10 * time.Second)
	if got := len(h.dbCalls()); got != 3 {
		t.Errorf("%d calls, want 3 (budget used)", got)
	}
	at = at.Add(time.Hour)
	before := len(h.dbCalls())
	expireStep(func() bool { return true })
	if len(h.dbCalls()) != before {
		t.Error("a step past its budget must not call the host")
	}
}

func TestMaintainLogsFailedSteps(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrTimeout, Message: "guest jane@example.com"}
	}
	maintain(time.Second)
	want := []string{"stay-booking maintain held failed: timeout", "stay-booking maintain expire failed: timeout",
		"stay-booking maintain rooms failed: unavailable", "stay-booking maintain prune failed: timeout",
		"stay-booking maintain checkin failed: timeout", "stay-booking maintain balance failed: timeout"}
	if len(h.logs) != len(want) {
		t.Fatalf("logs = %q, want %q", h.logs, want)
	}
	for i, w := range want {
		if h.logs[i] != w {
			t.Errorf("log %d = %q, want %q", i, h.logs[i], w)
		}
	}
}

func TestMaintainLogsNothingWhenHealthy(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return flowAnswer(c, `{"released":0}`), nil }
	h.entities = func(string, map[string]any) (string, error) { return `{"items":[],"next_cursor":""}`, nil }
	maintain(time.Second)
	if len(h.logs) != 0 {
		t.Errorf("logs = %q", h.logs)
	}
}
