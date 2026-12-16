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
		t.Fatalf("GET with go: status %d", r.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1`, id); n != 1 {
		t.Fatal("a GET with go deleted the row")
	}
	if r := serveReviewManagePost(managePost(tok, url.Values{"go": {g}})); r.Status != 200 {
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

// pgManagePost posts the edit form of review id with a fresh signed view.
func pgManagePost(t *testing.T, key []byte, id int64, action string, stars, text string) string {
	t.Helper()
	if err := kvSet(keyReviewDash, "/account"); err != nil {
		t.Fatal(err)
	}
	v := url.Values{"action": {action}, "stars": {stars}, "text": {text}, "name": {"Sam"}, "month": {reviewMonths(time.Now())[1].V}}
	r := serveReviewManagePost(managePost(signedManage(t, key, strconv.FormatInt(id, 10), 60), v))
	_, got := viewOf(t, key, location(t, r))
	return got.M
}

func TestPGReviewManageEditFollowsTheHoldSetting(t *testing.T) {
	text := strings.Repeat("Changed my mind a little. ", 3)
	for _, c := range []struct {
		hold, status string
		count        int64
		avg          string
	}{
		{"all", "held", 1, "5.00"},
		{"first", "published", 2, "3.50"},
	} {
		t.Run(c.hold, func(t *testing.T) {
			e, _, key := pgReviewEnv(t)
			e.settings = `{"review_hold":"` + c.hold + `"}`
			pgSeedReview(t, e, key, "e1", "a@example.com", "published", "", 5)
			id := pgSeedReview(t, e, key, "e1", "b@example.com", "published", "x", 5)
			syncRating("e1")
			if got := pgManagePost(t, key, id, "save", "2", text); got != "review_saved" {
				t.Fatalf("answer %q", got)
			}
			if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1 AND status = $2 AND stars = 2 AND body = $3 AND edited_at IS NOT NULL`, id, c.status, strings.TrimSpace(text)); n != 1 {
				t.Errorf("review is not %s with the new text", c.status)
			}
			if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'e1' AND rating_count = $1 AND rating_avg = $2::numeric`, c.count, c.avg); n != 1 {
				t.Errorf("rating is not %d / %s", c.count, c.avg)
			}
		})
	}
}

func TestPGReviewManageDeleteRemovesReplyAndReports(t *testing.T) {
	e, _, key := pgReviewEnv(t)
	pgSeedReview(t, e, key, "e1", "a@example.com", "published", "", 5)
	id := pgSeedReview(t, e, key, "e1", "b@example.com", "published", "x", 1)
	seed(t, e, `INSERT INTO lst_review_replies (review_id, body) VALUES ($1, 'Thank you.')`, id)
	seed(t, e, `INSERT INTO lst_review_reports (review_id, reporter_email, reason) VALUES ($1, 'r@example.com', 'fake')`, id)
	syncRating("e1")
	if got := pgManagePost(t, key, id, "delete", "", ""); got != "review_deleted" {
		t.Fatalf("answer %q", got)
	}
	for _, q := range []string{`SELECT count(*) FROM lst_reviews WHERE id = $1`, `SELECT count(*) FROM lst_review_replies WHERE review_id = $1`, `SELECT count(*) FROM lst_review_reports WHERE review_id = $1`} {
		if n := count(t, e, q, id); n != 0 {
			t.Errorf("%s = %d, want 0", q, n)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'e1' AND rating_count = 1 AND rating_avg = 5`); n != 1 {
		t.Error("rating did not follow the delete")
	}
	if got := pgManagePost(t, key, id, "delete", "", ""); got != "review_gone" {
		t.Errorf("second delete: %q", got)
	}
}
