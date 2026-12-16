package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// mailFake is a host with one queue entry and one booking. execs records the
// delete and retry statements by their text.
type mailFake struct {
	*fakeHost
	entry   string // the claim answer
	booking string // the booking answer
	execs   []call
}

func newMailFake(t *testing.T, kind string, atMostOnce bool, attempts int, booking string) *mailFake {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Lisbon","venue_name":"Osteria Marea","contact_email":"owner@example.com","phone":"555 0100","address":"1 Harbour Street"}`
	h.entities = func(string, map[string]any) (string, error) { return `{"url":"https://example.com/reserve"}`, nil }
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	m := &mailFake{fakeHost: h, booking: booking}
	m.entry = `{"id":4,"kind":"` + kind + `","booking_id":9,"at_most_once":` + map[bool]string{true: "true", false: "false"}[atMostOnce] + `,"attempts":` + string(rune('0'+attempts)) + `}`
	claimed := false
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH c AS (SELECT id FROM tb_mail_queue"):
			if claimed {
				return "null", nil
			}
			claimed = true
			return m.entry, nil
		case strings.HasPrefix(c.sql, "SELECT COALESCE((SELECT to_jsonb(r) FROM (\n  SELECT b.id"):
			return m.booking, nil
		case strings.HasPrefix(c.sql, "WITH i AS (INSERT INTO tb_meta"):
			return `"` + strings.Repeat("ab", 32) + `"`, nil
		case strings.HasPrefix(c.sql, "DELETE FROM tb_mail_queue"), strings.HasPrefix(c.sql, "UPDATE tb_mail_queue SET sending_at = NULL"):
			m.execs = append(m.execs, c)
			return "null", nil
		}
		t.Errorf("unexpected statement %.60q", c.sql)
		return "null", nil
	}
	return m
}

func (m *mailFake) deleted() bool {
	for _, c := range m.execs {
		if strings.HasPrefix(c.sql, "DELETE") {
			return true
		}
	}
	return false
}

func (m *mailFake) retried() (secs int, ok bool) {
	for _, c := range m.execs {
		if strings.HasPrefix(c.sql, "UPDATE") {
			n, _ := c.args[1].(int)
			return n, true
		}
	}
	return 0, false
}

func mailBooking(status, extra string) string {
	return `{"id":9,"status":"` + status + `","ref":"TB-1001","service_id":1,"service_name":"Dinner","area_name":"Inside","starts":1799000000,"ends":1799005400,"party":4,"name":"Ana\nReis","email":"ana@example.com","phone":"+351 912","occasion":"birthday","seq":1` + extra + `}`
}

func drain(t *testing.T) error {
	t.Helper()
	return drainMail(now().Add(time.Hour), 5)
}

func TestMailConfirmWithLinks(t *testing.T) {
	m := newMailFake(t, "confirm", false, 0, mailBooking("confirmed", `,"token_sealed":"S(tok:9):`+strings.Repeat("a", 32)+`"`))
	if err := drain(t); err != nil {
		t.Fatal(err)
	}
	if len(m.mails) != 1 || !m.deleted() {
		t.Fatalf("mails %d, deleted %v", len(m.mails), m.deleted())
	}
	got := m.mails[0]
	if got.To[0] != "ana@example.com" || got.Subject != "Your table at Osteria Marea is booked" {
		t.Errorf("mail = %+v", got)
	}
	for _, want := range []string{"Hi Ana,", "Booking TB-1001", "Sunday 3 January 2027 at 18:13", "4 guests", "https://example.com/my-reservation?t=" + strings.Repeat("a", 32),
		"https://example.com/p/table-booking/ics/", "1 Harbour Street", "call 555 0100"} {
		if !strings.Contains(got.Text, want) {
			t.Errorf("text lacks %q:\n%s", want, got.Text)
		}
	}
	if strings.Contains(got.Text, "\nReis") || !strings.Contains(got.HTML, `<a href="https://example.com/my-reservation?t=`) {
		t.Errorf("text or html wrong:\n%s\n%s", got.Text, got.HTML)
	}
	// The calendar link carries the calendar token, never the manage secret.
	if strings.Count(got.Text, strings.Repeat("a", 32)) != 1 {
		t.Error("the manage secret appears outside the manage link")
	}
}

func TestMailWithoutSealedTokenHasNoLinks(t *testing.T) {
	for name, booking := range map[string]string{"nothing sealed": mailBooking("confirmed", ""), "wrong context": mailBooking("confirmed", `,"token_sealed":"S(tok:8):`+strings.Repeat("a", 32)+`"`)} {
		m := newMailFake(t, "confirm", false, 0, booking)
		if err := drain(t); err != nil || len(m.mails) != 1 {
			t.Fatalf("%s: %v %d", name, err, len(m.mails))
		}
		txt := m.mails[0].Text
		if strings.Contains(txt, "https://") || !strings.Contains(txt, "link in your confirmation email") {
			t.Errorf("%s: %s", name, txt)
		}
	}
	// A host that cannot open seals too.
	m := newMailFake(t, "confirm", false, 0, mailBooking("confirmed", `,"token_sealed":"S(tok:9):`+strings.Repeat("a", 32)+`"`))
	m.sealOff = true
	_ = drain(t)
	if len(m.mails) != 1 || strings.Contains(m.mails[0].Text, "https://") {
		t.Errorf("seal off: %+v", m.mails)
	}
}

func TestOwnerMailHasNoDietNote(t *testing.T) {
	m := newMailFake(t, "owner", false, 0, mailBooking("confirmed", `,"token_sealed":"S(tok:9):`+strings.Repeat("a", 32)+`","diet_sealed":"S(diet:9):nuts"`))
	_ = drain(t)
	if len(m.mails) != 1 {
		t.Fatalf("mails = %d", len(m.mails))
	}
	got := m.mails[0]
	if got.To[0] != "owner@example.com" || !strings.Contains(got.Text, "+351 912") || !strings.Contains(got.Text, "Guest: Ana Reis") || !strings.Contains(got.Text, "TB-1001") {
		t.Errorf("owner mail = %+v", got)
	}
	if strings.Contains(strings.ToLower(got.Text+got.HTML), "nuts") || strings.Contains(strings.ToLower(got.Text), "diet") || strings.Contains(got.Text, "my-reservation") {
		t.Errorf("owner mail holds a diet note or a guest link:\n%s", got.Text)
	}
}

func TestMailKindsAndHTMLEscape(t *testing.T) {
	for kind, want := range map[string]string{"change": "was changed", "cancel": "was cancelled", "reminder": "Are you still coming"} {
		status := "confirmed"
		if kind == "cancel" {
			status = "cancelled"
		}
		m := newMailFake(t, kind, false, 0, strings.Replace(mailBooking(status, ""), "Ana\\nReis", "<b>Ana</b>", 1))
		_ = drain(t)
		if len(m.mails) != 1 || !strings.Contains(m.mails[0].Subject, want) {
			t.Errorf("%s: %+v", kind, m.mails)
			continue
		}
		if strings.Contains(m.mails[0].HTML, "<b>") {
			t.Errorf("%s: html is not escaped: %s", kind, m.mails[0].HTML)
		}
	}
}

func TestMailDroppedWhenBookingMovedOn(t *testing.T) {
	for kind, status := range map[string]string{"confirm": "cancelled", "reminder": "cancelled", "change": "expired", "cancel": "confirmed"} {
		m := newMailFake(t, kind, false, 0, mailBooking(status, ""))
		_ = drain(t)
		if len(m.mails) != 0 || !m.deleted() {
			t.Errorf("%s on a %s booking: sent %d, deleted %v", kind, status, len(m.mails), m.deleted())
		}
	}
	m := newMailFake(t, "confirm", false, 0, "null")
	_ = drain(t)
	if len(m.mails) != 0 || !m.deleted() {
		t.Error("a missing booking was mailed")
	}
}

func TestConfirmRetriedAfterUnknownFailure(t *testing.T) {
	m := newMailFake(t, "confirm", false, 1, mailBooking("confirmed", ""))
	m.mailErr = func(int) error { return &sdk.HostError{Code: sdk.ErrInternal, Message: "timeout"} }
	if err := drain(t); err != nil {
		t.Fatal(err)
	}
	secs, ok := m.retried()
	if m.deleted() || !ok || secs != 120 {
		t.Errorf("deleted %v retried %v after %d s, want kept with a 120 s backoff", m.deleted(), ok, secs)
	}
	// After the last attempt it is dropped.
	m = newMailFake(t, "confirm", false, 6, mailBooking("confirmed", ""))
	m.mailErr = func(int) error { return &sdk.HostError{Code: sdk.ErrInternal} }
	_ = drain(t)
	if !m.deleted() {
		t.Error("an entry that kept failing stayed")
	}
}

func TestReminderNeverRetriedAfterUnknownFailure(t *testing.T) {
	m := newMailFake(t, "reminder", true, 1, mailBooking("confirmed", ""))
	m.mailErr = func(int) error { return &sdk.HostError{Code: sdk.ErrInternal} }
	_ = drain(t)
	if !m.deleted() || len(m.mails) != 0 {
		t.Error("an at-most-once entry is kept after an unknown failure")
	}
}

func TestMailRateLimitedStopsAndReleases(t *testing.T) {
	m := newMailFake(t, "reminder", true, 1, mailBooking("confirmed", ""))
	m.mailErr = func(int) error { return &sdk.HostError{Code: sdk.ErrRateLimited} }
	if err := drain(t); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.retried(); !ok || m.deleted() {
		t.Error("a rate limited entry was not released for a later run")
	}
	if m.mailTries != 1 {
		t.Errorf("%d sends, the drain must stop at the first rate limit", m.mailTries)
	}
}

func TestReminderNotResentAfterDeleteFailure(t *testing.T) {
	m := newMailFake(t, "reminder", true, 1, mailBooking("confirmed", ""))
	inner := m.answer
	m.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "DELETE FROM tb_mail_queue") {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return inner(c)
	}
	// callHost answers exec errors through answer too; the send happened once.
	_ = drain(t)
	if len(m.mails) != 1 {
		t.Fatalf("sends = %d", len(m.mails))
	}
	// The claim SQL, not Go, keeps it from the next run: see TestMailClaimPG.
	if !strings.Contains(claimMailSQL, "NOT at_most_once AND sending_at <") {
		t.Error("claimMailSQL lets a stale at-most-once entry be taken again")
	}
}

func TestDeliverNowTakesOnlyThatEntry(t *testing.T) {
	m := newMailFake(t, "confirm", false, 0, mailBooking("confirmed", ""))
	deliverNow(9, "confirm")
	if len(m.mails) != 1 {
		t.Fatalf("mails = %d", len(m.mails))
	}
	var claim call
	for _, c := range m.calls {
		if strings.HasPrefix(c.sql, "WITH c AS (SELECT id FROM tb_mail_queue") {
			claim = c
		}
	}
	if claim.args[0] != int64(9) && claim.args[0] != 9 || claim.args[1] != "confirm" {
		t.Errorf("claim args = %v", claim.args)
	}
	// Nothing queued (no owner address): nothing is sent.
	m.mails = nil
	deliverNow(9, "owner")
	if len(m.mails) != 0 {
		t.Error("an owner mail without an entry")
	}
}

func TestDrainStopsAtDeadline(t *testing.T) {
	m := newMailFake(t, "confirm", false, 0, mailBooking("confirmed", ""))
	if err := drainMail(now().Add(-time.Second), 5); err != nil {
		t.Fatal(err)
	}
	for _, c := range m.calls {
		if strings.HasPrefix(c.sql, "WITH c AS") {
			t.Error("claimed an entry past the deadline")
		}
	}
}

func TestQueueRemindersOffWithZeroHours(t *testing.T) {
	h := newFakeHost(t)
	if n, err := queueReminders(engineSettings{ReminderHours: 0}); n != 0 || err != nil || len(h.calls) != 0 {
		t.Errorf("zero hours: %d %v %d", n, err, len(h.calls))
	}
}

func TestHTMLOfLinksOnlyThePluginsOwnLines(t *testing.T) {
	got := htmlOf([]string{"Guest: https://evil.example/x", "Change or cancel: https://site.example/my-reservation?t=abc"})
	if strings.Contains(got, `<a href="https://evil.example`) || !strings.Contains(got, "<p>Guest: https://evil.example/x</p>") {
		t.Errorf("guest text was linked: %s", got)
	}
	if !strings.Contains(got, `<a href="https://site.example/my-reservation?t=abc">`) {
		t.Errorf("the manage link lost its anchor: %s", got)
	}
}
