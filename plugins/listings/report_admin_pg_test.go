package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func adminReport(t *testing.T, id int64, action, body string) (int, map[string]any) {
	t.Helper()
	return enqPost(t, "/admin/reports/{id}/{action}", map[string]string{"id": strconv.FormatInt(id, 10), "action": action}, owner, body)
}

func pgSeedReport(t *testing.T, e *pgEnvT, review int64, target, reporter string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO lst_review_reports (review_id, target, reporter_email, reason, details) VALUES ($1, $2, $3, 'fake', 'Not a customer')`, review, target, reporter)
	var id int64
	if err := dbJSON(`SELECT to_jsonb(max(id)) FROM lst_review_reports`, &id); err != nil {
		t.Fatal(err)
	}
	return id
}

func reportReasonsText(t *testing.T, to string, mails []outMail, reasons string) {
	t.Helper()
	for _, m := range mails {
		if m.To == to && strings.Contains(m.Text, reasons) {
			return
		}
	}
	t.Errorf("no mail to %s with the reasons", to)
}

func TestPGAdminReportKeepMailsReporterAndReviewer(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	rv := pgSeedReview(t, e, key, "e1", "sam@example.com", "published", "", 1)
	id := pgSeedReport(t, e, rv, "review", "pat@example.com")
	const reasons = "The visit is documented."
	if code, body := adminReport(t, id, "keep", `{"reasons":"`+reasons+`"}`); code != http.StatusOK || body["status"] != "kept" {
		t.Fatalf("keep = %d %v", code, body)
	}
	if len(mm.sent) != 2 {
		t.Fatalf("mails = %d, want 2", len(mm.sent))
	}
	reportReasonsText(t, "pat@example.com", mm.sent, reasons)
	reportReasonsText(t, "sam@example.com", mm.sent, reasons)
	if n := count(t, e, `SELECT count(*) FROM lst_review_reports WHERE id = $1 AND status = 'kept' AND reasons = $2 AND decided_at IS NOT NULL AND decided_by = 'owner'`, id, reasons); n != 1 {
		t.Error("the report is not kept with the reasons")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1 AND status = 'published'`, rv); n != 1 {
		t.Error("keep changed the review")
	}
	if code, _ := adminReport(t, id, "keep", `{"reasons":"`+reasons+`"}`); code != http.StatusConflict {
		t.Errorf("decided report = %d, want 409", code)
	}
	if len(mm.sent) != 2 {
		t.Error("a refused decision sent mail")
	}
}

func TestPGAdminReportRemoveReviewHidesItAndDropsTheRating(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	pgSeedReview(t, e, key, "e1", "a@example.com", "published", "", 5)
	rv := pgSeedReview(t, e, key, "e1", "sam@example.com", "published", "x", 1)
	syncRating("e1")
	id := pgSeedReport(t, e, rv, "review", "pat@example.com")
	const reasons = "It describes another place."
	if code, body := adminReport(t, id, "remove", `{"reasons":"`+reasons+`"}`); code != http.StatusOK || body["status"] != "removed" {
		t.Fatalf("remove = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1 AND status = 'removed' AND removed_reasons = $2 AND removed_at IS NOT NULL`, rv, reasons); n != 1 {
		t.Error("the review is not removed")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'e1' AND rating_count = 1 AND rating_avg = 5`); n != 1 {
		t.Error("the rating did not drop")
	}
	if len(mm.sent) != 2 {
		t.Fatalf("mails = %d, want 2", len(mm.sent))
	}
	reportReasonsText(t, "pat@example.com", mm.sent, reasons)
	reportReasonsText(t, "sam@example.com", mm.sent, reasons)
}

func TestPGAdminReportRemoveReplyKeepsTheReview(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	rv := pgSeedReview(t, e, key, "e1", "sam@example.com", "published", "", 4)
	pgSeedReply(t, e, rv)
	id := pgSeedReport(t, e, rv, "reply", "pat@example.com")
	if code, _ := adminReport(t, id, "remove", `{"reasons":"The reply is not polite."}`); code != http.StatusOK {
		t.Fatalf("remove = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_review_replies WHERE review_id = $1`, rv); n != 0 {
		t.Error("the reply is still there")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1 AND status = 'published'`, rv); n != 1 {
		t.Error("the review was changed")
	}
	if len(mm.sent) != 2 {
		t.Fatalf("mails = %d, want 2", len(mm.sent))
	}
	reportReasonsText(t, "pat@example.com", mm.sent, "The reply is not polite.")
	reportReasonsText(t, "mgr@example.com", mm.sent, "The reply is not polite.")
	for _, m := range mm.sent {
		if m.To == "sam@example.com" || !strings.Contains(m.Subject, "reply") {
			t.Errorf("reply decision mail = %+v", m)
		}
	}
}

func TestPGAdminReportAskProofOnReplyMailsTheManager(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	rv := pgSeedReview(t, e, key, "e1", "sam@example.com", "published", "", 4)
	pgSeedReply(t, e, rv)
	id := pgSeedReport(t, e, rv, "reply", "pat@example.com")
	if code, _ := adminReport(t, id, "ask-proof", ``); code != http.StatusOK {
		t.Fatalf("ask-proof = %d", code)
	}
	if len(mm.sent) != 1 || mm.sent[0].To != "mgr@example.com" || strings.Contains(mm.sent[0].Text, "your visit") {
		t.Fatalf("mails = %+v", mm.sent)
	}
}

// pgSeedReply writes a reply to review rv by the contributor mgr@example.com.
func pgSeedReply(t *testing.T, e *pgEnvT, rv int64) {
	t.Helper()
	seed(t, e, `INSERT INTO lst_contributors (id, email, email_hash) VALUES (501, 'mgr@example.com', 'h501') ON CONFLICT DO NOTHING`)
	seed(t, e, `INSERT INTO lst_review_replies (review_id, contributor_id, body) VALUES ($1, 501, 'Thank you.')`, rv)
}

func TestPGAdminReportAskProofMailsTheReviewerThenKeepIsAllowed(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	e.settings = `{"owner_email":"owner@example.com"}`
	rv := pgSeedReview(t, e, key, "e1", "sam@example.com", "published", "", 1)
	id := pgSeedReport(t, e, rv, "review", "pat@example.com")
	if code, body := adminReport(t, id, "ask-proof", ``); code != http.StatusOK || body["status"] != "asked" {
		t.Fatalf("ask-proof = %d %v", code, body)
	}
	if len(mm.sent) != 1 || mm.sent[0].To != "sam@example.com" || strings.Contains(mm.sent[0].Text+mm.sent[0].HTML, "pat@example.com") {
		t.Fatalf("mails = %+v", mm.sent)
	}
	if code, _ := adminReport(t, id, "ask-proof", `{"message":"Please be quick."}`); code != http.StatusConflict {
		t.Errorf("second ask-proof = %d, want 409", code)
	}
	if code, body := enqGet(t, "/admin/reports", owner, nil); code != http.StatusOK || body["total"] != float64(1) {
		t.Errorf("an asked report is not in the open tab: %d %v", code, body)
	}
	if code, _ := adminReport(t, id, "keep", `{"reasons":"The proof was shown."}`); code != http.StatusOK {
		t.Errorf("keep after ask-proof = %d", code)
	}
	if len(mm.sent) != 3 {
		t.Errorf("mails = %d, want 1 + 2", len(mm.sent))
	}
	if code, body := enqGet(t, "/admin/reports", owner, map[string][]string{"status": {"decided"}}); code != http.StatusOK || body["total"] != float64(1) {
		t.Errorf("decided tab: %d %v", code, body)
	}
}

func TestPGAdminReportRemoveHeldReviewClosesAndRemoves(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	rv := pgSeedReview(t, e, key, "e1", "sam@example.com", "held", "x", 1)
	id := pgSeedReport(t, e, rv, "review", "pat@example.com")
	if code, body := adminReport(t, id, "remove", `{"reasons":"It describes another place."}`); code != http.StatusOK || body["status"] != "removed" {
		t.Fatalf("remove = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1 AND status = 'removed'`, rv); n != 1 {
		t.Error("a held review was not removed")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_review_reports WHERE id = $1 AND status = 'removed'`, id); n != 1 {
		t.Error("the report is not closed")
	}
	if len(mm.sent) != 2 {
		t.Errorf("mails = %d, want 2", len(mm.sent))
	}
}

func TestPGAdminReportRemoveNothingToRemoveSendsNoMail(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	rv := pgSeedReview(t, e, key, "e1", "sam@example.com", "removed", "x", 1)
	id := pgSeedReport(t, e, rv, "review", "pat@example.com")
	if code, _ := adminReport(t, id, "remove", `{"reasons":"It describes another place."}`); code != http.StatusOK {
		t.Fatalf("remove = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_review_reports WHERE id = $1 AND status = 'removed'`, id); n != 1 {
		t.Error("the report is not closed")
	}
	if len(mm.sent) != 0 {
		t.Errorf("mails = %d, want 0", len(mm.sent))
	}
	// A reply that is already gone is the same.
	rv2 := pgSeedReview(t, e, key, "e1", "kim@example.com", "published", "y", 4)
	id2 := pgSeedReport(t, e, rv2, "reply", "pat@example.com")
	if code, _ := adminReport(t, id2, "remove", `{"reasons":"The reply is not polite."}`); code != http.StatusOK || len(mm.sent) != 0 {
		t.Errorf("gone reply = %d, mails %d", code, len(mm.sent))
	}
}
