package main

import (
	"strings"
	"testing"
	"time"
)

// paidDayPurchase seeds a paid purchase of n booked desk days for a customer
// and returns the booking ids in date order. The room's arrival text is set.
func paidDayPurchase(t *testing.T, e *pgEnvT, d deskDays, cust int64, n int, arrival string) (purchase int64, bookings []int64) {
	t.Helper()
	seed(t, e, `UPDATE cb_rooms SET arrival_text = NULLIF($2, '') WHERE id = $1`, d.room, arrival)
	seed(t, e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, paid_at, credits)
		VALUES ($1, $2, $3, 'EUR', 'stripe', 'paid', now(), $4)`, cust, d.product, 2500*n, n)
	purchase = count(t, e, `SELECT max(id) FROM cb_purchases`)
	for i := range n {
		seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source, purchase_id, hold_id, reminder_queued_at)
			SELECT id, $2, starts_at, ends_at, 'booked', 'card', $3, $3, now() FROM cb_sessions WHERE id = $1`, d.sessions[i], cust, purchase)
		bookings = append(bookings, count(t, e, `SELECT max(id) FROM cb_bookings`))
	}
	return purchase, bookings
}

func TestDayBookedMailListsDatesAndArrival(t *testing.T) {
	e := openPG(t)
	bh := withBookHost(t)
	d := seedDeskDays(t, e, 2, 4)
	c := addCustomer(t, e, true)
	_, bk := paidDayPurchase(t, e, d, c, 2, "Ring the bell at door 4.")
	seed(t, e, `INSERT INTO cb_mail_queue (kind, ref_id) VALUES ('booked', $1)`, bk[0])
	mailCron(time.Minute)
	sent := bh.sent()
	if len(sent) != 1 {
		t.Fatalf("%d mails, want one", len(sent))
	}
	for i := range d.dates {
		day, _ := time.Parse(dayLayout, d.dates[i])
		if want := "Day: " + day.Format("Mon 2 Jan"); !strings.Contains(sent[0].Text, want) {
			t.Errorf("mail lacks %q:\n%s", want, sent[0].Text)
		}
	}
	if !strings.Contains(sent[0].Text, "Arrival\nRing the bell at door 4.") {
		t.Errorf("mail lacks the arrival block:\n%s", sent[0].Text)
	}
	if strings.Contains(sent[0].Text, "Cancel free until") {
		t.Error("a day mail names the class cancel window")
	}
	if strings.Contains(sent[0].Text, "Class:") {
		t.Errorf("a day mail says Class:\n%s", sent[0].Text)
	}
	if !strings.Contains(sent[0].Text, "Booking: ") {
		t.Errorf("a day mail lacks the Booking line:\n%s", sent[0].Text)
	}
}

func TestDayBookedMailArrivalDefault(t *testing.T) {
	e := openPG(t)
	bh := withBookHost(t)
	e.settings = `{"arrival_default":"Reception is on the first floor."}`
	d := seedDeskDays(t, e, 1, 4)
	c := addCustomer(t, e, true)
	_, bk := paidDayPurchase(t, e, d, c, 1, "")
	seed(t, e, `INSERT INTO cb_mail_queue (kind, ref_id) VALUES ('booked', $1)`, bk[0])
	mailCron(time.Minute)
	if sent := bh.sent(); len(sent) != 1 || !strings.Contains(sent[0].Text, "Arrival\nReception is on the first floor.") {
		t.Errorf("mails %+v, want the default arrival text", sent)
	}
}

func TestClassBookedMailHasNoArrival(t *testing.T) {
	m := newMailPG(t)
	seed(t, m.e, `UPDATE cb_rooms SET arrival_text = 'Secret door code'`)
	m.e.settings = `{"arrival_default":"Secret default"}`
	m.book(t, 72*time.Hour)
	mailCron(time.Minute)
	sent := m.bh.sent()
	if len(sent) != 1 || strings.Contains(sent[0].Text, "Arrival") || strings.Contains(sent[0].Text, "Secret") {
		t.Errorf("a class booked mail carries arrival info: %+v", sent)
	}
}

func TestBookingFailedRefundedMail(t *testing.T) {
	e := openPG(t)
	bh := withBookHost(t)
	d := seedDeskDays(t, e, 1, 4)
	c := addCustomer(t, e, true)
	_, bk := paidDayPurchase(t, e, d, c, 1, "Secret door code")
	seed(t, e, `UPDATE cb_bookings SET status = 'cancelled', refund_state = 'done', refund_cents = 2500 WHERE id = $1`, bk[0])
	seed(t, e, `INSERT INTO cb_mail_queue (kind, ref_id) VALUES ('booking_failed_refunded', $1)`, bk[0])
	mailCron(time.Minute)
	sent := bh.sent()
	if len(sent) != 1 || !strings.HasPrefix(sent[0].Subject, "Refunded:") || !strings.Contains(sent[0].Text, "Refunded: ") || !strings.Contains(sent[0].Text, "25") {
		t.Fatalf("mails %+v", sent)
	}
	if strings.Contains(sent[0].Text, "Secret") || strings.Contains(sent[0].Text, "Credits left") {
		t.Errorf("the refund mail carries arrival info or credits:\n%s", sent[0].Text)
	}
	// A booking that is not refunded sends nothing.
	seed(t, e, `UPDATE cb_bookings SET refund_state = NULL WHERE id = $1`, bk[0])
	seed(t, e, `INSERT INTO cb_mail_queue (kind, ref_id) VALUES ('booking_failed_refunded', $1) ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING`, bk[0])
	mailCron(time.Minute)
	if len(bh.sent()) != 1 {
		t.Error("a refund mail was sent for a booking with no refund")
	}
}

func TestArrivalText(t *testing.T) {
	s := defaultSettings()
	s.ArrivalDefault = "Default"
	if got := arrivalText(" Own ", s); got != "Own" {
		t.Errorf("own text: %q", got)
	}
	if got := arrivalText("  ", s); got != "Default" {
		t.Errorf("default: %q", got)
	}
	s.ArrivalDefault = ""
	if got := arrivalText("", s); got != "" {
		t.Errorf("none: %q", got)
	}
}

func TestDayBookedMailAfterDeskConversion(t *testing.T) {
	e := openPG(t)
	bh := withBookHost(t)
	d := seedDeskDays(t, e, 3, 4)
	// Push the days past the reminder window so the run does not depend on the hour of day.
	for i := range d.dates {
		day, _ := time.Parse(dayLayout, d.dates[i])
		d.dates[i] = day.AddDate(0, 0, 10).Format(dayLayout)
		seed(t, e, `UPDATE cb_sessions SET occurs_on = $1::date, starts_at = ($1::date + time '08:00') AT TIME ZONE 'UTC', ends_at = ($1::date + time '19:00') AT TIME ZONE 'UTC' WHERE id = $2`, d.dates[i], d.sessions[i])
	}
	c := addCustomer(t, e, true)
	hold := mustHold(t, c, d.dates)
	if res := convertTo(t, hold.PurchaseID, c, "desk", true); res.Reason != "ok" {
		t.Fatalf("%+v", res)
	}
	mailCron(time.Minute)
	sent := bh.sent()
	if len(sent) != 1 {
		t.Fatalf("%d mails, want one", len(sent))
	}
	for i := range d.dates {
		day, _ := time.Parse(dayLayout, d.dates[i])
		if want := "Day: " + day.Format("Mon 2 Jan"); !strings.Contains(sent[0].Text, want) {
			t.Errorf("mail lacks %q:\n%s", want, sent[0].Text)
		}
	}
	if !strings.Contains(sent[0].Text, "You pay EUR 75 at the desk.") {
		t.Errorf("mail does not owe all three days:\n%s", sent[0].Text)
	}
}
