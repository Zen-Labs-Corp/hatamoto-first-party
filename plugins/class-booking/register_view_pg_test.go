package main

import (
	"strings"
	"testing"
	"time"
)

func TestPGRegisterView(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Studio A', 10)`)
	start := time.Now().Add(3 * time.Hour)
	sid := seedSession(t, e, "yoga", 10, start)
	for _, c := range [][2]string{{"Ada Ode", "ada@example.test"}, {"Ben Tran", "ben@example.test"}, {"Gone Person", "gone@example.test"}} {
		seed(t, e, `INSERT INTO cb_customers (email, name) VALUES ($2, $1)`, c[0], c[1])
	}
	seed(t, e, `UPDATE cb_customers SET anonymised_at = now() WHERE email = 'gone@example.test'`)
	for _, email := range []string{"ada@example.test", "ben@example.test", "gone@example.test"} {
		seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, status, source, starts_at, ends_at, attendee_count)
			SELECT s.id, c.id, 'booked', 'desk', s.starts_at, s.ends_at, CASE WHEN c.email = 'ada@example.test' THEN 2 ELSE 1 END
			FROM cb_sessions s, cb_customers c WHERE s.id = $1 AND c.email = $2`, sid, email)
	}
	seed(t, e, `INSERT INTO cb_attendees (booking_id, position, first_name, dob)
		SELECT b.id, p.n, p.name, '2000-01-01' FROM cb_bookings b JOIN cb_customers c ON c.id = b.customer_id,
		(VALUES (1, 'Ada'), (2, 'Cy')) p(n, name) WHERE c.email = 'ada@example.test'`)
	adaAttendee := count(t, e, `SELECT a.id FROM cb_attendees a WHERE a.first_name = 'Cy'`)
	seed(t, e, `INSERT INTO cb_register (session_id, attendee_id, booking_id, mark)
		SELECT $1, a.id, a.booking_id, 'late' FROM cb_attendees a WHERE a.id = $2`, sid, adaAttendee)
	seed(t, e, `INSERT INTO cb_register (session_id, walkin_name, mark) VALUES ($1, 'Sam K.', 'present')`, sid)

	v, err := loadRegisterView(sid)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range v.Rows {
		got = append(got, r.Key[:1]+":"+r.Label+":"+r.Mark)
	}
	want := []string{"a:Ada O.:", "b:Ben T.:", "a:Cy O.:late", "w:Sam K.:in"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("rows = %v, want %v", got, want)
	}
	if v.Booked != 4 || v.Walkins != 1 { // the anonymised booking still holds a place
		t.Errorf("booked %d walkins %d", v.Booked, v.Walkins)
	}
	for _, r := range v.Rows {
		if strings.Contains(r.Label, "Gone") {
			t.Error("an anonymised customer is listed")
		}
	}
}
