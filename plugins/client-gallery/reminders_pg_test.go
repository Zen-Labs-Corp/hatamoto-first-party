package main

import (
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// remindClock sets the fake clock to a 2026 date and restores it after the test.
func remindClock(t *testing.T) func(month time.Month, day int) {
	t.Helper()
	orig := now
	t.Cleanup(func() { now = orig })
	return func(month time.Month, day int) {
		now = func() time.Time { return time.Date(2026, month, day, 10, 0, 0, 0, time.UTC) }
	}
}

// seedRemindGallery inserts an open gallery with an entry address, a closing date and an invited client.
func seedRemindGallery(t *testing.T, e *pgEnvT, code, closesOn, client string) int64 {
	t.Helper()
	gid := seedLockGallery(t, e, code)
	seed(t, e, `UPDATE cg_galleries SET entry_id = 'e-' || code, entry_url = 'https://site.test/g/' || code, closes_on = $2::date,
	  client_email = $3, invited_at = now() WHERE id = $1`, gid, closesOn, client)
	return gid
}

// TestPGReminders checks (A4, A5) a gallery closing in 7 days with an invited client and two email visitors (one unsubscribed)
// sends exactly two reminders however often the job runs, two more at 1 day left, and a new closing date starts a new round.
func TestPGReminders(t *testing.T) {
	e := openPG(t)
	mails := mailSink(e)
	at := remindClock(t)
	gid := seedRemindGallery(t, e, "remind0001", "2026-05-09", "client@example.com")
	seed(t, e, `INSERT INTO cg_visitors (gallery_id, email, unsubscribed_at) VALUES ($1, 'a@example.com', NULL), ($1, 'b@example.com', now())`, gid)
	seed(t, e, `INSERT INTO cg_visitors (gallery_id) VALUES ($1)`, gid) // a link visitor: no address, no mail

	run := func() {
		if err := expiryJob(sdk.CronEvent{}); err != nil {
			t.Fatal(err)
		}
	}
	at(time.May, 2)
	run()
	run()
	if got := mails(); got != 2 {
		t.Fatalf("%d mails after two runs, want 2", got)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_mail_log WHERE kind = 'reminder' AND reminder_days = 7 AND closes_on = '2026-05-09'`); n != 2 {
		t.Errorf("%d reminder rows, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_visitors WHERE gallery_id = $1 AND unsub_token_hash IS NOT NULL AND email = 'a@example.com'`, gid); n != 1 {
		t.Error("the subscribed visitor has no unsubscribe token")
	}
	if n := count(t, e, `SELECT count(*) FROM cg_visitors WHERE gallery_id = $1 AND unsub_token_hash IS NOT NULL AND email <> 'a@example.com'`, gid); n != 0 {
		t.Error("another visitor got a token")
	}

	at(time.May, 3) // 6 days left: still the 7 day round, nothing new
	run()
	if got := mails(); got != 2 {
		t.Fatalf("%d mails on day 6, want 2", got)
	}
	at(time.May, 8) // 1 day left
	run()
	run()
	if got := mails(); got != 4 {
		t.Fatalf("%d mails at 1 day left, want 4", got)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_mail_log WHERE kind = 'reminder' AND reminder_days = 1`); n != 2 {
		t.Errorf("%d one-day rows, want 2", n)
	}

	seed(t, e, `UPDATE cg_galleries SET closes_on = '2026-05-20' WHERE id = $1`, gid) // extended
	at(time.May, 13)
	run()
	run()
	if got := mails(); got != 6 {
		t.Fatalf("%d mails after the extension, want 6", got)
	}
}

// TestPGRemindersClientIsVisitor checks a client whose address is also a visitor's gets one mail, not two,
// and a closed gallery sends none.
func TestPGRemindersClientIsVisitor(t *testing.T) {
	e := openPG(t)
	mails := mailSink(e)
	remindClock(t)(time.May, 2)
	gid := seedRemindGallery(t, e, "remind0002", "2026-05-09", "Same@Example.com")
	seed(t, e, `INSERT INTO cg_visitors (gallery_id, email) VALUES ($1, 'same@example.com')`, gid)
	closed := seedRemindGallery(t, e, "remind0003", "2026-05-09", "late@example.com")
	seed(t, e, `UPDATE cg_galleries SET closed_at = now() WHERE id = $1`, closed)
	sendReminders(func() bool { return false })
	sendReminders(func() bool { return false })
	if got := mails(); got != 1 {
		t.Errorf("%d mails, want 1", got)
	}
}

// TestPGRemindersFailureUnclaims checks a refused mail leaves no booking so the next run sends it.
func TestPGRemindersFailureUnclaims(t *testing.T) {
	e := openPG(t)
	mails := mailSink(e)
	remindClock(t)(time.May, 2)
	seedRemindGallery(t, e, "remind0004", "2026-05-09", "client@example.com")
	ok := e.other
	e.other = func(fn string, args map[string]any) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrRateLimited, Message: "limit"}
	}
	sendReminders(func() bool { return false })
	if n := count(t, e, `SELECT count(*) FROM cg_mail_log WHERE kind = 'reminder'`); n != 0 {
		t.Fatalf("%d bookings left after a refused mail", n)
	}
	e.other = ok
	sendReminders(func() bool { return false })
	if got := mails(); got != 1 {
		t.Errorf("%d mails on the retry, want 1", got)
	}
}
