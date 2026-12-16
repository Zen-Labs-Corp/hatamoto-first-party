package main

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// pgReviewEnv is a real-database host with the published entries e1 and e2,
// a known site address and a recording mailer. The clock is the real one: the
// database clock decides expiry.
func pgReviewEnv(t *testing.T) (*pgEnvT, *alertMail, []byte) {
	e, mm, _, key := pgSigninHost(t)
	e.entities = func(fn string, args map[string]any) (any, error) {
		return map[string]any{"id": "e1", "url": "https://shop.example/places/cedar-hall"}, nil
	}
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status, name, path) VALUES
 ('e1', 'place', 'published', 'Cedar Hall', '/places/cedar-hall'), ('e2', 'place', 'published', 'Birch House', '/places/birch-house')`)
	return e, mm, key
}

// pgReviewForm is a valid review form for entry e by email, with a recent visit month.
func pgReviewForm(entry, email string) url.Values {
	v := goodReview()
	v.Set("e", entry)
	v.Set("email", email)
	v.Set("month", reviewMonths(time.Now())[1].V)
	return v
}

func TestPGReviewNewStoresUnconfirmedHashesOnly(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	r := serveReviewNew(reviewPost(pgReviewForm("e1", "Sam@Example.com")))
	if r.Status != 200 {
		t.Fatalf("status %d body %q", r.Status, r.Body)
	}
	if len(mm.sent) != 1 || mm.sent[0].To != "sam@example.com" {
		t.Fatalf("mail %+v", mm.sent)
	}
	ct := reviewConfirmLink.FindStringSubmatch(mm.sent[0].Text)
	mt := reviewManageLink.FindStringSubmatch(mm.sent[0].Text)
	if ct == nil || mt == nil {
		t.Fatalf("links missing: %q", mm.sent[0].Text)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE entity_id = 'e1' AND status = 'unconfirmed' AND confirm_hash = $1 AND manage_hash = $2
 AND confirm_expires_at > now() + interval '23 hours' AND confirm_expires_at < now() + interval '25 hours' AND published_at IS NULL`,
		keyedHash(key, "review-confirm", ct[1]), keyedHash(key, "review-manage", mt[1])); n != 1 {
		t.Errorf("rows = %d, want one unconfirmed row with the two hashes", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE confirm_hash IN ($1, $2) OR manage_hash IN ($1, $2)`, ct[1], mt[1]); n != 0 {
		t.Error("a raw token is stored")
	}
	if strings.Contains(r.Body, "@") {
		t.Error("the page shows the address")
	}
}

func TestPGReviewNewSecondPostSameEmailKeepsOneRowAndSendsNothing(t *testing.T) {
	e, mm, _ := pgReviewEnv(t)
	first := serveReviewNew(reviewPost(pgReviewForm("e1", "sam@example.com")))
	second := serveReviewNew(reviewPost(pgReviewForm("e1", "SAM@Example.COM")))
	if first.Status != 200 || second.Status != 200 || first.Body != second.Body {
		t.Fatalf("answers differ: %d %d", first.Status, second.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE entity_id = 'e1'`); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
	if len(mm.sent) != 1 {
		t.Errorf("mails = %d, want 1", len(mm.sent))
	}
	// Another entry, same address: a separate review.
	if r := serveReviewNew(reviewPost(pgReviewForm("e2", "sam@example.com"))); r.Status != 200 {
		t.Fatalf("other entry: status %d", r.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews`); n != 2 || len(mm.sent) != 2 {
		t.Errorf("rows %d mails %d, want 2 and 2", n, len(mm.sent))
	}
}

func TestPGReviewNewResubmitReplacesAnExpiredUnconfirmedRow(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	// Someone filed a review under this address and never confirmed it.
	old := pgSeedReview(t, e, key, "e1", "sam@example.com", "unconfirmed", "o", 1)
	seed(t, e, `UPDATE lst_reviews SET confirm_expires_at = now() - interval '1 hour' WHERE id = $1`, old)
	if r := serveReviewNew(reviewPost(pgReviewForm("e1", "sam@example.com"))); r.Status != 200 {
		t.Fatalf("status %d", r.Status)
	}
	if len(mm.sent) != 1 || mm.sent[0].To != "sam@example.com" {
		t.Fatalf("mails = %+v, want one new confirm mail", mm.sent)
	}
	ct := reviewConfirmLink.FindStringSubmatch(mm.sent[0].Text)
	if ct == nil {
		t.Fatalf("no confirm link: %q", mm.sent[0].Text)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE entity_id = 'e1' AND id = $1 AND status = 'unconfirmed' AND stars = 4 AND confirm_hash = $2 AND confirm_expires_at > now()`,
		old, keyedHash(key, "review-confirm", ct[1])); n != 1 {
		t.Error("the expired row was not refreshed with the new token")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE entity_id = 'e1'`); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
}

func TestPGReviewNewResubmitKeepsAPublishedReview(t *testing.T) {
	e, mm, key := pgReviewEnv(t)
	rv := pgSeedReview(t, e, key, "e1", "sam@example.com", "published", "", 4)
	serveReviewNew(reviewPost(pgReviewForm("e1", "sam@example.com")))
	if len(mm.sent) != 0 {
		t.Errorf("mails = %d, want 0", len(mm.sent))
	}
	if n := count(t, e, `SELECT count(*) FROM lst_reviews WHERE id = $1 AND status = 'published' AND stars = 4`, rv); n != 1 {
		t.Error("a published review was overwritten")
	}
}
