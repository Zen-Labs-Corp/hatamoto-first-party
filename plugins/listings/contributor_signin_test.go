package main

import (
	"net/url"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const testSID = "abababababababababababababababababababababababababababababababab"

var linkInMail = regexp.MustCompile(`/p/listings/c/link/([0-9a-f]{64})`)

func contributorFormReq(pattern string, v url.Values, cookies map[string]string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Path: "/p/listings" + pattern, Pattern: pattern, Body: v.Encode(), Cookies: cookies, AddrKey: "a1", NetKey: "n1",
		Headers: map[string]string{"origin": "https://shop.example"}}
}

// signinHost is a fake host that knows the site address and records mail.
func signinHost(t *testing.T) (*fakeHost, *alertMail, []byte) {
	h := originHost(t)
	mm := recordMail(t)
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	return h, mm, key
}

func signedBack(t *testing.T, key []byte) string {
	t.Helper()
	s := signBack(key, back{P: "/account"})
	if s == "" {
		t.Fatal("back not signed")
	}
	return s
}

// viewOf reads the t parameter of a redirect.
func viewOf(t *testing.T, key []byte, loc string) (string, view) {
	t.Helper()
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := readView(key, u.Query().Get("t"))
	if !ok {
		t.Fatalf("location %q has no valid view token", loc)
	}
	return u.Path, v
}

func TestSigninBadBackIs400(t *testing.T) {
	h, mm, key := signinHost(t)
	good := signedBack(t, key)
	for name, b := range map[string]string{"empty": "", "flipped": good[:len(good)-1] + flip(good[len(good)-1]), "junk": "a.b"} {
		r := serveSignin(contributorFormReq("/c/signin", url.Values{"email": {"jo@example.com"}, "b": {b}}, nil))
		if r.Status != 400 {
			t.Errorf("%s: status %d", name, r.Status)
		}
	}
	if len(h.dbCalls()) != 0 || len(mm.sent) != 0 {
		t.Error("a refused form stored or sent something")
	}
}

func TestSigninInvalidEmailSaysSentAndDoesNothing(t *testing.T) {
	h, mm, key := signinHost(t)
	r := serveSignin(contributorFormReq("/c/signin", url.Values{"email": {"not an email"}, "b": {signedBack(t, key)}}, nil))
	path, v := viewOf(t, key, location(t, r))
	if path != "/account" || v.K != "msg" || v.M != "sent" {
		t.Errorf("answer %q %+v", path, v)
	}
	if len(h.dbCalls()) != 0 || len(mm.sent) != 0 {
		t.Error("a bad email stored or sent something")
	}
}

func TestSigninOverLimitSaysSigninLimit(t *testing.T) {
	h, mm, key := signinHost(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if a, _ := args.(map[string]any); fn == sdk.FnDBExec && strings.Contains(a["sql"].(string), "lst_alert_limits") {
			return jsonInto(`{"rows_affected":0}`, out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	r := serveSignin(contributorFormReq("/c/signin", url.Values{"email": {"jo@example.com"}, "b": {signedBack(t, key)}}, nil))
	if _, v := viewOf(t, key, location(t, r)); v.M != "signin_limit" {
		t.Errorf("view %+v", v)
	}
	if len(mm.sent) != 0 {
		t.Error("mail sent over the limit")
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "lst_signin_tokens") {
			t.Error("a token was stored over the limit")
		}
	}
}

func TestSigninMailsLinkAndStoresOnlyHash(t *testing.T) {
	h, mm, key := signinHost(t)
	r := serveSignin(contributorFormReq("/c/signin", url.Values{"email": {"Jo@Example.com"}, "b": {signedBack(t, key)}}, nil))
	if _, v := viewOf(t, key, location(t, r)); v.M != "sent" {
		t.Fatalf("view %+v", v)
	}
	if len(mm.sent) != 1 || mm.sent[0].To != "Jo@Example.com" {
		t.Fatalf("mail %+v", mm.sent)
	}
	m := linkInMail.FindStringSubmatch(mm.sent[0].Text)
	if m == nil || !strings.Contains(mm.sent[0].Text, "https://shop.example/p/listings/c/link/") || !strings.Contains(mm.sent[0].HTML, m[1]) {
		t.Fatalf("mail text %q", mm.sent[0].Text)
	}
	raw := m[1]
	stored := false
	for _, c := range h.dbCalls() {
		if !strings.Contains(c.sql, "lst_signin_tokens") {
			continue
		}
		stored = true
		for _, a := range c.args {
			if a == raw {
				t.Error("the raw token reached the database")
			}
		}
		if c.args[0] != tokenHash(raw) {
			t.Error("the stored key is not the token hash")
		}
	}
	if !stored {
		t.Error("no token stored")
	}
	for _, l := range h.logs {
		if strings.Contains(l, raw) || strings.Contains(l, "example.com") {
			t.Errorf("log holds a secret: %q", l)
		}
	}
}

func TestSigninMailFailureIsLoggedWithoutSecrets(t *testing.T) {
	h, mm, key := signinHost(t)
	mm.sendErr = func(int) error { return &sdk.HostError{Code: sdk.ErrRateLimited, Message: "jo@example.com"} }
	r := serveSignin(contributorFormReq("/c/signin", url.Values{"email": {"jo@example.com"}, "b": {signedBack(t, key)}}, nil))
	if _, v := viewOf(t, key, location(t, r)); v.M != "sent" {
		t.Errorf("view %+v", v)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "example.com") {
			t.Errorf("log holds the address: %q", l)
		}
	}
}

func TestLinkGetBadTokenIs404WithoutDatabase(t *testing.T) {
	h, _, _ := signinHost(t)
	for _, tok := range []string{"", "xyz", strings.Repeat("g", 64)} {
		r := serveLinkCheck(sdk.HTTPRequest{Method: "GET", Pattern: "/c/link/{token}", PathValues: map[string]string{"token": tok}})
		if r.Status != 404 {
			t.Errorf("token %q: status %d", tok, r.Status)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a malformed token reached the database")
	}
}

func TestLinkPostNeedsLinkView(t *testing.T) {
	h, _, key := signinHost(t)
	msg := signView(key, view{K: "msg", M: "sent", X: now().Add(viewMsgTTL).Unix()})
	for name, tv := range map[string]string{"empty": "", "wrong kind": msg, "junk": "v1.a.b"} {
		r := serveLinkConsume(contributorFormReq("/c/link", url.Values{"t": {tv}}, nil))
		if r.Status != 404 {
			t.Errorf("%s: status %d", name, r.Status)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a refused view reached the database")
	}
}

func TestSessionPostsNeedSessionAndCSRF(t *testing.T) {
	h, _, key := signinHost(t)
	b := signedBack(t, key)
	cookies := map[string]string{"sid": testSID}
	form := func(c string) url.Values { return url.Values{"b": {b}, "c": {c}, "confirm": {"1"}} }
	for _, p := range []string{"/c/signout", "/c/signout-all", "/c/delete-me"} {
		// No session row: back with signed_out.
		r := serveContributors2(t, p, form(""), cookies)
		if _, v := viewOf(t, key, location(t, r)); v.M != "signed_out" {
			t.Errorf("%s without session: %+v", p, v)
		}
	}
	h.answer = func(c call) (string, error) { return `{"id":7,"email":"jo@example.com"}`, nil }
	for _, p := range []string{"/c/signout", "/c/signout-all", "/c/delete-me"} {
		if r := serveContributors2(t, p, form("bad"), cookies); r.Status != 400 {
			t.Errorf("%s bad csrf: status %d", p, r.Status)
		}
		if r := serveContributors2(t, p, url.Values{"c": {csrfFor(key, tokenHash(testSID))}}, cookies); r.Status != 303 || r.Headers["Location"] != "/" {
			t.Errorf("%s without back: %d %q", p, r.Status, r.Headers["Location"])
		}
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "DELETE") {
			t.Errorf("a refused post deleted: %.60s", c.sql)
		}
	}
}

func TestDeleteMeNeedsConfirm(t *testing.T) {
	h, _, key := signinHost(t)
	h.answer = func(c call) (string, error) { return `{"id":7,"email":"jo@example.com"}`, nil }
	f := url.Values{"b": {signedBack(t, key)}, "c": {csrfFor(key, tokenHash(testSID))}}
	if r := serveContributors2(t, "/c/delete-me", f, map[string]string{"sid": testSID}); r.Status != 400 {
		t.Errorf("status %d", r.Status)
	}
}

// serveContributors2 posts to one /c/ route through the dispatcher.
func serveContributors2(t *testing.T, pattern string, v url.Values, cookies map[string]string) sdk.HTTPResponse {
	t.Helper()
	r, ok := serveContributors(contributorFormReq(pattern, v, cookies))
	if !ok {
		t.Fatalf("%s is not routed", pattern)
	}
	return r
}

func TestContributorRoutesAreDispatched(t *testing.T) {
	for _, p := range []string{"/c/signin", "/c/link", "/c/signout", "/c/signout-all", "/c/delete-me"} {
		if _, ok := serveContributors(sdk.HTTPRequest{Method: "GET", Pattern: p}); ok {
			t.Errorf("GET %s is routed: no GET may change a row", p)
		}
	}
	if _, ok := serveContributors(sdk.HTTPRequest{Method: "POST", Pattern: "/c/link/{token}"}); ok {
		t.Error("POST /c/link/{token} is routed")
	}
}

// A site with no page at alerts_path can still sign contributors in: the
// origin comes from the page the form was on.
func TestSigninOriginComesFromTheFormPage(t *testing.T) {
	h, mm, key := signinHost(t)
	h.entities = func(fn string, args map[string]any) (string, error) {
		if args["path"] == "/account" {
			return `{"id":"p1","url":"https://shop.example/account"}`, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "not found"}
	}
	r := serveSignin(contributorFormReq("/c/signin", url.Values{"email": {"jo@example.com"}, "b": {signedBack(t, key)}}, nil))
	if _, v := viewOf(t, key, location(t, r)); v.M != "sent" {
		t.Fatalf("view %+v", v)
	}
	if len(mm.sent) != 1 || !strings.Contains(mm.sent[0].Text, "https://shop.example/p/listings/c/link/") {
		t.Fatalf("mail %+v", mm.sent)
	}
}

func TestSigninAndSessionPostsRefuseACrossSiteOrigin(t *testing.T) {
	_, mm, key := claimUnitHost(t, map[string]any{"public_email": "hello@shop.example.org"})
	cross := map[string]string{"origin": "https://evil.example"}
	req := contributorFormReq("/c/signin", url.Values{"email": {"jo@example.com"}, "b": {signedBack(t, key)}}, nil)
	req.Headers = cross
	if r := serveSignin(req); r.Status != 403 || len(mm.sent) != 0 {
		t.Errorf("sign-in: status %d, mail %d", r.Status, len(mm.sent))
	}
	req = contributorFormReq("/c/claim", claimForm(t, key, "p1", url.Values{"method": {"listed"}}), map[string]string{"sid": testSID})
	req.Headers = cross
	if r := serveClaim(req); r.Status != 403 || len(mm.sent) != 0 {
		t.Errorf("claim: status %d, mail %d", r.Status, len(mm.sent))
	}
}
