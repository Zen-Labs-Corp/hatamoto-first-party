package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// pgMoveDone moves an accepted request to done as the status route does.
func pgMoveDone(t *testing.T, id int64) {
	t.Helper()
	if n, err := dbExecN(statusMoveSQL, id, "accepted", "done", "", "u1"); err != nil || n != 1 {
		t.Fatalf("move to done = %d, %v", n, err)
	}
}

// pgReviewMails counts the review mails among the mails sent so far.
func pgReviewMails(e *pgEnvT) (n int) {
	for _, m := range e.mails {
		if m["subject"] == "How did we do?" {
			n++
		}
	}
	return n
}

// pgOptOutToken is the token in the opt-out link of the first review mail.
func pgOptOutToken(t *testing.T, e *pgEnvT) string {
	t.Helper()
	for _, m := range e.mails {
		if m["subject"] != "How did we do?" {
			continue
		}
		text, _ := m["text"].(string)
		if _, tok, ok := strings.Cut(text, "https://example.com/p/quotes/optout?t="); ok && len(tok) >= tokenLen {
			return tok[:tokenLen]
		}
	}
	t.Fatal("no review mail with an opt-out link")
	return ""
}

func TestPGReviewMailOncePerJob(t *testing.T) {
	e := openPG(t)
	e.settings = `{"review_link":"https://g.page/r/x"}`
	id := seedRequest(t, e, "accepted")

	// An accepted request is not asked; a done one is, once, across runs.
	if got := pgMaintainAt(t, e, time.Now().UTC()); len(got) != 0 {
		t.Fatalf("mails before done = %q", got)
	}
	pgMoveDone(t, id)
	pgMaintainAt(t, e, time.Now().UTC())
	pgMaintainAt(t, e, time.Now().UTC().Add(time.Hour))
	if n := pgReviewMails(e); n != 1 {
		t.Fatalf("review mails = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM review_requests WHERE request_id = $1::bigint`, id); n != 1 {
		t.Fatalf("review_requests rows = %d", n)
	}

	// The mail carries the headers; only the hash of the token is stored.
	tok := pgOptOutToken(t, e)
	hd, _ := e.mails[0]["headers"].(map[string]string)
	if hd[sdk.HeaderListUnsubscribePost] != sdk.ListUnsubscribeOneClick || !strings.Contains(hd[sdk.HeaderListUnsubscribe], tok) {
		t.Errorf("headers = %v", e.mails[0]["headers"])
	}
	if n := count(t, e, `SELECT count(*) FROM review_requests WHERE optout_hash = $1::text`, hashToken(tok)); n != 1 {
		t.Errorf("stored hash rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM review_requests WHERE optout_hash = $1::text`, tok); n != 0 {
		t.Error("the raw token is stored")
	}

	// A reopen at the store level and a second done move send nothing more.
	seed(t, e, `UPDATE requests SET status = 'accepted' WHERE id = $1::bigint`, id)
	pgMoveDone(t, id)
	pgMaintainAt(t, e, time.Now().UTC().Add(2*time.Hour))
	if n := pgReviewMails(e); n != 1 {
		t.Fatalf("review mails after the second done = %d, want 1", n)
	}
}

func TestPGOptOutRoute(t *testing.T) {
	e := openPG(t)
	e.settings = `{"review_link":"https://g.page/r/x"}`
	id := seedRequest(t, e, "accepted")
	pgMoveDone(t, id)
	pgMaintainAt(t, e, time.Now().UTC())
	tok := pgOptOutToken(t, e)

	req := func(method, t string) sdk.HTTPResponse {
		return serveOptOut(sdk.HTTPRequest{Method: method, Pattern: "/optout", Query: map[string][]string{"t": {t}}})
	}
	if resp := req(http.MethodGet, tok); resp.Status != 200 {
		t.Fatalf("GET = %+v", resp)
	}
	first := count(t, e, `SELECT extract(epoch FROM opted_out_at)::bigint FROM customers`)
	if first == 0 {
		t.Fatal("opted_out_at not set")
	}
	time.Sleep(1100 * time.Millisecond)
	fixedNow(t, time.Now().UTC().Add(time.Hour))
	if resp := req(http.MethodPost, tok); resp.Status != 200 {
		t.Fatalf("POST = %+v", resp)
	}
	if again := count(t, e, `SELECT extract(epoch FROM opted_out_at)::bigint FROM customers`); again != first {
		t.Errorf("opt-out time changed: %d -> %d", first, again)
	}
	other := newToken()
	if resp := req(http.MethodGet, other); resp.Status != 404 {
		t.Errorf("unknown token = %+v", resp)
	}
	if n := count(t, e, `SELECT count(*) FROM customers WHERE opted_out_at IS NOT NULL`); n != 1 {
		t.Errorf("opted-out customers = %d", n)
	}
}

func TestPGReviewSkipsOptedOutOldAndEmailless(t *testing.T) {
	e := openPG(t)
	e.settings = `{"review_link":"https://g.page/r/x"}`
	optedOut := seedRequest(t, e, "accepted")
	seed(t, e, `UPDATE customers SET opted_out_at = now()`)
	pgMoveDone(t, optedOut)

	// A second customer whose done event is 8 days old.
	seed(t, e, `INSERT INTO customers (name, email, email_key) VALUES ('Old Job', 'old@example.com', 'old@example.com')`)
	seed(t, e, `INSERT INTO requests (form_id, form_slug, submission_id, customer_id, status, submitted_at)
		SELECT 'f', 'quote-request', 's2', id, 'done', now() FROM customers WHERE email_key = 'old@example.com'`)
	seed(t, e, `INSERT INTO request_events (request_id, from_status, to_status, actor, reason, created_at)
		SELECT id, 'accepted', 'done', 'u1', '', now() - interval '8 days' FROM requests WHERE submission_id = 's2'`)

	// A third without an email.
	seed(t, e, `INSERT INTO customers (name, email, email_key) VALUES ('No Mail', '', 'none')`)
	seed(t, e, `INSERT INTO requests (form_id, form_slug, submission_id, customer_id, status, submitted_at)
		SELECT 'f', 'quote-request', 's3', id, 'accepted', now() FROM customers WHERE email_key = 'none'`)
	pgMoveDone(t, count(t, e, `SELECT id FROM requests WHERE submission_id = 's3'`))

	pgMaintainAt(t, e, time.Now().UTC())
	if n := pgReviewMails(e); n != 0 {
		t.Fatalf("review mails = %d, want 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM review_requests`); n != 0 {
		t.Errorf("claims = %d, want 0", n)
	}
}

func TestPGOptedOutCustomerGetsNoFollowupOrExpiryMail(t *testing.T) {
	e := openPG(t)
	e.settings = `{"follow_up_days":[3,7]}`
	mailed := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	id := sentQuote(t, e)
	pgMailed(t, e, id, mailed, "2027-01-10")
	seed(t, e, `UPDATE customers SET opted_out_at = now()`)

	if got := pgMaintainAt(t, e, mailed.AddDate(0, 0, 4)); len(got) != 0 {
		t.Fatalf("follow-up mails = %q, want none", got)
	}
	// The quote still expires, without a mail.
	if got := pgMaintainAt(t, e, time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC)); len(got) != 0 {
		t.Fatalf("expiry mails = %q, want none", got)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE status = 'lost' AND lost_reason = 'expired'`); n != 1 {
		t.Errorf("expired requests = %d, want 1", n)
	}
}
