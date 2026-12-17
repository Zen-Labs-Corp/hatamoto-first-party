package main

import (
	"testing"

	"hatamoto.dev/sdk"
)

func TestPGPostedEntryEnquiryWritesOneResponse(t *testing.T) {
	e := openPG(t)
	e.settings = `{"owner_email":"owner@example.com"}`
	e.entities = func(fn string, args map[string]any) (any, error) {
		if args["path"] == "/entries/orchard-row" {
			return map[string]any{"id": "e1", "schema_slug": "listing", "name": "4 Orchard Row", "status": "published", "url": "https://site.example/entries/orchard-row", "attributes": map[string]any{}}, nil
		}
		return nil, &sdk.HostError{Code: sdk.ErrNotFound}
	}
	mm := recordMail(t)
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnFormsFileLink {
			return inner(fn, args, out)
		}
		*(out.(*sdk.FormsFileLink)) = sdk.FormsFileLink{URL: "/-/ff/tok", ExpiresAt: "2027-01-08T12:00:00Z"}
		return nil
	}
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug) VALUES ('e1', 'listing')`)
	seed(t, e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ('e1', '2030-01-01', 1, 30, 'open')`)
	poster := pgContributor(t, e, "poster@example.com")
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ('e1', $1, 'submission', 'approved', 1)`, poster)

	ev := enquiryEvent("/entries/orchard-row")
	ev.SubmissionID = "pg-resp-1"
	ev.Fields["cv"] = map[string]any{"id": "f1", "name": "cv.pdf", "size": 1000.0, "type": "application/pdf"}
	for range 2 { // the second delivery is a redelivery
		if err := onFormSubmitted(ev); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM lst_enquiries WHERE submission_id = 'pg-resp-1' AND routed = 'submitter' AND entity_id = 'e1' AND staff_mail = 'sent'`); n != 1 {
		t.Errorf("submitter enquiry rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_responses r JOIN lst_enquiries q ON q.id = r.enquiry_id
WHERE q.submission_id = 'pg-resp-1' AND r.contributor_id = $1 AND r.entity_id = 'e1' AND r.file_field = 'cv' AND r.stage = '' AND r.notify_mail = 'sent' AND r.notified_at IS NOT NULL`, poster); n != 1 {
		t.Errorf("response rows = %d, want 1 notified", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_responses`); n != 1 {
		t.Errorf("responses after redelivery = %d, want 1", n)
	}
	if len(mm.sent) != 3 || mm.sent[0].To != "poster@example.com" {
		t.Errorf("mails = %d, first to %q", len(mm.sent), mm.sent[0].To)
	}

	// Daily preference: the next response stays pending.
	seed(t, e, `INSERT INTO lst_digest_prefs (contributor_id, mode) VALUES ($1, 'daily')`, poster)
	ev.SubmissionID = "pg-resp-2"
	if err := onFormSubmitted(ev); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_responses r JOIN lst_enquiries q ON q.id = r.enquiry_id WHERE q.submission_id = 'pg-resp-2' AND r.notified_at IS NULL AND r.notify_mail = ''`); n != 1 {
		t.Errorf("daily response pending = %d, want 1", n)
	}
}
