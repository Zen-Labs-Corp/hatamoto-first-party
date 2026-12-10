package main

import (
	"net/url"
	"testing"

	"hatamoto.dev/sdk"
)

// pgCustomer is a signed-in customer on real Postgres.
type pgCustomer struct {
	t      *testing.T
	id     int64
	cookie string
	csrf   string
}

// signedIn gives customer id a session; call withBookHost first.
func signedIn(t *testing.T, e *pgEnvT, id int64) *pgCustomer {
	t.Helper()
	cookie := newToken()
	seed(t, e, `INSERT INTO cb_auth_sessions (token_hash, customer_id, expires_at) VALUES ($1, $2, now() + interval '1 day')`, hashToken(cookie), id)
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	return &pgCustomer{t: t, id: id, cookie: cookie, csrf: csrfFor(key, hashToken(cookie))}
}

// post sends a form of the customer; csrf is added when the form has none.
func (c *pgCustomer) post(pattern string, form url.Values) sdk.HTTPResponse {
	c.t.Helper()
	if _, ok := form["csrf"]; !ok {
		form.Set("csrf", c.csrf)
	}
	res, err := serve(publicReq("POST", pattern, nil, form, map[string]string{sessionCookieName: c.cookie}))
	if err != nil {
		c.t.Fatal(err)
	}
	return res
}

func TestTermsOncePerVersion(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	s := bookFixture(t, e, 5)
	id := addCustomer(t, e, false)
	c := signedIn(t, e, id)
	form := func() url.Values { return url.Values{"session": {itoa(int(s))}, "accept": {"1"}, "name": {"Lea"}} }
	for range 2 {
		if res := c.post("/terms/accept", form()); res.Headers["Location"] != "/book?session="+itoa(int(s))+"&step=confirm" {
			t.Fatalf("answer %+v", res)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cb_terms_acceptances WHERE customer_id = $1 AND version = 1 AND accepted_at <= now()`, id); n != 1 {
		t.Errorf("%d acceptance rows for version 1, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND name = 'Lea'`, id); n != 1 {
		t.Error("the name was not saved")
	}
	e.settings = `{"terms_version":2}`
	c.post("/terms/accept", form())
	if n := count(t, e, `SELECT count(*) FROM cb_terms_acceptances WHERE customer_id = $1 AND version = 2`, id); n != 1 {
		t.Errorf("version 2 not stored")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_terms_acceptances WHERE customer_id = $1`, id); n != 2 {
		t.Errorf("%d rows, want 2", n)
	}
	// An empty name keeps the one saved.
	f := form()
	f.Set("name", "")
	c.post("/terms/accept", f)
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND name = 'Lea'`, id); n != 1 {
		t.Error("an empty name erased the saved one")
	}
}

func TestBookNeedsTerms(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	s := bookFixture(t, e, 5)
	c := signedIn(t, e, addCustomer(t, e, false))
	res := c.post("/book", url.Values{"session": {itoa(int(s))}})
	if res.Headers["Location"] != "/book?session="+itoa(int(s))+"&step=terms" {
		t.Errorf("answer %+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings`); n != 0 {
		t.Errorf("%d bookings without an acceptance", n)
	}
}

func TestBookEndToEnd(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	s := bookFixture(t, e, 5)
	id := addCustomer(t, e, true)
	seedCredits(t, e, id, 2, "", "all")
	c := signedIn(t, e, id)
	res := c.post("/book", url.Values{"session": {itoa(int(s))}, "expect": {"credit"}})
	if res.Headers["Location"] != "/book?session="+itoa(int(s))+"&step=booked" {
		t.Fatalf("answer %+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1 AND customer_id = $2 AND status = 'booked' AND source = 'credit'`, s, id); n != 1 {
		t.Error("no booking")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue q JOIN cb_bookings b ON b.id = q.ref_id WHERE q.kind = 'booked' AND b.session_id = $1`, s); n != 1 {
		t.Error("no mail row")
	}
	if n := balance(t, e, id); n != 1 {
		t.Errorf("balance %d, want 1", n)
	}
	// Posting again changes nothing.
	c.post("/book", url.Values{"session": {itoa(int(s))}})
	if n := count(t, e, `SELECT count(*) FROM cb_bookings`); n != 1 {
		t.Errorf("%d bookings after the second post", n)
	}
}
