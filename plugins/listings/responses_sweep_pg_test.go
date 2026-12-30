package main

import (
	"testing"
	"time"
)

// A response goes with its enquiry: two complete walks at most 18 hours apart
// that both miss the submission delete the pair, and a live one stays.
func TestPGSweepDeletesResponseOfPurgedSubmission(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug) VALUES ('e1', 'listing')`)
	poster := pgContributor(t, e, "poster@example.com")
	for _, id := range []string{"gone", "live"} {
		seed(t, e, `INSERT INTO lst_enquiries (submission_id, form_slug, entity_id, kind, routed, created_at) VALUES ($1, 'apply', 'e1', '', 'submitter', now() - interval '2 days')`, id)
		seed(t, e, `INSERT INTO lst_responses (enquiry_id, entity_id, contributor_id) SELECT id, 'e1', $1 FROM lst_enquiries WHERE submission_id = $2`, poster, id)
	}
	withForms(t, map[string]subsFn{"apply": listFn([]string{"live"}, nil)})

	at := func(h, m int) time.Time { return time.Date(2027, 1, 1, h, m, 0, 0, time.UTC) }
	walk := func(clock time.Time) {
		t.Helper()
		withClock(t, func() time.Time { return clock })
		st, due := sweepDue()
		if !due {
			t.Fatalf("sweep not due at %s", clock.Format(time.RFC3339))
		}
		runEnquirySweep(st, farDeadline())
	}
	walk(at(4, 30)) // first walk: one miss, nothing deleted
	if n := count(t, e, `SELECT count(*) FROM lst_responses`); n != 2 {
		t.Fatalf("responses after one walk = %d, want 2", n)
	}
	walk(at(12, 30)) // 8 hours later: the second miss deletes it
	if n := count(t, e, `SELECT count(*) FROM lst_enquiries WHERE submission_id = 'gone'`); n != 0 {
		t.Errorf("purged enquiry rows = %d, want 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_responses r JOIN lst_enquiries q ON q.id = r.enquiry_id WHERE q.submission_id = 'live'`); n != 1 {
		t.Errorf("live response rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_responses`); n != 1 {
		t.Errorf("responses left = %d, want 1 (the response goes with its enquiry)", n)
	}
}

// More forms than one run visits: the forms not swept for longest go first, so
// the next run reaches the ones past the limit.
func TestPGSweepReachesEveryFormInTurn(t *testing.T) {
	e := openPG(t)
	forms := map[string]subsFn{}
	for _, f := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		seed(t, e, `INSERT INTO lst_enquiries (submission_id, form_slug, kind, routed) VALUES ($1, $1, '', 'owner')`, "s-"+f)
		forms[f] = listFn([]string{"s-" + f}, nil)
	}
	withForms(t, forms)
	for i := 0; i < 2; i++ {
		runEnquirySweep(sweepState{Pass: int64(i)}, farDeadline())
	}
	if n := count(t, e, `SELECT count(*) FROM lst_enquiries WHERE sweep_pass = 0`); n != 0 {
		t.Errorf("rows never swept after two runs = %d, want 0", n)
	}
}
