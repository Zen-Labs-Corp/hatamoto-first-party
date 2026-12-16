package main

import (
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestPGReviewRetention(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status, name, path) VALUES ('e1', 'place', 'published', 'Cedar Hall', '/a'), ('e2', 'place', 'published', 'Birch House', '/b')`)
	row := func(tag, status, created, removed string) {
		seed(t, e, fmt.Sprintf(`INSERT INTO lst_reviews (entity_id, stars, body, visit_month, public_name, email, declared, status, manage_hash, created_at, published_at, removed_at)
 VALUES ('e1', 4, 'Text.', '2026-10', 'Sam', '%[1]s@example.com', true, '%[2]s', 'm-%[1]s', now() - interval '%[3]s', CASE WHEN '%[2]s' = 'published' THEN now() END, %[4]s)`,
			tag, status, created, removed))
	}
	row("u8", "unconfirmed", "8 days", "NULL")
	row("u6", "unconfirmed", "6 days", "NULL")
	row("held", "held", "30 days", "NULL")
	row("rm13", "removed", "20 months", "now() - interval '13 months'")
	row("rm11", "removed", "20 months", "now() - interval '11 months'")
	// Live reviews: a published one counts 5 stars; the rating columns of e1 are wrong and e2 holds stale numbers.
	row("pub", "published", "2 days", "NULL")
	seed(t, e, `UPDATE lst_reviews SET stars = 5 WHERE manage_hash = 'm-pub'`)
	seed(t, e, `UPDATE lst_entries SET rating_avg = 1.5, rating_count = 9 WHERE entity_id = 'e1'`)
	seed(t, e, `UPDATE lst_entries SET rating_avg = 3.0, rating_count = 2 WHERE entity_id = 'e2'`)
	// Reports: decided 13 months ago goes, 11 months stays, open stays.
	var ids [3]int64
	for i, hash := range []string{"m-held", "m-rm11", "m-pub"} {
		ids[i] = count(t, e, `SELECT id FROM lst_reviews WHERE manage_hash = $1`, hash)
	}
	rep := func(review int64, who, status, decided string) {
		seed(t, e, fmt.Sprintf(`INSERT INTO lst_review_reports (review_id, reporter_email, reason, status, reasons, decided_at)
 VALUES ($1, '%s@example.com', 'other', '%s', CASE WHEN '%s' IN ('kept','removed') THEN 'Reasons given here.' ELSE '' END, %s)`, who, status, status, decided), review)
	}
	rep(ids[0], "a", "kept", "now() - interval '13 months'")
	rep(ids[1], "b", "removed", "now() - interval '11 months'")
	rep(ids[2], "c", "open", "NULL")
	// Limits: 3 days old goes, 1 day old stays.
	seed(t, e, `INSERT INTO lst_review_limits (key_hash, kind, day, count) VALUES ('k1', 'addr', current_date - 3, 1), ('k2', 'addr', current_date - 1, 1)`)

	if err := onReviews(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, sql string
		want      int64
	}{
		{"unconfirmed 8 days gone", `SELECT count(*) FROM lst_reviews WHERE manage_hash = 'm-u8'`, 0},
		{"unconfirmed 6 days kept", `SELECT count(*) FROM lst_reviews WHERE manage_hash = 'm-u6'`, 1},
		{"held review kept", `SELECT count(*) FROM lst_reviews WHERE manage_hash = 'm-held'`, 1},
		{"removed 13 months gone", `SELECT count(*) FROM lst_reviews WHERE manage_hash = 'm-rm13'`, 0},
		{"removed 11 months kept", `SELECT count(*) FROM lst_reviews WHERE manage_hash = 'm-rm11'`, 1},
		{"decided report 13 months gone", `SELECT count(*) FROM lst_review_reports WHERE reporter_email = 'a@example.com'`, 0},
		{"decided report 11 months kept", `SELECT count(*) FROM lst_review_reports WHERE reporter_email = 'b@example.com'`, 1},
		{"open report kept", `SELECT count(*) FROM lst_review_reports WHERE reporter_email = 'c@example.com'`, 1},
		{"old limit gone", `SELECT count(*) FROM lst_review_limits WHERE key_hash = 'k1'`, 0},
		{"recent limit kept", `SELECT count(*) FROM lst_review_limits WHERE key_hash = 'k2'`, 1},
		{"wrong rating fixed", `SELECT count(*) FROM lst_entries WHERE entity_id = 'e1' AND rating_avg = 5.00 AND rating_count = 1`, 1},
		{"stale rating cleared", `SELECT count(*) FROM lst_entries WHERE entity_id = 'e2' AND rating_avg IS NULL AND rating_count = 0`, 1},
	} {
		if got := count(t, e, c.sql); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	// A second run changes nothing: every statement affects no row.
	for i, q := range reviewSweeps {
		if n, err := dbExecN(q); err != nil || n != 0 {
			t.Errorf("sweep %d on the second run: %d rows, %v", i, n, err)
		}
	}
}

func TestReviewCronSweepsStayOneStatementAndLogByStep(t *testing.T) {
	for i, q := range reviewSweeps {
		if strings.Contains(q, ";") {
			t.Errorf("sweep %d holds a semicolon", i)
		}
		assertGuardWords(t, q)
	}
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errTest }
	if err := onReviews(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(h.logs) != len(reviewSweeps) || h.logs[2] != "listings reviews sweep failed: 2" {
		t.Errorf("logs = %v", h.logs)
	}
}
