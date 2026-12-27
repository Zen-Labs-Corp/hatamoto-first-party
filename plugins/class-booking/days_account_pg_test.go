package main

import (
	"strings"
	"testing"
	"time"
)

// bookDay makes customer c a booked desk day on session sid.
func bookDay(t *testing.T, e *pgEnvT, c, sid int64) {
	t.Helper()
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
		SELECT id, $2, starts_at, ends_at, 'booked', 'desk' FROM cb_sessions WHERE id = $1`, sid, c)
}

func accountHTML(t *testing.T, sess *customerSession, s settings) string {
	t.Helper()
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	c, err := accountContent(sess, s, key)
	if err != nil {
		t.Fatal(err)
	}
	return renderSection(t, "class_account", c)
}

func TestAccountArrivalCard(t *testing.T) {
	e := openPG(t)
	hookEnv(e)
	withBookHost(t)
	d := seedDeskDays(t, e, 2, 4)
	seed(t, e, `UPDATE cb_rooms SET arrival_text = $2 WHERE id = $1`, d.room, "Door code 4711\nSecond floor")
	c := addCustomer(t, e, true)
	verify(t, e, c)
	sess := &customerSession{CustomerID: c, CSRF: "c5"}
	s := pgSettings()

	// a class booking only: no card
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	class := seedSession(t, e, "c2", 5, time.Now().Add(72*time.Hour))
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
		SELECT id, $2, starts_at, ends_at, 'booked', 'desk' FROM cb_sessions WHERE id = $1`, class, c)
	has(t, "no booking", accountHTML(t, sess, s), nil, "cb-arrival", "Door code")

	bookDay(t, e, c, d.sessions[0])
	out := accountHTML(t, sess, s)
	has(t, "day booking", out, []string{"cb-arrival", "Arrival info", "Desk room", "<p>Door code 4711</p>", "<p>Second floor</p>", "08:00 to 19:00", "Desk day"})

	// the room has no text: the owner's default fills in
	seed(t, e, `UPDATE cb_rooms SET arrival_text = NULL WHERE id = $1`, d.room)
	s.ArrivalDefault = "Ask at reception"
	has(t, "default", accountHTML(t, sess, s), []string{"Ask at reception"})
	s.ArrivalDefault = ""
	has(t, "no text anywhere", accountHTML(t, sess, s), nil, "cb-arrival")

	// only a past day: no card
	seed(t, e, `UPDATE cb_rooms SET arrival_text = 'Door code 4711' WHERE id = $1`, d.room)
	seed(t, e, `UPDATE cb_sessions SET starts_at = now() - interval '2 days', ends_at = now() - interval '1 day' WHERE id = $1`, d.sessions[0])
	seed(t, e, `UPDATE cb_bookings SET starts_at = now() - interval '2 days', ends_at = now() - interval '1 day' WHERE session_id = $1`, d.sessions[0])
	has(t, "past day", accountHTML(t, sess, pgSettings()), nil, "cb-arrival", "Door code")

	// another customer's booking is not shown
	other := addCustomer(t, e, true)
	bookDay(t, e, other, d.sessions[1])
	has(t, "other's day", accountHTML(t, sess, pgSettings()), nil, "Door code")

	// signed out: the sign-in form and no text
	out = accountHTML(t, nil, pgSettings())
	has(t, "signed out", out, []string{"Sign in", "Email me a link"}, "Door code", "cb-arrival")
}

func TestAccountDataHasNoArrival(t *testing.T) {
	e := openPG(t)
	hookEnv(e)
	withBookHost(t)
	d := seedDeskDays(t, e, 1, 4)
	seed(t, e, `UPDATE cb_rooms SET arrival_text = 'Door code 4711' WHERE id = $1`, d.room)
	c := addCustomer(t, e, true)
	bookDay(t, e, c, d.sessions[0])
	cust := signedIn(t, e, c)
	res := getData(t, cust.cookie)
	if strings.Contains(res.Body, "Door code") || strings.Contains(res.Body, "arrival") {
		t.Errorf("the data export carries arrival info: %s", res.Body)
	}
}
