package main

import (
	"net/url"
	"strconv"
	"testing"
)

// pgManagerSession signs a contributor in and approves a claim on entry e1; it
// returns the sid cookie value and the id of the contributor.
func pgManagerSession(t *testing.T, e *pgEnvT, entry string, approved bool) (sid string, id int64) {
	t.Helper()
	sid = "6666666666666666666666666666666666666666666666666666666666666666"
	seed(t, e, `INSERT INTO lst_contributors (email, email_hash) VALUES ('mgr@example.com', 'h-mgr')`)
	if err := dbJSON(`SELECT to_jsonb(id) FROM lst_contributors WHERE email_hash = 'h-mgr'`, &id); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO lst_sessions (sid_hash, contributor_id, expires_at) VALUES ($1, $2, now() + interval '1 day')`, tokenHash(sid), id)
	status := "waiting"
	if approved {
		status = "approved"
	}
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, status, method, slot) VALUES ($1, $2, $3, 'manual', CASE WHEN $3 = 'approved' THEN 1::smallint END)`, entry, id, status)
	return sid, id
}

func pgReport(v url.Values, sid string) int {
	req := reportPost(v)
	if sid != "" {
		req.Cookies = map[string]string{"sid": sid}
	}
	return serveReport(req).Status
}

func TestPGReportStoredFromManagerOnlyWithAnApprovedClaim(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	id := pgSeedReview(t, e, key, "e1", "a@example.com", "published", "", 1)
	sid, _ := pgManagerSession(t, e, "e1", true)
	rid := strconv.FormatInt(id, 10)
	mgr := url.Values{"review": {rid}, "target": {"review"}, "reason": {"conflict"}, "b": {signBack(key, back{P: "/account"})}, "c": {csrfFor(key, tokenHash(sid))}}
	if got := pgReport(mgr, sid); got != 303 {
		t.Fatalf("manager report: status %d", got)
	}
	vis := url.Values{"review": {rid}, "target": {"review"}, "reason": {"fake"}, "email": {"pat@example.com"}}
	if got := pgReport(vis, ""); got != 200 {
		t.Fatalf("visitor report: status %d", got)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_review_reports WHERE from_manager AND reporter_email = 'mgr@example.com' AND status = 'open'`); n != 1 {
		t.Errorf("manager reports = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_review_reports WHERE NOT from_manager AND reporter_email = 'pat@example.com'`); n != 1 {
		t.Errorf("visitor reports = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1 AND status = 'published'`, id); n != 1 {
		t.Error("a report changed the review")
	}
	if len(mm.sent) != 2 {
		t.Errorf("mails = %d, want one ack each", len(mm.sent))
	}
}

func TestPGReportOfAManagerWithoutAnApprovedClaimIsNotFromManager(t *testing.T) {
	e, _, key := pgReviewEnv(t)
	id := pgSeedReview(t, e, key, "e1", "a@example.com", "published", "", 1)
	sid, _ := pgManagerSession(t, e, "e1", false)
	v := url.Values{"review": {strconv.FormatInt(id, 10)}, "target": {"review"}, "reason": {"fake"}, "email": {"pat@example.com"},
		"b": {signBack(key, back{P: "/account"})}, "c": {csrfFor(key, tokenHash(sid))}}
	if got := pgReport(v, sid); got != 200 {
		t.Fatalf("status %d, want the public path", got)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_review_reports WHERE NOT from_manager AND reporter_email = 'pat@example.com'`); n != 1 {
		t.Error("the report is not stored as a visitor report")
	}
}

func TestPGReportRepeatOfAnOpenReportIsOneRowAndOneAck(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	e.settings = `{"owner_email":"owner@example.com"}`
	id := pgSeedReview(t, e, key, "e1", "a@example.com", "published", "", 1)
	v := url.Values{"review": {strconv.FormatInt(id, 10)}, "target": {"review"}, "reason": {"fake"}, "email": {"pat@example.com"}}
	first, second := serveReport(reportPost(v)), serveReport(reportPost(v))
	if first.Status != 200 || second.Status != 200 || first.Body != second.Body {
		t.Fatalf("answers differ: %d %d", first.Status, second.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_review_reports`); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
	if len(mm.sent) != 2 {
		t.Errorf("mails = %d, want the ack and the owner mail once", len(mm.sent))
	}
}

func TestPGReportOfAnUnpublishedReviewOrMissingReplyIs404(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	held := pgSeedReview(t, e, key, "e1", "a@example.com", "held", "", 1)
	pub := pgSeedReview(t, e, key, "e1", "b@example.com", "published", "x", 1)
	for name, v := range map[string]url.Values{
		"held":     {"review": {strconv.FormatInt(held, 10)}, "target": {"review"}, "reason": {"fake"}, "email": {"pat@example.com"}},
		"no reply": {"review": {strconv.FormatInt(pub, 10)}, "target": {"reply"}, "reason": {"fake"}, "email": {"pat@example.com"}},
		"unknown":  {"review": {"99999"}, "target": {"review"}, "reason": {"fake"}, "email": {"pat@example.com"}},
	} {
		if got := pgReport(v, ""); got != 404 {
			t.Errorf("%s: status %d, want 404", name, got)
		}
	}
	seed(t, e, `INSERT INTO lst_review_replies (review_id, body) VALUES ($1, 'Thank you.')`, pub)
	v := url.Values{"review": {strconv.FormatInt(pub, 10)}, "target": {"reply"}, "reason": {"fake"}, "email": {"pat@example.com"}}
	if got := pgReport(v, ""); got != 200 {
		t.Errorf("report of an existing reply: status %d", got)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_review_reports WHERE target = 'reply'`); n != 1 || len(mm.sent) != 1 {
		t.Errorf("rows %d mails %d, want 1 and 1", n, len(mm.sent))
	}
}
