package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// guidePG is a real database with the entries and the mail sending faked.
type guidePG struct {
	*pgEnvT
	sent []map[string]any
}

// pgGuideHost keeps the real database host and answers the room entries
// (home h1 has a house guide), the site address and mail.send.
func pgGuideHost(t *testing.T) *guidePG {
	t.Helper()
	e := openPG(t)
	g := &guidePG{pgEnvT: e}
	db := callHost
	callHost = func(fn string, args, out any) error {
		switch fn {
		case sdk.FnEntitiesList:
			return json.Unmarshal([]byte(`{"items":[
{"id":"h1","slug":"larch","name":"Larch Cabin","status":"published","attributes":{"stay_kind":"entire_place","house_guide":"<h3>Hot tub</h3><p>Cover it.</p>"}},
{"id":"r1","slug":"double","name":"Double","status":"published","attributes":{}}],"next_cursor":null}`), out)
		case sdk.FnEntitiesGet:
			return json.Unmarshal([]byte(`{"url":"https://site.example/book"}`), out)
		case sdk.FnMailSend:
			raw, _ := json.Marshal(args)
			var m map[string]any
			_ = json.Unmarshal(raw, &m)
			g.sent = append(g.sent, m)
			return nil
		}
		return db(fn, args, out)
	}
	t.Cleanup(func() { callHost = db })
	return g
}

// day sets the clock to 03:00 UTC of a 2027 day.
func (g *guidePG) day(t *testing.T, month time.Month, d int) {
	t.Helper()
	old := now
	t.Cleanup(func() { now = old })
	now = func() time.Time { return time.Date(2027, month, d, 3, 0, 0, 0, time.UTC) }
}

const guideBookingSQL = `INSERT INTO stay_bookings (id, code, secret, pay_code, status, room_type_id, check_in, check_out, adults, guest_name, guest_email, site_origin, quote)
VALUES ($1, $2, $3, $4, 'confirmed', $5, $6::date, $7::date, 2, 'Ana Lopez', 'ana@example.com', 'https://site.example', '{}'::jsonb)`

func (g *guidePG) seedHome(t *testing.T) {
	t.Helper()
	seed(t, g.pgEnvT, `INSERT INTO stay_room_types (id, name, stay_kind) VALUES ('h1', 'Larch Cabin', 'entire_place'), ('r1', 'Double', 'room')`)
	seed(t, g.pgEnvT, `INSERT INTO stay_info (room_type_id, address) VALUES ('h1', '1 Larch Lane')`)
}

func (g *guidePG) queued(t *testing.T, kind string) int64 {
	t.Helper()
	return count(t, g.pgEnvT, `SELECT count(*) FROM stay_mail_queue WHERE kind = $1`, kind)
}

// With check-in on (3 days) and the guide 7 days before arrival, one guide
// email goes out, claims the check-in email, and nothing else is queued later.
func TestGuideMailPGOneEmailWithCheckin(t *testing.T) {
	g := pgGuideHost(t)
	g.settings = `{"hold_minutes":30,"checkin_preset":"basic","checkin_days_before":3}`
	g.seedHome(t)
	seed(t, g.pgEnvT, guideBookingSQL, 1, "GM-0001", "00000000000000000000000000000001", "paycode-gm-0001", "h1", "2027-06-17", "2027-06-20")
	seed(t, g.pgEnvT, guideBookingSQL, 2, "GM-0002", "00000000000000000000000000000002", "paycode-gm-0002", "h1", "2027-06-30", "2027-07-03")
	g.day(t, 6, 10)

	if err := queueGuideMail(); err != nil {
		t.Fatal(err)
	}
	if n := g.queued(t, "guide_ready"); n != 1 {
		t.Fatalf("%d guide emails queued, want 1", n)
	}
	if n := count(t, g.pgEnvT, `SELECT count(*) FROM stay_checkin WHERE booking_id = 1 AND prearrival_sent_at IS NOT NULL`); n != 1 {
		t.Errorf("check-in email not claimed: %d", n)
	}
	if err := queueGuideMail(); err != nil {
		t.Fatal(err)
	}
	if n := g.queued(t, "guide_ready"); n != 1 {
		t.Errorf("%d guide emails after a second run, want 1", n)
	}

	mailCron(8 * time.Second) // sends it
	if len(g.sent) != 1 {
		t.Fatalf("%d mails sent", len(g.sent))
	}
	text, _ := g.sent[0]["text"].(string)
	if !strings.Contains(text, "https://site.example/my-stay?t=") || !strings.Contains(text, "https://site.example/check-in?t=") || strings.Contains(text, "1 Larch Lane") {
		t.Errorf("mail:\n%s", text)
	}

	// Day 3 before arrival: the check-in step and the guide step queue nothing.
	g.day(t, 6, 14)
	if err := queuePrearrival(); err != nil {
		t.Fatal(err)
	}
	mailCron(8 * time.Second)
	if g.queued(t, "checkin_invite") != 0 || g.queued(t, "guide_ready") != 0 || len(g.sent) != 1 {
		t.Errorf("later run: %d invites, %d guides queued, %d sent", g.queued(t, "checkin_invite"), g.queued(t, "guide_ready"), len(g.sent))
	}
}

// With check-in 10 days ahead, the invitation goes first and the guide step
// then queues nothing for the same booking.
func TestGuideMailPGCheckinFirst(t *testing.T) {
	g := pgGuideHost(t)
	g.settings = `{"hold_minutes":30,"checkin_preset":"basic","checkin_days_before":10}`
	g.seedHome(t)
	seed(t, g.pgEnvT, guideBookingSQL, 1, "GM-0001", "00000000000000000000000000000001", "paycode-gm-0001", "h1", "2027-06-19", "2027-06-22")
	g.day(t, 6, 10)

	mailCron(8 * time.Second)
	if len(g.sent) != 1 || !strings.Contains(g.sent[0]["text"].(string), "/check-in?t=") {
		t.Fatalf("sent %+v", g.sent)
	}
	g.day(t, 6, 12) // inside the guide window now
	if err := queueGuideMail(); err != nil {
		t.Fatal(err)
	}
	if g.queued(t, "guide_ready") != 0 || count(t, g.pgEnvT, `SELECT count(*) FROM stay_meta WHERE key LIKE 'gm:%'`) != 0 {
		t.Error("the guide step queued a second email")
	}
}

// With check-in off the guide email claims the check-in email too, so
// switching check-in on later never sends a second pre-arrival email.
func TestGuideMailPGCheckinOff(t *testing.T) {
	g := pgGuideHost(t)
	g.seedHome(t)
	seed(t, g.pgEnvT, guideBookingSQL, 1, "GM-0001", "00000000000000000000000000000001", "paycode-gm-0001", "h1", "2027-06-17", "2027-06-20")
	seed(t, g.pgEnvT, `INSERT INTO stay_bookings (id, code, secret, pay_code, status, room_type_id, check_in, check_out, adults)
VALUES (2, 'GM-0002', '00000000000000000000000000000002', 'paycode-gm-0002', 'cancelled', 'h1', '2027-06-17', '2027-06-20', 2)`)
	g.day(t, 6, 10)
	if err := queueGuideMail(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, g.pgEnvT, `SELECT count(*) FROM stay_checkin WHERE booking_id = 1 AND prearrival_sent_at IS NOT NULL`); g.queued(t, "guide_ready") != 1 || n != 1 {
		t.Errorf("guides %d, claimed check-in rows %d", g.queued(t, "guide_ready"), n)
	}
	// The owner switches check-in on before arrival: no invite for this booking.
	g.settings = `{"hold_minutes":30,"checkin_preset":"basic","checkin_days_before":10}`
	if err := queuePrearrival(); err != nil {
		t.Fatal(err)
	}
	if n := g.queued(t, "checkin_invite"); n != 0 {
		t.Errorf("%d check-in invites after the guide email", n)
	}
	// The marker of a stay that ended long ago is pruned.
	seed(t, g.pgEnvT, `INSERT INTO stay_meta (key, value) VALUES ('gm:99', 'x')`)
	if err := queueGuideMail(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, g.pgEnvT, `SELECT count(*) FROM stay_meta WHERE key = 'gm:99'`); n != 0 {
		t.Errorf("stale marker kept: %d", n)
	}
	if g.queued(t, "guide_ready") != 1 {
		t.Errorf("a second run queued again: %d", g.queued(t, "guide_ready"))
	}
}

// A hotel (room types only, check-in off) gets no new mail and no marker over a
// full mail cron.
func TestGuideMailPGHotelUnchanged(t *testing.T) {
	g := pgGuideHost(t)
	seed(t, g.pgEnvT, `INSERT INTO stay_room_types (id, name) VALUES ('r1', 'Double')`)
	seed(t, g.pgEnvT, guideBookingSQL, 1, "GM-0001", "00000000000000000000000000000001", "paycode-gm-0001", "r1", "2027-06-11", "2027-06-13")
	g.day(t, 6, 10)
	mailCron(8 * time.Second)
	mailCron(8 * time.Second)
	if n := count(t, g.pgEnvT, `SELECT count(*) FROM stay_mail_queue`); n != 0 {
		t.Errorf("%d mails queued", n)
	}
	if n := count(t, g.pgEnvT, `SELECT count(*) FROM stay_meta WHERE key LIKE 'gm:%'`); n != 0 {
		t.Errorf("%d guide markers", n)
	}
	if len(g.sent) != 0 {
		t.Errorf("%d mails sent", len(g.sent))
	}
}
