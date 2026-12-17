package main

import "testing"

func seedResponse(t *testing.T, e *pgEnvT, submission string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO lst_enquiries (submission_id, form_slug, entity_id, routed) VALUES ($1, 'enquiry', 'e1', 'submitter')`, submission)
	id := count(t, e, `SELECT id FROM lst_enquiries WHERE submission_id = $1`, submission)
	seed(t, e, `INSERT INTO lst_responses (enquiry_id, entity_id) VALUES ($1, 'e1')`, id)
	return id
}

func TestPGResponsesCascadeFromEnquiry(t *testing.T) {
	e := openPG(t)
	id := seedResponse(t, e, "r-sub-1")
	seed(t, e, `DELETE FROM lst_enquiries WHERE id = $1`, id)
	if n := count(t, e, `SELECT count(*) FROM lst_responses`); n != 0 {
		t.Errorf("responses after enquiry delete = %d, want 0", n)
	}
}

func TestPGResponsesContributorDelete(t *testing.T) {
	e := openPG(t)
	cid := pgContributor(t, e, "sub@example.com")
	id := seedResponse(t, e, "r-sub-2")
	seed(t, e, `UPDATE lst_responses SET contributor_id = $1 WHERE enquiry_id = $2`, cid, id)
	seed(t, e, `INSERT INTO lst_digest_prefs (contributor_id, mode) VALUES ($1, 'daily')`, cid)
	seed(t, e, `DELETE FROM lst_contributors WHERE id = $1`, cid)
	if n := count(t, e, `SELECT count(*) FROM lst_responses WHERE enquiry_id = $1 AND contributor_id IS NULL`, id); n != 1 {
		t.Errorf("response with null contributor = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_digest_prefs`); n != 0 {
		t.Errorf("prefs after contributor delete = %d, want 0", n)
	}
}

func TestPGResponsesChecks(t *testing.T) {
	e := openPG(t)
	id := seedResponse(t, e, "r-sub-3")
	if err := tryExec(t, e, `UPDATE lst_responses SET stage = 'Bad' WHERE enquiry_id = $1`, id); err == nil {
		t.Error("stage 'Bad' accepted")
	}
	if err := tryExec(t, e, `UPDATE lst_responses SET stage = 'shortlisted' WHERE enquiry_id = $1`, id); err != nil {
		t.Errorf("stage shortlisted: %v", err)
	}
	long := make([]byte, 1001)
	for i := range long {
		long[i] = 'a'
	}
	if err := tryExec(t, e, `UPDATE lst_responses SET note = $1 WHERE enquiry_id = $2`, string(long), id); err == nil {
		t.Error("note of 1001 chars accepted")
	}
	if err := tryExec(t, e, `INSERT INTO lst_digest_prefs (contributor_id, mode, hour) VALUES (1, 'weekly', 8)`); err == nil {
		t.Error("digest mode weekly accepted")
	}
}
