package main

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	tokA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	tokB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	tokC = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
)

// seedAlerts makes two alerts of one mailbox (ids 1 and 2) and one of another (3).
func seedAlerts(t *testing.T, e *pgEnvT) {
	t.Helper()
	for i, row := range []struct{ tok, hash string }{{tokA, "h1"}, {tokB, "h1"}, {tokC, "h2"}} {
		seed(t, e, `INSERT INTO lst_alerts (id, email, email_hash, filters, frequency, token) VALUES ($1, 'a@example.com', $2, '{}', 'daily', $3)`, i+1, row.hash, row.tok)
	}
	seed(t, e, `INSERT INTO lst_alert_sends (alert_id, entity_id) VALUES (1, 'e1'), (3, 'e1')`)
}

func postReq(pattern string, v url.Values) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Path: pattern, Pattern: pattern, Body: v.Encode()}
}

func getReq(pattern, tok string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "GET", Path: pattern, Pattern: pattern, PathValues: map[string]string{"token": tok}}
}

// viewFor follows the manage link of a mail token and returns the view token.
func viewFor(t *testing.T, tok string) string {
	t.Helper()
	r, ok := serveAlerts(getReq("/alerts/manage/{token}", tok))
	if !ok {
		t.Fatal("route not served")
	}
	loc := location(t, r)
	view, found := strings.CutPrefix(loc, "/alerts?t=")
	if !found || !tokenRe.MatchString(view) {
		t.Fatalf("location %q", loc)
	}
	return view
}

func TestPGAlertLinksMintViewTokenWithoutChangingAlert(t *testing.T) {
	e := openPG(t)
	seedAlerts(t, e)
	for pat, prefix := range map[string]string{"/alerts/manage/{token}": "/alerts?t=", "/alerts/unsubscribe/{token}": "/alerts?t=stop-"} {
		r, _ := serveAlerts(getReq(pat, tokA))
		loc, found := strings.CutPrefix(location(t, r), prefix)
		if !found || !tokenRe.MatchString(loc) {
			t.Errorf("%s: location %q", pat, location(t, r))
		}
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE id = 1 AND status = 'pending' AND confirmed_at IS NULL AND view_token_hash IS NOT NULL AND view_expires_at > now()`); n != 1 {
		t.Error("alert 1 must be unchanged except for the view token")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts`); n != 3 {
		t.Error("a GET deleted a row")
	}
	// The view token is stored hashed.
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE view_token_hash !~ '^[0-9a-f]{64}$'`); n != 0 {
		t.Error("view token hash shape")
	}
}

func TestPGAlertConfirmLinkShowsPageAndPostConfirms(t *testing.T) {
	e := openPG(t)
	seedAlerts(t, e)
	r, _ := serveAlerts(getReq("/alerts/confirm/{token}", tokA))
	view, found := strings.CutPrefix(location(t, r), "/alerts?t="+confirmPrefix)
	if !found || !tokenRe.MatchString(view) {
		t.Fatalf("location %q", location(t, r))
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE id = 1 AND status = 'pending' AND confirmed_at IS NULL AND view_token_hash IS NOT NULL`); n != 1 {
		t.Error("a GET must leave alert 1 pending")
	}
	post := postReq("/alerts/confirm", url.Values{"t": {view}, "id": {"1"}, "next": {"confirmed"}})
	r, _ = serveAlerts(post)
	if loc := location(t, r); loc != "/alerts?t=confirmed" {
		t.Errorf("location %q", loc)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE id = 1 AND status = 'active' AND confirmed_at IS NOT NULL`); n != 1 {
		t.Error("alert 1 not active")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE status = 'active'`); n != 1 {
		t.Error("another alert was confirmed")
	}
	if r, _ := serveAlerts(getReq("/alerts/confirm/{token}", strings.Repeat("0", 64))); r.Status != 303 {
		t.Errorf("unknown token: %d", r.Status)
	}
	if r, _ := serveAlerts(getReq("/alerts/confirm/{token}", tokA)); r.Status != 303 {
		t.Errorf("active alert behind a confirm link: %d", r.Status)
	}
}

func TestPGOneClickUnsubscribeDeletesRowAndSends(t *testing.T) {
	e := openPG(t)
	seedAlerts(t, e)
	req := getReq("/alerts/unsubscribe/{token}", tokA)
	req.Method, req.Body = "POST", "List-Unsubscribe=One-Click"
	if r, _ := serveAlerts(req); r.Status != 200 {
		t.Fatalf("status %d", r.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE id = 1`) + count(t, e, `SELECT count(*) FROM lst_alert_sends WHERE alert_id = 1`); n != 0 {
		t.Error("alert 1 or its sends remain")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts`); n != 2 {
		t.Errorf("other rows changed: %d", n)
	}
	if r, _ := serveAlerts(req); r.Status != 404 {
		t.Errorf("second POST: %d", r.Status)
	}
}

func TestPGAlertRoutesHandleBadTokens(t *testing.T) {
	e := openPG(t)
	seedAlerts(t, e)
	tampered := strings.Repeat("0", 64)
	for _, pat := range []string{"/alerts/confirm/{token}", "/alerts/manage/{token}", "/alerts/unsubscribe/{token}"} {
		for _, tok := range []string{tampered, "short", strings.ToUpper(tokA)} {
			if r, _ := serveAlerts(getReq(pat, tok)); r.Status != 303 || r.Headers["Location"] != "/alerts?t=expired#lst-alerts-message" {
				t.Errorf("GET %s %q: %d %v", pat, tok, r.Status, r.Headers)
			}
		}
	}
	for _, pat := range []string{"/alerts/confirm", "/alerts/update", "/alerts/unsubscribe"} {
		for _, tok := range []string{tampered, "short", ""} {
			r, _ := serveAlerts(postReq(pat, url.Values{"t": {tok}, "frequency": {"daily"}}))
			if r.Status != 404 {
				t.Errorf("POST %s %q: %d", pat, tok, r.Status)
			}
		}
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts`); n != 3 {
		t.Error("a bad token changed rows")
	}
}

func TestPGExpiredViewTokenIs404(t *testing.T) {
	e := openPG(t)
	seedAlerts(t, e)
	view := viewFor(t, tokA)
	seed(t, e, `UPDATE lst_alerts SET view_expires_at = now() - interval '1 minute'`)
	r, _ := serveAlerts(postReq("/alerts/confirm", url.Values{"t": {view}}))
	if r.Status != 404 {
		t.Errorf("status %d", r.Status)
	}
}

func TestPGConfirmActivates(t *testing.T) {
	e := openPG(t)
	seedAlerts(t, e)
	view := viewFor(t, tokA)
	r, _ := serveAlerts(postReq("/alerts/confirm", url.Values{"t": {view}}))
	if loc := location(t, r); loc != "/alerts?t="+view {
		t.Errorf("location %q", loc)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE id = 1 AND status = 'active' AND confirmed_at IS NOT NULL AND checked_at IS NOT NULL`); n != 1 {
		t.Error("alert 1 not active")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE status = 'active'`); n != 1 {
		t.Error("another alert changed")
	}
	// A sibling of the same mailbox can be confirmed by id; another mailbox cannot.
	if r, _ := serveAlerts(postReq("/alerts/confirm", url.Values{"t": {view}, "id": {"2"}})); r.Status != 303 {
		t.Errorf("sibling: %d", r.Status)
	}
	if r, _ := serveAlerts(postReq("/alerts/confirm", url.Values{"t": {view}, "id": {"3"}})); r.Status != 404 {
		t.Errorf("other mailbox: %d", r.Status)
	}
}

func TestPGUpdateFrequency(t *testing.T) {
	e := openPG(t)
	seedAlerts(t, e)
	view := viewFor(t, tokA)
	if r, _ := serveAlerts(postReq("/alerts/update", url.Values{"t": {view}, "frequency": {"weekly"}})); r.Status != 303 {
		t.Fatalf("status %d", r.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE id = 1 AND frequency = 'weekly'`); n != 1 {
		t.Error("frequency not changed")
	}
	if r, _ := serveAlerts(postReq("/alerts/update", url.Values{"t": {view}, "frequency": {"hourly"}})); r.Status != 400 {
		t.Errorf("bad frequency: %d", r.Status)
	}
	if r, _ := serveAlerts(postReq("/alerts/update", url.Values{"t": {view}, "frequency": {"daily"}, "id": {"3"}})); r.Status != 404 {
		t.Errorf("other mailbox: %d", r.Status)
	}
}

func TestPGUnsubscribeDeletesRowAndSends(t *testing.T) {
	e := openPG(t)
	seedAlerts(t, e)
	view := viewFor(t, tokA)
	r, _ := serveAlerts(postReq("/alerts/unsubscribe", url.Values{"t": {view}}))
	if loc := location(t, r); loc != "/alerts?t=gone" {
		t.Errorf("location %q", loc)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE id = 1`); n != 0 {
		t.Error("alert 1 still there")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alert_sends WHERE alert_id = 1`); n != 0 {
		t.Error("sends of alert 1 still there")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts`) + count(t, e, `SELECT count(*) FROM lst_alert_sends`); n != 3 {
		t.Errorf("other rows changed: %d", n)
	}
}

func TestPGUnsubscribeAllDeletesTheMailbox(t *testing.T) {
	e := openPG(t)
	seedAlerts(t, e)
	view := viewFor(t, tokB)
	r, _ := serveAlerts(postReq("/alerts/unsubscribe", url.Values{"t": {view}, "all": {"1"}}))
	if loc := location(t, r); loc != "/alerts?t=gone" {
		t.Errorf("location %q", loc)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE email_hash = 'h1'`); n != 0 {
		t.Error("mailbox alerts remain")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE email_hash = 'h2'`); n != 1 {
		t.Error("another mailbox was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alert_sends`); n != 1 {
		t.Errorf("sends = %d, want 1", n)
	}
}

func TestAlertRoutesArePublicInServe(t *testing.T) {
	newFakeHost(t)
	r, err := serve(getReq("/alerts/confirm/{token}", "zz"))
	if err != nil || r.Status != 303 {
		t.Errorf("%v %d", err, r.Status)
	}
	if r, _ := serve(postReq("/alerts/update", url.Values{})); r.Status != 404 {
		t.Errorf("missing t: %d", r.Status)
	}
	if _, ok := serveAlerts(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/alerts"}); ok {
		t.Error("admin route taken by the public dispatcher")
	}
}

// The one-click POST and the GET links route without a database: the GET
// unsubscribe link never reaches a DELETE, and the confirm link only ever
// updates pending alerts (a scanner must not renew an active one).
func TestAlertLinkRoutesStatements(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "null", nil }
	for _, c := range []struct{ method, pat, verb string }{
		{"GET", "/alerts/manage/{token}", "UPDATE"}, {"GET", "/alerts/unsubscribe/{token}", "UPDATE"},
		{"GET", "/alerts/confirm/{token}", "UPDATE"}, {"POST", "/alerts/unsubscribe/{token}", "DELETE"},
	} {
		h.calls = nil
		req := getReq(c.pat, tokA)
		req.Method = c.method
		if _, ok := serveAlerts(req); !ok {
			t.Fatalf("%s %s not routed", c.method, c.pat)
		}
		for _, q := range h.dbCalls() {
			if c.pat == "/alerts/confirm/{token}" && !strings.Contains(q.sql, "status = 'pending'") {
				t.Errorf("confirm link statement not limited to pending: %q", q.sql)
			}
			if strings.HasPrefix(q.sql, "DELETE") != (c.verb == "DELETE") {
				t.Errorf("%s %s ran %.20q", c.method, c.pat, q.sql)
			}
		}
	}
}
