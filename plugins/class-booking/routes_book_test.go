package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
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
	if len(args) != 19 || args[15] != "public" || args[17] != false || args[0] != 7.0 && args[0] != int64(7) || args[2] != "yoga" || args[3] != false || args[4] != 3 || args[6] != "Europe/Berlin" || args[7] != int64(0) || args[9] != "credit" || args[10] != false || args[11] != false || args[12] != "" || args[13] != "" || args[14] != int64(0) {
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

// deskRig answers the products and the intro check on top of the book rig.
func deskRig(t *testing.T, introUsed bool) *bookRig {
	t.Helper()
	r := newBookRig(t)
	inner := r.answer
	r.answer = func(c call) (string, error) {
		switch {
		case c.sql == productsSQL:
			b, _ := json.Marshal(priceList())
			return string(b), nil
		case strings.HasPrefix(c.sql, "SELECT to_jsonb(CASE WHEN $1::bigint = 0"):
			return strconv.FormatBool(introUsed), nil
		}
		return inner(c)
	}
	return r
}

func TestPayAtDeskOwesTheChosenProduct(t *testing.T) {
	for _, c := range []struct {
		name      string
		product   string
		introUsed bool
		want      string
	}{
		{"intro", "3", false, "/book?owing=3&session=7&step=booked"},
		{"drop-in", "1", false, "/book?owing=1&session=7&step=booked"},
		{"intro already used", "3", true, "/book?owing=1&session=7&step=booked"},
		{"pack falls back to the drop-in", "2", false, "/book?owing=1&session=7&step=booked"},
		{"membership falls back to the drop-in", "4", false, "/book?owing=1&session=7&step=booked"},
		{"unknown product", "99", false, "/book?owing=1&session=7&step=booked"},
		{"no product", "", false, "/book?owing=1&session=7&step=booked"},
	} {
		r := deskRig(t, c.introUsed)
		res := r.post("/checkout", url.Values{"session": {"7"}, "product": {c.product}, "pay": {"desk"}})
		if c.product == "" {
			if res.Status != http.StatusBadRequest {
				t.Errorf("%s: status %d, want 400", c.name, res.Status)
			}
			continue
		}
		if res.Status != http.StatusSeeOther || res.Headers["Location"] != c.want {
			t.Errorf("%s: %d %q, want %q", c.name, res.Status, res.Headers["Location"], c.want)
		}
		if r.writes("claim_seq") != 1 {
			t.Errorf("%s: %d booking statements, want 1", c.name, r.writes("claim_seq"))
		}
		wantID, _ := strconv.ParseInt(strings.TrimPrefix(strings.SplitN(c.want, "&", 2)[0], "/book?owing="), 10, 64)
		if args := r.bookArgs(); len(args) != 19 || args[3] != true || args[14] != wantID {
			t.Errorf("%s: booking args %v, want desk allowed and product %d", c.name, args, wantID)
		}
	}
}

// bookArgs are the arguments of the last booking statement.
func (r *bookRig) bookArgs() []any {
	for i := len(r.calls) - 1; i >= 0; i-- {
		if strings.Contains(r.calls[i].sql, "claim_seq") {
			return r.calls[i].args
		}
	}
	return nil
}

func TestPayAtDeskRefusedWhenNothingFits(t *testing.T) {
	r := deskRig(t, false)
	inner := r.answer
	r.answer = func(c call) (string, error) {
		if c.sql == productsSQL {
			b, _ := json.Marshal(priceList()[1:2]) // a pack only
			return string(b), nil
		}
		return inner(c)
	}
	r.reason = "no_payment"
	res := r.post("/checkout", url.Values{"session": {"7"}, "product": {"2"}, "pay": {"desk"}})
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/book?session=7&step=pay" {
		t.Errorf("%d %q", res.Status, res.Headers["Location"])
	}
	if args := r.bookArgs(); len(args) != 19 || args[3] != false || args[14] != int64(0) {
		t.Errorf("booking args %v, want desk not allowed", args)
	}
}

func TestPayAtDeskNeedsASession(t *testing.T) {
	r := deskRig(t, false)
	if res := r.post("/checkout", url.Values{"product": {"1"}, "pay": {"desk"}}); res.Status != http.StatusBadRequest {
		t.Errorf("status %d, want 400", res.Status)
	}
	if r.writes("claim_seq") != 0 {
		t.Error("booked without a session")
	}
}

// bookArgsOf is the arguments of the last booking statement the rig saw.
func (r *bookRig) bookArgsOf() []any {
	var args []any
	for _, c := range r.calls {
		if strings.Contains(c.sql, "claim_seq") {
			args = c.args
		}
	}
	return args
}

func TestBookWithoutAttendeesSendsAnEmptyList(t *testing.T) {
	r := newBookRig(t)
	r.post("/book", url.Values{"session": {"7"}, "expect": {"credit"}})
	args := r.bookArgsOf()
	list, ok := args[18].([]attendee)
	if len(args) != 19 || !ok || len(list) != 0 || list == nil {
		t.Errorf("attendees argument = %#v", args)
	}
}

func TestBookRefusesTamperedAttendees(t *testing.T) {
	for name, form := range map[string]url.Values{
		"bad date":         {"new_name": {"Ann"}, "new_dob": {"2015-13-40"}},
		"unknown saved id": {"attendee": {"99"}},
	} {
		r := newBookRig(t)
		form.Set("session", "7")
		if res := r.post("/book", form); res.Status != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, res.Status)
		}
		if r.writes("claim_seq") != 0 {
			t.Errorf("%s: reached the booking statement", name)
		}
	}
}

func TestBookTooManyAttendeesSendsToTheStep(t *testing.T) {
	r := newBookRig(t) // max_attendees defaults to 4
	form := url.Values{"session": {"7"}}
	for _, n := range []string{"A", "B", "C", "D", "E"} {
		form.Add("new_name", n)
		form.Add("new_dob", "2010-01-01")
	}
	res := r.post("/book", form)
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/book?session=7&step=attendees" {
		t.Errorf("%d %q", res.Status, res.Headers["Location"])
	}
	if r.writes("claim_seq") != 0 {
		t.Error("reached the booking statement")
	}
}

func TestBookPartyWithoutPaymentGoesToCredits(t *testing.T) {
	r := newBookRig(t)
	r.reason = "no_payment"
	res := r.post("/book", url.Values{"session": {"7"}, "new_name": {"A", "B"}, "new_dob": {"2010-01-01", "2011-01-01"}})
	if res.Headers["Location"] != "/book?session=7&step=credits" {
		t.Errorf("%q", res.Headers["Location"])
	}
	r.reason = "places"
	if res := r.post("/book", url.Values{"session": {"7"}}); res.Headers["Location"] != "/book?session=7&step=places" {
		t.Errorf("places: %q", res.Headers["Location"])
	}
}
