package main

import (
	"net/http"
	"net/url"
	"regexp"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// pgSignin drives the sign-in routes on real Postgres with the mail captured.
type pgSignin struct {
	e  *pgEnvT
	bh *bookHost
}

func newPGSignin(t *testing.T) *pgSignin {
	t.Helper()
	e := openPG(t)
	return &pgSignin{e: e, bh: withBookHost(t)}
}

// ft is a form time token that is already old enough for POST /signin.
func (p *pgSignin) ft(t *testing.T) string {
	t.Helper()
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	orig := now
	now = func() time.Time { return orig().Add(-10 * time.Second) }
	defer func() { now = orig }()
	return formToken(key)
}

func (p *pgSignin) post(t *testing.T, email string) sdk.HTTPResponse {
	t.Helper()
	form := url.Values{"email": {email}, "ft": {p.ft(t)}, "next": {"/book?session=4"}}
	res, err := serve(publicReq("POST", "/signin", nil, form, nil))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

var linkRe = regexp.MustCompile(regexp.QuoteMeta(testOrigin) + `/p/class-booking/s/([A-Za-z0-9_-]{43})\?next=`)

// lastLink is the raw token of the newest mail.
func (p *pgSignin) lastLink(t *testing.T) string {
	t.Helper()
	mails := p.bh.sent()
	if len(mails) == 0 {
		t.Fatal("no mail was sent")
	}
	m := linkRe.FindStringSubmatch(mails[len(mails)-1].Text)
	if m == nil {
		t.Fatalf("no link in\n%s", mails[len(mails)-1].Text)
	}
	return m[1]
}

func (p *pgSignin) verify(t *testing.T, tok string) sdk.HTTPResponse {
	t.Helper()
	form := url.Values{"t": {tok}, "ft": {p.ft(t)}}
	res, err := serve(publicReq("POST", "/verify", nil, form, nil))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPGSigninFlow(t *testing.T) {
	p := newPGSignin(t)
	res := p.post(t, "lea@example.test")
	if res.Headers["Location"] != "/signin?step=sent" {
		t.Fatalf("POST /signin = %+v", res)
	}
	tok := p.lastLink(t)

	get, _ := serve(publicReq("GET", "/s/{token}", map[string]string{"token": tok}, nil, nil))
	loc, _ := url.Parse(get.Headers["Location"])
	if loc.Path != "/signin" || loc.Query().Get("t") != tok {
		t.Fatalf("GET /s = %+v", get)
	}
	if n := count(t, p.e, `SELECT count(*) FROM cb_signin_tokens`); n != 1 {
		t.Fatalf("GET /s consumed the link: %d rows", n)
	}

	ok := p.verify(t, loc.Query().Get("t"))
	if ok.Status != http.StatusSeeOther || ok.Headers["Location"] != "/book?session=4" || len(ok.SetCookies) != 1 {
		t.Fatalf("POST /verify = %+v", ok)
	}
	sess, _, err := currentSession(ok.SetCookies[0].Value)
	if err != nil || sess == nil || sess.Email != "lea@example.test" {
		t.Fatalf("currentSession = %+v, %v", sess, err)
	}

	again := p.verify(t, tok)
	if again.Headers["Location"] != "/signin" || len(again.SetCookies) != 0 {
		t.Errorf("second verify = %+v", again)
	}
	if n := count(t, p.e, `SELECT count(*) FROM cb_auth_sessions`); n != 1 {
		t.Errorf("%d sessions, want 1", n)
	}

	// Sign out: the row goes, the cookie is cleared.
	out, _ := serve(publicReq("POST", "/signout", nil, url.Values{"csrf": {sess.CSRF}}, map[string]string{"s": ok.SetCookies[0].Value}))
	if out.Headers["Location"] != "/" || len(out.SetCookies) != 1 || out.SetCookies[0].Value != "" {
		t.Errorf("POST /signout = %+v", out)
	}
	if n := count(t, p.e, `SELECT count(*) FROM cb_auth_sessions`); n != 0 {
		t.Errorf("%d sessions after sign-out", n)
	}
}

func TestPGSigninExpired(t *testing.T) {
	p := newPGSignin(t)
	p.post(t, "lea@example.test")
	tok := p.lastLink(t)
	seed(t, p.e, `UPDATE cb_signin_tokens SET expires_at = now() - interval '1 minute'`)
	res := p.verify(t, tok)
	if res.Headers["Location"] != "/signin" || len(res.SetCookies) != 0 {
		t.Errorf("expired link = %+v", res)
	}
	if n := count(t, p.e, `SELECT count(*) FROM cb_auth_sessions`); n != 0 {
		t.Errorf("an expired link opened a session")
	}
}

func TestPGSigninCapPerAddress(t *testing.T) {
	p := newPGSignin(t)
	p.e.settings = `{"signin_links_per_hour":3}`
	first := p.post(t, "lea@example.test")
	for i := 0; i < 3; i++ {
		if res := p.post(t, "lea@example.test"); res.Headers["Location"] != first.Headers["Location"] || res.Status != first.Status {
			t.Errorf("post %d answered %+v", i+2, res)
		}
	}
	if n := len(p.bh.sent()); n != 3 {
		t.Errorf("%d mails for 4 posts, want 3", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM cb_signin_tokens`); n != 3 {
		t.Errorf("%d tokens, want 3", n)
	}
	p.post(t, "other@example.test")
	if n := len(p.bh.sent()); n != 4 {
		t.Errorf("another address was held back: %d mails", n)
	}
}
