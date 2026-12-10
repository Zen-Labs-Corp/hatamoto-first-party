package main

import (
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// unsubKey is the key the fake host answers for the signing key.
func unsubKey() []byte {
	k, _ := hex.DecodeString(strings.Repeat("ab", 32))
	return k
}

const unsubCode = "0123456789abcdef0123456789abcdef"

// unsubFixture answers the unsubscribe statements and records every statement
// that changes something.
func unsubFixture(t *testing.T) (*nlHost, func() []string) {
	t.Helper()
	h := useNLHost(t)
	useClock(t, clock0)
	seen := interceptDB(t,
		sqlRule{"INSERT INTO newsletter_meta", okCell("")},
		sqlRule{"FROM newsletter_meta WHERE key", okCell(`"` + strings.Repeat("ab", 32) + `"`)},
		sqlRule{"FROM members m WHERE m.id IN", okCell(`[{"id":7,"email":"Member@Example.com"}]`)},
		sqlRule{"INSERT INTO suppressions", okCell("")},
		sqlRule{"DELETE FROM member_segments", okCell("")},
		sqlRule{"UPDATE sends SET state = 'cancelled'", okCell("")},
		sqlRule{"INSERT INTO events", okCell("")},
	)
	return h, func() []string {
		var w []string
		for _, s := range *seen {
			if !strings.HasPrefix(s.sql, "SELECT") && !strings.Contains(s.sql, "newsletter_meta") {
				w = append(w, s.sql)
			}
		}
		return w
	}
}

func unsubReq(method, tok string, extra map[string]string) sdk.HTTPRequest {
	q := map[string][]string{}
	if tok != "" {
		q["t"] = []string{tok}
	}
	for k, v := range extra {
		q[k] = []string{v}
	}
	return sdk.HTTPRequest{Method: method, Path: "/unsubscribe", Pattern: "/unsubscribe", Query: q, Headers: map[string]string{}}
}

func wroteUnsub(writes []string) bool {
	for _, w := range writes {
		if strings.HasPrefix(w, "INSERT INTO suppressions") {
			return true
		}
	}
	return false
}

func TestUnsubscribeOneClick(t *testing.T) {
	key := unsubKey()
	tok := signTok(key, kindListUnsub, unsubCode)

	for name, ctype := range map[string]string{
		"urlencoded": "application/x-www-form-urlencoded",
		"multipart":  "multipart/form-data; boundary=x",
		"none":       "",
	} {
		_, writes := unsubFixture(t)
		r := unsubReq("POST", tok, nil)
		r.Headers["content-type"] = ctype
		r.Body = "List-Unsubscribe=One-Click"
		res := serveUnsubscribe(r)
		w := writes()
		if res.Status != 200 || res.Headers["Cache-Control"] != "no-store" || !wroteUnsub(w) {
			t.Fatalf("%s: %d, writes %v", name, res.Status, w)
		}
		// The suppression holds the keyed hash, the lists go, the queue stops,
		// and the member row itself is never written.
		joined := strings.Join(w, "\n")
		for _, want := range []string{"INSERT INTO suppressions", "DELETE FROM member_segments", "UPDATE sends SET state = 'cancelled'", "INSERT INTO events"} {
			if !strings.Contains(joined, want) {
				t.Errorf("%s: no %q", name, want)
			}
		}
		if strings.Contains(joined, "UPDATE members") || strings.Contains(joined, "status") && strings.Contains(joined, "members SET") {
			t.Errorf("%s: members.status was written: %s", name, joined)
		}
	}

	// Nothing logged holds the token or an address.
	h, _ := unsubFixture(t)
	serveUnsubscribe(unsubReq("POST", tok, nil))
	assertNoSecrets(t, h.logs, tok)

	// Idempotent: a second POST is 200 as well.
	_, _ = unsubFixture(t)
	if res := serveUnsubscribe(unsubReq("POST", tok, nil)); res.Status != 200 {
		t.Errorf("second post: %d", res.Status)
	}

	// Forged and other-kind tokens: 404 and no write.
	for name, bad := range map[string]string{
		"forged":      unsubCode + "." + strings.Repeat("0", 32),
		"open kind":   signTok(key, kindOpen, unsubCode),
		"click kind":  signTok(key, kindClick(1), unsubCode),
		"yes kind":    signTok(key, kindUnsubYes, unsubCode),
		"wrong key":   signTok(make([]byte, 32), kindListUnsub, unsubCode),
		"short":       "abc",
		"none":        "",
		"extra field": tok + ".x",
	} {
		_, writes := unsubFixture(t)
		for _, method := range []string{"POST", "GET"} {
			res := serveUnsubscribe(unsubReq(method, bad, nil))
			if res.Status != 404 || len(writes()) != 0 {
				t.Errorf("%s %s: %d, writes %v", name, method, res.Status, writes())
			}
		}
	}

	// An oversized body is refused before any write.
	_, writes := unsubFixture(t)
	r := unsubReq("POST", tok, nil)
	r.Body = strings.Repeat("x", maxUnsubBody+1)
	if res := serveUnsubscribe(r); res.Status != 413 || len(writes()) != 0 {
		t.Errorf("oversized: %d, %v", res.Status, writes())
	}
}

// TestUnsubscribeGetConfirms: a bare GET shows a page with a link and writes
// nothing; the link (a second token) unsubscribes; that token is useless alone.
func TestUnsubscribeGetConfirms(t *testing.T) {
	key := unsubKey()
	tok := signTok(key, kindListUnsub, unsubCode)
	_, writes := unsubFixture(t)
	res := serveUnsubscribe(unsubReq("GET", tok, nil))
	if res.Status != 200 || len(writes()) != 0 {
		t.Fatalf("GET: %d, writes %v", res.Status, writes())
	}
	if !strings.Contains(res.Headers["Content-Type"], "text/html") || strings.Contains(res.Body, "<form") || strings.Contains(res.Body, "<script") {
		t.Errorf("the page has a form or a script: %s", res.Body)
	}
	i := strings.Index(res.Body, `href="/p/members/unsubscribe?`)
	if i < 0 {
		t.Fatalf("no confirm link: %s", res.Body)
	}
	href := res.Body[i+len(`href="`):]
	href = html2text(href[:strings.Index(href, `"`)])
	u, err := url.Parse(href)
	if err != nil || u.Path != "/p/members/unsubscribe" {
		t.Fatalf("link %q: %v", href, err)
	}
	yes := u.Query().Get("yes")
	if _, ok := verifyTok(key, kindUnsubYes, yes); !ok || u.Query().Get("t") != tok {
		t.Fatalf("link tokens: %v", u.Query())
	}
	// The confirm token is not a list token: it cannot unsubscribe on a POST.
	if res := serveUnsubscribe(unsubReq("POST", yes, nil)); res.Status != 404 || len(writes()) != 0 {
		t.Errorf("yes token as list token: %d", res.Status)
	}
	// A yes token of another send does not confirm this one.
	other := signTok(key, kindUnsubYes, strings.Repeat("1", 32))
	if res := serveUnsubscribe(unsubReq("GET", tok, map[string]string{"yes": other})); res.Status != 404 || len(writes()) != 0 {
		t.Errorf("foreign yes: %d, %v", res.Status, writes())
	}
	if res := serveUnsubscribe(unsubReq("GET", tok, map[string]string{"yes": "junk"})); res.Status != 404 || len(writes()) != 0 {
		t.Errorf("junk yes: %d", res.Status)
	}
	res = serveUnsubscribe(unsubReq("GET", tok, map[string]string{"yes": yes}))
	if res.Status != http.StatusOK || !wroteUnsub(writes()) || !strings.Contains(res.Body, "unsubscribed") {
		t.Errorf("GET with yes: %d, writes %v", res.Status, writes())
	}
}

func html2text(s string) string {
	return strings.NewReplacer("&amp;", "&", "&#39;", "'", "&#34;", `"`).Replace(s)
}

// TestUnsubscribeHostFailure: a failed write answers 503, never 200.
func TestUnsubscribeHostFailure(t *testing.T) {
	h, _ := unsubFixture(t)
	tok := signTok(unsubKey(), kindListUnsub, unsubCode)
	h.hostErr[sdk.FnLog] = nil
	next := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBExec {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return next(fn, args, out)
	}
	if res := serveUnsubscribe(unsubReq("POST", tok, nil)); res.Status != 503 {
		t.Errorf("status %d", res.Status)
	}
}

// TestUnsubscribePG runs the unsubscribe on real SQL: a suppression with the
// keyed hash, the lists gone, queued sends cancelled, members.status untouched,
// and a bounce is not turned into an unsubscribe.
func TestUnsubscribePG(t *testing.T) {
	e, issueID := pgNewsletter(t, 2)
	seed(t, e, `INSERT INTO segments (kind, slug, name) VALUES ('list', 'weekly', 'Weekly'), ('label', 'vip', 'VIP')`)
	seed(t, e, `INSERT INTO member_segments (member_id, segment_id) SELECT m.id, g.id FROM members m, segments g`)
	code := "0123456789abcdef0123456789abcdef"
	seed(t, e, `UPDATE sends SET code = $1 WHERE id = (SELECT min(id) FROM sends)`, code)
	key, err := nlKey()
	if err != nil {
		t.Fatal(err)
	}
	r := unsubReq("POST", signTok(key, kindListUnsub, code), nil)
	if res := serveUnsubscribe(r); res.Status != 200 {
		t.Fatalf("status %d", res.Status)
	}
	serveUnsubscribe(r)
	if n := count(t, e, `SELECT count(*) FROM suppressions WHERE reason = 'unsubscribe'`); n != 1 {
		t.Errorf("%d suppressions", n)
	}
	if n := count(t, e, `SELECT count(*) FROM members WHERE email = 'm1@example.com' AND status = 'active'`); n != 1 {
		t.Errorf("the member is no longer active")
	}
	if n := count(t, e, `SELECT count(*) FROM member_segments ms JOIN segments g ON g.id = ms.segment_id WHERE g.kind = 'list' AND ms.member_id = (SELECT id FROM members WHERE email = 'm1@example.com')`); n != 0 {
		t.Errorf("the member still has lists")
	}
	if n := count(t, e, `SELECT count(*) FROM member_segments ms JOIN segments g ON g.id = ms.segment_id WHERE g.kind = 'label'`); n != 2 {
		t.Errorf("labels were touched")
	}
	if n := count(t, e, `SELECT count(*) FROM member_segments ms JOIN segments g ON g.id = ms.segment_id WHERE g.kind = 'list'`); n != 1 {
		t.Errorf("the other member's list was touched")
	}
	if n := count(t, e, `SELECT count(*) FROM sends WHERE state = 'cancelled' AND reason = 'unsubscribed'`); n != 1 {
		t.Errorf("queued send not cancelled")
	}
	if n := count(t, e, `SELECT count(*) FROM sends WHERE issue_id = $1 AND state = 'queued'`, issueID); n != 1 {
		t.Errorf("the other member's send was cancelled")
	}
	if n := count(t, e, `SELECT count(*) FROM events WHERE kind = 'prefs' AND ref = 'unsubscribe'`); n != 2 {
		t.Errorf("events %d", n)
	}
	// A bounce stays a bounce.
	seed(t, e, `UPDATE suppressions SET reason = 'bounce'`)
	serveUnsubscribe(r)
	if n := count(t, e, `SELECT count(*) FROM suppressions WHERE reason = 'bounce'`); n != 1 {
		t.Errorf("a bounce was rewritten")
	}
}

// TestUnsubscribePagesHaveNoInlineStyle: the confirm and done pages use the
// plugin page wrapper (a <style> block, no style attribute, a button link).
func TestUnsubscribePagesHaveNoInlineStyle(t *testing.T) {
	key := unsubKey()
	tok := signTok(key, kindListUnsub, unsubCode)
	unsubFixture(t)
	confirm := serveUnsubscribe(unsubReq("GET", tok, nil))
	if confirm.Status != 200 || !strings.Contains(confirm.Body, `class="btn"`) {
		t.Fatalf("confirm: %d %s", confirm.Status, confirm.Body)
	}
	i := strings.Index(confirm.Body, `href="/p/members/unsubscribe?`)
	if i < 0 {
		t.Fatalf("no confirm link: %s", confirm.Body)
	}
	href := confirm.Body[i+len(`href="`):]
	u, err := url.Parse(html2text(href[:strings.Index(href, `"`)]))
	if err != nil {
		t.Fatal(err)
	}
	done := serveUnsubscribe(unsubReq("GET", u.Query().Get("t"), map[string]string{"yes": u.Query().Get("yes")}))
	for name, res := range map[string]sdk.HTTPResponse{"confirm": confirm, "done": done} {
		if strings.Contains(res.Body, `style="`) || !strings.Contains(res.Body, "<main>") {
			t.Errorf("%s page: %s", name, res.Body)
		}
	}
}

// With a published /unsubscribe page the mail link lands on the site page, the
// section shows the confirm link, and the confirm hands back to the page.
func TestUnsubscribeThemedPage(t *testing.T) {
	key := unsubKey()
	tok := signTok(key, kindListUnsub, unsubCode)
	h, writes := unsubFixture(t)
	h.entities = append(h.entities, map[string]any{"id": "u1", "path": "/unsubscribe", "status": "published"})

	res := serveUnsubscribe(unsubReq("GET", tok, nil))
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/unsubscribe?t="+url.QueryEscape(tok) || len(writes()) != 0 {
		t.Fatalf("GET: %d %v writes %v", res.Status, res.Headers, writes())
	}

	out, _ := pageFilter(pageAt("/unsubscribe", map[string]string{"t": tok}, nil))
	b := blockOf(t, out, "members_unsubscribe")
	if b.Content["state"] != "confirm" || len(writes()) != 0 {
		t.Fatalf("content %v writes %v", b.Content, writes())
	}
	html := renderSection(t, "members_unsubscribe", b.Content)
	i := strings.Index(html, `href="/p/members/unsubscribe?`)
	if i < 0 || strings.Contains(html, `style="`) || strings.Contains(html, "<form") {
		t.Fatalf("section: %s", html)
	}
	href := html[i+len(`href="`):]
	u, err := url.Parse(html2text(href[:strings.Index(href, `"`)]))
	if err != nil {
		t.Fatal(err)
	}
	done := serveUnsubscribe(unsubReq("GET", u.Query().Get("t"), map[string]string{"yes": u.Query().Get("yes")}))
	if done.Status != http.StatusSeeOther || done.Headers["Location"] != "/unsubscribe?done=1" || !wroteUnsub(writes()) {
		t.Fatalf("confirm: %d %v writes %v", done.Status, done.Headers, writes())
	}
	out, _ = pageFilter(pageAt("/unsubscribe", map[string]string{"done": "1"}, nil))
	if html := renderSection(t, "members_unsubscribe", blockOf(t, out, "members_unsubscribe").Content); !strings.Contains(html, "You are unsubscribed") {
		t.Errorf("done: %s", html)
	}

	// A bad token shows the invalid state; no token leaves the page alone.
	out, _ = pageFilter(pageAt("/unsubscribe", map[string]string{"t": "junk"}, nil))
	if blockOf(t, out, "members_unsubscribe").Content["state"] != "invalid" {
		t.Error("junk token")
	}
	bare := pageAt("/unsubscribe", nil, nil)
	if out, _ = pageFilter(bare); len(out.Blocks) != len(bare.Blocks) {
		t.Errorf("bare page changed: %+v", out.Blocks)
	}
}
