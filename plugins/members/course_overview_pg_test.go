package main

import "testing"

// TestOverviewFinishedCountsEnrolledPG: a certificate of a student whose
// enrolment was revoked later is not counted, so finished never exceeds enrolled.
func TestOverviewFinishedCountsEnrolledPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO course_map (entity_id, key, slug, title) VALUES ('e1', 'basics', 'basics', 'Basics')`)
	for i, email := range []string{"a@example.com", "b@example.com"} {
		seed(t, e, `INSERT INTO members (email, status, source, added_by) VALUES ($1, 'active', '', 'form')`, email)
		seed(t, e, `INSERT INTO course_enrolments (member_id, course_id, source, revoked_at) SELECT m.id, c.id, 'comp', CASE WHEN $2 THEN now() END FROM members m, course_map c WHERE m.email = $1`, email, i == 1)
		seed(t, e, `INSERT INTO course_certificates (code, member_id, course_id, name, title) SELECT $2, m.id, c.id, 'N', 'Basics' FROM members m, course_map c WHERE m.email = $1`, email, "ABCD234"+string(rune('5'+i)))
	}
	var tot struct{ Enrolments, Finished int }
	if err := dbJSON(sqlOverviewTotals, &tot, int64(1), timeArg(now())); err != nil {
		t.Fatal(err)
	}
	if tot.Enrolments != 1 || tot.Finished != 1 {
		t.Errorf("enrolments %d, finished %d, want 1 and 1", tot.Enrolments, tot.Finished)
	}
}
