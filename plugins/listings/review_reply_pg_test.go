package main

import (
	"net/url"
	"strconv"
	"testing"
)

func pgReply(t *testing.T, key []byte, sid string, review int64, text string) string {
	t.Helper()
	rid := strconv.FormatInt(review, 10)
	req := replyReq(rid, url.Values{"text": {text}}, key)
	req.Cookies = map[string]string{"sid": sid}
	req.Body = url.Values{"text": {text}, "b": {signBack(key, back{P: "/account"})}, "c": {csrfFor(key, tokenHash(sid))}}.Encode()
	req.AddrKey, req.NetKey = "a1", "n1"
	r, ok := serveContributors(req)
	if !ok {
		t.Fatal("route not served")
	}
	return replyAnswer(t, key, r)
}

func TestPGReplyFirstPostInsertsSecondEditsTheSameRow(t *testing.T) {
	e, _, key := pgReviewEnv(t)
	id := pgSeedReview(t, e, key, "e1", "a@example.com", "published", "", 2)
	sid, _ := pgManagerSession(t, e, "e1", true)
	if got := pgReply(t, key, sid, id, "Thank you for the note."); got != "reply_saved" {
		t.Fatalf("first answer %q", got)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_review_replies WHERE review_id = $1 AND body = 'Thank you for the note.' AND edited_at IS NULL`, id); n != 1 {
		t.Fatal("first reply not stored")
	}
	if got := pgReply(t, key, sid, id, "We changed the process."); got != "reply_saved" {
		t.Fatalf("second answer %q", got)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_review_replies WHERE review_id = $1`, id); n != 1 {
		t.Errorf("replies = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_review_replies WHERE review_id = $1 AND body = 'We changed the process.' AND edited_at IS NOT NULL`, id); n != 1 {
		t.Error("the second post did not edit the reply")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1 AND status = 'published'`, id); n != 1 {
		t.Error("a reply changed the review")
	}
}

func TestPGReplyRefusedForAHeldReviewOrWithoutAnApprovedClaim(t *testing.T) {
	e, _, key := pgReviewEnv(t)
	held := pgSeedReview(t, e, key, "e1", "a@example.com", "held", "", 2)
	pub := pgSeedReview(t, e, key, "e1", "b@example.com", "published", "x", 2)
	other := pgSeedReview(t, e, key, "e2", "c@example.com", "published", "y", 2)
	sid, _ := pgManagerSession(t, e, "e1", true)
	for name, id := range map[string]int64{"held": held, "other entry": other} {
		if got := pgReply(t, key, sid, id, "Thank you."); got != "not_allowed" {
			t.Errorf("%s: answer %q", name, got)
		}
	}
	seed(t, e, `UPDATE lst_claims SET status = 'revoked', slot = NULL`)
	if got := pgReply(t, key, sid, pub, "Thank you."); got != "not_allowed" {
		t.Errorf("revoked claim: answer %q", got)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_review_replies`); n != 0 {
		t.Errorf("replies = %d, want 0", n)
	}
}

func TestPGDashboardListsOnlyPublishedReviewsOfApprovedClaims(t *testing.T) {
	e, _, key := pgReviewEnv(t)
	pgSeedReview(t, e, key, "e1", "a@example.com", "published", "", 5)
	pgSeedReview(t, e, key, "e1", "b@example.com", "held", "x", 1)
	pgSeedReview(t, e, key, "e1", "c@example.com", "unconfirmed", "y", 1)
	pgSeedReview(t, e, key, "e2", "d@example.com", "published", "z", 3)
	_, id := pgManagerSession(t, e, "e1", true)
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, status, method) VALUES ('e2', $1, 'waiting', 'manual')`, id)
	lst := map[string]any{}
	if !dashView(lst, key, "/p/x", &contributor{ID: id, Email: "mgr@example.com"}, dashText) {
		t.Fatal("dashView failed")
	}
	claims := lst["dash"].(map[string]any)["claims"].([]map[string]any)
	if len(claims) != 2 {
		t.Fatalf("claims = %d, want 2", len(claims))
	}
	rev, _ := claims[0]["reviews"].([]map[string]any)
	if len(rev) != 1 || rev[0]["stars"] != "★★★★★" {
		t.Errorf("approved claim reviews = %v, want the one published review", rev)
	}
	if _, has := claims[1]["reviews"]; has {
		t.Error("a waiting claim lists reviews")
	}
}
