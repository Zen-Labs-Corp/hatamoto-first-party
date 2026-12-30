package main

import (
	"strings"
	"testing"
	"time"
)

// roomMailRig is a booked room booking (2 h at 25.00) of a customer, with
// Stripe-free mail sending.
type roomMailRig struct {
	*roomRig
	bh      *bookHost
	cust    int64
	booking int64
	pur     int64
}

func newRoomMailRig(t *testing.T) *roomMailRig {
	t.Helper()
	r := newRoomRig(t)
	m := &roomMailRig{roomRig: r, bh: withBookHost(t), cust: addCustomer(t, r.e, true)}
	seed(t, r.e, `UPDATE cb_rooms SET arrival_text = 'Door code 4711' WHERE id = $1`, r.room)
	seed(t, r.e, `UPDATE cb_customers SET name = 'Lea', email = 'lea@example.test' WHERE id = $1`, m.cust)
	hold := r.hold(t, m.cust, r.at(10, 0), 120)
	if hold.Reason != "ok" {
		t.Fatalf("%+v", hold)
	}
	m.booking, m.pur = hold.BookingID, hold.PurchaseID
	seed(t, r.e, `UPDATE cb_purchases SET status = 'paid', paid_at = now() WHERE id = $1`, m.pur)
	seed(t, r.e, `UPDATE cb_bookings SET status = 'booked', hold_expires_at = NULL WHERE id = $1`, m.booking)
	return m
}

func (m *roomMailRig) send(t *testing.T, kind string, ref int64) sentMail {
	t.Helper()
	seed(t, m.e, `INSERT INTO cb_mail_queue (kind, ref_id) VALUES ($1, $2)`, kind, ref)
	mailCron(time.Minute)
	sent := m.bh.sent()
	if len(sent) != 1 {
		t.Fatalf("%s: %d mails, want 1", kind, len(sent))
	}
	return sent[0]
}

func TestRoomBookedMail(t *testing.T) {
	m := newRoomMailRig(t)
	got := m.send(t, "booked", m.booking)
	date := m.at(10, 0).Format("Mon 2 Jan")
	for _, want := range []string{"Hi Lea,", "Room: Canal Room\n", "When: " + date + ", 10:00 to 12:00\n", "Cancel free until: ", "Arrival\nDoor code 4711\n", "Add to calendar: " + testOrigin + "/p/class-booking/ics/"} {
		if !strings.Contains(got.Text, want) {
			t.Errorf("mail lacks %q:\n%s", want, got.Text)
		}
	}
	if got.Subject != "You're booked: Canal Room, "+date+", 10:00 to 12:00" {
		t.Errorf("subject %q", got.Subject)
	}
	if strings.Contains(got.Text, "Class:") || strings.Contains(got.Text, "Instructor") || strings.Contains(got.Text, "at the desk") {
		t.Errorf("mail:\n%s", got.Text)
	}
	if len(got.To) != 1 || got.To[0] != "lea@example.test" {
		t.Errorf("to %v", got.To)
	}
}

// A desk booking says what is owed; a phone booking (no purchase at all) too.
func TestRoomBookedMailOwing(t *testing.T) {
	m := newRoomMailRig(t)
	seed(t, m.e, `UPDATE cb_bookings SET source = 'desk', purchase_id = NULL WHERE id = $1`, m.booking)
	if got := m.send(t, "booked", m.booking); !strings.Contains(got.Text, "You pay EUR 50 at the desk.") {
		t.Errorf("desk converted booking:\n%s", got.Text)
	}
	seed(t, m.e, `UPDATE cb_bookings SET hold_id = NULL, price_cents = 2500 WHERE id = $1`, m.booking)
	m.bh.mails = nil
	seed(t, m.e, `DELETE FROM cb_mail_queue`)
	if got := m.send(t, "booked", m.booking); !strings.Contains(got.Text, "You pay EUR 25 at the desk.") {
		t.Errorf("phone booking:\n%s", got.Text)
	}
}

func TestRoomCancelMails(t *testing.T) {
	for kind, status := range map[string]string{"cancelled": "cancelled", "late_cancel": "late_cancelled"} {
		m := newRoomMailRig(t)
		seed(t, m.e, `UPDATE cb_bookings SET status = $2, cancelled_at = now() WHERE id = $1`, m.booking, status)
		got := m.send(t, kind, m.booking)
		if !strings.Contains(got.Text, "Room: Canal Room\n") || !strings.Contains(got.Subject, "Canal Room, "+m.at(10, 0).Format("Mon 2 Jan")+", 10:00 to 12:00") {
			t.Errorf("%s: %q\n%s", kind, got.Subject, got.Text)
		}
	}
	m := newRoomMailRig(t)
	seed(t, m.e, `UPDATE cb_bookings SET status = 'cancelled', cancelled_at = now(), refund_state = 'done', refund_cents = 5000 WHERE id = $1`, m.booking)
	got := m.send(t, "booking_failed_refunded", m.booking)
	if !strings.Contains(got.Text, "Refunded: EUR 50.00") || !strings.Contains(got.Text, "Room: Canal Room\n") {
		t.Errorf("refund mail:\n%s", got.Text)
	}
}

func TestRoomReceiptMail(t *testing.T) {
	m := newRoomMailRig(t)
	got := m.send(t, "purchase_receipt", m.pur)
	if got.Subject != "Receipt: Room booking, Canal Room" || !strings.Contains(got.Text, "Amount: EUR 50.00") || !strings.Contains(got.Text, "Room: Canal Room\n") ||
		!strings.Contains(got.Text, "10:00 to 12:00") {
		t.Errorf("receipt %q:\n%s", got.Subject, got.Text)
	}
}

// There is no reminder for a room booking, and none is queued for it.
func TestRoomNoReminder(t *testing.T) {
	m := newRoomMailRig(t)
	seed(t, m.e, `UPDATE cb_bookings SET starts_at = now() + interval '5 hours', ends_at = now() + interval '7 hours' WHERE id = $1`, m.booking)
	mailCron(time.Minute)
	if n := len(m.bh.sent()); n != 0 {
		t.Errorf("%d mails for a room booking within a day", n)
	}
	if n := count(t, m.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND reminder_queued_at IS NULL`, m.booking); n != 1 {
		t.Error("a reminder was queued for a room booking")
	}
	// A queued reminder of a room booking sends nothing and leaves the queue.
	seed(t, m.e, `INSERT INTO cb_mail_queue (kind, ref_id) VALUES ('reminder', $1)`, m.booking)
	mailCron(time.Minute)
	if n := len(m.bh.sent()); n != 0 {
		t.Errorf("%d reminder mails", n)
	}
}

// The receipt goes out after the visitor cancelled in time: it still names the
// room (it used to be "Receipt:" with nothing after it).
func TestRoomReceiptMailAfterCancel(t *testing.T) {
	m := newRoomMailRig(t)
	seed(t, m.e, `UPDATE cb_bookings SET status = 'cancelled' WHERE id = $1`, m.booking)
	got := m.send(t, "purchase_receipt", m.pur)
	if got.Subject != "Receipt: Room booking, Canal Room" || !strings.Contains(got.Text, "Amount: EUR 50.00") {
		t.Errorf("receipt %q:\n%s", got.Subject, got.Text)
	}
}
