package main

import (
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// signinRig is the fake host of the sign-in routes: a signing key, a counter
// for the address that the test sets, and plausible answers for the rest.
type signinRig struct {
	*fakeHost
	bh      *bookHost
	key     []byte
	addrN   int // answer of the address counter
	allN    int // answer of the overall counter
	session string
}

func newSigninRig(t *testing.T) *signinRig {
	t.Helper()
	r := &signinRig{fakeHost: newFakeHost(t), addrN: 1, allN: 1}
	r.bh = withBookHost(t)
	r.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM cb_meta"):
			return testKeyCell, nil
		case strings.Contains(c.sql, "INSERT INTO cb_signin_tokens"):
			return "7", nil
		case strings.Contains(c.sql, "INSERT INTO cb_rate_counters") && c.args[0] == "all":
			return itoa(r.allN), nil
		case strings.Contains(c.sql, "INSERT INTO cb_rate_counters"):
			return itoa(r.addrN), nil
		case strings.Contains(c.sql, "DELETE FROM cb_signin_tokens"):
			return `{"ok":true,"next":"/book?session=4"}`, nil
		case strings.Contains(c.sql, "FROM cb_mail_templates"):
			return `{}`, nil
		}
		return "null", nil
	}
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	r.key = key
	return r
}

func itoa(n int) string { return strconv.Itoa(n) }

// token issues a form time token that is age old at the clock of the test.
func (r *signinRig) token(t *testing.T, age time.Duration) string {
	t.Helper()
	at := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)
	clockAt(t, at)
	tok := formToken(r.key)
	now = func() time.Time { return at.Add(age) }
	return tok
}

func (r *signinRig) post(t *testing.T, email string, extra url.Values, age time.Duration) sdk.HTTPResponse {
	t.Helper()
	form := url.Values{"email": {email}, "ft": {r.token(t, age)}, "next": {"/book?session=4"}}
	for k, v := range extra {
		form[k] = v
	}
	res, err := serve(publicReq("POST", "/signin", nil, form, nil))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (r *signinRig) dbWrites() int {
	n := 0
	for _, c := range r.calls {
		if strings.Contains(c.sql, "INSERT INTO cb_signin_tokens") {
			n++
		}
	}
	return n
}

func TestSigninSameAnswer(t *testing.T) {
	r := newSigninRig(t)
	known := r.post(t, "known@example.test", nil, 3*time.Second)
	if known.Status != http.StatusSeeOther || known.Headers["Location"] != "/signin?step=sent" {
		t.Fatalf("known = %+v", known)
	}
	if len(r.bh.sent()) != 1 || r.dbWrites() != 1 {
		t.Fatalf("%d mails, %d tokens", len(r.bh.sent()), r.dbWrites())
	}
	unknown := r.post(t, "unknown@example.test", nil, 3*time.Second)
	malformed := r.post(t, "not an address", nil, 3*time.Second)
	r.addrN = 4 // over the address cap
	overCap := r.post(t, "known@example.test", nil, 3*time.Second)
	r.addrN, r.allN = 1, 101 // over the overall cap
	overAll := r.post(t, "other@example.test", nil, 3*time.Second)
	for name, res := range map[string]sdk.HTTPResponse{"unknown": unknown, "malformed": malformed, "over cap": overCap, "over all": overAll} {
		if !reflect.DeepEqual(res, known) {
			t.Errorf("%s answer differs: %+v", name, res)
		}
	}
	if len(r.bh.sent()) != 2 || r.dbWrites() != 2 {
		t.Errorf("%d mails and %d tokens after six posts, want 2 and 2", len(r.bh.sent()), r.dbWrites())
	}
}

func TestSigninSendsTheLink(t *testing.T) {
	r := newSigninRig(t)
	r.post(t, " Known@Example.test ", nil, 3*time.Second)
	mails := r.bh.sent()
	if len(mails) != 1 || mails[0].To[0] != "known@example.test" {
		t.Fatalf("mails = %+v", mails)
	}
	if !strings.Contains(mails[0].Text, "Sign in: "+testOrigin+"/p/class-booking/s/") ||
		!strings.Contains(mails[0].Text, "?next=%2Fbook%3Fsession%3D4\n") {
		t.Errorf("text:\n%s", mails[0].Text)
	}
	if mails[0].Subject != "Your sign-in link" {
		t.Errorf("subject %q", mails[0].Subject)
	}
}

func TestSigninHoneypot(t *testing.T) {
	r := newSigninRig(t)
	want := r.post(t, "a@example.test", nil, 3*time.Second)
	r.calls, r.bh.mails = nil, nil
	got := r.post(t, "a@example.test", url.Values{"website": {"http://spam.example"}}, 3*time.Second)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("honeypot answer differs: %+v", got)
	}
	if len(r.calls) != 0 || len(r.bh.sent()) != 0 {
		t.Errorf("honeypot: %d db calls, %d mails", len(r.calls), len(r.bh.sent()))
	}
}

func TestSigninForeignOrigin403(t *testing.T) {
	r := newSigninRig(t)
	form := url.Values{"email": {"a@example.test"}, "ft": {r.token(t, 3*time.Second)}}
	req := publicReq("POST", "/signin", nil, form, nil)
	req.Headers["origin"] = "https://evil.example"
	res, _ := serve(req)
	if res.Status != http.StatusForbidden || r.dbWrites() != 0 || len(r.bh.sent()) != 0 {
		t.Errorf("status %d, %d tokens, %d mails", res.Status, r.dbWrites(), len(r.bh.sent()))
	}
	req = publicReq("POST", "/signin", nil, form, nil)
	req.Headers["content-type"] = "text/plain"
	if res, _ := serve(req); res.Status != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain: status %d", res.Status)
	}
}

func TestSigninTooFast(t *testing.T) {
	r := newSigninRig(t)
	res := r.post(t, "a@example.test", nil, time.Second)
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/signin?next=%2Fbook%3Fsession%3D4" {
		t.Errorf("answer = %+v, want back to a new form", res)
	}
	if r.dbWrites() != 0 || len(r.bh.sent()) != 0 {
		t.Error("a too fast post sent a link")
	}
	res = r.post(t, "a@example.test", url.Values{"ft": {"bad"}, "next": {"//evil"}}, 3*time.Second)
	if res.Headers["Location"] != "/signin" {
		t.Errorf("bad token and next: %+v", res)
	}
}

func TestLinkGetNoHostCall(t *testing.T) {
	r := newSigninRig(t)
	r.bh.calls.Store(0)
	r.calls = nil
	tok := newToken()
	req := publicReq("GET", "/s/{token}", map[string]string{"token": tok}, nil, nil)
	req.Query = map[string][]string{"next": {"/book?session=4&step=confirm"}}
	res, _ := serve(req)
	loc, _ := url.Parse(res.Headers["Location"])
	if res.Status != http.StatusSeeOther || loc.Path != "/signin" || loc.Query().Get("t") != tok ||
		loc.Query().Get("next") != "/book?session=4&step=confirm" {
		t.Errorf("answer = %+v", res)
	}
	req.Method = "HEAD"
	req.Query = map[string][]string{"next": {"//evil.example"}}
	res, _ = serve(req)
	if loc, _ = url.Parse(res.Headers["Location"]); loc.Query().Has("next") || loc.Query().Get("t") != tok {
		t.Errorf("HEAD with a bad next: %+v", res)
	}
	req.PathValues = map[string]string{"token": "short"}
	if res, _ = serve(req); res.Headers["Location"] != "/signin" {
		t.Errorf("bad shape: %+v", res)
	}
	// the only host call of a request is the sign-in mode check; no database call
	if r.bh.calls.Load() > 3 || len(r.calls) != 0 {
		t.Errorf("GET /s/{token} made %d host calls, %d database calls", r.bh.calls.Load(), len(r.calls))
	}
}

func TestVerifyBadShape(t *testing.T) {
	r := newSigninRig(t)
	for name, form := range map[string]url.Values{
		"short token": {"t": {"abc"}, "ft": {r.token(t, 0)}},
		"no token":    {"ft": {r.token(t, 0)}},
		"bad ft":      {"t": {newToken()}, "ft": {"1.abc"}},
		"no ft":       {"t": {newToken()}},
	} {
		res, _ := serve(publicReq("POST", "/verify", nil, form, nil))
		if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/signin" || len(res.SetCookies) != 0 {
			t.Errorf("%s: %+v", name, res)
		}
	}
	for _, c := range r.calls {
		if strings.Contains(c.sql, "cb_signin_tokens") {
			t.Errorf("a bad post reached the token table")
		}
	}
}

func TestVerifySetsTheSessionCookie(t *testing.T) {
	r := newSigninRig(t)
	form := url.Values{"t": {newToken()}, "ft": {r.token(t, 0)}}
	res, _ := serve(publicReq("POST", "/verify", nil, form, nil))
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/book?session=4" ||
		res.Headers["Cache-Control"] != "private, no-store" {
		t.Fatalf("answer = %+v", res)
	}
	if len(res.SetCookies) != 1 || res.SetCookies[0].Name != "s" || !validTokenShape(res.SetCookies[0].Value) || res.SetCookies[0].MaxAge != sessionMaxAge {
		t.Errorf("cookies = %+v", res.SetCookies)
	}
	// The stored next goes through the allowlist again.
	r.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM cb_meta") {
			return testKeyCell, nil
		}
		return `{"ok":true,"next":"https://evil.example"}`, nil
	}
	if res, _ = serve(publicReq("POST", "/verify", nil, form, nil)); res.Headers["Location"] != "/account" {
		t.Errorf("a bad stored next: %+v", res)
	}
}

func TestSignoutClearsCookie(t *testing.T) {
	r := newSigninRig(t)
	// No session: sent home with the cookie cleared.
	res, _ := serve(publicReq("POST", "/signout", nil, url.Values{}, map[string]string{"s": "gone"}))
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/" || len(res.SetCookies) != 1 ||
		res.SetCookies[0].Value != "" || res.SetCookies[0].MaxAge != 1 {
		t.Errorf("no session: %+v", res)
	}
	// A live session needs its csrf value.
	r.answer = authAnswers(now())
	sess, _, _ := currentSession("cookie")
	res, _ = serve(publicReq("POST", "/signout", nil, url.Values{"csrf": {"wrong"}}, map[string]string{"s": "cookie"}))
	if res.Status != http.StatusForbidden {
		t.Errorf("bad csrf: status %d", res.Status)
	}
	r.calls = nil
	res, _ = serve(publicReq("POST", "/signout", nil, url.Values{"csrf": {sess.CSRF}}, map[string]string{"s": "cookie"}))
	if res.Status != http.StatusSeeOther || len(res.SetCookies) != 1 || res.SetCookies[0].Value != "" {
		t.Errorf("signed out: %+v", res)
	}
	deleted := false
	for _, c := range r.calls {
		deleted = deleted || (strings.Contains(c.sql, "DELETE FROM cb_auth_sessions") && c.args[0] == hashToken("cookie"))
	}
	if !deleted {
		t.Error("the session row was not deleted")
	}
}

func TestCustomerForm(t *testing.T) {
	r := newSigninRig(t)
	post := func(cookies map[string]string, csrf string) (*customerSession, *sdk.HTTPResponse) {
		_, s, _, refused := customerForm(publicReq("POST", "/x", nil, url.Values{"csrf": {csrf}}, cookies), "/book?session=4&step=confirm")
		return s, refused
	}
	if _, refused := post(nil, ""); refused == nil || refused.Headers["Location"] != "/signin?next=%2Fbook%3Fsession%3D4%26step%3Dconfirm" {
		t.Errorf("no session: %+v", refused)
	}
	r.answer = authAnswers(now())
	live, _, _ := currentSession("cookie")
	if _, refused := post(map[string]string{"s": "cookie"}, "wrong"); refused == nil || refused.Status != http.StatusForbidden {
		t.Errorf("bad csrf: %+v", refused)
	}
	if got, refused := post(map[string]string{"s": "cookie"}, live.CSRF); refused != nil || got == nil || got.CustomerID != 5 {
		t.Errorf("good csrf: %+v %+v", got, refused)
	}
}

func TestLogsCarryNoAddress(t *testing.T) {
	r := newSigninRig(t)
	leak := &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom for secret@example.test"}
	base := r.answer
	r.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "INSERT INTO cb_signin_tokens") {
			return "", leak
		}
		return base(c)
	}
	res := r.post(t, "secret@example.test", nil, 3*time.Second)
	if res.Headers["Location"] != "/signin?step=sent" || strings.Contains(res.Body, "secret") {
		t.Errorf("answer = %+v", res)
	}
	r.answer = base
	r.bh.mailErr = leak
	r.post(t, "secret@example.test", nil, 3*time.Second)
	if len(r.logs) < 2 {
		t.Fatalf("logs = %v", r.logs)
	}
	for _, l := range r.logs {
		if strings.Contains(l, "secret") || strings.Contains(l, "boom") || strings.Contains(l, "example.test") {
			t.Errorf("log line %q carries data", l)
		}
	}
}

func TestServeDispatchPublicFirst(t *testing.T) {
	newSigninRig(t)
	res, err := serve(publicReq("GET", "/s/{token}", map[string]string{"token": "short"}, nil, nil))
	if err != nil || res.Status != http.StatusSeeOther {
		t.Errorf("public route without a user: %+v %v", res, err)
	}
	if res, _ = serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/status"}); res.Status != http.StatusForbidden {
		t.Errorf("admin route without a user: status %d", res.Status)
	}
	if res, _ = serve(sdk.HTTPRequest{Method: "GET", Pattern: "/nothing", User: asOwner}); res.Status != http.StatusNotFound {
		t.Errorf("unknown route: status %d", res.Status)
	}
}

func TestSigninDeletedNotice(t *testing.T) {
	s := defaultSettings()
	key := []byte("k")
	c := signinContent(map[string]string{"step": "deleted"}, nil, s, key)
	if c["notice"] != "Your account was deleted." || c["screen"] != "form" {
		t.Fatalf("content %v", c)
	}
	has(t, "deleted", renderSection(t, "class_signin", c), []string{"Your account was deleted.", "Email me a link"})
	for _, step := range []string{"sent", "junk", ""} {
		if c := signinContent(map[string]string{"step": step}, nil, s, key); c["notice"] != nil {
			t.Errorf("step %q: notice %v", step, c["notice"])
		}
	}
}
