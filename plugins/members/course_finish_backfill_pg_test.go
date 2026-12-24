package main

import (
	"os"
	"strings"
	"testing"
)

// TestCourseFinishBackfillPG runs the 011 backfill on orders without a member:
// a guest checkout that is still open or recent keeps its address for the
// grant, an old order of a deleted member is blanked.
func TestCourseFinishBackfillPG(t *testing.T) {
	e := openPGBare(t)
	e.applyMigrations(t, "migrations/00*.sql")
	e.applyMigrations(t, "migrations/010_*.sql")
	seed(t, e, `INSERT INTO course_map (entity_id, key, slug, title) VALUES ('e1', 'basics', 'basics', 'Basics')`)
	seed(t, e, `INSERT INTO course_offers (kind, title, courses, amount) SELECT 'course', 'Basics', ARRAY[id], 1000 FROM course_map`)
	order := func(email, status, age string) {
		seed(t, e, `INSERT INTO course_orders (offer_id, email, name, courses, amount, currency, status, created_at) `+
			`SELECT id, $1, 'Buyer', courses, 1000, 'EUR', $2, now() - $3::interval FROM course_offers`, email, status, age)
	}
	order("open-new@example.com", "open", "1 hour")
	order("open-stuck@example.com", "open", "60 days")
	order("expired-new@example.com", "expired", "2 days")
	order("orphan-old@example.com", "paid", "90 days")
	order("refunded-old@example.com", "refunded", "90 days")

	raw, err := os.ReadFile("migrations/011_course_finish.sql")
	if err != nil {
		t.Fatal(err)
	}
	var update string
	for _, s := range strings.Split(sqlLineComment.ReplaceAllString(string(raw), ""), ";") {
		if strings.Contains(s, "UPDATE course_orders") {
			update = s
		}
	}
	if update == "" {
		t.Fatal("no backfill statement")
	}
	for i := 0; i < 2; i++ { // the second run changes nothing
		seed(t, e, update)
	}
	var got map[string]string
	if err := dbJSON(`SELECT coalesce(jsonb_object_agg(status || '/' || (created_at < now() - interval '30 days')::text, email), '{}'::jsonb) FROM course_orders`, &got); err != nil {
		t.Fatal(err)
	}
	if got["open/false"] != "open-new@example.com" || got["expired/false"] != "expired-new@example.com" || got["open/true"] != "open-stuck@example.com" {
		t.Errorf("live or recent orders lost their address: %v", got)
	}
	if got["paid/true"] != "" || got["refunded/true"] != "" {
		t.Errorf("old orphaned orders still hold an address: %v", got)
	}
}
