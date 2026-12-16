package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// pgFuncReview inserts one review row with the given status; a published one
// gets the stated age in hours.
func pgFuncReview(t *testing.T, e *pgEnvT, entry, email, status, body string, stars, ageHours int) {
	t.Helper()
	seed(t, e, `INSERT INTO lst_reviews (entity_id, stars, body, visit_month, public_name, email, declared, status, manage_hash, published_at)
 VALUES ($1, $2::smallint, $3, '2026-10', 'Sam', $4, true, $5, md5($4 || $1 || $3),
 CASE WHEN $5 = 'published' THEN now() - make_interval(hours => $6::int) END)`, entry, stars, body, email, status, ageHours)
}

func TestPGReviewsFuncPublishedOnly(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status, name, path) VALUES ('e1', 'place', 'published', 'Cedar Hall', '/places/cedar-hall')`)
	pgFuncReview(t, e, "e1", "a1@example.com", "published", "Old but good.", 5, 30)
	pgFuncReview(t, e, "e1", "a2@example.com", "published", "Newest review.", 4, 1)
	pgFuncReview(t, e, "e1", "a3@example.com", "held", "Held text.", 1, 0)
	pgFuncReview(t, e, "e1", "a4@example.com", "unconfirmed", "Unconfirmed text.", 1, 0)
	pgFuncReview(t, e, "e1", "a5@example.com", "removed", "Removed text.", 1, 0)
	seed(t, e, `INSERT INTO lst_review_replies (review_id, body) SELECT id, 'Thanks for coming.' FROM lst_reviews WHERE body = 'Newest review.'`)
	syncRating("e1")

	got, err := reviewsFunc(fnArgs(`"entry"`, `"e1"`))
	if err != nil || got == "" {
		t.Fatalf("%q, %v", got, err)
	}
	for _, bad := range []string{"Held text", "Unconfirmed text", "Removed text", "@", "example.com"} {
		if strings.Contains(got, bad) {
			t.Errorf("output holds %q: %s", bad, got)
		}
	}
	var doc struct {
		Rating struct{ Avg string }
		Items  []struct {
			Body  string
			Reply *struct{ Body string }
		}
		More int
	}
	if err := json.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Items) != 2 || doc.Items[0].Body != "Newest review." || doc.Items[1].Body != "Old but good." || doc.More != 0 {
		t.Fatalf("items = %+v more %d", doc.Items, doc.More)
	}
	if doc.Items[0].Reply == nil || doc.Items[0].Reply.Body != "Thanks for coming." || doc.Items[1].Reply != nil {
		t.Errorf("replies = %+v", doc.Items)
	}
	if doc.Rating.Avg != "4.5" {
		t.Errorf("avg = %q", doc.Rating.Avg)
	}
	latest, _ := reviewsFunc(fnArgs(`"latest"`, `5`))
	for _, bad := range []string{"Held text", "Unconfirmed text", "Removed text", "@"} {
		if strings.Contains(latest, bad) {
			t.Errorf("latest holds %q: %s", bad, latest)
		}
	}
	var rows []struct{ Body, Href, Entry string }
	if err := json.Unmarshal([]byte(latest), &rows); err != nil || len(rows) != 2 || rows[0].Body != "Newest review." || rows[0].Href != "/places/cedar-hall" || rows[0].Entry != "Cedar Hall" {
		t.Errorf("latest = %v, %s", err, latest)
	}
}

func TestPGRatingFuncMatchesCard(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status, name, path) VALUES ('e1', 'place', 'published', 'Cedar Hall', '/p'), ('e2', 'place', 'published', 'Empty', '/q')`)
	for i, s := range []int{5, 4, 4, 4} {
		pgFuncReview(t, e, "e1", "r"+string(rune('a'+i))+"@example.com", "published", "Text.", s, i)
	}
	syncRating("e1")
	if got, _ := ratingFunc(fnArgs(`"e1"`)); got != "4.3;4" {
		t.Errorf("rating = %q, want 4.3;4", got)
	}
	var avg float64 = 4.25
	card := map[string]any{}
	ratingView(card, searchRow{RatingAvg: &avg, RatingCount: 4}, map[string]string{"rating_count": "{n} reviews"})
	if card["rating"] != "4.3" {
		t.Errorf("card rating = %v", card["rating"])
	}
	for _, id := range []string{"e2", "missing"} {
		if got, _ := ratingFunc(fnArgs(`"` + id + `"`)); got != "" {
			t.Errorf("%s = %q", id, got)
		}
	}
}

// strip removes the review ids, the only value that differs between two entries.
func stripIDs(t *testing.T, raw string) string {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	items, _ := doc["items"].([]any)
	for _, it := range items {
		delete(it.(map[string]any), "id")
	}
	out, _ := json.Marshal(doc)
	return string(out)
}

func TestPGReviewsIgnoreClaimedAndFeatured(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status, name, path, claimed, featured) VALUES
 ('e1', 'place', 'published', 'Cedar Hall', '/a', true, true), ('e2', 'place', 'published', 'Cedar Hall', '/a', false, false)`)
	for _, id := range []string{"e1", "e2"} {
		for i, s := range []int{5, 2, 4} {
			pgFuncReview(t, e, id, "x"+string(rune('a'+i))+"@example.com", "published", "Review number "+string(rune('a'+i)), s, i+1)
		}
		syncRating(id)
	}
	a, _ := reviewsFunc(fnArgs(`"entry"`, `"e1"`))
	b, _ := reviewsFunc(fnArgs(`"entry"`, `"e2"`))
	if a == "" || stripIDs(t, a) != stripIDs(t, b) {
		t.Errorf("claimed/featured changed the output:\n%s\n%s", a, b)
	}
	ra, _ := ratingFunc(fnArgs(`"e1"`))
	rb, _ := ratingFunc(fnArgs(`"e2"`))
	if ra == "" || ra != rb {
		t.Errorf("ratings differ: %q %q", ra, rb)
	}
}
