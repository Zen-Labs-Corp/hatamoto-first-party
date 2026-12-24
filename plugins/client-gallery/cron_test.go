package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func TestExpirySQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlPurgeSessionsBatch, sqlCloseDue, sqlPurgeFails, sqlPurgeFindLimits, sqlPurgeMailLog} {
		assertGuardWords(t, q)
	}
}

// cronFake answers sqlCloseDue with the given batches in order, then an empty list; the clock is 2026-05-02.
func cronFake(t *testing.T, batches ...[]closedGallery) *fakeHost {
	t.Helper()
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 5, 2, 10, 0, 0, 0, time.UTC) }
	h := newFakeHost(t)
	h.siteTitle = "Studio"
	h.settings = `{"owner_email":"owner@example.com"}`
	next := 0
	h.answer = func(c call) (string, error) {
		if c.sql != sqlCloseDue {
			return "null", nil
		}
		rows := []closedGallery{}
		if next < len(batches) {
			rows = batches[next]
			next++
		}
		b, _ := json.Marshal(rows)
		return string(b), nil
	}
	return h
}

func runExpiry(t *testing.T) {
	t.Helper()
	if _, err := guest.Handle(guest.CronExport("expiry"), []byte(`{"name":"expiry"}`)); err != nil {
		t.Fatal(err)
	}
}

// TestCloseDueMails checks the cut-off is today from the fake clock, only an invited client with a valid address is mailed,
// the mail has the title, the date and the owner, and the log keeps no address.
func TestCloseDueMails(t *testing.T) {
	h := cronFake(t, []closedGallery{
		{ID: 1, Title: "Spring", ClientEmail: "client@example.com", Invited: true, ClosesOn: "2026-05-01"},
		{ID: 2, Title: "Summer", ClientEmail: "other@example.com", Invited: false, ClosesOn: "2026-05-01"},
		{ID: 3, Title: "Autumn", ClientEmail: "not an address", Invited: true, ClosesOn: "2026-05-01"},
	})
	runExpiry(t)
	var close call
	for _, c := range h.fnCalls(sdk.FnDBQuery) {
		if c.sql == sqlCloseDue {
			close = c
			break
		}
	}
	if close.args[0] != "2026-05-02" || close.args[1] != "2026-05-02T10:00:00Z" || close.args[2] != float64(closeBatch) {
		t.Errorf("close args = %v", close.args)
	}
	mails := h.mails()
	if len(mails) != 1 {
		t.Fatalf("%d mails, want 1", len(mails))
	}
	m := mails[0]
	if m["subject"] != "Your gallery has closed: Spring" || !strings.Contains(m["text"].(string), "The gallery Spring closed on ") ||
		!strings.Contains(m["text"].(string), "Write to owner@example.com if you need more time.") {
		t.Errorf("mail = %v", m)
	}
	logged := 0
	for _, c := range h.fnCalls(sdk.FnDBExec) {
		if c.sql == sqlMailLogKind {
			logged++
			if c.args[2] != mailKindClosed || c.args[0] != float64(1) {
				t.Errorf("log args = %v", c.args)
			}
		}
	}
	if logged != 1 {
		t.Errorf("%d mail log rows", logged)
	}
}

// TestCloseDueMailFailureLogsCode checks a failing mail logs only the host code and the job goes on.
func TestCloseDueMailFailureLogsCode(t *testing.T) {
	h := cronFake(t, []closedGallery{
		{ID: 1, Title: "A", ClientEmail: "a@example.com", Invited: true, ClosesOn: "2026-05-01"},
		{ID: 2, Title: "B", ClientEmail: "b@example.com", Invited: true, ClosesOn: "2026-05-01"},
	})
	h.mailErrs = []error{&sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "a@example.com refused"}}
	runExpiry(t)
	if len(h.mails()) != 2 {
		t.Errorf("%d mails, want 2 (the second still goes out)", len(h.mails()))
	}
	for _, l := range h.logs {
		if strings.Contains(l, "@") || strings.Contains(l, "refused") {
			t.Errorf("log holds the address or message: %q", l)
		}
	}
	if len(h.logs) == 0 || !strings.Contains(strings.Join(h.logs, "|"), "mail failed: "+string(sdk.ErrInvalidArgument)) {
		t.Errorf("logs = %v", h.logs)
	}
}

// TestCloseDueRateLimitStopsMails checks a refused mail quota stops further mails but not the closing.
func TestCloseDueRateLimitStopsMails(t *testing.T) {
	h := cronFake(t, []closedGallery{
		{ID: 1, Title: "A", ClientEmail: "a@example.com", Invited: true, ClosesOn: "2026-05-01"},
		{ID: 2, Title: "B", ClientEmail: "b@example.com", Invited: true, ClosesOn: "2026-05-01"},
	})
	h.mailErr = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "limit"}
	runExpiry(t)
	if n := h.count(sdk.FnMailSend); n != 1 {
		t.Errorf("%d mail attempts, want 1", n)
	}
}

// TestExpiryBudget checks a spent budget stops the job before any batch.
func TestExpiryBudget(t *testing.T) {
	h := cronFake(t)
	clock := time.Date(2026, 5, 2, 10, 0, 0, 0, time.UTC)
	now = func() time.Time { t := clock; clock = clock.Add(expiryBudget); return t }
	runExpiry(t)
	for _, c := range h.calls {
		if c.sql == sqlCloseDue || c.sql == sqlPurgeSessionsBatch || c.sql == sqlReminderGalleries {
			t.Errorf("batch ran after the budget: %.40s", c.sql)
		}
	}
}

// TestPurgeSessionsBatches checks full batches repeat and a short one stops.
func TestPurgeSessionsBatches(t *testing.T) {
	h := cronFake(t)
	rows := []int64{sessionBatch, sessionBatch, 5}
	h.execRows = 0
	h.answer = func(c call) (string, error) {
		if c.sql == sqlPurgeSessionsBatch {
			h.execRows, rows = rows[0], rows[1:]
		}
		return "null", nil
	}
	purgeSessions(func() bool { return false })
	if n := len(h.fnCalls(sdk.FnDBExec)); n != 3 {
		t.Errorf("%d batches, want 3", n)
	}
}
