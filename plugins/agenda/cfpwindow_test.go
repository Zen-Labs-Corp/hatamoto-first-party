package main

import (
	"testing"
	"time"
)

func cfpSettings(t *testing.T, zone, opens, closes string) settings {
	t.Helper()
	s := defaultSettings()
	s.TimeZone = zone
	loc := s.location()
	s.CFPOpens = parseLocal(opens, loc)
	s.CFPCloses = parseLocal(closes, loc)
	return s
}

func utc(t *testing.T, v string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, v)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

func TestCFPPhaseBoundariesInZone(t *testing.T) {
	s := cfpSettings(t, "Asia/Kolkata", "2027-02-01T09:00", "2027-03-14T23:59")
	for _, c := range []struct{ at, want string }{
		{"2027-02-01T03:29:59Z", phaseSoon},
		{"2027-02-01T03:30:00Z", phaseOpen},
		{"2027-03-14T18:28:59Z", phaseOpen},
		{"2027-03-14T18:29:00Z", phaseClosed},
	} {
		if got := s.cfpPhase(utc(t, c.at)); got != c.want {
			t.Errorf("phase at %s = %s, want %s", c.at, got, c.want)
		}
	}
}

func TestCFPPhaseUnsetAndHalfOpen(t *testing.T) {
	now := utc(t, "2027-01-01T00:00:00Z")
	if got := cfpSettings(t, "UTC", "", "").cfpPhase(now); got != phaseClosed {
		t.Errorf("both unset = %s, want closed", got)
	}
	if got := cfpSettings(t, "UTC", "", "2027-03-14T23:59").cfpPhase(now); got != phaseOpen {
		t.Errorf("only closes = %s, want open", got)
	}
	if got := cfpSettings(t, "UTC", "2027-02-01T09:00", "").cfpPhase(utc(t, "2030-01-01T00:00:00Z")); got != phaseOpen {
		t.Errorf("only opens, later = %s, want open", got)
	}
}

func TestCFPUnknownZoneFallsBackToUTC(t *testing.T) {
	s := cfpSettings(t, "Nowhere/Land", "2027-02-01T09:00", "2027-03-14T23:59")
	if got := s.cfpPhase(utc(t, "2027-02-01T08:59:59Z")); got != phaseSoon {
		t.Errorf("phase = %s, want soon", got)
	}
	if got := s.cfpPhase(utc(t, "2027-02-01T09:00:00Z")); got != phaseOpen {
		t.Errorf("phase = %s, want open", got)
	}
}

func TestCFPDSTGapParses(t *testing.T) {
	s := cfpSettings(t, "Europe/London", "2027-03-28T01:30", "2027-10-31T01:30")
	if s.CFPOpens.IsZero() || s.CFPCloses.IsZero() {
		t.Fatalf("dates in a DST gap/overlap did not parse: %v %v", s.CFPOpens, s.CFPCloses)
	}
}

func TestCFPStatusLine(t *testing.T) {
	s := cfpSettings(t, "UTC", "2027-02-01T09:00", "2027-03-14T23:59")
	for _, c := range []struct{ at, want string }{
		{"2027-01-10T00:00:00Z", "The call for proposals opens on 1 February."},
		{"2027-03-02T12:00:00Z", "Call for proposals closes in 13 days"},
		{"2027-03-13T23:59:00Z", "Call for proposals closes in 1 day"},
		{"2027-03-14T10:00:00Z", "Call for proposals closes today at 23:59"},
		{"2027-03-15T00:00:00Z", "The call for proposals is closed."},
	} {
		if got := s.statusLine(utc(t, c.at)); got != c.want {
			t.Errorf("statusLine(%s) = %q, want %q", c.at, got, c.want)
		}
	}
	if got := cfpSettings(t, "UTC", "2027-01-01T00:00", "").statusLine(utc(t, "2027-02-01T00:00:00Z")); got != "The call for proposals is open" {
		t.Errorf("no close: %q", got)
	}
	if got := s.statusLine(utc(t, "2026-12-01T00:00:00Z")); got != "The call for proposals opens on 1 February 2027." {
		t.Errorf("other year: %q", got)
	}
	if got := s.closeLabel(); got != "14 March" {
		t.Errorf("closeLabel = %q", got)
	}
	if got := defaultSettings().closeLabel(); got != "" {
		t.Errorf("closeLabel without close = %q", got)
	}
}

func TestCFPEditExpiry(t *testing.T) {
	now := utc(t, "2027-01-01T00:00:00Z")
	s := cfpSettings(t, "UTC", "2027-01-01T00:00", "2027-03-14T23:59")
	if got := s.editExpiry(now); !got.Equal(s.CFPCloses) {
		t.Errorf("expiry = %v, want the close", got)
	}
	if got := defaultSettings().editExpiry(now); !got.Equal(now.AddDate(0, 0, 180)) {
		t.Errorf("expiry without close = %v", got)
	}
}
