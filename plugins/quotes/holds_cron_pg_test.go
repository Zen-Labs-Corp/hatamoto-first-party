package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// holdsEnv is a database with the three resources and a hold on the hall (it
// covers the lawn and the bar) for the first request, ending at endsAt (an SQL
// timestamp expression).
func holdsEnv(t *testing.T, settingsJSON, endsAt string) (*pgEnvT, []int64, string, int64) {
	t.Helper()
	e := openPG(t)
	e.settings = settingsJSON
	seedResources(t, e)
	reqs := seedRequests(t, e, 3)
	day := guardDay(5)
	seed(t, e, `INSERT INTO dates (resource, date, state, request_id, expires_at) VALUES ('hall', $1::date, 'held', $2, `+endsAt+`)`, day, reqs[0])
	hold := count(t, e, `SELECT id FROM dates WHERE resource = 'hall'`)
	seed(t, e, `INSERT INTO dates (resource, date, state, parent_id) SELECT r, $1::date, 'covered', $2 FROM (VALUES ('lawn'), ('bar')) v(r)`, day, hold)
	return e, reqs, day, hold
}

func runMaintain(t *testing.T, e *pgEnvT) []string {
	t.Helper()
	before := len(e.mails)
	if err := onCronMaintain(sdk.CronEvent{Name: "maintain"}); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range e.mails[before:] {
		out = append(out, m["subject"].(string))
	}
	return out
}

func TestPGHoldReminderSentOnce(t *testing.T) {
	e, _, _, hold := holdsEnv(t, `{"resource_type":"room","notify_email":"owner@example.com"}`, `now() + interval '30 hours'`)
	got := runMaintain(t, e)
	if len(got) != 2 {
		t.Fatalf("mails = %v, want the owner notice and the customer reminder", got)
	}
	joined := strings.Join(got, "|")
	if !strings.Contains(joined, "A date hold is ending") || !strings.Contains(joined, "Your held date ends soon") {
		t.Errorf("subjects = %v", got)
	}
	if got := runMaintain(t, e); len(got) != 0 {
		t.Errorf("second run mailed %v", got)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE id = $1 AND reminded_at IS NOT NULL`, hold); n != 1 {
		t.Error("reminded_at not set")
	}
	// A hold with more time left than the reminder window is left alone.
	seed(t, e, `UPDATE dates SET reminded_at = NULL, expires_at = now() + interval '5 days' WHERE id = $1`, hold)
	if got := runMaintain(t, e); len(got) != 0 {
		t.Errorf("early run mailed %v", got)
	}
}

func TestPGHoldExpiryReleasesAndHandsOver(t *testing.T) {
	e, reqs, day, _ := holdsEnv(t, `{"resource_type":"room","notify_email":"owner@example.com"}`, `now() - interval '1 hour'`)
	// First in line has a lost request and is skipped; the second gets the date.
	seed(t, e, `UPDATE requests SET status = 'lost' WHERE id = $1`, reqs[2])
	seed(t, e, `INSERT INTO date_queue (resource, date, request_id, position) VALUES ('hall', $1::date, $2, 1), ('hall', $1::date, $3, 2)`, day, reqs[2], reqs[1])
	got := runMaintain(t, e)
	joined := strings.Join(got, "|")
	for _, want := range []string{"Your date hold has ended", "The date you waited for is held for you", "A date hold passed to the next in line"} {
		if !strings.Contains(joined, want) {
			t.Errorf("mails %v lack %q", got, want)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date AND request_id = $2 AND state = 'held' AND expires_at > now() + interval '5 days'`, day, reqs[1]); n != 1 {
		t.Errorf("hold for the next in line = %d rows, want 1 of hold_days length", n)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date AND state = 'covered'`, day); n != 2 {
		t.Errorf("covered rows = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM date_queue WHERE request_id = $1`, reqs[1]); n != 0 {
		t.Error("the queue row of the winner is still there")
	}
	if n := count(t, e, `SELECT count(*) FROM date_queue WHERE request_id = $1`, reqs[2]); n != 1 {
		t.Error("the lost request left the queue early")
	}
	if got := runMaintain(t, e); len(got) != 0 {
		t.Errorf("second run mailed %v", got)
	}
}

func TestPGHoldExpiryWithoutQueueSettingKeepsQueue(t *testing.T) {
	e, reqs, day, _ := holdsEnv(t, `{"resource_type":"room"}`, `now() - interval '1 hour'`)
	seed(t, e, `UPDATE requests SET status = 'quoted'`)
	seed(t, e, `INSERT INTO date_queue (resource, date, request_id, position) VALUES ('hall', $1::date, $2, 1)`, day, reqs[1])
	e.settings = `{"resource_type":"room","queue":false}`
	runMaintain(t, e)
	if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date`, day); n != 0 {
		t.Errorf("rows = %d, want the date free", n)
	}
	if n := count(t, e, `SELECT count(*) FROM date_queue`); n != 1 {
		t.Error("queue changed with queue off")
	}
}

func TestPGHoldExpiryWarnKeepsTheHold(t *testing.T) {
	e, _, _, hold := holdsEnv(t, `{"resource_type":"room","notify_email":"owner@example.com","hold_expiry":"warn","hold_reminder_days":0}`, `now() - interval '1 hour'`)
	got := runMaintain(t, e)
	if len(got) != 1 || !strings.Contains(got[0], "A date hold is ending") {
		t.Fatalf("mails = %v, want one owner notice", got)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE id = $1 AND state = 'held' AND warned_at IS NOT NULL`, hold); n != 1 {
		t.Error("the hold was not kept and marked")
	}
	if got := runMaintain(t, e); len(got) != 0 {
		t.Errorf("second run mailed %v", got)
	}
}

func TestPGHoldExpiryWaitsForAPendingPayment(t *testing.T) {
	e, reqs, _, hold := holdsEnv(t, `{"resource_type":"room"}`, `now() - interval '1 hour'`)
	seed(t, e, `INSERT INTO quotes (id, request_id, number, prefix) VALUES (1, $1, 1001, 'Q-')`, reqs[0])
	seed(t, e, `INSERT INTO quote_versions (quote_id, version, rev, currency) VALUES (1, 1, 1, 'GBP')`)
	seed(t, e, `INSERT INTO acceptances (id, quote_id, version, state, typed_name, version_hash, accepted_at)
		VALUES (1, 1, 1, 'accepted', 'A', $1, now())`, strings.Repeat("a", 64))
	seed(t, e, `INSERT INTO payments (acceptance_id, attempt, session_id, amount_minor, currency, status, expires_at, date_id)
		VALUES (1, 1, 'cs_test_1', 5000, 'GBP', 'pending', now() + interval '30 minutes', $1)`, hold)
	runMaintain(t, e)
	if n := count(t, e, `SELECT count(*) FROM dates WHERE id = $1`, hold); n != 1 {
		t.Fatal("the hold was released while a payment session was open")
	}
	// A session that ended more than an hour ago no longer keeps it.
	seed(t, e, `UPDATE payments SET expires_at = now() - interval '2 hours'`)
	runMaintain(t, e)
	if n := count(t, e, `SELECT count(*) FROM dates WHERE id = $1`, hold); n != 0 {
		t.Error("the hold stayed after the payment grace")
	}
}

func TestPGPurgeDropsPassedAndLostQueueRows(t *testing.T) {
	e := openPG(t)
	e.settings = `{"resource_type":"room"}`
	seedResources(t, e)
	reqs := seedRequests(t, e, 3)
	seed(t, e, `UPDATE requests SET status = 'lost' WHERE id = $1`, reqs[2])
	future := guardDay(3)
	seed(t, e, `INSERT INTO dates (resource, date, state) VALUES ('hall', '2020-01-01', 'booked')`)
	seed(t, e, `INSERT INTO date_queue (resource, date, request_id, position) VALUES
		('hall', '2020-01-01', $1, 1), ('hall', $4::date, $2, 1), ('lawn', $4::date, $3, 1)`, reqs[0], reqs[1], reqs[2], future)
	if err := onCronPurge(sdk.CronEvent{Name: "purge"}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM date_queue`); n != 1 {
		t.Errorf("queue rows = %d, want only the live one", n)
	}
	if n := count(t, e, `SELECT count(*) FROM dates`); n != 1 {
		t.Error("purge removed a dates row")
	}
}

// Dates off: the cron makes no date query at all.
func TestPGMaintainDatesOffTouchesNoDates(t *testing.T) {
	e := openPG(t)
	h := newFakeHost(t)
	_ = e
	h.settings = `{}`
	h.siteInfo = `{"title":"T","time_zone":"UTC"}`
	if err := onCronMaintain(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "dates") || strings.Contains(c.sql, "resources_cache") {
			t.Errorf("a date statement ran with dates off: %.80s", c.sql)
		}
	}
}
