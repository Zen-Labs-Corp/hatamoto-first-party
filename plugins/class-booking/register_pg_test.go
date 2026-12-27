package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// regFixture is a session of instructor i1 with two bookings (one with two
// attendees, one without) and a second session with a booking of its own.
type regFixture struct {
	e                   *pgEnvT
	sid, other          int64
	attA1, attA2, bookB int64
	foreign, foreignAtt int64
	key                 []byte
	loc                 *time.Location
	start               time.Time
}

func newRegFixture(t *testing.T) *regFixture {
	t.Helper()
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Studio A', 10)`)
	f := &regFixture{e: e, start: time.Now().Add(48 * time.Hour).Truncate(time.Minute)}
	f.sid = seedSession(t, e, "c1", 10, f.start)
	f.other = seedSession(t, e, "c2", 10, f.start.Add(2*time.Hour))
	book := func(sid int64, email, name string, attendees ...string) int64 {
		seed(t, e, `INSERT INTO cb_customers (email, name) VALUES ($1, $2)`, email, name)
		seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, status, source, starts_at, ends_at, attendee_count)
			SELECT s.id, (SELECT max(id) FROM cb_customers), 'booked', 'desk', s.starts_at, s.ends_at, $2 FROM cb_sessions s WHERE s.id = $1`,
			sid, max(1, len(attendees)))
		b := count(t, e, `SELECT max(id) FROM cb_bookings`)
		for i, a := range attendees {
			seed(t, e, `INSERT INTO cb_attendees (booking_id, position, first_name, dob) VALUES ($1, $2, $3, '2000-01-01')`, b, i+1, a)
		}
		return b
	}
	b1 := book(f.sid, "ada@example.test", "Ada Ode", "Ada", "Cy")
	f.attA1 = count(t, e, `SELECT id FROM cb_attendees WHERE booking_id = $1 AND position = 1`, b1)
	f.attA2 = count(t, e, `SELECT id FROM cb_attendees WHERE booking_id = $1 AND position = 2`, b1)
	f.bookB = book(f.sid, "ben@example.test", "Ben Tran")
	f.foreign = book(f.other, "eve@example.test", "Eve Fox", "Eve")
	f.foreignAtt = count(t, e, `SELECT id FROM cb_attendees WHERE booking_id = $1`, f.foreign)
	var err error
	if f.key, err = signingKey(); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	f.loc = s.Loc
	return f
}

func (f *regFixture) token(sid int64, instructor string) string {
	start := f.start
	if sid == f.other {
		start = f.start.Add(2 * time.Hour)
	}
	return signRegister(f.key, sid, registerExpiry(start, f.loc), instructor)
}

func (f *regFixture) get(t *testing.T, tok string) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(publicReq("GET", "/register/{token}", map[string]string{"token": tok}, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (f *regFixture) post(t *testing.T, tok string, form url.Values, origin string) sdk.HTTPResponse {
	t.Helper()
	r := publicReq("POST", "/register/{token}", map[string]string{"token": tok}, form, nil)
	if origin != "" {
		r.Headers["origin"] = origin
	}
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (f *regFixture) form(tok string, kv ...string) url.Values {
	v := url.Values{"ft": {registerFormToken(f.key, tok)}}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v
}

func (f *regFixture) written(t *testing.T) (int64, int64) {
	t.Helper()
	return count(t, f.e, `SELECT count(*) FROM cb_register`), count(t, f.e, `SELECT count(*) FROM cb_audit WHERE action = 'register_saved'`)
}

func atTime(t *testing.T, at time.Time) {
	t.Helper()
	orig := now
	now = func() time.Time { return at }
	t.Cleanup(func() { now = orig })
}

// TestRegisterToken: the link and the post refuse every token that is not for
// this session, this instructor and this day, and write nothing.
func TestRegisterToken(t *testing.T) {
	f := newRegFixture(t)
	good := f.token(f.sid, "i1")
	res := f.get(t, good)
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/register?t="+good || res.Headers["Cache-Control"] != "private, no-store" {
		t.Fatalf("valid link: %d %v", res.Status, res.Headers)
	}

	altered := good[:len(good)-1] + map[bool]string{true: "0", false: "1"}[good[len(good)-1] != '0']
	otherSession := strings.Replace(good, strings.SplitN(good, ".", 2)[0]+".", f.tokenSessionPrefix(f.other), 1)
	cases := map[string]string{
		"altered": altered, "other session": otherSession, "replaced instructor": f.token(f.sid, "i2"), "garbage": "x",
	}
	for name, tok := range cases {
		if res := f.get(t, tok); res.Status != http.StatusForbidden || res.Headers["Cache-Control"] != "private, no-store" {
			t.Errorf("GET %s: %d %v", name, res.Status, res.Headers)
		}
		if res := f.post(t, tok, f.form(tok, "m_a"+i64(f.attA1), "in"), ""); res.Status != http.StatusForbidden {
			t.Errorf("POST %s: %d", name, res.Status)
		}
	}

	// A cover after the link was made kills it.
	seed(t, f.e, `UPDATE cb_sessions SET instructor_id = 'i2' WHERE id = $1`, f.sid)
	if res := f.get(t, good); res.Status != http.StatusForbidden {
		t.Errorf("after a cover: %d", res.Status)
	}
	seed(t, f.e, `UPDATE cb_sessions SET instructor_id = 'i1', status = 'cancelled' WHERE id = $1`, f.sid)
	if res := f.get(t, good); res.Status != http.StatusForbidden {
		t.Errorf("cancelled session: %d", res.Status)
	}
	seed(t, f.e, `UPDATE cb_sessions SET status = 'scheduled' WHERE id = $1`, f.sid)
	if res := f.get(t, good); res.Status != http.StatusSeeOther {
		t.Fatalf("restored session: %d", res.Status)
	}

	exp := registerExpiry(f.start, f.loc)
	atTime(t, exp.Add(time.Second))
	if res := f.get(t, good); res.Status != http.StatusForbidden {
		t.Errorf("expired: %d", res.Status)
	}
	if res := f.post(t, good, f.form(good, "m_a"+i64(f.attA1), "in"), ""); res.Status != http.StatusForbidden {
		t.Errorf("POST expired: %d", res.Status)
	}
	atTime(t, exp.Add(-time.Second))
	if res := f.get(t, good); res.Status != http.StatusSeeOther {
		t.Errorf("one second before the end of the day: %d", res.Status)
	}

	// Form checks.
	for name, c := range map[string]struct {
		form   url.Values
		origin string
	}{
		"wrong ft":         {url.Values{"ft": {strings.Repeat("0", 32)}, "m_a" + i64(f.attA1): {"in"}}, ""},
		"no ft":            {url.Values{"m_a" + i64(f.attA1): {"in"}}, ""},
		"foreign booking":  {f.form(good, "m_b"+i64(f.foreign), "in"), ""},
		"foreign attendee": {f.form(good, "m_a"+i64(f.foreignAtt), "in"), ""},
		"bad value":        {f.form(good, "m_a"+i64(f.attA1), "maybe"), ""},
		"odd key":          {f.form(good, "m_x1", "in"), ""},
		"good plus bad":    {f.form(good, "m_a"+i64(f.attA1), "in", "m_b"+i64(f.foreign), "in"), ""},
		"foreign origin":   {f.form(good, "m_a"+i64(f.attA1), "in"), "https://elsewhere.example.test"},
	} {
		if res := f.post(t, good, c.form, c.origin); res.Status != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", name, res.Status)
		}
	}
	if rows, audits := f.written(t); rows != 0 || audits != 0 {
		t.Errorf("refused posts wrote %d register rows and %d audit rows", rows, audits)
	}
}

// TestRegisterSave: saving twice keeps the last marks, a walk-in is added once,
// the roster shows it all and the walk-in takes no place.
func TestRegisterSave(t *testing.T) {
	f := newRegFixture(t)
	tok := f.token(f.sid, "i1")
	a1, b := "m_a"+i64(f.attA1), "m_b"+i64(f.bookB)
	res := f.post(t, tok, f.form(tok, a1, "in", b, "late", "walkin", "Sam K."), "")
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/register?step=saved&t="+tok || res.Headers["Cache-Control"] != "private, no-store" {
		t.Fatalf("save: %d %v", res.Status, res.Headers)
	}
	if res := f.post(t, tok, f.form(tok, a1, "no", "walkin", "sam k."), ""); res.Status != http.StatusSeeOther {
		t.Fatalf("second save: %d", res.Status)
	}
	marked := func(want, where string, args ...any) bool {
		return count(t, f.e, `SELECT count(*) FROM cb_register WHERE mark = '`+want+`' AND `+where, args...) == 1
	}
	if !marked("absent", `attendee_id = $1`, f.attA1) {
		t.Error("attendee mark is not absent")
	}
	if !marked("late", `booking_id = $1 AND attendee_id IS NULL`, f.bookB) {
		t.Error("booking mark is not late (unmarked rows keep theirs)")
	}
	if rows, audits := f.written(t); rows != 3 || audits != 2 {
		t.Errorf("%d register rows, %d audit rows, want 3 and 2", rows, audits)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_register WHERE walkin_name IS NOT NULL AND booking_id IS NULL AND attendee_id IS NULL`); n != 1 {
		t.Errorf("%d walk-ins, want 1", n)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_audit WHERE action = 'register_saved' AND (detail LIKE '%`+tok[:8]+`%' OR actor_role <> 'system')`); n != 0 {
		t.Error("audit row names the token or a role")
	}

	// A walk-in mark can be changed by its key.
	walk := count(t, f.e, `SELECT id FROM cb_register WHERE walkin_name IS NOT NULL`)
	if res := f.post(t, tok, f.form(tok, "m_w"+i64(walk), "late"), ""); res.Status != http.StatusSeeOther {
		t.Fatalf("walk-in mark: %d", res.Status)
	}
	if !marked("late", `id = $1`, walk) {
		t.Error("walk-in mark is not late")
	}

	body, rows := rosterOf(t, f.sid)
	reg := rows[f.bookB]["register"].([]any)
	if len(reg) != 1 || reg[0].(map[string]any)["mark"] != "late" {
		t.Errorf("roster register %v", rows[f.bookB]["register"])
	}
	if w := body["walkins"].([]any); len(w) != 1 || w[0].(map[string]any)["name"] != "Sam K." {
		t.Errorf("roster walkins %v", body["walkins"])
	}
	if got := body["session"].(map[string]any)["booked"]; got != 3.0 {
		t.Errorf("booked %v, want 3 (a walk-in takes no place)", got)
	}
}

// tokenSessionPrefix is the "<id>." a token of session sid starts with.
func (f *regFixture) tokenSessionPrefix(sid int64) string { return i64(sid) + "." }

func i64(n int64) string { return strconv.FormatInt(n, 10) }
