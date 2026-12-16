package main

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// pgSigninHost is a real-database host that knows the site address, records
// mail and every log line.
func pgSigninHost(t *testing.T) (*pgEnvT, *alertMail, *[]string, []byte) {
	e := openPG(t)
	// The database clock decides expiry, so the view tokens must use the real one.
	orig := now
	now = time.Now
	t.Cleanup(func() { now = orig })
	e.entities = func(fn string, args map[string]any) (any, error) {
		return map[string]any{"id": "p1", "url": "https://shop.example/account"}, nil
	}
	var logs []string
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnLog {
			a, _ := args.(map[string]any)
			logs = append(logs, a["message"].(string))
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	mm := recordMail(t)
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	return e, mm, &logs, key
}

func pgSignin(t *testing.T, key []byte, email string) {
	t.Helper()
	r := serveSignin(contributorFormReq("/c/signin", url.Values{"email": {email}, "b": {signedBack(t, key)}}, nil))
	if _, v := viewOf(t, key, location(t, r)); v.M != "sent" {
		t.Fatalf("sign-in answered %+v", v)
	}
}

func pgLinkGet(tok string) sdk.HTTPResponse {
	return serveLinkCheck(sdk.HTTPRequest{Method: "GET", Pattern: "/c/link/{token}", PathValues: map[string]string{"token": tok}})
}

func TestPGSigninLinkWorksOnceAndGetChangesNothing(t *testing.T) {
	e, mm, logs, key := pgSigninHost(t)
	pgSignin(t, key, "Jo@Example.com")
	tok := linkInMail.FindStringSubmatch(mm.sent[0].Text)[1]
	if n := count(t, e, `SELECT count(*) FROM lst_signin_tokens WHERE token_hash = $1 AND used_at IS NULL AND email = 'Jo@Example.com'`, tokenHash(tok)); n != 1 {
		t.Fatalf("token rows = %d", n)
	}
	// GET: a view token for the hash, and no row changes (mail scanners).
	for range 2 {
		path, v := viewOf(t, key, location(t, pgLinkGet(tok)))
		if path != "/account" || v.K != "link" || v.L != tokenHash(tok) {
			t.Fatalf("GET answered %q %+v", path, v)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM lst_signin_tokens WHERE used_at IS NOT NULL`); n != 0 {
		t.Error("GET consumed the token")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_contributors`) + count(t, e, `SELECT count(*) FROM lst_sessions`); n != 0 {
		t.Error("GET created an account or a session")
	}
	_, v := viewOf(t, key, location(t, pgLinkGet(tok)))
	link := signView(key, v)
	r := serveLinkConsume(contributorFormReq("/c/link", url.Values{"t": {link}}, nil))
	path, msg := viewOf(t, key, location(t, r))
	if path != "/account" || msg.M != "signed_in" {
		t.Fatalf("POST answered %q %+v", path, msg)
	}
	if len(r.SetCookies) != 1 || r.SetCookies[0].Name != "sid" || r.SetCookies[0].MaxAge != 30*86400 || !tokenRe.MatchString(r.SetCookies[0].Value) {
		t.Fatalf("cookies %+v", r.SetCookies)
	}
	if strings.Contains(r.Headers["Location"], "example.com") {
		t.Error("the redirect echoes the address")
	}
	sid := r.SetCookies[0].Value
	if n := count(t, e, `SELECT count(*) FROM lst_sessions WHERE sid_hash = $1`, tokenHash(sid)); n != 1 {
		t.Errorf("session rows = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_sessions WHERE sid_hash = $1`, sid); n != 0 {
		t.Error("the raw session id is stored")
	}
	if c := sessionOf(map[string]string{"sid": sid}); c == nil || c.Email != "Jo@Example.com" {
		t.Errorf("session contributor %+v", c)
	}
	// Second use, and the old GET link, are the same 404 as an unknown token.
	if r := serveLinkConsume(contributorFormReq("/c/link", url.Values{"t": {link}}, nil)); r.Status != 404 {
		t.Errorf("second use: status %d", r.Status)
	}
	if r := pgLinkGet(tok); r.Status != 404 {
		t.Errorf("GET after use: status %d", r.Status)
	}
	if r := pgLinkGet(strings.Repeat("0", 64)); r.Status != 404 {
		t.Errorf("unknown: status %d", r.Status)
	}
	// The same address signs in again as the same contributor.
	pgSignin(t, key, "jo@example.com")
	tok2 := linkInMail.FindStringSubmatch(mm.sent[1].Text)[1]
	_, v2 := viewOf(t, key, location(t, pgLinkGet(tok2)))
	serveLinkConsume(contributorFormReq("/c/link", url.Values{"t": {signView(key, v2)}}, nil))
	if n := count(t, e, `SELECT count(*) FROM lst_contributors`); n != 1 {
		t.Errorf("contributors = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_sessions`); n != 2 {
		t.Errorf("sessions = %d, want 2", n)
	}
	for _, l := range *logs {
		if strings.Contains(l, tok) || strings.Contains(l, sid) || strings.Contains(l, "xample.com") {
			t.Errorf("log holds a secret: %q", l)
		}
	}
}

func TestPGSigninLinkExpires(t *testing.T) {
	e, mm, _, key := pgSigninHost(t)
	pgSignin(t, key, "jo@example.com")
	tok := linkInMail.FindStringSubmatch(mm.sent[0].Text)[1]
	if n := count(t, e, `SELECT count(*) FROM lst_signin_tokens WHERE expires_at > now() + interval '14 minutes' AND expires_at < now() + interval '16 minutes'`); n != 1 {
		t.Fatalf("expiry is not 15 minutes: %d", n)
	}
	_, v := viewOf(t, key, location(t, pgLinkGet(tok)))
	if x := v.X - now().Unix(); x > 15*60 || x < 14*60 {
		t.Errorf("view token lives %d s", x)
	}
	if err := dbExec(`UPDATE lst_signin_tokens SET expires_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if r := pgLinkGet(tok); r.Status != 404 {
		t.Errorf("GET after expiry: status %d", r.Status)
	}
	if r := serveLinkConsume(contributorFormReq("/c/link", url.Values{"t": {signView(key, v)}}, nil)); r.Status != 404 {
		t.Errorf("POST after expiry: status %d", r.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_contributors`); n != 0 {
		t.Error("an expired link made an account")
	}
}

// pgSessionFor starts a session of the contributor and returns its raw id.
func pgSessionFor(t *testing.T, e *pgEnvT, id int64) string {
	t.Helper()
	sid, err := startSession(id, 30)
	if err != nil {
		t.Fatal(err)
	}
	return sid
}

func sessionForm(t *testing.T, key []byte, sid string, extra url.Values) url.Values {
	t.Helper()
	v := url.Values{"b": {signedBack(t, key)}, "c": {csrfFor(key, tokenHash(sid))}}
	for k, e := range extra {
		v[k] = e
	}
	return v
}

func TestPGSignoutAndSignoutAll(t *testing.T) {
	e, _, _, key := pgSigninHost(t)
	a := pgContributor(t, e, "a@example.com")
	other := pgContributor(t, e, "b@example.com")
	a1, a2, b1 := pgSessionFor(t, e, a), pgSessionFor(t, e, a), pgSessionFor(t, e, other)

	r := serveContributors2(t, "/c/signout", sessionForm(t, key, a1, nil), map[string]string{"sid": a1})
	if _, v := viewOf(t, key, location(t, r)); v.M != "signed_out" {
		t.Errorf("view %+v", v)
	}
	if len(r.SetCookies) != 1 || r.SetCookies[0].Name != "sid" || r.SetCookies[0].Value != "" {
		t.Errorf("cookie not cleared: %+v", r.SetCookies)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_sessions WHERE contributor_id = $1`, a); n != 1 {
		t.Errorf("after signout a has %d sessions, want 1", n)
	}
	// A signed-out cookie is a visitor without a session.
	r = serveContributors2(t, "/c/signout-all", sessionForm(t, key, a1, nil), map[string]string{"sid": a1})
	if _, v := viewOf(t, key, location(t, r)); v.M != "signed_out" || len(r.SetCookies) != 0 {
		t.Errorf("dead session: %+v %+v", v, r.SetCookies)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_sessions WHERE contributor_id = $1`, a); n != 1 {
		t.Errorf("a dead session removed another: %d", n)
	}
	a3 := pgSessionFor(t, e, a)
	r = serveContributors2(t, "/c/signout-all", sessionForm(t, key, a2, nil), map[string]string{"sid": a2})
	if len(r.SetCookies) != 1 || r.SetCookies[0].Value != "" {
		t.Errorf("cookie not cleared: %+v", r.SetCookies)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_sessions WHERE contributor_id = $1`, a); n != 0 {
		t.Errorf("a has %d sessions after sign out everywhere", n)
	}
	if sessionOf(map[string]string{"sid": a3}) != nil {
		t.Error("another session of a still works")
	}
	if sessionOf(map[string]string{"sid": b1}) == nil {
		t.Error("sign out everywhere ended the session of someone else")
	}
}

func TestPGDeleteMeCascadesAndClearsClaimed(t *testing.T) {
	e, _, _, key := pgSigninHost(t)
	for _, id := range []string{"p1", "p2"} {
		seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, claimed) VALUES ($1, 'listing', true)`, id)
	}
	a := pgContributor(t, e, "a@example.com")
	b := pgContributor(t, e, "b@example.com")
	// p1: held by a alone. p2: held by a and b.
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES
('p1', $1, 'manual', 'approved', 1), ('p2', $1, 'manual', 'approved', 1), ('p2', $2, 'manual', 'approved', 2)`, a, b)
	seed(t, e, `INSERT INTO lst_claim_notes (claim_id, note) SELECT id, 'note' FROM lst_claims WHERE contributor_id = $1`, a)
	sid := pgSessionFor(t, e, a)

	// Without confirm nothing happens.
	if r := serveContributors2(t, "/c/delete-me", sessionForm(t, key, sid, nil), map[string]string{"sid": sid}); r.Status != 400 {
		t.Fatalf("no confirm: status %d", r.Status)
	}
	r := serveContributors2(t, "/c/delete-me", sessionForm(t, key, sid, url.Values{"confirm": {"1"}}), map[string]string{"sid": sid})
	if _, v := viewOf(t, key, location(t, r)); v.M != "deleted" || len(r.SetCookies) != 1 || r.SetCookies[0].Value != "" {
		t.Errorf("answer %+v %+v", v, r.SetCookies)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_contributors WHERE id = $1`, a); n != 0 {
		t.Error("contributor not deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_sessions WHERE contributor_id = $1`, a) + count(t, e, `SELECT count(*) FROM lst_claim_notes`); n != 0 {
		t.Errorf("sessions and notes left: %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims`); n != 1 {
		t.Errorf("claims = %d, want only b's", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'p1' AND NOT claimed`); n != 1 {
		t.Error("p1 is still claimed")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'p2' AND claimed`); n != 1 {
		t.Error("p2 lost its claimed mark though b still holds it")
	}
}

// A sign-in link asked for by someone else must not sign a visitor in when the
// form is posted from another site (login CSRF).
func TestPGLinkConsumeRefusesACrossSitePost(t *testing.T) {
	e, mm, _, key := pgSigninHost(t)
	pgSignin(t, key, "jo@example.com")
	tok := linkInMail.FindStringSubmatch(mm.sent[0].Text)[1]
	_, v := viewOf(t, key, location(t, pgLinkGet(tok)))
	form := url.Values{"t": {signView(key, v)}}
	for name, h := range map[string]map[string]string{
		"other origin":     {"origin": "https://evil.example"},
		"other referer":    {"referer": "https://evil.example/x"},
		"null origin":      {"origin": "null"},
		"no origin header": nil,
	} {
		req := contributorFormReq("/c/link", form, nil)
		req.Headers = h
		if r := serveLinkConsume(req); r.Status != 403 || len(r.SetCookies) != 0 {
			t.Errorf("%s: status %d, cookies %v", name, r.Status, r.SetCookies)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM lst_signin_tokens WHERE used_at IS NOT NULL`) + count(t, e, `SELECT count(*) FROM lst_sessions`); n != 0 {
		t.Fatal("a refused post spent the link or made a session")
	}
	req := contributorFormReq("/c/link", form, nil)
	req.Headers = map[string]string{"referer": "https://shop.example/account?t=x"}
	if r := serveLinkConsume(req); r.Status != 303 || len(r.SetCookies) != 1 {
		t.Errorf("same-site referer: status %d", r.Status)
	}
}

func TestPGDeleteMeKeepsExpiryAndPendingJobQueues(t *testing.T) {
	e, _, _, key := pgSigninHost(t)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status, claimed) VALUES ('x1', 'listing', 'open', true)`)
	seed(t, e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ('x1', '2020-01-01', 1, 30, 'open')`)
	a := pgContributor(t, e, "a@example.com")
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ('x1', $1, 'submission', 'approved', 1)`, a)
	seed(t, e, `INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, state) VALUES ($1, 'create', 'listing', 'n', 'draft')`, a)
	sid := pgSessionFor(t, e, a)
	r := serveContributors2(t, "/c/delete-me", sessionForm(t, key, sid, url.Values{"confirm": {"1"}}), map[string]string{"sid": sid})
	if _, v := viewOf(t, key, location(t, r)); v.M != "deleted" {
		t.Fatalf("answer %+v", v)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims`) + count(t, e, `SELECT count(*) FROM lst_pending`); n != 0 {
		t.Errorf("claims and posts left: %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entry_expiry WHERE entity_id = 'x1'`); n != 1 {
		t.Error("expiry row removed")
	}
	e.entities = func(fn string, args map[string]any) (any, error) {
		return map[string]any{"id": "x1", "schema_slug": "listing", "name": "X", "attributes": map[string]any{"status": "open"}}, nil
	}
	if err := onPending(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE action = 'expire' AND entity_id = 'x1'`); n != 1 {
		t.Errorf("expiry queued = %d, want 1", n)
	}
}
