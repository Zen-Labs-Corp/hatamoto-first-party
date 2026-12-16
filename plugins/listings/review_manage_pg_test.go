package main

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPGReviewManageLinkDeletesWithTheSecondStepOnly(t *testing.T) {
	e, _, key := pgReviewEnv(t)
	tok := strings.Repeat("e", 64)
	pgSeedReview(t, e, key, "e1", "a@example.com", "published", "", 5)
	id := pgSeedReview(t, e, key, "e1", "b@example.com", "published", "x", 1)
	seed(t, e, `UPDATE lst_reviews SET manage_hash = $2 WHERE id = $1`, id, keyedHash(key, "review-manage", tok))
	syncRating("e1")
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'e1' AND rating_count = 2 AND rating_avg = 3.0`); n != 1 {
		t.Fatal("seed rating not synced")
	}
	// No dashboard page known: the fallback page. A GET without go keeps the row.
	if r := serveReviewManage(manageReq(tok, nil)); r.Status != 200 {
		t.Fatalf("status %d", r.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1`, id); n != 1 {
		t.Fatal("a GET without go deleted the row")
	}
	g := signView(key, view{K: "rdelete", L: strconv.FormatInt(id, 10), X: time.Now().Add(time.Minute).Unix()})
	if r := serveReviewManage(manageReq(tok, url.Values{"go": {g}})); r.Status != 200 {
		t.Fatalf("delete: status %d", r.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1`, id); n != 0 {
		t.Error("the row is still there")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'e1' AND rating_count = 1 AND rating_avg = 5.0`); n != 1 {
		t.Error("the rating did not follow the delete")
	}
	if r := serveReviewManage(manageReq(tok, nil)); r.Status != 410 {
		t.Errorf("deleted review: status %d, want 410", r.Status)
	}
}
