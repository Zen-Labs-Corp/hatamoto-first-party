package main

import (
	"testing"
	"time"
)

func i64(v int64) *int64 { return &v }

func TestNeedsTestDeadline(t *testing.T) {
	set := defaultSettings() // 48 h lead, 183 days
	svc := map[string]availService{
		"cut":    {ID: "cut"},
		"colour": {ID: "colour", RequiresServiceID: "patch"},
		"toner":  {ID: "toner", RequiresServiceID: "patch", RequiresLeadHours: i64(72), RequiresValidDays: i64(30)},
	}
	items := func(ids ...string) []holdItem {
		var out []holdItem
		for _, id := range ids {
			out = append(out, holdItem{Kind: "service", ServiceID: id, StartsAt: "2027-01-15T10:00:00Z"})
		}
		return out
	}
	if n := needsTest(items("cut"), svc, set); n != nil {
		t.Errorf("a service without a rule needs %+v", n)
	}
	n := needsTest(items("cut", "colour"), svc, set)
	if n == nil || n.ServiceID != "patch" || n.LeadHours != 48 || n.ValidDays != 183 ||
		!n.Deadline.Equal(time.Date(2027, 1, 13, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("colour: %+v", n)
	}
	n = needsTest(items("toner"), svc, set)
	if n == nil || n.LeadHours != 72 || n.ValidDays != 30 || !n.Deadline.Equal(time.Date(2027, 1, 12, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("toner override: %+v", n)
	}
	set.TestLeadHours = 24
	if n = needsTest(items("colour"), svc, set); n.LeadHours != 24 {
		t.Errorf("setting lead = %d, want 24", n.LeadHours)
	}
	if n = needsTest(items("nope"), svc, set); n != nil {
		t.Error("an unknown service needs a test")
	}
	if n = needsTest([]holdItem{{Kind: "test", ServiceID: "colour", StartsAt: "2027-01-15T10:00:00Z"}}, svc, set); n != nil {
		t.Error("a test line asks for a test")
	}
	if n = needsTest([]holdItem{{Kind: "service", ServiceID: "colour", StartsAt: "bad"}}, svc, set); n != nil {
		t.Error("a bad start asks for a test")
	}
	loc, _ := time.LoadLocation("America/New_York")
	late := &testNeed{BStart: time.Date(2027, 1, 16, 2, 0, 0, 0, time.UTC)} // 21:00 on the 15th in New York
	if d := late.Day(loc).Format(dateLayout); d != "2027-01-15" {
		t.Errorf("local day = %s", d)
	}
}

func TestPrereqSQLGuardWords(t *testing.T) {
	assertGuardWords(t, hasValidTestSQL)
	assertGuardWords(t, holdAddTestSQL)
}

func TestNeedsTestOnlyAfter(t *testing.T) {
	svc := map[string]availService{
		"first":  {ID: "first", RequiresServiceID: "patch", RequiresMode: requiresOnlyAfter},
		"offer":  {ID: "offer", RequiresServiceID: "patch", RequiresMode: requiresOffer},
		"legacy": {ID: "legacy", RequiresServiceID: "patch"},
	}
	for id, want := range map[string]bool{"first": true, "offer": false, "legacy": false} {
		items := []holdItem{{Kind: "service", ServiceID: id, StartsAt: "2027-01-15T10:00:00Z"}}
		if n := needsTest(items, svc, defaultSettings()); n == nil || n.OnlyAfter != want {
			t.Errorf("%s: %+v, want OnlyAfter %v", id, n, want)
		}
	}
}

func TestHasRecordSQLGuardWords(t *testing.T) {
	assertGuardWords(t, hasRecordSQL)
	assertGuardWords(t, bookingEmailSQL)
}
