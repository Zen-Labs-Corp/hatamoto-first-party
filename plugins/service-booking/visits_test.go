package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidWindows(t *testing.T) {
	w := func(label, start, end string) arrivalWindow { return arrivalWindow{label, start, end} }
	seven := make([]arrivalWindow, 7)
	for i := range seven {
		seven[i] = w("w", clockText(i*60), clockText(i*60+60))
	}
	cases := []struct {
		name string
		in   []arrivalWindow
		ok   bool
	}{
		{"defaults", defaultWindows, true},
		{"one window to midnight", []arrivalWindow{w("Evening", "18:00", "24:00")}, true},
		{"empty", nil, false},
		{"seven", seven, false},
		{"six", seven[:6], true},
		{"overlap", []arrivalWindow{w("a", "08:00", "12:00"), w("b", "11:55", "16:00")}, false},
		{"touching is fine", []arrivalWindow{w("a", "08:00", "12:00"), w("b", "12:00", "16:00")}, true},
		{"out of order", []arrivalWindow{w("b", "12:00", "16:00"), w("a", "08:00", "12:00")}, false},
		{"end before start", []arrivalWindow{w("a", "12:00", "08:00")}, false},
		{"empty window", []arrivalWindow{w("a", "12:00", "12:00")}, false},
		{"start at 24:00", []arrivalWindow{w("a", "24:00", "24:00")}, false},
		{"past 24:00", []arrivalWindow{w("a", "20:00", "24:05")}, false},
		{"not on 5 minutes", []arrivalWindow{w("a", "08:03", "12:00")}, false},
		{"no label", []arrivalWindow{w("", "08:00", "12:00")}, false},
		{"long label", []arrivalWindow{w(strings.Repeat("x", 41), "08:00", "12:00")}, false},
		{"label of 40 runes", []arrivalWindow{w(strings.Repeat("é", 40), "08:00", "12:00")}, true},
	}
	for _, c := range cases {
		if got := validWindows(c.in); (got == "") != c.ok {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}

func TestWindowsOrDefault(t *testing.T) {
	custom := `[{"label":"Morning","start":"07:00","end":"11:00"}]`
	for raw, want := range map[string]int{"": 2, "null": 2, "{}": 2, "[]": 2, `[{"label":"","start":"07:00","end":"11:00"}]`: 2, custom: 1} {
		if got := windowsOrDefault(json.RawMessage(raw)); len(got) != want {
			t.Errorf("%q: %d windows", raw, len(got))
		}
	}
	ws := engineWindows(windowsOrDefault(json.RawMessage(`[{"label":"Late","start":"18:00","end":"24:00"}]`)))
	if len(ws) != 1 || ws[0].Label != "Late" || ws[0].StartMin != 1080 || ws[0].EndMin != 1440 {
		t.Errorf("engine windows: %+v", ws)
	}
}

func TestValidateServiceRowVisits(t *testing.T) {
	yes := true
	row := serviceRowIn{ServiceID: "svc-root", PaymentMode: "none", Bookable: &yes}
	if got := validateServiceRow(row); got != "" {
		t.Fatalf("no location is at the business: %q", got)
	}
	row.Location = "somewhere"
	if got := validateServiceRow(row); got == "" {
		t.Error("an unknown location passed")
	}
	row.Location = locCustomer
	row.ArrivalWindows = defaultWindows
	if got := validateServiceRow(row); got != "" {
		t.Errorf("at the customer with default windows: %q", got)
	}
	row.ResourceIDs = []int64{1}
	if got := validateServiceRow(row); got != "A visit at the customer's address cannot need a room." {
		t.Errorf("room refusal: %q", got)
	}
	row.ResourceIDs = nil
	row.ArrivalWindows = nil
	if got := validateServiceRow(row); got == "" {
		t.Error("an at-customer visit without windows passed")
	}
	row.Location = locBusiness
	row.ResourceIDs = []int64{1}
	if got := validateServiceRow(row); got != "" {
		t.Errorf("a room at the business, windows ignored: %q", got)
	}
}
