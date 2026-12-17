package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// submitterHost is managersHost whose database also answers the submitter
// read with subCell (a JSON object), or fails it when subCell is "".
func submitterHost(t *testing.T, settings, subCell, managersCell string) *mailHost {
	h, _ := managersHost(t, settings, managersCell)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "method = 'submission'") {
			if subCell == "" {
				return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
			}
			return subCell, nil
		}
		return inner(c)
	}
	return h
}

func TestRouteForSubmitter(t *testing.T) {
	const owner = `{"owner_email":"owner@example.com"}`
	const sub = `{"id":9,"email":"Poster@Example.com"}`
	for _, tc := range []struct {
		name, path, kind, subCell, managers string
		wantKind, wantTo                    string
		wantManagers                        string
	}{
		{"posted entry", "/entries/orchard-row", "viewing", sub, `["poster@example.com","m2@example.org"]`, "submitter", "Poster@Example.com", "m2@example.org"},
		{"submitter alone", "/entries/orchard-row", "", sub, `["poster@example.com"]`, "submitter", "Poster@Example.com", ""},
		{"no submitter keeps managers", "/entries/orchard-row", "viewing", "null", `["m1@example.com"]`, "contributors", "", "m1@example.com"},
		{"submitter read error falls through", "/entries/orchard-row", "viewing", "", `["m1@example.com"]`, "contributors", "", "m1@example.com"},
		{"submitter read error without managers", "/entries/orchard-row", "viewing", "", `[]`, "contact", "jo@example.com", ""},
		{"invalid submitter address", "/entries/orchard-row", "viewing", `{"id":9,"email":"nope"}`, `[]`, "contact", "jo@example.com", ""},
		{"report never goes to the submitter", "/entries/orchard-row", "report", sub, `["m1@example.com"]`, "contact", "jo@example.com", ""},
		{"not an entry", "/about", "viewing", sub, `["m1@example.com"]`, "owner", "owner@example.com", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			submitterHost(t, owner, tc.subCell, tc.managers)
			rt, _ := routeFor(loadSettings(), tc.path, tc.kind)
			if rt.Kind != tc.wantKind || rt.To != tc.wantTo || strings.Join(rt.Managers, ",") != tc.wantManagers {
				t.Errorf("route = %+v", rt)
			}
			if tc.wantKind == "submitter" && (rt.SubmitterID != 9 || rt.EntityID != "e1") {
				t.Errorf("route = %+v", rt)
			}
		})
	}
}

func TestRouteForNeverTakesRecipientFromFields(t *testing.T) {
	// routeFor has no fields parameter; a crafted address in the event is only
	// ever an applicant address, never a staff recipient.
	h := submitterHost(t, `{"owner_email":"owner@example.com"}`, `{"id":9,"email":"poster@example.com"}`, `["poster@example.com"]`)
	ev := enquiryEvent("/entries/orchard-row")
	ev.Fields["to"], ev.Fields["manager"] = "evil@example.net", "evil@example.net"
	submit(t, ev)
	for _, to := range recipients(h) {
		if to == "evil@example.net" {
			t.Fatalf("crafted address was mailed: %v", recipients(h))
		}
	}
}
