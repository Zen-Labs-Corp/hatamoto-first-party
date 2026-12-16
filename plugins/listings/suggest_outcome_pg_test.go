package main

import (
	"fmt"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func pgOutcomeEntity(e *pgEnvT, name, postcode string) {
	e.entities = func(fn string, args map[string]any) (any, error) {
		if fn != sdk.FnEntitiesGet {
			return nil, fmt.Errorf("unexpected %s", fn)
		}
		return map[string]any{"id": args["id"], "schema_slug": "listing", "name": name, "status": "published",
			"published_at": time.Now().UTC().Format(time.RFC3339Nano),
			"attributes":   map[string]any{"postcode": postcode, "phone": "01632 960000"}}, nil
	}
}

func pgSubmission(t *testing.T, e *pgEnvT, c int64, name, postcode, status string) {
	t.Helper()
	seed(t, e, `INSERT INTO lst_submissions (contributor_id, fields, name_key, postcode_key, status, sent_at) VALUES ($1, '{}', $2, $3, $4, now() - interval '1 day')`,
		c, nameKey(name), postcodeKey(postcode), status)
}

func TestPGLinkSubmission(t *testing.T) {
	e := openPG(t)
	pgOutcomeEntity(e, "Corran & Daughters", "ab1 2cd")
	c := pgContributor(t, e, "sender@example.com")
	pgSubmission(t, e, c, "Corran & Daughters", "AB1 2CD", "sent")
	pgSubmission(t, e, c, "Corran & Daughters", "AB1 2CD", "declined")
	fire(t, sdk.EntityPublished, event("n1", "listing", "published"))
	if n := count(t, e, `SELECT count(*) FROM lst_submissions WHERE status = 'published' AND entity_id = 'n1'`); n != 1 {
		t.Fatalf("published submissions = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE entity_id = 'n1' AND method = 'submission' AND status = 'approved' AND slot = 1 AND contributor_id = $1`, c); n != 1 {
		t.Fatalf("approved claims = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'n1' AND claimed`); n != 1 {
		t.Fatal("entry not marked claimed")
	}

	// two matching sent submissions: none linked
	pgSubmission(t, e, c, "Corran & Daughters", "AB1 2CD", "sent")
	pgSubmission(t, e, c, "Corran & Daughters", "AB1 2CD", "sent")
	fire(t, sdk.EntityPublished, event("n2", "listing", "published"))
	if n := count(t, e, `SELECT count(*) FROM lst_submissions WHERE entity_id = 'n2'`); n != 0 {
		t.Fatal("linked among two candidates")
	}
}

func TestPGLinkSubmissionGuards(t *testing.T) {
	e := openPG(t)
	pgOutcomeEntity(e, "Corran & Daughters", "AB1 2CD")
	c := pgContributor(t, e, "sender@example.com")
	pgSubmission(t, e, c, "Corran & Daughters", "AB1 2CD", "open")
	fire(t, sdk.EntityPublished, event("n3", "listing", "published"))
	if n := count(t, e, `SELECT count(*) FROM lst_submissions WHERE entity_id = 'n3'`); n != 0 {
		t.Fatal("linked an open submission")
	}

	seed(t, e, `UPDATE lst_submissions SET status = 'sent'`)
	other := pgContributor(t, e, "owner@example.com")
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ('n4', $1, 'manual', 'approved', 1)`, other)
	// the entry is not indexed yet, so the hook sees it fresh; the approved claim still blocks the link
	fire(t, sdk.EntityPublished, event("n4", "listing", "published"))
	if n := count(t, e, `SELECT count(*) FROM lst_submissions WHERE entity_id = 'n4'`); n != 0 {
		t.Fatal("linked an entry that has an approved claim")
	}
}

func TestPGLinkSubmissionTakeover(t *testing.T) {
	e := openPG(t)
	pgOutcomeEntity(e, "Corran & Daughters", "AB1 2CD")
	c := pgContributor(t, e, "sender@example.com")
	linked := func(id string) bool {
		fire(t, sdk.EntityPublished, event(id, "listing", "published"))
		return count(t, e, `SELECT count(*) FROM lst_submissions WHERE entity_id = $1`, id) == 1
	}

	pgSubmission(t, e, c, "Corran & Daughters", "AB1 2CD", "sent")
	seed(t, e, `UPDATE lst_submissions SET sent_at = now() - interval '31 days'`)
	if linked("t1") {
		t.Fatal("linked a stale sent row")
	}

	seed(t, e, `UPDATE lst_submissions SET sent_at = now() + interval '1 hour'`)
	if linked("t2") {
		t.Fatal("linked an entry published before the submission was staged")
	}

	seed(t, e, `UPDATE lst_submissions SET sent_at = now() - interval '1 day', phone_key = '01632999999'`)
	if linked("t3") {
		t.Fatal("linked with a different phone number")
	}

	seed(t, e, `UPDATE lst_submissions SET phone_key = '01632960000'`)
	if !linked("t4") {
		t.Fatal("did not link with a matching phone number")
	}
}

func TestPGStaleSentSubmissionsExpire(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "sender@example.com")
	pgSubmission(t, e, c, "Old Mill", "AB1 2CD", "sent")
	pgSubmission(t, e, c, "New Mill", "AB1 2CD", "sent")
	seed(t, e, `UPDATE lst_submissions SET sent_at = now() - interval '31 days' WHERE name_key = $1`, nameKey("Old Mill"))
	if err := onContributors(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_submissions WHERE status = 'declined' AND decided_by = 'expired' AND name_key = $1`, nameKey("Old Mill")); n != 1 {
		t.Fatal("stale row not expired")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_submissions WHERE status = 'sent'`); n != 1 {
		t.Fatal("fresh row expired")
	}
}

func TestPGSuggestionOutcome(t *testing.T) {
	e := openPG(t)
	pgOutcomeEntity(e, "Corran & Daughters", "AB1 2CD")
	c := pgContributor(t, e, "owner@example.com")
	seed(t, e, `INSERT INTO lst_suggestions (entity_id, contributor_id, fields, status) VALUES ('s1', $1, '{"phone":"01632 960000"}', 'sent')`, c)
	fire(t, sdk.EntityUpdated, event("s1", "listing", "published"))
	if n := count(t, e, `SELECT count(*) FROM lst_suggestions WHERE entity_id = 's1' AND status = 'published' AND decided_at IS NOT NULL AND decided_by = 'publish'`); n != 1 {
		t.Fatal("suggestion not published")
	}
	fire(t, sdk.EntityUpdated, event("s1", "listing", "published")) // idempotent
	if n := count(t, e, `SELECT count(*) FROM lst_suggestions WHERE entity_id = 's1' AND status = 'published'`); n != 1 {
		t.Fatal("second run changed the row")
	}
}
