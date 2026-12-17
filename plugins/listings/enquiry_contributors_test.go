package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// managersHost is enquiryHost whose database also answers the managers read
// with the given cell (a JSON array of addresses), or fails it when cell is "".
// The submitter read (method = 'submission') finds no submitter.
func managersHost(t *testing.T, settings, cell string) (*mailHost, *[]call) {
	h, updates := enquiryHost(t, settings)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "method = 'submission'") {
			return "null", nil
		}
		if strings.Contains(c.sql, "lst_claims") {
			if cell == "" {
				return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
			}
			return cell, nil
		}
		return inner(c)
	}
	return h, updates
}

func TestEnquiryRoutesToVerifiedManagersOnly(t *testing.T) {
	h, updates := managersHost(t, `{"owner_email":"owner@example.com"}`, `["m1@example.com","m2@example.org"]`)
	submit(t, enquiryEvent("/entries/orchard-row"))
	if got := strings.Join(recipients(h), ","); got != "m1@example.com,m2@example.org,ann@example.com" {
		t.Fatalf("recipients = %s", got)
	}
	if h.sent[0].Subject != "Viewing request: 4 Orchard Row, Kingsbridge" || h.sent[1].Subject != h.sent[0].Subject || strings.HasPrefix(h.sent[0].Subject, "Copy") {
		t.Errorf("subjects = %q, %q", h.sent[0].Subject, h.sent[1].Subject)
	}
	if !strings.Contains(h.sent[0].Text, enquirerMessage) || h.sent[0].Text != h.sent[1].Text {
		t.Error("both managers get the same staff mail")
	}
	reply := h.sent[2]
	for _, leak := range []string{"Ann", enquirerPhone, enquirerMessage} {
		if strings.Contains(reply.Text, leak) {
			t.Errorf("reply echoes %q", leak)
		}
	}
	var insert call
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH ins AS") {
			insert = c
		}
	}
	if insert.args[2] != "e1" || insert.args[3] != "" || insert.args[5] != "contributors" {
		t.Errorf("insert args = %v", insert.args)
	}
	if len(*updates) != 1 || (*updates)[0].args[1] != "contributors" || (*updates)[0].args[2] != "sent" {
		t.Errorf("updates = %+v", *updates)
	}
}

func TestEnquiryNoManagersKeepsContactAndOwnerCopy(t *testing.T) {
	h, _ := managersHost(t, `{"owner_email":"owner@example.com"}`, `[]`)
	submit(t, enquiryEvent("/entries/orchard-row"))
	if got := strings.Join(recipients(h), ","); got != "jo@example.com,owner@example.com,ann@example.com" {
		t.Fatalf("recipients = %s", got)
	}
}

func TestEnquiryManagersReadErrorFallsThrough(t *testing.T) {
	h, updates := managersHost(t, `{"owner_email":"owner@example.com"}`, "")
	submit(t, enquiryEvent("/entries/orchard-row"))
	if got := strings.Join(recipients(h), ","); got != "jo@example.com,owner@example.com,ann@example.com" {
		t.Fatalf("recipients = %s", got)
	}
	if len(*updates) != 1 || (*updates)[0].args[1] != "contact" {
		t.Errorf("updates = %+v", *updates)
	}
}

func TestRouteForManagersErrorFallsThrough(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"owner_email":"owner@example.com"}`
	h.entities = func(fn string, a map[string]any) (string, error) {
		return orchardEntry, nil
	}
	h.answer = func(c call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}
	rt, _ := routeFor(loadSettings(), "/entries/orchard-row", "viewing")
	if rt.Kind != "contact" && rt.Kind != "owner" {
		t.Fatalf("route = %+v", rt)
	}
}

func TestEnquiryReportNeverGoesToManagers(t *testing.T) {
	h, _ := managersHost(t, `{"owner_email":"owner@example.com"}`, `["m1@example.com"]`)
	ev := enquiryEvent("/entries/orchard-row")
	ev.FormSlug, ev.Fields = "listing-report", map[string]any{"name": "Ann Example", "email": "ann@example.com", "message": "wrong phone"}
	submit(t, ev)
	for _, to := range recipients(h) {
		if to == "m1@example.com" {
			t.Fatalf("a report was mailed to a manager: %v", recipients(h))
		}
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "lst_claims") {
			t.Error("a report read the managers")
		}
	}
}

func TestRouteForContributorsUsesNoSubmissionAddress(t *testing.T) {
	managersHost(t, `{"owner_email":"owner@example.com"}`, `["m1@example.com"]`)
	rt, e := routeFor(loadSettings(), "/entries/orchard-row", "viewing")
	if rt.Kind != "contributors" || len(rt.Managers) != 1 || rt.Managers[0] != "m1@example.com" || rt.To != "" || rt.EntityID != "e1" || e == nil {
		t.Errorf("route = %+v", rt)
	}
}
