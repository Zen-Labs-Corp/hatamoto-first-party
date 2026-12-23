package main

import (
	"net/http"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestDayBounds(t *testing.T) {
	loc, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	from, to, ok := dayBounds("2027-03-28", loc) // clocks go forward that day
	if !ok || to.Sub(from) != 23*time.Hour {
		t.Errorf("2027-03-28: %v to %v ok=%v", from, to, ok)
	}
	if from.Format(time.RFC3339) != "2027-03-28T00:00:00Z" {
		t.Errorf("from = %v", from)
	}
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2027, 1, 14, 23, 30, 0, 0, time.UTC) }
	berlin, _ := time.LoadLocation("Europe/Berlin")
	if from, _, ok := dayBounds("", berlin); !ok || from.Format("2006-01-02") != "2027-01-15" {
		t.Errorf("today in Berlin = %v ok=%v", from, ok)
	}
	for _, bad := range []string{"2027-13-01", "tomorrow", "2027-1-1x"} {
		if _, _, ok := dayBounds(bad, loc); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestInboxRefusesWithoutStaffUserBeforeAnyHostCall(t *testing.T) {
	h := newFakeHost(t)
	for name, u := range map[string]*sdk.HTTPUser{"nobody": nil, "viewer": {ID: "v", Role: "viewer"}} {
		if code, _ := adminGet(t, "/admin/inbox", u); code != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls, want 0", len(h.calls))
	}
}
