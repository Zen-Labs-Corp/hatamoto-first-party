package main

import "testing"

// A purge event deletes the enquiry and its response at once, only for the
// named form and ids, and a repeat changes nothing.
func TestPGPurgeEventDeletesEnquiryAndResponse(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug) VALUES ('e1', 'listing')`)
	poster := pgContributor(t, e, "poster@example.com")
	for _, r := range [][2]string{{"apply", "gone"}, {"apply", "live"}, {"other", "other-gone"}} {
		seed(t, e, `INSERT INTO lst_enquiries (submission_id, form_slug, entity_id, kind, routed) VALUES ($2, $1, 'e1', '', 'submitter')`, r[0], r[1])
		seed(t, e, `INSERT INTO lst_responses (enquiry_id, entity_id, contributor_id) SELECT id, 'e1', $1 FROM lst_enquiries WHERE submission_id = $2`, poster, r[1])
	}
	for i := 0; i < 2; i++ {
		if err := purged(t, purgedEvent{FormSlug: "apply", SubmissionIDs: []string{"gone", "other-gone"}}); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM lst_enquiries WHERE submission_id = 'gone'`); n != 0 {
		t.Errorf("purged enquiry rows = %d, want 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_enquiries`); n != 2 {
		t.Errorf("enquiry rows = %d, want 2 (live, and the id of another form)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_responses`); n != 2 {
		t.Errorf("responses = %d, want 2 (the response goes with its enquiry)", n)
	}
}
