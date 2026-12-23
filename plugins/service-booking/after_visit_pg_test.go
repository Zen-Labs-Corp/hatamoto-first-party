package main

import (
	"strings"
	"testing"
	"time"
)

const afterVisitSettings = `{"contact_email":"` + ownerMail + `","timezone":"Europe/Paris","after_visit_email":true,"review_url":"https://reviews.example/kelford"}`

// afterVisitBooking seeds a client and a booking of the given status that
// ended at ends; parent is the id of the booking it is a test visit of, or 0.
func afterVisitBooking(t *testing.T, e *pgEnvT, name, status, ends string, parent int64) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO sbk_clients (name, email) VALUES ($1, $1 || '@example.test')`, name)
	client := count(t, e, `SELECT id FROM sbk_clients WHERE name = $1`, name)
	seed(t, e, `INSERT INTO sbk_bookings (ref, client_id, staff_id, status, starts_at, ends_at, source, parent_booking_id)
      VALUES ('V' || lpad($1::bigint::text, 7, '0'), $1::bigint, 1, $2, $3::timestamptz - interval '1 hour', $3::timestamptz, 'phone', NULLIF($4::bigint, 0))`,
		client, status, ends, parent)
	return count(t, e, `SELECT id FROM sbk_bookings WHERE client_id = $1`, client)
}

// One mail per finished visit, once across cron runs, only inside the look-back
// and never for a visit that did not take place or a test visit.
func TestPGAfterVisitQueuedOnce(t *testing.T) {
	e, rec := mailSalon(t)
	e.settings = afterVisitSettings
	at(t, "2027-01-20T12:00:00Z")
	ok := afterVisitBooking(t, e, "ok", "confirmed", "2027-01-20T09:00:00Z", 0)
	done := afterVisitBooking(t, e, "done", "done", "2027-01-19T09:00:00Z", 0)
	afterVisitBooking(t, e, "fresh", "confirmed", "2027-01-20T11:00:00Z", 0) // ended 1 h ago: too early
	afterVisitBooking(t, e, "old", "done", "2027-01-15T09:00:00Z", 0)        // 5 days ago: past the look-back
	afterVisitBooking(t, e, "noshow", "no_show", "2027-01-20T09:00:00Z", 0)
	afterVisitBooking(t, e, "cancelled", "cancelled", "2027-01-20T09:00:00Z", 0)
	afterVisitBooking(t, e, "test", "confirmed", "2027-01-20T09:00:00Z", ok)

	mailCron(time.Minute)
	mailCron(time.Minute)
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'after_visit'`); n != 2 {
		t.Fatalf("%d after-visit rows, want 2", n)
	}
	for _, id := range []int64{ok, done} {
		if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'after_visit' AND ref = $1 AND sent_at IS NOT NULL`, itoa(id)); n != 1 {
			t.Errorf("booking %d: %d sent rows, want 1", id, n)
		}
	}
	got := rec.to("ok@example.test", "Thank you for your visit")
	if len(got) != 1 || !strings.Contains(got[0].Text, "https://reviews.example/kelford") {
		t.Fatalf("mails to ok = %v", got)
	}
	if len(rec.all()) != 2 {
		t.Errorf("%d mails sent, want 2", len(rec.all()))
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE after_visit_queued_at IS NOT NULL`); n != 2 {
		t.Errorf("%d bookings claimed, want 2", n)
	}
}

// Nothing is queued unless both the setting and the review address are set.
func TestPGAfterVisitNeedsBothSettings(t *testing.T) {
	for name, settings := range map[string]string{
		"off":    `{"after_visit_email":false,"review_url":"https://reviews.example/kelford","timezone":"Europe/Paris"}`,
		"no url": `{"after_visit_email":true,"review_url":"","timezone":"Europe/Paris"}`,
		"http":   `{"after_visit_email":true,"review_url":"http://reviews.example/kelford","timezone":"Europe/Paris"}`,
	} {
		t.Run(name, func(t *testing.T) {
			e, rec := mailSalon(t)
			e.settings = settings
			at(t, "2027-01-20T12:00:00Z")
			afterVisitBooking(t, e, "ok", "confirmed", "2027-01-20T09:00:00Z", 0)
			mailCron(time.Minute)
			if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'after_visit'`); n != 0 || len(rec.all()) != 0 {
				t.Errorf("%d rows queued, %d mails sent", n, len(rec.all()))
			}
			if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE after_visit_queued_at IS NOT NULL`); n != 0 {
				t.Error("a booking was claimed")
			}
		})
	}
}
