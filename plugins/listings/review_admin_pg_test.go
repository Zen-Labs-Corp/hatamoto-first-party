package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func adminReview(t *testing.T, id int64, action, body string) (int, map[string]any) {
	t.Helper()
	return enqPost(t, "/admin/reviews/{id}/{action}", map[string]string{"id": strconv.FormatInt(id, 10), "action": action}, owner, body)
}

func TestPGAdminReviewPublishThenSecondPublishIs409(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	pgSeedReview(t, e, key, "e1", "a@example.com", "published", "", 5)
	id := pgSeedReview(t, e, key, "e1", "b@example.com", "held", "x", 3)
	syncRating("e1")
	if code, body := adminReview(t, id, "publish", ""); code != http.StatusOK || body["status"] != "published" {
		t.Fatalf("publish = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1 AND status = 'published' AND published_at IS NOT NULL`, id); n != 1 {
		t.Error("the review is not published")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'e1' AND rating_count = 2 AND rating_avg = 4.0`); n != 1 {
		t.Error("the rating did not follow the publish")
	}
	if code, body := adminReview(t, id, "publish", ""); code != http.StatusConflict || body["error"] != "This review changed; reload." {
		t.Errorf("second publish = %d %v, want 409", code, body)
	}
	if len(mm.sent) != 0 {
		t.Errorf("a publish sent %d mails", len(mm.sent))
	}
}

func TestPGAdminReviewRemoveMailsTheReasonsOnce(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	id := pgSeedReview(t, e, key, "e1", "sam@example.com", "held", "x", 1)
	pub := pgSeedReview(t, e, key, "e1", "b@example.com", "published", "y", 1)
	const reasons = "The text describes a different place."
	if code, _ := adminReview(t, id, "remove", `{"reasons":"short"}`); code != http.StatusBadRequest {
		t.Errorf("short reasons = %d, want 400", code)
	}
	if code, body := adminReview(t, pub, "remove", `{"reasons":"`+reasons+`"}`); code != http.StatusConflict {
		t.Errorf("remove of a published review = %d %v, want 409", code, body)
	}
	if code, body := adminReview(t, id, "remove", `{"reasons":"`+reasons+`"}`); code != http.StatusOK || body["status"] != "removed" {
		t.Fatalf("remove = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1 AND status = 'removed' AND removed_reasons = $2 AND removed_at IS NOT NULL`, id, reasons); n != 1 {
		t.Error("the review is not removed with the reasons")
	}
	if len(mm.sent) != 1 || mm.sent[0].To != "sam@example.com" || !strings.Contains(mm.sent[0].Text, reasons) || !strings.Contains(mm.sent[0].Text, "Cedar Hall") {
		t.Fatalf("mails = %+v", mm.sent)
	}
	if code, _ := adminReview(t, id, "remove", `{"reasons":"`+reasons+`"}`); code != http.StatusConflict {
		t.Errorf("second remove = %d, want 409", code)
	}
	if len(mm.sent) != 1 {
		t.Errorf("a refused remove sent a mail: %d", len(mm.sent))
	}
}

func TestPGAdminReviewsListIsHeldOldestFirstWithMaskedEmail(t *testing.T) {
	e, _, key := pgReviewEnv(t)
	first := pgSeedReview(t, e, key, "e1", "sam@example.com", "held", "a", 2)
	second := pgSeedReview(t, e, key, "e1", "pat@example.com", "held", "b", 4)
	pgSeedReview(t, e, key, "e1", "lee@example.com", "published", "c", 5)
	pgSeedReview(t, e, key, "e2", "kim@example.com", "unconfirmed", "d", 5)
	seed(t, e, `UPDATE lst_reviews SET created_at = now() - interval '2 days' WHERE id = $1`, second)
	code, body := enqGet(t, "/admin/reviews", owner, nil)
	if code != http.StatusOK || body["total"] != float64(2) {
		t.Fatalf("list = %d %v", code, body)
	}
	rows, _ := body["rows"].([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["id"] != float64(second) || rows[1].(map[string]any)["id"] != float64(first) {
		t.Fatalf("rows = %v, want the older review first", rows)
	}
	text := jsonText(body)
	for _, full := range []string{"sam@example.com", "pat@example.com"} {
		if strings.Contains(text, full) {
			t.Errorf("list leaks %s", full)
		}
	}
	if row := rows[0].(map[string]any); row["entry"] != "Cedar Hall" || row["email"] != "p***@example.com" {
		t.Errorf("row = %v", row)
	}
}
