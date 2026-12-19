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

func TestRouteForEntryThatAppliesElsewhere(t *testing.T) {
	const sub = `{"id":9,"email":"poster@example.com"}`
	for _, tc := range []struct {
		name, owner, mode, kind string
		wantKind, wantTo        string
	}{
		{"link mode goes to the owner", `{"owner_email":"owner@example.com"}`, "link", "application", "owner", "owner@example.com"},
		{"link mode without an owner goes nowhere", `{}`, "link", "application", "none", ""},
		{"on_site keeps the submitter", `{"owner_email":"owner@example.com"}`, "on_site", "application", "submitter", "poster@example.com"},
		{"no mode keeps the submitter", `{"owner_email":"owner@example.com"}`, "", "application", "submitter", "poster@example.com"},
		{"report on a link entry is unchanged", `{"owner_email":"owner@example.com"}`, "link", "report", "contact", "jo@example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := submitterHost(t, tc.owner, sub, `["poster@example.com","m2@example.org"]`)
			entry := hookEntry
			if tc.mode != "" {
				entry = strings.Replace(entry, `"attributes":{`, `"attributes":{"apply_mode":"`+tc.mode+`",`, 1)
			}
			inner := h.entities
			h.entities = func(fn string, a map[string]any) (string, error) {
				if a["path"] == "/entries/orchard-row" {
					return entry, nil
				}
				return inner(fn, a)
			}
			rt, _ := routeFor(loadSettings(), "/entries/orchard-row", tc.kind)
			if rt.Kind != tc.wantKind || rt.To != tc.wantTo {
				t.Fatalf("route = %+v", rt)
			}
			if tc.wantKind != "submitter" && (rt.SubmitterID != 0 || len(rt.Managers) != 0 || rt.EntityID != "e1") {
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
