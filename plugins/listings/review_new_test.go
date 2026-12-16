package main

import (
	"net/url"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var (
	reviewConfirmLink = regexp.MustCompile(`https://shop\.example/p/listings/r/confirm/([0-9a-f]{64})`)
	reviewManageLink  = regexp.MustCompile(`https://shop\.example/p/listings/r/manage/([0-9a-f]{64})`)
)

// reviewHost is a fake host with one published entry "e1", a known site
// address and a recording mailer.
func reviewHost(t *testing.T) *mailHost {
	h := newMailHost(t)
	h.entities = func(fn string, args map[string]any) (string, error) {
		return `{"id":"e1","url":"https://shop.example/places/cedar-hall"}`, nil
	}
	h.answer = func(c call) (string, error) {
		return `{"name":"Cedar Hall","path":"/places/cedar-hall"}`, nil
	}
	return h
}

func reviewPost(v url.Values) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Path: "/p/listings/r/new", Pattern: "/r/new", Body: v.Encode(), AddrKey: "a1", NetKey: "n1",
		Headers: map[string]string{"origin": "https://shop.example"}}
}

func countStmts(h *mailHost, word string) int {
	n := 0
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, word) {
			n++
		}
	}
	return n
}

func TestReviewNewCrossSiteIs403(t *testing.T) {
	h := reviewHost(t)
	req := reviewPost(goodReview())
	req.Headers = map[string]string{"origin": "https://evil.example"}
	if r := serveReviewNew(req); r.Status != 403 {
		t.Errorf("status %d", r.Status)
	}
	req.Headers = nil
	if r := serveReviewNew(req); r.Status != 403 {
		t.Errorf("no origin: status %d", r.Status)
	}
	if countStmts(h, "INSERT INTO lst_reviews") != 0 || len(h.sent) != 0 {
		t.Error("a cross-site post stored or sent something")
	}
}

func TestReviewNewValidationErrorsAre400(t *testing.T) {
	cases := map[string]func(v url.Values){
		"stars":   func(v url.Values) { v.Set("stars", "0") },
		"short":   func(v url.Values) { v.Set("text", "Too short.") },
		"long":    func(v url.Values) { v.Set("text", strings.Repeat("x", 2001)) },
		"declare": func(v url.Values) { v.Del("declare") },
		"link":    func(v url.Values) { v.Set("text", strings.Repeat("See www.example.com now. ", 4)) },
		"month":   func(v url.Values) { v.Set("month", "1999-01") },
		"name":    func(v url.Values) { v.Set("name", "") },
		"email":   func(v url.Values) { v.Set("email", "nope") },
	}
	for name, set := range cases {
		h := reviewHost(t)
		v := goodReview()
		set(v)
		r := serveReviewNew(reviewPost(v))
		if r.Status != 400 {
			t.Errorf("%s: status %d", name, r.Status)
		}
		if countStmts(h, "INSERT INTO lst_reviews") != 0 || len(h.sent) != 0 {
			t.Errorf("%s: stored or sent something", name)
		}
	}
}

func TestReviewNewBadEntryIs404(t *testing.T) {
	h := reviewHost(t)
	v := goodReview()
	v.Set("e", "bad id!")
	if r := serveReviewNew(reviewPost(v)); r.Status != 404 {
		t.Errorf("bad id: status %d", r.Status)
	}
	if len(h.sent) != 0 {
		t.Error("mail sent")
	}
}

func TestReviewNewCapSpentIs429AndSendsNothing(t *testing.T) {
	h := reviewHost(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if a, _ := args.(map[string]any); fn == sdk.FnDBExec && strings.Contains(a["sql"].(string), "lst_review_limits") {
			return jsonInto(`{"rows_affected":0}`, out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	r := serveReviewNew(reviewPost(goodReview()))
	if r.Status != 429 || !strings.Contains(r.Body, "Too many reviews today. Try again tomorrow.") {
		t.Errorf("status %d body %q", r.Status, r.Body)
	}
	if countStmts(h, "INSERT INTO lst_reviews") != 0 || len(h.sent) != 0 {
		t.Error("a spent cap stored or sent something")
	}
}

func TestReviewNewSendsOneMailWithBothLinksAndNoText(t *testing.T) {
	h := reviewHost(t)
	v := goodReview()
	r := serveReviewNew(reviewPost(v))
	if r.Status != 200 || !strings.Contains(r.Body, "Check your email to confirm your review of Cedar Hall. The link works for 24 hours.") {
		t.Fatalf("status %d body %q", r.Status, r.Body)
	}
	if strings.Contains(r.Body, "example.com") || strings.Contains(r.Body, "@") {
		t.Error("the page shows the address")
	}
	if !strings.Contains(r.Body, `href="/places/cedar-hall"`) {
		t.Errorf("no link back to the entry: %q", r.Body)
	}
	if len(h.sent) != 1 || h.sent[0].To != "sam@example.com" {
		t.Fatalf("mail = %+v", h.sent)
	}
	m := h.sent[0]
	if m.Subject != "Confirm your review of Cedar Hall" {
		t.Errorf("subject %q", m.Subject)
	}
	ct := reviewConfirmLink.FindStringSubmatch(m.Text)
	mt := reviewManageLink.FindStringSubmatch(m.Text)
	if ct == nil || mt == nil {
		t.Fatalf("links missing: %q", m.Text)
	}
	if strings.Contains(m.Text+m.HTML, v.Get("text")) || strings.Contains(m.Text+m.HTML, "Lovely visit") {
		t.Error("the mail holds the review text")
	}
	key, _ := hmacSecret()
	var ins *call
	for i, c := range h.dbCalls() {
		if strings.Contains(c.sql, "INSERT INTO lst_reviews") {
			ins = &h.dbCalls()[i]
		}
	}
	if ins == nil {
		t.Fatal("no insert")
	}
	if !strings.Contains(ins.sql, "now() + make_interval") || !strings.Contains(ins.sql, "ON CONFLICT (entity_id, lower(email)) WHERE status <> 'removed' DO UPDATE SET") {
		t.Errorf("insert: %s", ins.sql)
	}
	assertGuardWords(t, ins.sql)
	var hashes int
	for _, a := range ins.args {
		switch a {
		case keyedHash(key, "review-confirm", ct[1]), keyedHash(key, "review-manage", mt[1]):
			hashes++
		case ct[1], mt[1]:
			t.Error("a raw token is stored")
		}
	}
	if hashes != 2 {
		t.Errorf("hashes stored = %d, want 2", hashes)
	}
}

func TestReviewNewMailFailureFreesTheAddress(t *testing.T) {
	h := reviewHost(t)
	h.sendErr = func(int) error { return &sdk.HostError{Code: sdk.ErrUnavailable} }
	r := serveReviewNew(reviewPost(goodReview()))
	if r.Status != 503 {
		t.Errorf("status %d", r.Status)
	}
	if countStmts(h, "DELETE FROM lst_reviews") != 1 {
		t.Error("the unconfirmed row stays after a mail failure")
	}
	for _, l := range h.logs {
		if strings.Contains(l, "example.com") || strings.Contains(l, "Sam") {
			t.Errorf("log %q holds visitor data", l)
		}
	}
}
