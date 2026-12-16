package main

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// pgSeedReview inserts a review for entry with the given status and returns its
// id. An unconfirmed row gets the confirm hash of tok, expiring in an hour.
func pgSeedReview(t *testing.T, e *pgEnvT, key []byte, entry, email, status, tok string, stars int) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO lst_reviews (entity_id, stars, body, visit_month, public_name, email, declared, status, confirm_hash, confirm_expires_at, manage_hash, published_at)
 VALUES ($1, $2::smallint, 'A long enough review text for the table.', $3, 'Sam', $4, true, $5,
 CASE WHEN $5 = 'unconfirmed' THEN $6 END, CASE WHEN $5 = 'unconfirmed' THEN now() + interval '1 hour' END, $7,
 CASE WHEN $5 = 'published' THEN now() END)`,
		entry, stars, reviewMonths(time.Now())[1].V, email, status, keyedHash(key, "review-confirm", tok), keyedHash(key, "review-manage", "m"+tok))
	var id int64
	if err := dbJSON(`SELECT to_jsonb(id) FROM lst_reviews WHERE manage_hash = $1`, &id, keyedHash(key, "review-manage", "m"+tok)); err != nil {
		t.Fatal(err)
	}
	return id
}

// pgConfirm runs both steps of the confirm link and returns the answer of the second.
func pgConfirm(t *testing.T, key []byte, tok string, id int64) int {
	t.Helper()
	g := signView(key, view{K: "rconfirm", L: strconv.FormatInt(id, 10), X: time.Now().Add(time.Minute).Unix()})
	return serveReviewConfirm(confirmReq(tok, url.Values{"go": {g}})).Status
}

func TestPGReviewConfirmHoldRules(t *testing.T) {
	tok := func(c string) string { return strings.Repeat(c, 64) }
	cases := []struct {
		name, hold string
		// published is whether the address already has a published review on another entry.
		published bool
		want      string
	}{
		{"first, new address", "first", false, "held"},
		{"first, address with a published review", "first", true, "published"},
		{"all, new address", "all", false, "held"},
		{"all, address with a published review", "all", true, "held"},
		{"none, new address", "none", false, "published"},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, _, key := pgReviewEnv(t)
			e.settings = `{"review_hold":"` + c.hold + `"}`
			if c.published {
				pgSeedReview(t, e, key, "e2", "sam@example.com", "published", tok("b"), 5)
			}
			id := pgSeedReview(t, e, key, "e1", "Sam@example.com", "unconfirmed", tok("a"), 3)
			if got := pgConfirm(t, key, tok("a"), id); got != 200 {
				t.Fatalf("case %d: status %d", i, got)
			}
			if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1 AND status = $2 AND confirm_hash IS NULL AND confirmed_at IS NOT NULL
 AND (published_at IS NOT NULL) = ($2 = 'published')`, id, c.want); n != 1 {
				t.Errorf("review is not %s with the token spent", c.want)
			}
			// A second click on the spent link finds nothing.
			if got := pgConfirm(t, key, tok("a"), id); got != 410 {
				t.Errorf("spent link: status %d, want 410", got)
			}
		})
	}
}

func TestPGReviewConfirmPublishedUpdatesRatingCount(t *testing.T) {
	e, _, key := pgReviewEnv(t)
	e.settings = `{"review_hold":"none"}`
	pgSeedReview(t, e, key, "e1", "a@example.com", "published", "", 5)
	id := pgSeedReview(t, e, key, "e1", "b@example.com", "unconfirmed", strings.Repeat("c", 64), 2)
	if got := pgConfirm(t, key, strings.Repeat("c", 64), id); got != 200 {
		t.Fatalf("status %d", got)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'e1' AND rating_count = 2 AND rating_avg = 3.5`); n != 1 {
		t.Error("rating_count and rating_avg of e1 were not synced")
	}
}

func TestPGReviewConfirmHeldLeavesRatingAlone(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	e.settings = `{"review_hold":"all","owner_email":"owner@example.com"}`
	id := pgSeedReview(t, e, key, "e1", "b@example.com", "unconfirmed", strings.Repeat("c", 64), 2)
	pgConfirm(t, key, strings.Repeat("c", 64), id)
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'e1' AND rating_count = 0 AND rating_avg IS NULL`); n != 1 {
		t.Error("a held review reached the rating")
	}
	if len(mm.sent) != 1 || mm.sent[0].To != "owner@example.com" {
		t.Errorf("owner mail %+v", mm.sent)
	}
}

func TestPGReviewConfirmExpiredIs410AndFirstGetDoesNotConsume(t *testing.T) {
	e, _, key := pgReviewEnv(t)
	tok := strings.Repeat("d", 64)
	id := pgSeedReview(t, e, key, "e1", "b@example.com", "unconfirmed", tok, 4)
	// The first GET shows the confirm link and changes nothing.
	if r := serveReviewConfirm(confirmReq(tok, nil)); r.Status != 200 {
		t.Fatalf("first GET status %d", r.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1 AND status = 'unconfirmed' AND confirm_hash IS NOT NULL`, id); n != 1 {
		t.Error("the first GET changed the row")
	}
	seed(t, e, `UPDATE lst_reviews SET confirm_expires_at = now() - interval '1 hour' WHERE id = $1`, id)
	if r := serveReviewConfirm(confirmReq(tok, nil)); r.Status != 410 {
		t.Errorf("expired first GET: status %d", r.Status)
	}
	if got := pgConfirm(t, key, tok, id); got != 410 {
		t.Errorf("expired go: status %d", got)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1 AND status = 'unconfirmed'`, id); n != 1 {
		t.Error("an expired link confirmed the review")
	}
}
