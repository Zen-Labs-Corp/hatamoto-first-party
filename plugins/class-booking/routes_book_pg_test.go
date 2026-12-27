package main

import (
	"net/url"
	"testing"
	"time"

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

// TestPGBookRouteAttendees: a booking with two new attendees stores both and
// saves them; the next booking reuses a saved one without a duplicate.
func TestPGBookRouteAttendees(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	s1 := bookFixture(t, e, 5)
	s2 := seedSession(t, e, "c1", 5, time.Now().Add(72*time.Hour).Truncate(time.Minute))
	id := addCustomer(t, e, true)
	seedCredits(t, e, id, 5, "", "all")
	c := signedIn(t, e, id)
	c.post("/book", url.Values{"session": {itoa(int(s1))}, "expect": {"credit"},
		"new_name": {"Ann", "Bob"}, "new_dob": {"2010-02-03", "2012-04-05"}})
	if n := count(t, e, `SELECT count(*) FROM cb_attendees a JOIN cb_bookings b ON b.id = a.booking_id WHERE b.session_id = $1 AND b.customer_id = $2`, s1, id); n != 2 {
		t.Fatalf("%d attendee rows, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_saved_attendees WHERE customer_id = $1`, id); n != 2 {
		t.Fatalf("%d saved attendees, want 2", n)
	}
	seed(t, e, `UPDATE cb_saved_attendees SET last_used_at = now() - interval '1 day' WHERE customer_id = $1`, id)
	ann := count(t, e, `SELECT id FROM cb_saved_attendees WHERE customer_id = $1 AND first_name = 'Ann'`, id)
	c.post("/book", url.Values{"session": {itoa(int(s2))}, "expect": {"credit"}, "attendee": {itoa(int(ann))}})
	if n := count(t, e, `SELECT count(*) FROM cb_saved_attendees WHERE customer_id = $1`, id); n != 2 {
		t.Errorf("%d saved attendees after reuse, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_saved_attendees WHERE customer_id = $1 AND last_used_at > now() - interval '1 hour'`, id); n != 1 {
		t.Errorf("%d rows with a bumped last_used_at, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_attendees a JOIN cb_bookings b ON b.id = a.booking_id WHERE b.session_id = $1 AND a.first_name = 'Ann'`, s2); n != 1 {
		t.Errorf("second booking attendee rows: %d, want 1", n)
	}
	if got := balance(t, e, id); got != 2 {
		t.Errorf("balance %d, want 2", got)
	}
}
