package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestCourseEnrolledPG runs the enrolment queries of access.check on a real
// database: the answers, the index they use and that they write nothing.
func TestCourseEnrolledPG(t *testing.T) {
	e := openPG(t)
	at := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)
	for _, email := range []string{"m1@example.com", "m2@example.com"} {
		seed(t, e, `INSERT INTO members (email, status, source, added_by) VALUES ($1, 'active', '', 'admin')`, email)
	}
	seed(t, e, `INSERT INTO course_map (entity_id, key, slug, title) VALUES ('e1', 'basics', 'basics', 'Basics'), ('e2', 'adv', 'adv', 'Advanced')`)
	seed(t, e, `INSERT INTO course_map (entity_id, key, slug, title, published) VALUES ('e3', 'old', 'old', 'Old', false)`)
	m1 := count(t, e, `SELECT id FROM members WHERE email = 'm1@example.com'`)
	m2 := count(t, e, `SELECT id FROM members WHERE email = 'm2@example.com'`)
	seed(t, e, `INSERT INTO course_enrolments (member_id, course_id, source) SELECT $1, id, 'comp' FROM course_map WHERE key = 'basics'`, m1)
	seed(t, e, `INSERT INTO course_enrolments (member_id, course_id, source, revoked_at) SELECT $1, id, 'comp', $2 FROM course_map WHERE key = 'adv'`, m1, at.Add(-time.Hour))
	seed(t, e, `INSERT INTO course_enrolments (member_id, course_id, source, starts_at, ends_at) SELECT $1, id, 'comp', $2, $3 FROM course_map WHERE key = 'basics'`, m2, at.Add(-48*time.Hour), at.Add(-time.Hour))
	// Filler, so the planner prefers the (member_id, course_id) index.
	seed(t, e, `INSERT INTO members (email, status, source, added_by) SELECT 'f' || g || '@example.com', 'active', '', 'admin' FROM generate_series(1, 2000) g`)
	seed(t, e, `INSERT INTO course_enrolments (member_id, course_id, source) SELECT m.id, c.id, 'comp' FROM members m, course_map c WHERE m.email LIKE 'f%' AND c.key IN ('basics', 'adv')`)
	seed(t, e, `ANALYZE course_enrolments`)
	seed(t, e, `ANALYZE members`)

	tables := []string{"members", "course_map", "course_enrolments", "events", "consents"}
	before := make([]int64, len(tables))
	for i, tb := range tables {
		before[i] = count(t, e, `SELECT count(*) FROM `+tb)
	}
	stamp := timeArg(at)
	for _, c := range []struct {
		name   string
		member int64
		course string
		want   bool
	}{{"active", m1, "e1", true}, {"revoked", m1, "e2", false}, {"ended", m2, "e1", false}, {"any course", m1, "", true}, {"no enrolment", m2, "e2", false}} {
		var ok bool
		if err := dbJSON(sqlCourseEnrolled, &ok, c.member, c.course, stamp); err != nil || ok != c.want {
			t.Errorf("%s: %v, %v, want %v", c.name, ok, err, c.want)
		}
	}
	for _, c := range []struct {
		name   string
		member int64
		keys   string
		want   bool
	}{{"active", m1, `["basics"]`, true}, {"revoked", m1, `["adv"]`, false}, {"ended", m2, `["basics"]`, false}, {"one of two", m1, `["adv","basics"]`, true}, {"unknown", m1, `["nope"]`, false}} {
		var ok bool
		if err := dbJSON(sqlCourseKeyEnrolled, &ok, c.member, c.keys, stamp); err != nil || ok != c.want {
			t.Errorf("key %s: %v, %v, want %v", c.name, ok, err, c.want)
		}
	}
	// A course key that is also an owner tier slug grants nothing.
	seed(t, e, `INSERT INTO tiers (slug, name, monthly_amount) VALUES ('course-basics', 'Owner tier', 500)`)
	var shadowed bool
	if err := dbJSON(sqlCourseKeyEnrolled, &shadowed, m1, `["basics"]`, stamp); err != nil || shadowed {
		t.Errorf("key shadowed by a tier: %v, %v", shadowed, err)
	}
	seed(t, e, `DELETE FROM tiers WHERE slug = 'course-basics'`)
	var opts []struct{ Key, Title string }
	if err := dbJSON(sqlCourseOptions, &opts); err != nil || len(opts) != 2 || opts[0].Title != "Advanced" || opts[1].Key != "basics" {
		t.Errorf("options %+v %v", opts, err)
	}
	for i, tb := range tables {
		if n := count(t, e, `SELECT count(*) FROM `+tb); n != before[i] {
			t.Errorf("%s changed: %d -> %d", tb, before[i], n)
		}
	}

	for name, q := range map[string]struct {
		sql  string
		args []any
	}{
		"entity": {sqlCourseEnrolled, []any{m1, "e1", stamp}},
		"key":    {sqlCourseKeyEnrolled, []any{m1, `["basics"]`, stamp}},
	} {
		plan := explain(t, e, q.sql, q.args...)
		if !strings.Contains(plan, "course_enrolments_member_id_course_id_key") || strings.Contains(plan, "Seq Scan on course_enrolments") {
			t.Errorf("%s: the plan does not use the (member_id, course_id) index:\n%s", name, plan)
		}
	}
}

// explain returns the plan text of one statement, in the test schema.
func explain(t *testing.T, e *pgEnv, sql string, args ...any) string {
	t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(ctx, "EXPLAIN "+sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, l)
	}
	return strings.Join(lines, "\n")
}
