package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestPGEnquiryReachesApprovedManagersOnly(t *testing.T) {
	e := openPG(t)
	e.settings = `{"owner_email":"owner@example.com"}`
	e.entities = func(fn string, args map[string]any) (any, error) {
		if args["path"] == "/entries/orchard-row" {
			return map[string]any{"id": "e1", "schema_slug": "listing", "name": "4 Orchard Row", "status": "published", "attributes": map[string]any{}}, nil
		}
		return nil, &sdk.HostError{Code: sdk.ErrNotFound}
	}
	mm := recordMail(t)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug) VALUES ('e1', 'listing')`)
	ok := pgContributor(t, e, "ok@example.com")
	gone := pgContributor(t, e, "gone@example.com")
	wait := pgContributor(t, e, "wait@example.com")
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ('e1', $1, 'manual', 'approved', 1)`, ok)
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, decided_by) VALUES ('e1', $1, 'manual', 'revoked', 'owner')`, gone)
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status) VALUES ('e1', $1, 'manual', 'waiting')`, wait)

	ev := enquiryEvent("/entries/orchard-row")
	ev.SubmissionID = "pg-sub-1"
	if err := onFormSubmitted(ev); err != nil {
		t.Fatal(err)
	}
	var to []string
	for _, m := range mm.sent {
		to = append(to, m.To)
	}
	if got := strings.Join(to, ","); got != "ok@example.com,ann@example.com" {
		t.Fatalf("recipients = %s", got)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_enquiries WHERE submission_id = 'pg-sub-1' AND routed = 'contributors' AND entity_id = 'e1' AND contact_id IS NULL AND staff_mail = 'sent'`); n != 1 {
		t.Errorf("enquiry rows routed to contributors = %d, want 1", n)
	}
}
