package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// bookRig is a fake host with a signed-in customer (id 5) and a scripted
// booking statement.
type bookRig struct {
	*fakeHost
	bh     *bookHost
	cookie string
	csrf   string
	reason string // what the booking statement answers
}

func newBookRig(t *testing.T) *bookRig {
	t.Helper()
	r := &bookRig{fakeHost: newFakeHost(t), cookie: strings.Repeat("c", tokenLen), reason: "booked"}
	r.bh = withBookHost(t)
	r.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM cb_meta"):
			return testKeyCell, nil
		case strings.Contains(c.sql, "FROM cb_auth_sessions"):
			return `{"id":1,"customer_id":5,"email":"a@example.test","name":"","last_used_at":"` + now().UTC().Format("2006-01-02T15:04:05Z") + `"}`, nil
		case strings.Contains(c.sql, "SELECT class_id FROM cb_sessions"):
			return `"c1"`, nil
		case strings.Contains(c.sql, "claim_seq"):
			return `{"reason":"` + r.reason + `","booking_id":9,"source":"desk","first_class":false}`, nil
		case strings.Contains(c.sql, "INSERT INTO cb_terms_acceptances"):
			return `{"stored":true}`, nil
		}
		return "null", nil
	}
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	r.csrf = csrfFor(key, hashToken(r.cookie))
	return r
}

// post sends a form with the cookie and the csrf value of the rig.
func (r *bookRig) post(pattern string, form url.Values) sdk.HTTPResponse {
	if form.Get("csrf") == "" && form.Get("nocsrf") == "" {
		form.Set("csrf", r.csrf)
	}
	form.Del("nocsrf")
	res, _ := serve(publicReq("POST", pattern, nil, form, map[string]string{sessionCookieName: r.cookie}))
	return res
}

func (r *bookRig) writes(substr string) int {
	n := 0
	for _, c := range r.calls {
		if strings.Contains(c.sql, substr) {
			n++
		}
	}
	return n
}

func TestBookRedirects(t *testing.T) {
	for reason, want := range map[string]string{
		"booked": "/book?session=7&step=booked", "already": "/book?session=7&step=booked",
		"full": "/book?session=7&step=waitlist", "terms": "/book?session=7&step=terms",
		"no_payment": "/book?session=7&step=pay", "changed": "/book?session=7&step=confirm",
		"busy": "/book?session=7&step=confirm", "closed": "/book?session=7",
	} {
		r := newBookRig(t)
		r.reason = reason
		res := r.post("/book", url.Values{"session": {"7"}, "expect": {"desk"}})
		if res.Status != http.StatusSeeOther || res.Headers["Location"] != want {
			t.Errorf("%s: %d %q, want %q", reason, res.Status, res.Headers["Location"], want)
		}
	}
}

func TestBookPassesTheSourceAndSettings(t *testing.T) {
	r := newBookRig(t)
	r.settings = `{"pay_at_desk":false,"terms_version":3,"timezone":"Europe/Berlin"}`
	r.bh.categories["c1"] = "yoga"
	r.post("/book", url.Values{"session": {"7"}, "expect": {"credit"}})
	var args []any
	for _, c := range r.calls {
		if strings.Contains(c.sql, "claim_seq") {
			args = c.args
		}
	}
	if len(args) != 10 || args[0] != 7.0 && args[0] != int64(7) || args[2] != "yoga" || args[3] != false || args[4] != 3 || args[6] != "Europe/Berlin" || args[7] != int64(0) || args[9] != "credit" {
		t.Errorf("statement args = %#v", args)
	}
}

func TestBookBadExpectAndSession(t *testing.T) {
	r := newBookRig(t)
	for _, form := range []url.Values{
		{"session": {"7"}, "expect": {"free"}}, {"session": {"0"}}, {"session": {"x"}}, {},
	} {
		if res := r.post("/book", form); res.Status != http.StatusBadRequest {
			t.Errorf("%v: status %d, want 400", form, res.Status)
		}
	}
	if r.writes("claim_seq") != 0 {
		t.Error("a bad post reached the booking statement")
	}
}

func TestBookBadCsrf403(t *testing.T) {
	r := newBookRig(t)
	for _, csrf := range []string{"bad", strings.Repeat("0", 32)} {
		res := r.post("/book", url.Values{"session": {"7"}, "csrf": {csrf}})
		if res.Status != http.StatusForbidden {
			t.Errorf("csrf %q: status %d, want 403", csrf, res.Status)
		}
	}
	if res := r.post("/book", url.Values{"session": {"7"}, "nocsrf": {"1"}, "csrf": {""}}); res.Status != http.StatusForbidden {
		t.Errorf("no csrf: status %d", res.Status)
	}
	if r.writes("claim_seq") != 0 {
		t.Error("a post without csrf reached the booking statement")
	}
}

func TestBookNoSession303Signin(t *testing.T) {
	r := newBookRig(t)
	r.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM cb_meta") {
			return testKeyCell, nil
		}
		return "null", nil
	}
	res, _ := serve(publicReq("POST", "/book", nil, url.Values{"session": {"7"}}, map[string]string{sessionCookieName: r.cookie}))
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/signin?next=%2Fbook%3Fsession%3D7" {
		t.Errorf("answer %d %q", res.Status, res.Headers["Location"])
	}
	res, _ = serve(publicReq("POST", "/terms/accept", nil, url.Values{"session": {"7"}}, nil))
	if res.Headers["Location"] != "/signin?next=%2Fbook%3Fsession%3D7%26step%3Dterms" {
		t.Errorf("terms answer %q", res.Headers["Location"])
	}
}

func TestBookForeignOrigin403(t *testing.T) {
	r := newBookRig(t)
	for _, pattern := range []string{"/book", "/terms/accept"} {
		req := publicReq("POST", pattern, nil, url.Values{"session": {"7"}, "csrf": {r.csrf}, "accept": {"1"}}, map[string]string{sessionCookieName: r.cookie})
		req.Headers["origin"] = "https://evil.example"
		if res, _ := serve(req); res.Status != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", pattern, res.Status)
		}
	}
	if r.writes("claim_seq") != 0 || r.writes("cb_terms_acceptances") != 0 {
		t.Error("a foreign post wrote")
	}
}

func TestTermsNeedsTick(t *testing.T) {
	r := newBookRig(t)
	res := r.post("/terms/accept", url.Values{"session": {"7"}, "name": {"Lea"}})
	if res.Headers["Location"] != "/book?session=7&step=terms" || r.writes("cb_terms_acceptances") != 0 {
		t.Errorf("without the tick: %q, %d writes", res.Headers["Location"], r.writes("cb_terms_acceptances"))
	}
	res = r.post("/terms/accept", url.Values{"session": {"7"}, "accept": {"1"}, "name": {" Lea\n"}})
	if res.Headers["Location"] != "/book?session=7&step=confirm" || r.writes("cb_terms_acceptances") != 1 {
		t.Errorf("with the tick: %q, %d writes", res.Headers["Location"], r.writes("cb_terms_acceptances"))
	}
	res = r.post("/terms/accept", url.Values{"session": {"7"}, "accept": {"1"}, "back": {"waitlist"}})
	if res.Headers["Location"] != "/book?session=7&step=waitlist" {
		t.Errorf("from the waitlist: %q", res.Headers["Location"])
	}
	for _, c := range r.calls {
		if strings.Contains(c.sql, "cb_terms_acceptances") && (c.args[1] != 1 || (c.args[2] != "Lea" && c.args[2] != "")) {
			t.Errorf("terms args %#v", c.args)
		}
	}
}
