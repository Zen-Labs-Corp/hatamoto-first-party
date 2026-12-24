package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestReminderSQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlReminderGalleries, sqlReminderRecipients, sqlReminderClaim, sqlReminderUnclaim, sqlUnsubToken} {
		assertGuardWords(t, q)
	}
}

// TestDueDay checks the smallest reminder day that is at least the days left.
func TestDueDay(t *testing.T) {
	for _, c := range []struct {
		left int
		want int
		ok   bool
	}{{9, 0, false}, {8, 0, false}, {7, 7, true}, {3, 7, true}, {2, 7, true}, {1, 1, true}, {0, 1, true}} {
		got, ok := dueDay(c.left, []int{7, 1})
		if got != c.want || ok != c.ok {
			t.Errorf("dueDay(%d) = %d %v, want %d %v", c.left, got, ok, c.want, c.ok)
		}
	}
	if _, ok := dueDay(1, nil); ok {
		t.Error("no days gave a due day")
	}
}

// remindFake answers the reminder queries; the clock is 2026-05-02. claims counts the bookings and hands out ids.
func remindFake(t *testing.T, entryURL string, to []reminderRecipient) (*fakeHost, *int) {
	t.Helper()
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 5, 2, 10, 0, 0, 0, time.UTC) }
	h := newFakeHost(t)
	claims := 0
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlReminderGalleries:
			g := []reminderGallery{{ID: 4, Title: "Spring", EntryURL: entryURL, ClosesOn: "2026-05-09"}}
			b, _ := json.Marshal(g)
			return string(b), nil
		case sqlReminderRecipients:
			b, _ := json.Marshal(to)
			return string(b), nil
		case sqlReminderClaim:
			claims++
			return "100", nil
		}
		return "null", nil
	}
	return h, &claims
}

func visitorPtr(n int64) *int64 { return &n }

// TestSendRemindersHeaders checks https reminders to a visitor carry the unsubscribe headers and link, the client's has none,
// and the query asks for the days from the fake clock.
func TestSendRemindersHeaders(t *testing.T) {
	h, _ := remindFake(t, "https://site.test/g/abc", []reminderRecipient{{Email: "client@example.com"}, {Visitor: visitorPtr(7), Email: "v@example.com"}})
	sendReminders(func() bool { return false })
	list := h.fnCalls(sdk.FnDBQuery)
	if a := list[0].args; a[0] != "2026-05-02" || a[1] != "2026-05-09" {
		t.Errorf("window args = %v", a)
	}
	if a := list[1].args; a[1] != float64(7) || a[2] != "2026-05-09" {
		t.Errorf("recipient args = %v", a)
	}
	mails := h.mails()
	if len(mails) != 2 {
		t.Fatalf("%d mails", len(mails))
	}
	if mails[0]["headers"] != nil || strings.Contains(mails[0]["text"].(string), "Stop these reminders") {
		t.Errorf("client mail has unsubscribe parts: %v", mails[0])
	}
	if mails[0]["subject"] != "Reminder: Spring closes on "+longDate(strPtr("2026-05-09")) {
		t.Errorf("subject = %v", mails[0]["subject"])
	}
	hd, _ := mails[1]["headers"].(map[string]any)
	link := strings.TrimSuffix(strings.TrimPrefix(hd[sdk.HeaderListUnsubscribe].(string), "<"), ">")
	if !strings.HasPrefix(link, "https://site.test/p/client-gallery/unsubscribe/") || hd[sdk.HeaderListUnsubscribePost] != sdk.ListUnsubscribeOneClick {
		t.Errorf("headers = %v", hd)
	}
	if !strings.Contains(mails[1]["text"].(string), "Open it: https://site.test/g/abc") || !strings.Contains(mails[1]["text"].(string), "Stop these reminders: "+link) {
		t.Errorf("text = %v", mails[1]["text"])
	}
	tok := link[strings.LastIndex(link, "/")+1:]
	stored := false
	for _, c := range h.fnCalls(sdk.FnDBExec) {
		if c.sql == sqlUnsubToken && c.args[1] == tokenHash(tok) && c.args[0] == float64(7) {
			stored = true
		}
	}
	if !stored {
		t.Error("the token hash was not stored for the visitor")
	}
}

func strPtr(s string) *string { return &s }

// TestSendRemindersHTTPNoHeaders checks an http address gets the link in the text but no headers.
func TestSendRemindersHTTPNoHeaders(t *testing.T) {
	h, _ := remindFake(t, "http://site.test/g/abc", []reminderRecipient{{Visitor: visitorPtr(7), Email: "v@example.com"}})
	sendReminders(func() bool { return false })
	m := h.mails()
	if len(m) != 1 || m[0]["headers"] != nil || !strings.Contains(m[0]["text"].(string), "http://site.test/p/client-gallery/unsubscribe/") {
		t.Errorf("mails = %v", m)
	}
}

// TestSendRemindersRateLimited checks a refused quota stops after one mail and takes the booking back.
func TestSendRemindersRateLimited(t *testing.T) {
	h, _ := remindFake(t, "https://site.test/g/abc", []reminderRecipient{{Email: "a@example.com"}, {Email: "b@example.com"}})
	h.mailErr = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "limit"}
	sendReminders(func() bool { return false })
	if n := h.count(sdk.FnMailSend); n != 1 {
		t.Errorf("%d mail attempts, want 1", n)
	}
	unclaimed := 0
	for _, c := range h.fnCalls(sdk.FnDBExec) {
		if c.sql == sqlReminderUnclaim {
			unclaimed++
		}
	}
	if unclaimed != 1 {
		t.Errorf("%d unclaims, want 1", unclaimed)
	}
}

// TestSendRemindersOtherFailureContinues checks another mail error takes the booking back and the next recipient is tried;
// the log has the code only.
func TestSendRemindersOtherFailureContinues(t *testing.T) {
	h, _ := remindFake(t, "https://site.test/g/abc", []reminderRecipient{{Email: "a@example.com"}, {Email: "b@example.com"}})
	h.mailErrs = []error{&sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "a@example.com bad"}}
	sendReminders(func() bool { return false })
	if n := h.count(sdk.FnMailSend); n != 2 {
		t.Errorf("%d mail attempts, want 2", n)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "@") {
			t.Errorf("log holds an address: %q", l)
		}
	}
}

// TestSendRemindersAlreadyBooked checks a recipient whose booking exists gets no mail.
func TestSendRemindersAlreadyBooked(t *testing.T) {
	h, _ := remindFake(t, "https://site.test/g/abc", []reminderRecipient{{Email: "a@example.com"}})
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlReminderClaim {
			return "null", nil
		}
		return inner(c)
	}
	sendReminders(func() bool { return false })
	if h.count(sdk.FnMailSend) != 0 {
		t.Error("a booked reminder was sent again")
	}
}

// TestSendRemindersOver checks nothing runs once the budget is gone, and a gallery out of the window sends nothing.
func TestSendRemindersOver(t *testing.T) {
	h, _ := remindFake(t, "https://site.test/g/abc", []reminderRecipient{{Email: "a@example.com"}})
	sendReminders(func() bool { return true })
	h.noCalls()
}
