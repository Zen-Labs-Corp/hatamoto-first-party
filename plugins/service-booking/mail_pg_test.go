package main

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// sentMail records the messages the fake host was asked to send. fail, when
// set, answers every mail.send with that error.
type sentMail struct {
	mu   sync.Mutex
	msgs []outMail
	fail error
	// privateKeys counts the messages sent with a "private" key at all.
	privateKeys int
}

func (m *sentMail) all() []outMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]outMail(nil), m.msgs...)
}

// to is the messages sent to addr whose subject starts with prefix.
func (m *sentMail) to(addr, prefix string) []outMail {
	var out []outMail
	for _, x := range m.all() {
		if x.To == addr && strings.HasPrefix(x.Subject, prefix) {
			out = append(out, x)
		}
	}
	return out
}

// withMail makes mail.send record into the returned value. Set it before any
// goroutine starts.
func withMail(t *testing.T) *sentMail {
	t.Helper()
	rec := &sentMail{}
	base := callHost
	t.Cleanup(func() { callHost = base })
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnMailSend {
			return base(fn, args, out)
		}
		a := args.(map[string]any)
		rec.mu.Lock()
		defer rec.mu.Unlock()
		if rec.fail != nil {
			return rec.fail
		}
		private, has := a["private"].(bool)
		if has {
			rec.privateKeys++
		}
		rec.msgs = append(rec.msgs, outMail{To: a["to"].([]string)[0], Subject: a["subject"].(string),
			Text: a["text"].(string), HTML: a["html"].(string), Private: private})
		return nil
	}
	return rec
}

const mailSettings = `{"contact_email":"` + ownerMail + `","timezone":"Europe/Paris","address":"1 High Street, Springfield","phone":"+1 555 0100"}`

func mailSalon(t *testing.T) (*pgEnvT, *sentMail) {
	e := holdSalon(t)
	e.settings = mailSettings
	return e, withMail(t)
}

func TestPGMailLifecycle(t *testing.T) {
	e, rec := mailSalon(t)
	const ana = "ana@example.test"
	tok, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, ana, nil)
	prefix := itoa(id) + ":"

	// Confirmation and owner notice go out once.
	mailCron(time.Minute)
	mailCron(time.Minute)
	conf := rec.to(ana, "Your appointment on")
	if len(conf) != 1 || len(rec.all()) != 2 {
		t.Fatalf("after confirm: %d confirmations, %d mails", len(conf), len(rec.all()))
	}
	if !strings.Contains(conf[0].Text, testOrigin+pathManage+"?t="+url.QueryEscape(tok)) {
		t.Errorf("the confirmation lacks the manage link of the booking:\n%s", conf[0].Text)
	}
	if !strings.Contains(conf[0].Text, "When: Fri 15 Jan, 11:00 to 12:00") || !strings.Contains(conf[0].Text, "Phone: +1 555 0100") {
		t.Errorf("the confirmation is not in site time or lacks the contact:\n%s", conf[0].Text)
	}
	if n := len(rec.to(ownerMail, "New booking: ")); n != 1 {
		t.Errorf("%d owner notices, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE sent_at IS NULL`); n != 0 {
		t.Errorf("%d rows left unsent", n)
	}

	// 23 h 59 m before the start: one reminder, and no second one.
	at(t, "2027-01-14T10:01:00Z")
	mailCron(time.Minute)
	mailCron(time.Minute)
	if n := len(rec.to(ana, "Reminder: ")); n != 1 {
		t.Fatalf("%d reminders, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'reminder' AND ref = $1`, prefix+"1800007200"); n != 1 {
		t.Error("the reminder ref is not <id>:<start unix>")
	}

	// A move before the window: changed and owner notice, the claim is reset,
	// a reminder of the old time is skipped and the new time gets its own.
	at(t, "2027-01-10T09:00:00Z")
	if u := postManage(t, routeMove, moveForm(tok, "2027-01-15T10:15:00Z")); u.Query().Get("step") != stepMoved {
		t.Fatalf("move = %s", u)
	}
	seed(t, e, `INSERT INTO sbk_mail_queue (kind, ref, to_email) VALUES ('reminder', $1, $2)`, prefix+"1800000000", ana)
	mailCron(time.Minute)
	if n := len(rec.to(ana, "Your appointment moved to")); n != 1 {
		t.Errorf("%d changed mails, want 1", n)
	}
	if n := len(rec.to(ownerMail, "Booking moved: ")); n != 1 {
		t.Errorf("%d owner move notices, want 1", n)
	}
	if n := len(rec.to(ana, "Reminder: ")); n != 1 {
		t.Errorf("the reminder of an old time was sent: %d reminders", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'reminder' AND ref = $1 AND sent_at IS NOT NULL`, prefix+"1800000000"); n != 1 {
		t.Error("the stale reminder row is not marked done")
	}
	at(t, "2027-01-14T10:20:00Z")
	mailCron(time.Minute)
	mailCron(time.Minute)
	if n := len(rec.to(ana, "Reminder: ")); n != 2 {
		t.Errorf("%d reminders after the move, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'reminder' AND ref = $1`, prefix+"1800007200"); n != 1 {
		t.Error("the old reminder ref was queued again")
	}

	// A cancel: one cancelled mail and one owner notice; no reminder follows.
	at(t, "2027-01-14T10:30:00Z")
	if u := postManage(t, routeCancel, url.Values{"t": {tok}}); u.Query().Get("step") != stepCancelled {
		t.Fatalf("cancel = %s", u)
	}
	mailCron(time.Minute)
	mailCron(time.Minute)
	cancelled := rec.to(ana, "Your appointment on")
	if len(cancelled) != 2 || len(rec.to(ownerMail, "Booking cancelled: ")) != 1 {
		t.Errorf("cancel mails: client %d, owner %d", len(cancelled), len(rec.to(ownerMail, "Booking cancelled: ")))
	}
	if last := cancelled[len(cancelled)-1]; !strings.HasSuffix(last.Subject, "is cancelled") || strings.Contains(last.Text, "/my-appointment") {
		t.Errorf("cancelled mail:\n%s\n%s", last.Subject, last.Text)
	}
	if n := len(rec.all()); n != 8 {
		t.Errorf("%d mails in all, want 8", n)
	}
}

func TestPGMailNoOwnerAddressNoOwnerNotice(t *testing.T) {
	e, rec := mailSalon(t)
	e.settings = `{"timezone":"Europe/Paris"}`
	bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	mailCron(time.Minute)
	if len(rec.all()) != 1 || count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'owner_notice'`) != 0 {
		t.Errorf("%d mails, want only the confirmation", len(rec.all()))
	}
}

func TestPGNoReminderForABookingMadeInsideTheWindow(t *testing.T) {
	e, rec := mailSalon(t)
	_, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	seed(t, e, `UPDATE sbk_bookings SET created_at = starts_at - interval '3 hours' WHERE id = $1`, id)
	at(t, "2027-01-15T08:00:00Z")
	mailCron(time.Minute)
	if n := len(rec.to("ana@example.test", "Reminder: ")); n != 0 {
		t.Errorf("%d reminders for a booking made inside the window", n)
	}
}

func TestPGNoReminderForPhoneBookings(t *testing.T) {
	e, rec := mailSalon(t)
	_, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	seed(t, e, `UPDATE sbk_bookings SET source = 'phone' WHERE id = $1`, id)
	at(t, "2027-01-14T10:30:00Z")
	mailCron(time.Minute)
	if n := len(rec.to("ana@example.test", "Reminder: ")); n != 0 {
		t.Errorf("%d reminders for a phone booking", n)
	}
}

func TestPGMailRetryAndGiveBack(t *testing.T) {
	e, rec := mailSalon(t)
	bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)

	// A rate limit stops the drain and gives the attempt back.
	rec.fail = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "slow down"}
	mailCron(time.Minute)
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE attempts = 0 AND sent_at IS NULL`); n != 2 {
		t.Errorf("%d rows kept their attempts after a rate limit, want 2", n)
	}

	// Another error counts the attempt and backs the row off.
	rec.fail = &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "bad address"}
	seed(t, e, `UPDATE sbk_mail_queue SET send_after = now()`)
	mailCron(time.Minute)
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE attempts = 1 AND sent_at IS NULL AND send_after > now() + interval '4 minutes'`); n != 2 {
		t.Errorf("%d rows backed off, want 2", n)
	}

	// Backed off rows are not tried; once due and the host works, they go out.
	rec.fail = nil
	mailCron(time.Minute)
	if len(rec.all()) != 0 {
		t.Error("a backed off row was sent early")
	}
	seed(t, e, `UPDATE sbk_mail_queue SET send_after = now()`)
	mailCron(time.Minute)
	if len(rec.all()) != 2 {
		t.Errorf("%d mails after the retry, want 2", len(rec.all()))
	}

	// A row that failed ten times is left alone.
	seed(t, e, `INSERT INTO sbk_mail_queue (kind, ref, to_email, attempts) VALUES ('confirmation', '999999', 'x@example.test', 10)`)
	mailCron(time.Minute)
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE ref = '999999' AND attempts = 10 AND sent_at IS NULL`); n != 1 {
		t.Error("a row that gave up was claimed again")
	}
}

func TestPGMailSkipsWhatIsNotToBeSent(t *testing.T) {
	e, rec := mailSalon(t)
	_, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	seed(t, e, `UPDATE sbk_bookings SET status = 'cancelled' WHERE id = $1`, id)
	seed(t, e, `INSERT INTO sbk_mail_queue (kind, ref, to_email) VALUES ('confirmation', '424242', 'ghost@example.test'),
      ('changed', 'junk', 'ana@example.test'), ('confirmation', $1, 'not an address')`, itoa(id)+":9")
	mailCron(time.Minute)
	if n := len(rec.all()); n != 0 { // not even the owner notice: the booking is no longer confirmed
		t.Errorf("%d mails: %+v", n, rec.all())
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE sent_at IS NULL`); n != 0 {
		t.Errorf("%d rows left open", n)
	}
}

func TestPGMailWaitsWhenTheTimeZoneDoesNotLoad(t *testing.T) {
	e, rec := mailSalon(t)
	bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	e.settings = `{"timezone":"Mars/Olympus"}`
	mailCron(time.Minute)
	if len(rec.all()) != 0 || count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE sent_at IS NULL AND attempts = 0`) != 2 {
		t.Errorf("%d mails sent with a time zone that does not load", len(rec.all()))
	}
}

func TestPGPruneMail(t *testing.T) {
	e, _ := mailSalon(t)
	seed(t, e, `INSERT INTO sbk_mail_queue (kind, ref, to_email, sent_at, attempts) VALUES
      ('confirmation', '1', 'a@example.test', now() - interval '31 days', 1),
      ('confirmation', '2', 'a@example.test', now() - interval '29 days', 1),
      ('confirmation', '3', 'a@example.test', NULL, 10)`)
	seed(t, e, `UPDATE sbk_mail_queue SET send_after = now() - interval '31 days' WHERE ref = '3'`)
	mailCron(time.Minute)
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE ref = '2'`); n != 1 {
		t.Error("a row sent 29 days ago was pruned")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE ref IN ('1', '3')`); n != 0 {
		t.Errorf("%d old rows kept", n)
	}
}

// TestPGTestVisitGetsItsReminder: the test visit of a treatment is claimed
// for a reminder and the reminder goes out, for the test and not the
// treatment, without the treatment's links.
func TestPGTestVisitGetsItsReminder(t *testing.T) {
	e := prereqSalon(t)
	e.settings = mailSettings
	rec := withMail(t)
	const ana = "ana@example.test"
	hold := postHold(t, holdForm([]string{"colour"}, "1", "2027-01-15", holdSlot, raceFormToken(t)))
	done := postDetails(t, detailsForm(hold.Query().Get("t"), url.Values{"email": {ana}, "test_start": {"2027-01-12T09:00:00Z"}}))
	if done.Path != pathConfirmed {
		t.Fatalf("details = %s", done)
	}
	mailCron(time.Minute)
	at(t, "2027-01-11T10:00:00Z") // 23 hours before the test, 4 days before the treatment
	mailCron(time.Minute)
	mailCron(time.Minute)
	got := rec.to(ana, "Reminder: ")
	if len(got) != 1 {
		t.Fatalf("%d reminders, want 1 (the test visit's)", len(got))
	}
	if !strings.Contains(got[0].Subject, "Tue 12 Jan") || !strings.Contains(got[0].Text, "Hello Ana,") || strings.Contains(got[0].Text, "/my-appointment") {
		t.Errorf("reminder:\n%s\n%s", got[0].Subject, got[0].Text)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'reminder' AND sent_at IS NOT NULL`); n != 1 {
		t.Errorf("%d reminder rows done, want 1", n)
	}
}

// The cancelled mail says what became of the deposit, from the rows as they
// are when it is composed.
func TestCancelledMailSaysWhatHappenedToTheDeposit(t *testing.T) {
	for name, c := range map[string]struct {
		extra, want string
	}{
		"outside the window": {"", "Your deposit of 20 EUR is refunded to your card."},
		"inside the window":  {`"cancel_window_hours":336`, "As agreed, your deposit of 20 EUR is kept."},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, tok, id := confirmedDeposit(t, c.extra)
			cancelAt(t, tok)
			env, err := loadMailEnv()
			if err != nil {
				t.Fatal(err)
			}
			m, ok, err := compose(mailCancelled, itoa(id), "ana@example.test", env)
			if err != nil || !ok || !strings.Contains(m.Text, c.want) || !strings.Contains(m.HTML, c.want) {
				t.Errorf("mail = %+v %v %v, want %q", m, ok, err, c.want)
			}
		})
	}
	// A booking with no deposit says nothing about one.
	e := holdSalon(t)
	id := heldBooking(t, e, []string{"cut"}, "1", holdSlot, 1)
	if _, err := confirmBooking(id, ""); err != nil {
		t.Fatal(err)
	}
	if ok, err := cancelBooking(id, "", false); !ok || err != nil {
		t.Fatal(ok, err)
	}
	env, _ := loadMailEnv()
	m, ok, err := compose(mailCancelled, itoa(id), "guest1@example.test", env)
	if err != nil || !ok || strings.Contains(m.Text, "deposit") {
		t.Errorf("plain mail = %+v %v %v", m, ok, err)
	}
}

const feeClient = "Ana@Example.test"

// feeMailSalon is a no-show card booking with mail recorded.
func feeMailSalon(t *testing.T) (*pgEnvT, *fakeStripe, *sentMail, int64) {
	t.Helper()
	e, fs, id := noShowSalon(t)
	e.settings = withKeys(mailSettings)
	return e, fs, withMail(t), id
}

func TestPaymentLinkMailSentOnce(t *testing.T) {
	_, fs, rec, id := feeMailSalon(t)
	fs.failPath(paymentIntents, 402, scaBody)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeLinkSent {
		t.Fatalf("result = %+v", res)
	}
	mailCron(time.Minute)
	mailCron(time.Minute)
	got := rec.to(feeClient, "Please confirm the no-show fee for your visit on")
	if len(got) != 1 {
		t.Fatalf("%d payment_link mails: %+v", len(got), rec.all())
	}
	m := got[0]
	for _, want := range []string{"a no-show fee of 30 EUR applies", "https://checkout.stripe.com/c/pay/cs_test_fake", "Hello Ana,"} {
		if !strings.Contains(m.Text, want) || !strings.Contains(m.HTML, want) {
			t.Errorf("mail lacks %q:\n%s", want, m.Text)
		}
	}
	if strings.Contains(m.Text, "my-appointment") || strings.Contains(m.Text, "pm_") || strings.Contains(m.Text, "cus_") {
		t.Errorf("mail carries a manage link or a Stripe id:\n%s", m.Text)
	}
}

func TestPaymentLinkMailSkippedWhenPaidOrLapsed(t *testing.T) {
	for name, sql := range map[string]string{
		"paid":   `UPDATE sbk_payments SET status = 'paid' WHERE kind = 'fee'`,
		"lapsed": `UPDATE sbk_payments SET session_expires_at = '2027-01-01 11:00:00+00' WHERE kind = 'fee'`,
	} {
		t.Run(name, func(t *testing.T) {
			e, fs, rec, id := feeMailSalon(t)
			fs.failPath(paymentIntents, 402, scaBody)
			if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeLinkSent {
				t.Fatalf("result = %+v", res)
			}
			seed(t, e, sql)
			mailCron(time.Minute)
			if got := rec.to(feeClient, "Please confirm"); len(got) != 0 {
				t.Errorf("sent: %+v", got)
			}
			if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'payment_link' AND sent_at IS NOT NULL`); n != 1 {
				t.Error("the skipped row is not closed")
			}
		})
	}
}

func TestNoShowFeeMailAfterCharge(t *testing.T) {
	_, _, rec, id := feeMailSalon(t)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeCharged {
		t.Fatalf("result = %+v", res)
	}
	mailCron(time.Minute)
	mailCron(time.Minute)
	got := rec.to(feeClient, "No-show fee for your visit on")
	if len(got) != 1 || !strings.Contains(got[0].Text, "a no-show fee of 30 EUR was charged to your saved card.") {
		t.Fatalf("mails = %+v", rec.all())
	}
	if strings.Contains(got[0].Text, "pi_") || strings.Contains(got[0].Text, "card ending") {
		t.Errorf("card or Stripe details in the mail:\n%s", got[0].Text)
	}
}

func TestNoShowFeeMailNotSentUnlessPaid(t *testing.T) {
	e, _, rec, id := feeMailSalon(t)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeCharged {
		t.Fatalf("result = %+v", res)
	}
	seed(t, e, `UPDATE sbk_payments SET status = 'refund_due' WHERE kind = 'fee'`)
	mailCron(time.Minute)
	if got := rec.to(feeClient, "No-show fee"); len(got) != 0 {
		t.Errorf("sent: %+v", got)
	}
}

// The video link of a video booking is on the confirmed page, the manage
// page and the confirmation and reminder mails only. It is not in the changed
// mail, the owner notice, the calendar file, the admin replies or the pages of
// an in-person booking.
func TestPGVideoLinkPlaces(t *testing.T) {
	const link = "https://meet.example/room-priya"
	const ana = "ana@example.test"
	e := videoSalon(t, "video")
	e.settings = mailSettings
	rec := withMail(t)
	sealed, err := sealStaff(1, link)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE sbk_staff SET video_link = $1 WHERE id = 1`, sealed)
	seed(t, e, `UPDATE sbk_services SET mode = 'in_person' WHERE service_id = 'colour'`)
	tok, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, ana, nil)
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND mode = 'video'`, id); n != 1 {
		t.Fatal("not a video booking")
	}

	mailCron(time.Minute)
	conf := rec.to(ana, "Your appointment on")
	if len(conf) != 1 || !strings.Contains(conf[0].Text, "Join by video: "+link) || !strings.Contains(conf[0].HTML, `href="`+link+`"`) {
		t.Fatalf("the confirmation lacks the link: %v", conf)
	}
	if n := len(rec.to(ownerMail, "New booking: ")); n != 1 || strings.Contains(rec.to(ownerMail, "New booking: ")[0].Text+rec.to(ownerMail, "New booking: ")[0].HTML, "meet.example") {
		t.Error("the owner notice is missing or carries the link")
	}

	at(t, "2027-01-14T10:01:00Z")
	mailCron(time.Minute)
	if rem := rec.to(ana, "Reminder: "); len(rem) != 1 || !strings.Contains(rem[0].Text, link) {
		t.Errorf("the reminder lacks the link: %v", rem)
	}

	at(t, "2027-01-10T09:00:00Z")
	if u := postManage(t, routeMove, moveForm(tok, "2027-01-15T12:00:00Z")); u.Query().Get("step") != stepMoved {
		t.Fatalf("move = %s", u)
	}
	mailCron(time.Minute)
	if ch := rec.to(ana, "Your appointment moved to"); len(ch) != 1 || strings.Contains(ch[0].Text+ch[0].HTML, "meet.example") {
		t.Errorf("the changed mail is missing or carries the link: %v", ch)
	}

	// Pages: the confirmed and manage pages of this booking carry it.
	for _, path := range []string{pathConfirmed, pathManage} {
		if page := renderPath(t, path, map[string]string{"t": tok}); !strings.Contains(contentJSON(page), link) {
			t.Errorf("%s lacks the link", path)
		}
	}

	// Nowhere else: the calendar file and the admin replies.
	key := mustKey(t)
	secret, _ := verifyToken(key, kindBooking, tok)
	idText := itoa(id)
	for name, r := range map[string]sdk.HTTPRequest{
		"ics":      icsReq(signCode(key, kindICS, secret)),
		"staff":    {Method: http.MethodGet, Path: "/admin/staff", Pattern: "/admin/staff", User: asOwner},
		"detail":   {Method: http.MethodGet, Path: "/admin/bookings/" + idText, Pattern: "/admin/bookings/{id}", PathValues: map[string]string{"id": idText}, User: asOwner},
		"bookings": {Method: http.MethodGet, Path: "/admin/exports/bookings.csv", Pattern: "/admin/exports/bookings.csv", User: asOwner},
		"clients":  {Method: http.MethodGet, Path: "/admin/exports/clients.csv", Pattern: "/admin/exports/clients.csv", User: asOwner},
	} {
		res, err := serve(r)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Contains(res.Body, "meet.example") {
			t.Errorf("%s carries the video link", name)
		}
		if name == "ics" && res.Status != http.StatusOK {
			t.Errorf("ics = %d", res.Status)
		}
	}

	// Another booking of the same person, in person, has no link on its pages.
	tok2, _ := bookOnline(t, e, []string{"colour"}, "1", "2027-01-15T14:00:00Z", "bo@example.test", nil)
	for _, path := range []string{pathConfirmed, pathManage} {
		if page := renderPath(t, path, map[string]string{"t": tok2}); strings.Contains(contentJSON(page), "meet.example") {
			t.Errorf("an in-person booking's %s carries the link", path)
		}
	}
}

// formKey is a well-formed link key for the tests.
const formKey = "pik1_AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8"

// A service with a form puts the form link in the confirmation, the move and
// the reminder, all private; the cancelled mail has neither; the owner notice
// and the calendar file never carry the link.
func TestPGMailFormLinkAndPrivate(t *testing.T) {
	e, rec := mailSalon(t)
	e.settings = `{"contact_email":"` + ownerMail + `","timezone":"Europe/Paris","intake_link_key":"` + formKey + `"}`
	seed(t, e, `UPDATE sbk_services SET intake_form = 'first-visit' WHERE service_id = 'cut'`)
	const ana = "ana@example.test"
	tok, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, ana, nil)
	mailCron(time.Minute)
	mailCron(time.Minute)
	conf := rec.to(ana, "Your appointment on")
	if len(conf) != 1 || !conf[0].Private || !strings.Contains(conf[0].Text, "Fill in your form: "+testOrigin+"/p/patient-intake/start?v=1&d=") ||
		!strings.Contains(conf[0].Text, "Skip this if you have done it.") {
		t.Fatalf("confirmation:\n%+v", conf)
	}
	if strings.Contains(conf[0].Subject, "Ana") || strings.Contains(conf[0].Text, "ana@example.test") {
		t.Errorf("name or email in the clear:\n%s\n%s", conf[0].Subject, conf[0].Text)
	}
	if o := rec.to(ownerMail, "New booking: "); len(o) != 1 || o[0].Private || strings.Contains(o[0].Text, "start?v=1") {
		t.Errorf("owner notice: %+v", o)
	}
	for _, path := range []string{pathConfirmed, pathManage} {
		page := contentJSON(renderPath(t, path, map[string]string{"t": tok}))
		if !strings.Contains(page, "start?v=1") || strings.Contains(page, "ana@example.test") {
			t.Errorf("%s: form link missing or email shown", path)
		}
	}
	b := &flowBooking{}
	if err := dbJSON(bookingByIDSQL, &b, id); err != nil || b.IntakeForm != "first-visit" {
		t.Fatalf("loader: %+v %v", b, err)
	}
	b.Secret = "s"
	if strings.Contains(writeICS(b, defaultSettings(), "h", time.Now()), "start?v=1") {
		t.Error("the calendar file carries the form link")
	}
	at(t, "2027-01-14T10:01:00Z")
	mailCron(time.Minute)
	mailCron(time.Minute)
	if r := rec.to(ana, "Reminder: "); len(r) != 1 || !r[0].Private || !strings.Contains(r[0].Text, "Fill in your form") {
		t.Errorf("reminder: %+v", r)
	}
	if u := postManage(t, routeCancel, url.Values{"t": {tok}}); u.Query().Get("step") != stepCancelled {
		t.Fatalf("cancel = %s", u)
	}
	mailCron(time.Minute)
	mailCron(time.Minute)
	all := rec.to(ana, "Your appointment on")
	last := all[len(all)-1]
	if !strings.HasSuffix(last.Subject, "is cancelled") || last.Private || strings.Contains(last.Text, "Fill in your form") {
		t.Errorf("cancelled mail: private %v\n%s", last.Private, last.Text)
	}
}

// A plain booking has no link and no private key; a form service without a
// link key has no link either, but is still private.
func TestPGMailPlainBookingAndNoKey(t *testing.T) {
	e, rec := mailSalon(t)
	const ana = "ana@example.test"
	bookOnline(t, e, []string{"cut"}, "1", holdSlot, ana, nil)
	mailCron(time.Minute)
	mailCron(time.Minute)
	if c := rec.to(ana, "Your appointment on"); len(c) != 1 || c[0].Private || rec.privateKeys != 0 || strings.Contains(c[0].Text, "Fill in your form") {
		t.Errorf("plain booking: %+v, %d private keys", c, rec.privateKeys)
	}
}

// A form service without a link key has no link, but is still private.
func TestPGMailFormWithoutKey(t *testing.T) {
	e, rec := mailSalon(t)
	const ana = "ana@example.test"
	seed(t, e, `UPDATE sbk_services SET intake_form = 'first-visit' WHERE service_id = 'cut'`)
	bookOnline(t, e, []string{"cut"}, "1", holdSlot, ana, nil)
	mailCron(time.Minute)
	mailCron(time.Minute)
	if c := rec.to(ana, "Your appointment on"); len(c) != 1 || !c[0].Private || strings.Contains(c[0].Text, "Fill in your form") {
		t.Errorf("no key: %+v", c)
	}
}
