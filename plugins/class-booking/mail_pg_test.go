package main

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// mailPG is a booked class on real Postgres with the mail captured.
type mailPG struct {
	e    *pgEnvT
	bh   *bookHost
	cust int64
}

func newMailPG(t *testing.T) *mailPG {
	t.Helper()
	e := openPG(t)
	m := &mailPG{e: e, bh: withBookHost(t)}
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	m.cust = addCustomer(t, e, true)
	seedCredits(t, e, m.cust, 5, "", "all")
	return m
}

// book books a session starting in d and returns the booking id.
func (m *mailPG) book(t *testing.T, d time.Duration) (session, booking int64) {
	t.Helper()
	session = seedSession(t, m.e, "c1", 5, time.Now().Add(d).Truncate(time.Minute))
	res := mustBook(t, args(session, m.cust))
	if res.Reason != "booked" {
		t.Fatalf("%+v", res)
	}
	return session, res.BookingID
}

func (m *mailPG) kinds() string {
	var subjects []string
	for _, s := range m.bh.sent() {
		subjects = append(subjects, strings.SplitN(s.Subject, ":", 2)[0])
	}
	return strings.Join(subjects, "|")
}

func TestReminderOnce(t *testing.T) {
	m := newMailPG(t)
	_, b := m.book(t, 2*time.Hour)
	mailCron(time.Minute)
	mailCron(time.Minute)
	// A class 2 h away is on today's date, or on tomorrow's after 22:00 UTC.
	word := "Tomorrow"
	if sameLocalDay(time.Now().Add(2*time.Hour), time.Now(), time.UTC) {
		word = "Today"
	}
	if got := m.kinds(); got != "You're booked|"+word && got != word+"|You're booked" {
		t.Errorf("mails %q, want one booked and one reminder", got)
	}
	if n := count(t, m.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND reminder_queued_at IS NOT NULL`, b); n != 1 {
		t.Error("reminder_queued_at not set")
	}
	if n := count(t, m.e, `SELECT count(*) FROM cb_mail_queue`); n != 0 {
		t.Errorf("%d queue rows left", n)
	}
}

func TestReminderNotYet(t *testing.T) {
	m := newMailPG(t)
	_, b := m.book(t, 72*time.Hour)
	mailCron(time.Minute)
	if got := m.kinds(); got != "You're booked" {
		t.Errorf("mails %q, want only the booked mail", got)
	}
	if n := count(t, m.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND reminder_queued_at IS NULL`, b); n != 1 {
		t.Error("the reminder was marked too early")
	}
}

func TestReminderAtEighteenTheDayBefore(t *testing.T) {
	m := newMailPG(t)
	e := m.e
	e.settings = `{"timezone":"Europe/Berlin"}`
	loc := berlin(t)
	// A class at 07:00 Berlin the day after tomorrow: its reminder moment is
	// 18:00 Berlin tomorrow, which has not come yet; a class tomorrow at 07:00
	// has its reminder moment today at 18:00.
	tomorrow := time.Now().In(loc).AddDate(0, 0, 1)
	start := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 7, 0, 0, 0, loc)
	session := seedSession(t, e, "c1", 5, start)
	if res := mustBook(t, args(session, m.cust)); res.Reason != "booked" {
		t.Fatalf("%+v", res)
	}
	mailCron(time.Minute)
	due := time.Now().In(loc).Hour() >= 18
	if got := strings.Contains(m.kinds(), "Tomorrow"); got != due {
		t.Errorf("reminder sent = %v at %v Berlin time, want %v", got, time.Now().In(loc).Format("15:04"), due)
	}
}

func TestBookedMailHasIcsLink(t *testing.T) {
	m := newMailPG(t)
	_, b := m.book(t, 72*time.Hour)
	mailCron(time.Minute)
	sent := m.bh.sent()
	if len(sent) != 1 || !strings.Contains(sent[0].Text, testOrigin+"/p/class-booking/ics/"+itoa(int(b))+".") {
		t.Fatalf("sent %+v", sent)
	}
	if !strings.Contains(sent[0].Text, "Credits left: 4") {
		t.Errorf("no credits line:\n%s", sent[0].Text)
	}
}

func TestPromotedMailSubject(t *testing.T) {
	m := newMailPG(t)
	s := bookFixture(t, m.e, 1)
	a := addCustomer(t, m.e, true)
	seedCredits(t, m.e, a, 1, "", "all")
	if res := mustBook(t, args(s, a)); res.Reason != "booked" {
		t.Fatal(res)
	}
	if got := join(t, s, m.cust, defaultSettings()); got != "joined" {
		t.Fatal(got)
	}
	signedIn(t, m.e, a).post("/cancel", url.Values{"session": {itoa(int(s))}, "late": {"0"}})
	mailCron(time.Minute)
	var promoted, joined bool
	for _, s := range m.bh.sent() {
		promoted = promoted || strings.HasPrefix(s.Subject, "A spot opened: you're in.")
		joined = joined || strings.HasPrefix(s.Subject, "On the waitlist:")
	}
	if !promoted {
		t.Errorf("no promoted mail in %q", m.kinds())
	}
	if joined {
		t.Error("the join mail is stale once the customer is booked and must not be sent")
	}
}

func TestWaitlistJoinedMailPosition(t *testing.T) {
	m := newMailPG(t)
	s := fullSession(t, m.e)
	if got := join(t, s, m.cust, defaultSettings()); got != "joined" {
		t.Fatal(got)
	}
	mailCron(time.Minute)
	sent := m.bh.sent()
	if len(sent) != 1 || !strings.Contains(sent[0].Text, "Waitlist position: 1") {
		t.Errorf("sent %+v", sent)
	}
}

func TestAnonymisedSkipped(t *testing.T) {
	m := newMailPG(t)
	m.book(t, 72*time.Hour)
	seed(t, m.e, `UPDATE cb_customers SET anonymised_at = now() WHERE id = $1`, m.cust)
	mailCron(time.Minute)
	if len(m.bh.sent()) != 0 {
		t.Errorf("mails %q to an anonymised customer", m.kinds())
	}
	if n := count(t, m.e, `SELECT count(*) FROM cb_mail_queue`); n != 0 {
		t.Errorf("%d queue rows left", n)
	}
}

func TestCancelledBeforeReminder(t *testing.T) {
	m := newMailPG(t)
	s, _ := m.book(t, 2*time.Hour)
	signedIn(t, m.e, m.cust).post("/cancel", url.Values{"session": {itoa(int(s))}, "late": {"1"}})
	mailCron(time.Minute)
	if got := m.kinds(); got != "Late cancel" {
		t.Errorf("mails %q, want only the late cancel notice", got)
	}
}

func TestPGSessionCancelledMail(t *testing.T) {
	m := newMailPG(t)
	e := m.e
	e.settings = ""
	session, _ := m.book(t, 72*time.Hour) // credit booking of m.cust
	desk := addCustomer(t, e, true)
	if res := mustBook(t, args(session, desk)); res.Source != "desk" {
		t.Fatalf("%+v", res)
	}
	held := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	mustStart(t, pack, held, session)
	mailCron(time.Minute) // the booked mails
	before := len(m.bh.sent())
	studioCancel(t, session)
	mailCron(time.Minute)
	sent := m.bh.sent()[before:]
	if len(sent) != 2 {
		t.Fatalf("%d mails, want 2 (the booked ones, not the held)", len(sent))
	}
	credit, nothing := 0, 0
	for _, s := range sent {
		if !strings.HasPrefix(s.Subject, "Cancelled by the studio: ") {
			t.Errorf("subject %q", s.Subject)
		}
		if strings.Contains(s.Text, "A class credit is back in your account.") {
			credit++
		}
		if strings.Contains(s.Text, "Nothing was charged for this booking.") {
			nothing++
		}
	}
	if credit != 1 || nothing != 1 {
		t.Errorf("credit lines %d, desk lines %d, want 1 and 1", credit, nothing)
	}
}

func TestPGReceiptMailOnce(t *testing.T) {
	m := newMailPG(t)
	m.e.settings = ""
	session := seedSession(t, m.e, "c1", 5, time.Now().Add(72*time.Hour).Truncate(time.Minute))
	c := addCustomer(t, m.e, true)
	pack := seedSyncedProduct(t, m.e, "pack", 10000)
	res, cs := startPaid(t, m.e, pack, c, session)
	in := grantIn{PurchaseID: res.PurchaseID, SessionID: cs}
	mustGrant(t, in)
	mustGrant(t, in)
	mailCron(time.Minute)
	var receipts, booked int
	for _, s := range m.bh.sent() {
		switch {
		case strings.HasPrefix(s.Subject, "Receipt: "):
			receipts++
			for _, w := range []string{"Amount: EUR 100.00", "Product: ", "Includes: ", "Class: "} {
				if !strings.Contains(s.Text, w) {
					t.Errorf("receipt lacks %q:\n%s", w, s.Text)
				}
			}
		case strings.HasPrefix(s.Subject, "You're booked"):
			booked++
		}
	}
	if receipts != 1 || booked != 1 {
		t.Errorf("%d receipts, %d booked mails, want 1 and 1", receipts, booked)
	}
}

func TestPGMembershipFailedSkippedWhenActiveAgain(t *testing.T) {
	m := newMailPG(t)
	m.e.settings = ""
	session := seedSession(t, m.e, "c1", 5, time.Now().Add(72*time.Hour).Truncate(time.Minute))
	c := addCustomer(t, m.e, true)
	payMembership(t, m.e, session, c)
	mailCron(time.Minute)
	before := len(m.bh.sent())
	if _, err := applyInvoiceFailed(invoiceInfo{ID: "in_f", Subscription: "sub_pg1"}); err != nil {
		t.Fatal(err)
	}
	mailCron(time.Minute)
	sent := m.bh.sent()[before:]
	if len(sent) != 1 || !strings.HasPrefix(sent[0].Subject, "Payment failed: ") || !strings.Contains(sent[0].Text, "/p/class-booking/portal") {
		t.Fatalf("mails %+v", sent)
	}
	// a second failure after it was paid again, with the mail not yet sent
	seed(t, m.e, `UPDATE cb_memberships SET status = 'past_due'`)
	seed(t, m.e, `INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'membership_failed', id FROM cb_memberships`)
	seed(t, m.e, `UPDATE cb_memberships SET status = 'active'`)
	mailCron(time.Minute)
	if got := len(m.bh.sent()[before:]); got != 1 {
		t.Errorf("%d mails after the membership was active again, want still 1", got)
	}
	if n := count(t, m.e, `SELECT count(*) FROM cb_mail_queue`); n != 0 {
		t.Errorf("%d queue rows left", n)
	}
}

// TestPGBookedMailStatesWhatIsOwed: the mail of an unpaid desk booking says
// what the client pays at the desk; a paid desk booking and a credit booking
// get no such line.
func TestPGBookedMailStatesWhatIsOwed(t *testing.T) {
	e := openPG(t)
	bh := withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, credits, currency, applies_to) VALUES ('Intro', 'intro', 3900, 3, 'EUR', 'all')`)
	intro := count(t, e, `SELECT id FROM cb_products WHERE name = 'Intro'`)
	session := seedSession(t, e, "c1", 5, time.Now().Add(72*time.Hour).Truncate(time.Minute))
	deskBook := func() (cust, booking int64) {
		cust = addCustomer(t, e, true)
		a := args(session, cust)
		a.DeskProduct = intro
		res := mustBook(t, a)
		if res.Reason != "booked" || res.Source != "desk" {
			t.Fatalf("%+v", res)
		}
		return cust, res.BookingID
	}
	_, _ = deskBook()
	_, settled := deskBook()
	if code, body := paid(t, settled, "cash"); code != 200 {
		t.Fatalf("%d %v", code, body)
	}
	byCredit := addCustomer(t, e, true)
	seedCredits(t, e, byCredit, 5, "", "all")
	if res := mustBook(t, args(session, byCredit)); res.Source != "credit" {
		t.Fatalf("%+v", res)
	}
	mailCron(time.Minute)
	sent := bh.sent()
	if len(sent) != 3 {
		t.Fatalf("%d mails, want 3", len(sent))
	}
	owing := 0
	for _, m := range sent {
		if strings.Contains(m.Text, "You pay EUR 39 at the desk.") {
			owing++
		}
	}
	if owing != 1 {
		t.Errorf("%d mails state the amount owed, want 1 (the unpaid desk booking)", owing)
	}
}
