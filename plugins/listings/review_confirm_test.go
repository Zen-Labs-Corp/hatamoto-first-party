package main

import (
	"html"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const testConfirmTok = "abababababababababababababababababababababababababababababababab"

var goInPage = regexp.MustCompile(`href="[^"?]*\?go=([^"]+)"`)

func confirmReq(tok string, q url.Values) sdk.HTTPRequest {
	r := sdk.HTTPRequest{Method: "GET", Pattern: "/r/confirm/{token}", PathValues: map[string]string{"token": tok}, Query: map[string][]string{}}
	for k, v := range q {
		r.Query[k] = v
	}
	return r
}

func updates(h *mailHost) int { return countStmts(h, "UPDATE lst_reviews") }

func TestReviewConfirmFirstGetNeverWrites(t *testing.T) {
	h := reviewHost(t)
	h.answer = func(c call) (string, error) { return `{"id":7,"entry":"Cedar Hall","path":"/places/cedar-hall"}`, nil }
	r := serveReviewConfirm(confirmReq(testConfirmTok, nil))
	if r.Status != 200 || !strings.Contains(r.Body, "Confirm your review of Cedar Hall") {
		t.Fatalf("status %d body %q", r.Status, r.Body)
	}
	if updates(h) != 0 || countStmts(h, "DELETE") != 0 || countStmts(h, "INSERT") != 0 {
		t.Error("the first GET changed a row")
	}
	if strings.Contains(r.Body, "<form") {
		t.Error("the page holds a form")
	}
	m := goInPage.FindStringSubmatch(r.Body)
	if m == nil {
		t.Fatalf("no go link: %q", r.Body)
	}
	g, _ := url.QueryUnescape(html.UnescapeString(m[1]))
	key, _ := hmacSecret()
	v, ok := readView(key, g)
	if !ok || v.K != "rconfirm" || v.L != "7" {
		t.Errorf("go view = %+v, %v", v, ok)
	}
	if v.X-now().Unix() > 15*60 {
		t.Errorf("go lives %ds", v.X-now().Unix())
	}
}

func TestReviewConfirmBadGoWritesNothing(t *testing.T) {
	h := reviewHost(t)
	key, _ := hmacSecret()
	good := signView(key, view{K: "rconfirm", L: "7", X: now().Add(60e9).Unix()})
	for name, g := range map[string]string{
		"junk":    "junk",
		"flipped": good[:len(good)-1] + flip(good[len(good)-1]),
		"expired": signView(key, view{K: "rconfirm", L: "7", X: now().Unix() - 1}),
		"kind":    signView(key, view{K: "rdelete", L: "7", X: now().Add(60e9).Unix()}),
		"no id":   signView(key, view{K: "rconfirm", L: "x", X: now().Add(60e9).Unix()}),
	} {
		r := serveReviewConfirm(confirmReq(testConfirmTok, url.Values{"go": {g}}))
		if r.Status != 410 {
			t.Errorf("%s: status %d", name, r.Status)
		}
	}
	if updates(h) != 0 {
		t.Error("a bad go wrote")
	}
}

func TestReviewConfirmBadTokenIs410(t *testing.T) {
	h := reviewHost(t)
	if r := serveReviewConfirm(confirmReq("nope", nil)); r.Status != 410 {
		t.Errorf("status %d", r.Status)
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a malformed token reached the database")
	}
}

func TestReviewConfirmValidGoRunsOneStatementWithTheHoldSetting(t *testing.T) {
	h := reviewHost(t)
	h.settings = `{"review_hold":"all","owner_email":"owner@example.com"}`
	h.answer = func(c call) (string, error) {
		return `{"id":7,"entity_id":"e1","status":"held","name":"Sam","entry":"Cedar Hall","path":"/places/cedar-hall"}`, nil
	}
	key, _ := hmacSecret()
	g := signView(key, view{K: "rconfirm", L: "7", X: now().Add(60e9).Unix()})
	r := serveReviewConfirm(confirmReq(testConfirmTok, url.Values{"go": {g}}))
	if r.Status != 200 || !strings.Contains(r.Body, "Thanks, Sam. Your review gets a quick check by a person before it appears.") {
		t.Fatalf("status %d body %q", r.Status, r.Body)
	}
	if updates(h) != 1 {
		t.Fatalf("update statements = %d", updates(h))
	}
	c := h.dbCalls()[0]
	assertGuardWords(t, c.sql)
	if strings.Contains(c.sql, ";") {
		t.Error("more than one statement")
	}
	if c.args[0] != keyedHash(key, "review-confirm", testConfirmTok) || c.args[1] != "all" {
		t.Errorf("args %v", c.args)
	}
	if len(h.sent) != 1 || h.sent[0].To != "owner@example.com" || !strings.Contains(h.sent[0].Text, "waits for your check") {
		t.Fatalf("owner mail %+v", h.sent)
	}
	if strings.Contains(h.sent[0].Text, "Sam") || strings.Contains(h.sent[0].Text, "@example.com\n") {
		t.Error("the owner mail names the reviewer")
	}
}

func TestReviewConfirmPublishedSyncsRatingAndSendsNoOwnerMail(t *testing.T) {
	h := reviewHost(t)
	h.settings = `{"owner_email":"owner@example.com"}`
	h.answer = func(c call) (string, error) {
		return `{"id":7,"entity_id":"e1","status":"published","name":"Sam","entry":"Cedar Hall","path":"/places/cedar-hall"}`, nil
	}
	key, _ := hmacSecret()
	g := signView(key, view{K: "rconfirm", L: "7", X: now().Add(60e9).Unix()})
	r := serveReviewConfirm(confirmReq(testConfirmTok, url.Values{"go": {g}}))
	if r.Status != 200 || !strings.Contains(r.Body, "Thanks, Sam. Your review is live. You can edit or delete it from the link in that email.") {
		t.Fatalf("status %d body %q", r.Status, r.Body)
	}
	if countStmts(h, "UPDATE lst_entries") != 1 || len(h.sent) != 0 {
		t.Errorf("rating syncs %d, mails %d", countStmts(h, "UPDATE lst_entries"), len(h.sent))
	}
}
