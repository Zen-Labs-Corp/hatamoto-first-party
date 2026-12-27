package main

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

var registerLinkRe = regexp.MustCompile(regexp.QuoteMeta(testOrigin) + `/p/class-booking/register/([0-9.a-f]+)`)

// TestRegisterMailOnce drives the mail cron with a fake clock: one register
// mail per session and instructor, at the hour set, only for an instructor with
// an email and only while the site has a /register page.
func TestRegisterMailOnce(t *testing.T) {
	e := openPG(t)
	bh := withBookHost(t)
	bh.registerPage = true
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Studio A', 10)`)
	seed(t, e, `INSERT INTO cb_instructor_emails (instructor_id, email) VALUES ('i1', 'priya@example.test'), ('i3', 'sam@example.test')`)
	start := time.Now().Add(72 * time.Hour).Truncate(time.Minute)
	s1 := seedSession(t, e, "c1", 10, start)
	s2 := seedSession(t, e, "c2", 10, start)
	seed(t, e, `UPDATE cb_sessions SET instructor_id = 'i2', instructor_name = 'Nobody' WHERE id = $1`, s2)

	at := func(d time.Duration) {
		atTime(t, start.Add(d))
		mailCron(time.Minute)
	}
	mails := func() []sentMail { return bh.sent() }

	at(-3 * time.Hour)
	if n := len(mails()); n != 0 {
		t.Fatalf("%d mails 3h before, want 0", n)
	}
	at(-2*time.Hour + time.Minute)
	got := mails()
	if len(got) != 1 || len(got[0].To) != 1 || got[0].To[0] != "priya@example.test" || !strings.HasPrefix(got[0].Subject, "Register: ") ||
		strings.Contains(got[0].Text, "My account") || !strings.Contains(got[0].Text, "/p/class-booking/register/") {
		t.Fatalf("mails after 2h: %+v", got)
	}
	at(-time.Hour)
	if n := len(mails()); n != 1 {
		t.Errorf("%d mails after a second run, want 1", n)
	}

	// The link in the mail opens the register at that time.
	m := registerLinkRe.FindStringSubmatch(got[0].Text)
	if m == nil {
		t.Fatalf("no link in\n%s", got[0].Text)
	}
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	st, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if link, status := verifyRegisterLink(m[1], st, key); link == nil || link.Session.ID != s1 {
		t.Errorf("link of the mail refused: %d", status)
	}

	// A cover with an email gets one new mail; the old link dies.
	seed(t, e, `UPDATE cb_sessions SET instructor_id = 'i3', instructor_name = 'Sam' WHERE id = $1`, s1)
	at(-30 * time.Minute)
	got = mails()
	if len(got) != 2 || got[1].To[0] != "sam@example.test" {
		t.Fatalf("mails after the cover: %+v", got)
	}
	if link, _ := verifyRegisterLink(m[1], st, key); link != nil {
		t.Error("the old instructor's link still works after the cover")
	}
	at(-20 * time.Minute)
	if n := len(mails()); n != 2 {
		t.Errorf("%d mails, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE ref_id = $1`, s2); n != 0 {
		t.Error("a session whose instructor has no email was queued")
	}
}

// TestRegisterMailNeedsPage: without a /register page nothing is queued.
func TestRegisterMailNeedsPage(t *testing.T) {
	e := openPG(t)
	bh := withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Studio A', 10)`)
	seed(t, e, `INSERT INTO cb_instructor_emails (instructor_id, email) VALUES ('i1', 'priya@example.test')`)
	start := time.Now().Add(72 * time.Hour).Truncate(time.Minute)
	seedSession(t, e, "c1", 10, start)
	atTime(t, start.Add(-time.Hour))
	mailCron(time.Minute)
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'register_link'`); n != 0 || len(bh.sent()) != 0 {
		t.Errorf("%d queued, %d sent without a /register page", n, len(bh.sent()))
	}
	if n := count(t, e, `SELECT count(*) FROM cb_sessions WHERE register_mailed_to IS NOT NULL`); n != 0 {
		t.Error("a session was marked without a /register page")
	}
}
