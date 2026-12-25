package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const mailSettings = `{"hotel_name":"Casa Azul","contact_email":"desk@hotel.example","phone":"+34 600 111 222","address":"1 Plaza Mayor, Madrid",` +
	`"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12"}`

// mailHostT is flowHost plus an in-memory mail queue (the statements of
// mail.go and enqueueMail) and a mail.send that records and can fail.
type mailHostT struct {
	*flowHostT
	queue   []*queuedMail
	backoff map[int64]bool // entries hidden until advance()
	nextID  int64
	sent    []outMail
	sendErr func(n int) error // n is the 1-based send attempt
	attempt int
	marked  int // mailed_at updates
	bodies  map[int64]string
}

func newMailHost(t *testing.T) *mailHostT {
	h := &mailHostT{flowHostT: flowHost(t), backoff: map[int64]bool{}, bodies: map[int64]string{}}
	h.settings = mailSettings
	h.booking = ""
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "UPDATE stay_bookings SET status = 'expired'"):
			return `[]`, nil
		case strings.Contains(c.sql, "'balance_reminder'") || strings.Contains(c.sql, "'owner_balance_unpaid'"):
			return `null`, nil // the balance steps: nothing is due
		case c.sql == homeTypesSQL:
			return `[]`, nil // a hotel: no whole home
		case strings.Contains(c.sql, "stay_checkin"):
			return `[]`, nil // the pre-arrival claim: nothing is due
		case strings.Contains(c.sql, "FROM stay_bookings b"):
			if cell, ok := h.bodies[c.args[0].(int64)]; ok {
				return cell, nil
			}
			return `null`, nil
		case strings.Contains(c.sql, "INSERT INTO stay_mail_queue"):
			kind, ref := c.args[0].(string), c.args[1].(int64)
			for _, q := range h.queue {
				if q.Kind == kind && q.RefID == ref {
					return `null`, nil
				}
			}
			h.nextID++
			h.queue = append(h.queue, &queuedMail{ID: h.nextID, Kind: kind, RefID: ref, Payload: c.args[2].(string)})
			return `null`, nil
		case strings.Contains(c.sql, "FROM stay_mail_queue WHERE next_at"):
			for _, q := range h.queue {
				if !h.backoff[q.ID] {
					h.backoff[q.ID] = true // leased
					cp := *q
					return jsonText(cp), nil
				}
			}
			return `null`, nil
		case strings.Contains(c.sql, "DELETE FROM stay_mail_queue"):
			for i, q := range h.queue {
				if q.ID == c.args[0].(int64) {
					h.queue = append(h.queue[:i], h.queue[i+1:]...)
					break
				}
			}
			return `null`, nil
		case strings.Contains(c.sql, "UPDATE stay_mail_queue SET attempts"):
			for _, q := range h.queue {
				if q.ID == c.args[0].(int64) {
					q.Attempts++
				}
			}
			return `null`, nil
		case strings.Contains(c.sql, "SET mailed_at"):
			h.marked++
			return `null`, nil
		}
		return inner(c)
	}
	db := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnMailSend {
			return db(fn, args, out)
		}
		a := args.(map[string]any)
		h.attempt++
		if h.sendErr != nil {
			if err := h.sendErr(h.attempt); err != nil {
				return err
			}
		}
		h.sent = append(h.sent, outMail{To: a["to"].([]string)[0], Subject: a["subject"].(string), Text: a["text"].(string), HTML: a["html"].(string)})
		if _, ok := a["reply_to"]; ok {
			t.Error("mail.send has no reply_to")
		}
		return nil
	}
	return h
}

// advance makes every backed-off entry due again.
func (h *mailHostT) advance() { h.backoff = map[int64]bool{} }

func (h *mailHostT) put(id int64, mods ...string) {
	cell := heldBookingCell(append([]string{`"status":"held"`, `"status":"confirmed"`,
		`"guest_name":""`, `"guest_name":"Ana Lopez"`}, mods...)...)
	cell = strings.Replace(cell, `"hold_id":7,`, `"hold_id":7,"guest_name":"Ana Lopez","guest_email":"ana@example.com","guest_phone":"+34 611","site_origin":"https://hotel.example","paid_cents":51600,`, 1)
	cell = strings.Replace(cell, `"guest_name":"","`, `"`, 1)
	h.bodies[id] = cell
}

func (h *mailHostT) drain(t *testing.T) {
	t.Helper()
	if err := drainMail(func() bool { return false }, 100); err != nil {
		t.Fatal(err)
	}
}

func TestMailOncePerEvent(t *testing.T) {
	h := newMailHost(t)
	h.put(4)
	for range 3 { // a replayed completion queues the same mail again
		if err := enqueueMail(mailConfirm, 4, ""); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.queue) != 1 {
		t.Fatalf("%d queued", len(h.queue))
	}
	h.drain(t)
	h.drain(t)
	if len(h.sent) != 1 || len(h.queue) != 0 || h.marked != 1 {
		t.Fatalf("sent %d queued %d marked %d", len(h.sent), len(h.queue), h.marked)
	}
	m := h.sent[0]
	if m.To != "ana@example.com" || m.Subject != "Booking confirmed AB-2345" {
		t.Errorf("mail = %q %q", m.To, m.Subject)
	}
	tok := signCode(testKeyBytes(), kindBooking, detailSecret)
	ics := signCode(testKeyBytes(), kindICS, detailSecret)
	for _, want := range []string{"Hello Ana,", "Your booking AB-2345 is confirmed.", "Sat 19 to Tue 22 Jun", "EUR 516.00", "Paid: EUR 516.00",
		"Check-in: from 15:00", "Check-out: by 11:00", "https://hotel.example/my-booking?t=" + tok, "https://hotel.example/p/stay-booking/ics/" + ics,
		"Free cancellation until 5 Jun.", "online check-in"} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("text lacks %q:\n%s", want, m.Text)
		}
	}
	if strings.Contains(m.Subject, tok) || !strings.Contains(m.HTML, `<a href="https://hotel.example/my-booking?t=`) {
		t.Errorf("subject %q html %s", m.Subject, m.HTML)
	}
	// Already mailed: a confirmation that comes again sends nothing.
	h.put(4, `"hold_id":7`, `"hold_id":7,"mailed_at":"2027-01-01T12:00:00Z"`)
	_ = enqueueMail(mailConfirm, 4, "")
	h.drain(t)
	if len(h.sent) != 1 {
		t.Errorf("%d mails after a second confirmation", len(h.sent))
	}
}

func TestMailRetryNoDuplicate(t *testing.T) {
	h := newMailHost(t)
	h.put(4)
	h.sendErr = func(n int) error {
		if n == 1 {
			return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "smtp down ana@example.com"}
		}
		return nil
	}
	_ = enqueueMail(mailConfirm, 4, "")
	h.drain(t)
	if len(h.sent) != 0 || len(h.queue) != 1 || h.queue[0].Attempts != 1 {
		t.Fatalf("after the failure: sent %d queue %+v", len(h.sent), h.queue)
	}
	h.drain(t) // backed off: not due yet
	if h.attempt != 1 {
		t.Errorf("retried at once: %d attempts", h.attempt)
	}
	h.advance()
	h.drain(t)
	h.advance()
	h.drain(t)
	if len(h.sent) != 1 || len(h.queue) != 0 || h.marked != 1 {
		t.Errorf("sent %d queue %d marked %d", len(h.sent), len(h.queue), h.marked)
	}
}

func TestMailGivesUpAfterTenAttempts(t *testing.T) {
	h := newMailHost(t)
	h.put(4)
	h.sendErr = func(int) error { return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "bad"} }
	_ = enqueueMail(mailConfirm, 4, "")
	for range maxMailAttempts + 1 {
		h.advance()
		h.drain(t)
	}
	if len(h.queue) != 0 || h.attempt != maxMailAttempts || len(h.sent) != 0 {
		t.Errorf("queue %d attempts %d", len(h.queue), h.attempt)
	}
}

func TestNoMailBeforeConfirm(t *testing.T) {
	for _, status := range []string{"held", "expired", "cancelled", "attention"} {
		h := newMailHost(t)
		h.put(4, `"status":"confirmed"`, `"status":"`+status+`"`)
		_ = enqueueMail(mailConfirm, 4, "")
		_ = enqueueMail(mailOwnerNew, 4, "")
		h.drain(t)
		if len(h.sent) != 0 || len(h.queue) != 0 {
			t.Errorf("%s: sent %d queue %d", status, len(h.sent), len(h.queue))
		}
	}
	h := newMailHost(t) // an unknown booking
	_ = enqueueMail(mailConfirm, 99, "")
	h.drain(t)
	if len(h.sent) != 0 || len(h.queue) != 0 {
		t.Errorf("unknown booking: sent %d queue %d", len(h.sent), len(h.queue))
	}
}

func TestMailCarriesHotelContact(t *testing.T) {
	h := newMailHost(t)
	h.put(4)
	_ = enqueueMail(mailConfirm, 4, "")
	h.drain(t)
	m := h.sent[0]
	for _, part := range []string{m.Text, m.HTML} {
		for _, want := range []string{"Casa Azul", "desk@hotel.example", "600 111 222", "1 Plaza Mayor, Madrid"} {
			if !strings.Contains(part, want) {
				t.Errorf("mail lacks %q:\n%s", want, part)
			}
		}
	}
	if !strings.Contains(m.Text, "Reply to desk@hotel.example") {
		t.Errorf("no reply line:\n%s", m.Text)
	}
}

func TestCancelMailStatesRefund(t *testing.T) {
	h := newMailHost(t)
	h.put(4, `"status":"confirmed"`, `"status":"cancelled","refunded_cents":25800`)
	_ = enqueueMail(mailCancel, 4, "")
	_ = enqueueMail(mailOwnerCancel, 4, "")
	h.drain(t)
	if len(h.sent) != 2 || h.sent[0].To != "ana@example.com" || h.sent[1].To != "desk@hotel.example" {
		t.Fatalf("sent %+v", h.sent)
	}
	if !strings.Contains(h.sent[0].Text, "EUR 258.00 is refunded") || !strings.Contains(h.sent[0].Subject, "Booking cancelled AB-2345") {
		t.Errorf("guest mail:\n%s", h.sent[0].Text)
	}
	if !strings.Contains(h.sent[1].Text, "Refunded: EUR 258.00") {
		t.Errorf("owner mail:\n%s", h.sent[1].Text)
	}
	h2 := newMailHost(t)
	h2.put(4, `"status":"confirmed"`, `"status":"cancelled"`)
	_ = enqueueMail(mailCancel, 4, "")
	h2.drain(t)
	if !strings.Contains(h2.sent[0].Text, "No refund is due.") || strings.Contains(h2.sent[0].Text, "is refunded") {
		t.Errorf("non-refundable cancel mail:\n%s", h2.sent[0].Text)
	}
}

func TestOwnerMailSkippedWithoutContact(t *testing.T) {
	h := newMailHost(t)
	h.settings = keysSettings
	h.put(4)
	_ = enqueueMail(mailOwnerNew, 4, "")
	_ = enqueueMail(mailConfirm, 4, "")
	h.drain(t)
	if len(h.sent) != 1 || h.sent[0].To != "ana@example.com" || len(h.queue) != 0 {
		t.Fatalf("sent %+v queue %d", h.sent, len(h.queue))
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "owner_new skipped") || strings.Contains(h.logs[0], "@") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestDrainStopsOnRateLimit(t *testing.T) {
	h := newMailHost(t)
	for id := int64(1); id <= 3; id++ {
		h.put(id)
		_ = enqueueMail(mailConfirm, id, "")
	}
	h.sendErr = func(int) error { return &sdk.HostError{Code: sdk.ErrRateLimited, Message: "slow down"} }
	h.drain(t)
	if h.attempt != 1 || len(h.queue) != 3 || len(h.sent) != 0 {
		t.Errorf("attempts %d queue %d", h.attempt, len(h.queue))
	}
	for _, q := range h.queue {
		if q.Attempts != 0 {
			t.Errorf("a rate limit counted as a failed attempt: %+v", q)
		}
	}
	h.sendErr = nil
	h.advance()
	h.drain(t)
	if len(h.sent) != 3 || len(h.queue) != 0 {
		t.Errorf("after the limit lifted: sent %d queue %d", len(h.sent), len(h.queue))
	}
}

func TestDrainStopsWhenOver(t *testing.T) {
	h := newMailHost(t)
	for id := int64(1); id <= 3; id++ {
		h.put(id)
		_ = enqueueMail(mailConfirm, id, "")
	}
	calls := 0
	if err := drainMail(func() bool { calls++; return calls > 2 }, 100); err != nil || len(h.sent) != 2 {
		t.Errorf("sent %d err %v", len(h.sent), err)
	}
}

func TestMailEscapesGuestData(t *testing.T) {
	h := newMailHost(t)
	h.put(4, `"guest_name":"Ana Lopez"`, `"guest_name":"<script>alert(1)</script> Lopez"`)
	h.bodies[4] = strings.Replace(h.bodies[4], `"guest_name":"Ana Lopez"`, `"guest_name":"<script>alert(1)</script> Lopez"`, 1)
	_ = enqueueMail(mailConfirm, 4, "")
	_ = enqueueMail(mailAsk, 4, "Can we\r\nBcc: evil@example.com move to <b>June</b>?")
	h.drain(t)
	if len(h.sent) != 2 {
		t.Fatalf("sent %d", len(h.sent))
	}
	for _, m := range h.sent {
		if strings.Contains(m.HTML, "<script") || strings.Contains(m.HTML, "<b>") || strings.Contains(m.Subject, "\n") {
			t.Errorf("unescaped mail:\n%s", m.HTML)
		}
	}
	ask := h.sent[1]
	if ask.To != "desk@hotel.example" || strings.Contains(ask.Text, "\r") || !strings.Contains(ask.Text, "Can we  Bcc: evil@example.com move") {
		t.Errorf("ask mail to %q:\n%s", ask.To, ask.Text)
	}
}

func TestMailAlertAndLateRefund(t *testing.T) {
	h := newMailHost(t)
	h.put(4, `"status":"confirmed"`, `"status":"attention","problem":"late_payment"`)
	_ = enqueueMail(mailOwnerAlert, 4, "")
	_ = enqueueMail(mailLateRefund, 4, "")
	h.drain(t)
	if len(h.sent) != 2 || !strings.Contains(h.sent[0].Text, "refunded in full") || !strings.Contains(h.sent[1].Text, "We refunded EUR 516.00 in full") {
		t.Errorf("sent %+v", h.sent)
	}
}

func TestMailCronDrainsAndNeverFails(t *testing.T) {
	h := newMailHost(t)
	// The pre-arrival step runs only when a registration form is chosen.
	h.settings = strings.Replace(mailSettings, `{`, `{"checkin_preset":"basic",`, 1)
	h.put(4)
	_ = enqueueMail(mailConfirm, 4, "")
	mailCron(8 * time.Second)
	if len(h.sent) != 1 {
		t.Errorf("sent %d", len(h.sent))
	}
	// A database error is logged by code and does not escape.
	h.answer = func(c call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "ana@example.com"}
	}
	mailCron(8 * time.Second)
	if len(h.logs) != 5 || h.logs[0] != "stay-booking mail held failed: unavailable" || h.logs[1] != "stay-booking mail guide failed: unavailable" ||
		h.logs[2] != "stay-booking mail prearrival failed: unavailable" || h.logs[3] != "stay-booking mail balance failed: unavailable" ||
		h.logs[4] != "stay-booking mail drain failed: unavailable" {
		t.Errorf("logs = %v", h.logs)
	}
}

func homeMailHost(t *testing.T) *mailHostT {
	h := newMailHost(t)
	list := strings.Replace(homesList, `"max_adults":2,"max_children":1}},
{"id":"r2"`, `"max_adults":2,"max_children":1,"registration_number":"ESFCTU00001234567","check_in_from":"16:00","check_out_by":"10:00"}},
{"id":"r2"`, 1)
	get := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return get(fn, a)
		}
		return list, nil
	}
	return h
}

func TestConfirmMailForAHome(t *testing.T) {
	h := homeMailHost(t)
	h.put(4, `"paid_cents":51600`, `"paid_cents":15480`, `"balance_cents":0`, `"balance_cents":36120`)
	_ = enqueueMail(mailConfirm, 4, "")
	h.drain(t)
	if len(h.sent) != 1 {
		t.Fatalf("%d mails", len(h.sent))
	}
	for _, part := range []string{h.sent[0].Text, h.sent[0].HTML} {
		for _, want := range []string{"Registration no.", "ESFCTU00001234567", "To pay on arrival", "from 16:00", "by 10:00", "paid on arrival"} {
			if !strings.Contains(part, want) {
				t.Errorf("mail lacks %q:\n%s", want, part)
			}
		}
		if strings.Contains(part, "at the hotel") {
			t.Errorf("home mail says hotel:\n%s", part)
		}
	}
}

// A hotel confirmation keeps its words and makes one entry lookup; a failing
// lookup still sends the mail with the hotel words.
func TestConfirmMailHotelAndFailOpen(t *testing.T) {
	h := newMailHost(t)
	h.put(4, `"paid_cents":51600`, `"paid_cents":15480`, `"balance_cents":0`, `"balance_cents":36120`)
	_ = enqueueMail(mailConfirm, 4, "")
	before := len(h.entityCalls)
	h.drain(t)
	m := h.sent[0]
	if !strings.Contains(m.Text, "To pay at the hotel") || strings.Contains(m.Text, "Registration no.") || strings.Contains(m.Text, "from 15:00") == false {
		t.Errorf("hotel mail:\n%s", m.Text)
	}
	if n := len(h.entityCalls) - before; n != 1 {
		t.Errorf("%d entity lists for one confirmation", n)
	}

	h = homeMailHost(t)
	h.put(4, `"paid_cents":51600`, `"paid_cents":15480`, `"balance_cents":0`, `"balance_cents":36120`)
	h.entities = func(string, map[string]any) (string, error) { return "", errors.New("host down") }
	_ = enqueueMail(mailConfirm, 4, "")
	h.drain(t)
	if len(h.sent) != 1 || !strings.Contains(h.sent[0].Text, "To pay at the hotel") || strings.Contains(h.sent[0].Text, "Registration no.") {
		t.Errorf("fail open: %+v", h.sent)
	}
}

// owedMods turns the fixture booking into a confirmed whole-home stay with a
// balance of EUR 423.50 due on the given day.
func owedMods(due string, more ...string) []string {
	return append([]string{`"balance_cents":0`, `"balance_cents":42350,"balance_due":"` + due + `"`}, more...)
}

func TestBalanceMailsCompose(t *testing.T) {
	for _, c := range []struct {
		kind, payload, to, subject, text string
	}{
		{mailBalanceDue, "", "ana@example.com", "Balance due by 20 May AB-2345", "due by 20 May."},
		{mailBalanceReminder, "7", "ana@example.com", "Reminder: balance due by 20 May AB-2345", "is due in 7 days (by 20 May)."},
		{mailBalanceReminder, "1", "ana@example.com", "Reminder: balance due by 20 May AB-2345", "is due tomorrow (by 20 May)."},
		{mailOwnerBalanceUnpaid, "", "desk@hotel.example", "Balance not paid AB-2345", "Nothing was cancelled."},
	} {
		h := newMailHost(t)
		due := "2027-05-20"
		if c.kind == mailOwnerBalanceUnpaid {
			due = "2020-05-20" // overdue
		}
		h.put(4, owedMods(due)...)
		_ = enqueueMail(c.kind, 4, c.payload)
		h.drain(t)
		if len(h.sent) != 1 {
			t.Fatalf("%s: sent %d", c.kind, len(h.sent))
		}
		m := h.sent[0]
		if m.To != c.to || !strings.Contains(m.Subject, c.subject) || !strings.Contains(m.Text, c.text) || !strings.Contains(m.Text, "EUR 423.50") {
			t.Errorf("%s:\nto %s subject %q\n%s", c.kind, m.To, m.Subject, m.Text)
		}
		if c.to != "desk@hotel.example" && !strings.Contains(m.Text, "Pay the balance: https://hotel.example/my-booking?") {
			t.Errorf("%s: no manage link:\n%s", c.kind, m.Text)
		}
	}
	h := newMailHost(t)
	h.put(4, `"balance_cents":0`, `"balance_cents":0,"balance_due":"2027-05-20","balance_paid_at":"2027-05-01T10:00:00Z"`)
	_ = enqueueMail(mailBalancePaid, 4, "42350") // the booking's balance is 0 once paid; the payload keeps the amount
	h.drain(t)
	if len(h.sent) != 1 || !strings.Contains(h.sent[0].Text, "We received the balance of EUR 423.50") {
		t.Errorf("balance_paid: %+v", h.sent)
	}
}

// A refunded balance payment is told as that, with its own amount, not as the
// deposit of a room that was released.
func TestBalanceRefundMail(t *testing.T) {
	h := newMailHost(t)
	h.put(4, `"status":"confirmed"`, `"status":"cancelled"`)
	_ = enqueueMail(mailLateRefund, 4, balanceRefundPrefix+"30000")
	h.drain(t)
	if len(h.sent) != 1 {
		t.Fatalf("sent %d", len(h.sent))
	}
	text := h.sent[0].Text
	if !strings.Contains(text, "for the balance of booking") || !strings.Contains(text, "EUR 300.00") || strings.Contains(text, "room was released") {
		t.Errorf("text:\n%s", text)
	}
}

func TestBalanceMailsSkipped(t *testing.T) {
	paid := `"balance_due":"2027-05-20","balance_paid_at":"2027-05-01T10:00:00Z"`
	for name, c := range map[string]struct {
		kind string
		mods []string
	}{
		"due, paid":              {mailBalanceDue, []string{`"balance_cents":0`, `"balance_cents":42350,` + paid}},
		"reminder, cancelled":    {mailBalanceReminder, owedMods("2027-05-20", `"status":"confirmed"`, `"status":"cancelled"`)},
		"due, no balance date":   {mailBalanceDue, nil},
		"paid, not paid":         {mailBalancePaid, owedMods("2027-05-20")},
		"owner, not yet overdue": {mailOwnerBalanceUnpaid, owedMods("2099-05-20")},
		"owner, balance is paid": {mailOwnerBalanceUnpaid, []string{`"balance_cents":0`, `"balance_cents":42350,` + paid}},
		"owner, no balance date": {mailOwnerBalanceUnpaid, nil},
	} {
		h := newMailHost(t)
		h.put(4, c.mods...)
		_ = enqueueMail(c.kind, 4, "7")
		h.drain(t)
		if len(h.sent) != 0 {
			t.Errorf("%s: sent %d mails: %+v", name, len(h.sent), h.sent[0])
		}
	}
	h := newMailHost(t)
	h.settings = strings.Replace(mailSettings, `"contact_email":"desk@hotel.example",`, "", 1)
	h.put(4, owedMods("2020-05-20")...)
	_ = enqueueMail(mailOwnerBalanceUnpaid, 4, "")
	h.drain(t)
	if len(h.sent) != 0 {
		t.Errorf("owner mail without a contact email was sent: %+v", h.sent)
	}
}

func TestConfirmMailSaysBalanceDueBy(t *testing.T) {
	h := newMailHost(t)
	h.put(4, owedMods("2027-05-20", `"paid_cents":51600`, `"paid_cents":9000`)...)
	_ = enqueueMail(mailConfirm, 4, "")
	h.drain(t)
	if m := h.sent[0].Text; !strings.Contains(m, "Balance due by 20 May: EUR 423.50") || strings.Contains(m, "To pay") {
		t.Errorf("confirmation:\n%s", m)
	}
}
