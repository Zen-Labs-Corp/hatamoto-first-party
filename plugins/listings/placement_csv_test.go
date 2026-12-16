package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestPlacementsCSV(t *testing.T) {
	rows := []csvPlacement{
		{ID: 2, Entry: "=HYPERLINK(1)", EntityID: "p1", Plan: "Front", ScopeID: "site", Slot: 1, Status: "active", StartsAt: "2027-01-01T12:00:00+00:00",
			EndsAt: "2027-01-31T12:00:00+00:00", AmountMinor: 2950, Currency: "GBP", PaymentIntent: "pi_test_abc123", CreatedAt: "2027-01-01T11:59:00Z"},
		{ID: 1, Entry: "Cafe", EntityID: "p2", Plan: "Cat", ScopeID: "cafes", Slot: 2, Status: "active", Comp: true, AmountMinor: 0, Currency: "GBP", CreatedAt: "2027-01-01T11:00:00Z"},
	}
	out, fits, err := placementsCSV(rows, maxCSVBytes)
	if err != nil || !fits {
		t.Fatalf("fits %v err %v", fits, err)
	}
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(out, csvBOM)), "\n")
	if len(lines) != 3 || lines[0] != strings.Join(placementsCSVHead, ",") {
		t.Fatalf("lines = %q", lines)
	}
	if !strings.Contains(lines[1], "'=HYPERLINK(1)") || !strings.Contains(lines[1], ",29.50,GBP,pi_test_abc123,") ||
		!strings.Contains(lines[1], "2027-01-01T12:00:00Z") {
		t.Errorf("row = %s", lines[1])
	}
	if !strings.Contains(lines[2], ",true,") || !strings.Contains(lines[2], ",0,GBP,") {
		t.Errorf("comp row = %s", lines[2])
	}
	if strings.Contains(out, "@") || strings.Contains(placementsCSVSQL, "email") || strings.Contains(placementsCSVSQL, "contributor") {
		t.Error("the export holds an address or a contributor")
	}
	if _, fits, _ := placementsCSV(rows, 10); fits {
		t.Error("an oversize file was written")
	}
	assertGuardWords(t, placementsCSVSQL)
}

func TestPlacementsCSVRoute(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `[{"id":5,"entry":"Cafe","status":"active","amount_minor":100,"currency":"GBP"}]`, nil
	}
	res, _ := serve(sdkGet("/admin/placements.csv"))
	if res.Status != 200 || !strings.HasPrefix(res.Headers["Content-Type"], "text/csv") || !strings.Contains(res.Headers["Content-Disposition"], "placements-2027-01-01.csv") {
		t.Fatalf("%d %v", res.Status, res.Headers)
	}
	if !strings.Contains(res.Body, "Cafe") {
		t.Errorf("body %q", res.Body)
	}
}

func sdkGet(pattern string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "GET", Pattern: pattern, User: owner}
}
