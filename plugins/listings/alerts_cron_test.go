package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// clockAt fixes the plugin clock at one time for the test.
func clockAt(t *testing.T, at time.Time) { withClock(t, func() time.Time { return at }) }

// withQuota answers the permissions host function with a mail quota.
func withQuota(t *testing.T, perHour int) {
	t.Helper()
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn != "permissions" {
			return inner(fn, args, out)
		}
		return jsonInto(fmt.Sprintf(`{"granted":["mail.send"],"requested":["mail.send"],"mail":{"recipients_per_hour":%d}}`, perHour), out)
	}
}

// cronPG is a real database with the origin answer, the mail recorder and a
// mail quota. The clock is 2027-01-01 12:00 UTC.
func cronPG(t *testing.T, perHour int) (*pgEnvT, *alertMail) {
	t.Helper()
	e, mm := pgSignupHost(t)
	withQuota(t, perHour)
	return e, mm
}

const emptyFilters = `{"v":1,"path":"","title":"T","filters":[],"fixed":{},"q":{},"iat":0}`

// alertSeed is one lst_alerts row; empty time fields stay null.
type alertSeed struct {
	email, status, freq                string
	created, confirmed, checked        string
	confirmSent, renewalSent, lastSent string
	filters                            string
}

var seedN int

func seedAlert(t *testing.T, e *pgEnvT, a alertSeed) string {
	t.Helper()
	seedN++
	tok, _ := newToken()
	if a.email == "" {
		a.email = fmt.Sprintf("p%d@example.com", seedN)
	}
	if a.status == "" {
		a.status = "active"
	}
	if a.freq == "" {
		a.freq = "instant"
	}
	if a.created == "" {
		a.created = ago(30 * day)
	}
	if a.filters == "" {
		a.filters = emptyFilters
	}
	nz := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	seed(t, e, `INSERT INTO lst_alerts (email, email_hash, filters, frequency, status, token, created_at, confirmed_at, checked_at, confirm_sent_at, renewal_sent_at, last_sent_at)
 VALUES ($1, $1, $2::jsonb, $3, $4, $5, $6::timestamptz, $7::timestamptz, $8::timestamptz, $9::timestamptz, $10::timestamptz, $11::timestamptz)`,
		a.email, a.filters, a.freq, a.status, tok, a.created, nz(a.confirmed), nz(a.checked), nz(a.confirmSent), nz(a.renewalSent), nz(a.lastSent))
	return tok
}

var day = 24 * time.Hour

func ago(d time.Duration) string { return now().Add(-d).Format(time.RFC3339) }

// A1: unconfirmed alerts are deleted after 7 days; nothing else is touched.
func TestPGCronDeletesPendingAfterSevenDays(t *testing.T) {
	e, mm := cronPG(t, 360)
	clockAt(t, time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC))
	seedAlert(t, e, alertSeed{status: "pending", created: ago(7*day + time.Minute), confirmSent: ago(7 * day)})
	seedAlert(t, e, alertSeed{status: "pending", created: ago(6 * day), confirmSent: ago(6 * day)})
	seedAlert(t, e, alertSeed{status: "active", created: ago(300 * day), confirmed: ago(300 * day), checked: ago(time.Hour)})
	seed(t, e, `INSERT INTO lst_alert_limits (key_hash, kind, day) VALUES ('old', 'addr', $1::date), ('new', 'addr', $2::date)`, "2027-01-07", "2027-01-09")
	if err := onAlerts(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE status = 'pending'`); n != 1 {
		t.Errorf("pending rows = %d, want the 6 day old one", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE status = 'active'`); n != 1 {
		t.Errorf("active rows = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alert_limits`); n != 1 {
		t.Errorf("limit rows = %d, want 1", n)
	}
	if len(mm.sent) != 0 {
		t.Errorf("mails sent: %d", len(mm.sent))
	}
}

func TestPGCronPrunesOldSends(t *testing.T) {
	e, _ := cronPG(t, 360)
	clockAt(t, time.Date(2027, 6, 1, 12, 0, 0, 0, time.UTC))
	seedAlert(t, e, alertSeed{checked: ago(time.Hour), confirmed: ago(day)})
	seed(t, e, `INSERT INTO lst_alert_sends (alert_id, entity_id, sent_at) SELECT id, 'old', $1::timestamptz FROM lst_alerts`, ago(401*day))
	seed(t, e, `INSERT INTO lst_alert_sends (alert_id, entity_id, sent_at) SELECT id, 'new', $1::timestamptz FROM lst_alerts`, ago(399*day))
	_ = onAlerts(sdk.CronEvent{})
	if n := count(t, e, `SELECT count(*) FROM lst_alert_sends WHERE entity_id = 'new'`); n != 1 {
		t.Errorf("recent send kept = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alert_sends WHERE entity_id = 'old'`); n != 0 {
		t.Errorf("old send kept = %d", n)
	}
}

// A3 (queue): a confirm mail the quota refused is sent by the next run.
func TestPGCronRetriesRefusedConfirmMails(t *testing.T) {
	e, mm := cronPG(t, 360)
	clockAt(t, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	tok := seedAlert(t, e, alertSeed{status: "pending", created: ago(time.Hour)})
	seedAlert(t, e, alertSeed{status: "pending", created: ago(time.Minute), confirmSent: ago(time.Minute)}) // already sent
	if err := onAlerts(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(mm.sent) != 1 || !strings.Contains(mm.sent[0].Text, "/alerts/confirm/"+tok) {
		t.Fatalf("mails = %+v", mm.sent)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE status = 'pending' AND confirm_sent_at IS NULL`); n != 0 {
		t.Errorf("unsent rows left = %d", n)
	}
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 1 {
		t.Errorf("second run mailed again: %d", len(mm.sent))
	}
}

func TestPGCronStopsAtFirstRateLimited(t *testing.T) {
	e, mm := cronPG(t, 360)
	for range 5 {
		seedAlert(t, e, alertSeed{status: "pending", created: ago(time.Hour)})
	}
	mm.sendErr = func(n int) error {
		if n == 2 {
			return &sdk.HostError{Code: sdk.ErrRateLimited, Message: "quota"}
		}
		return nil
	}
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 2 {
		t.Errorf("attempts = %d, want 2 (one sent, one refused, then stop)", len(mm.sent))
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE confirm_sent_at IS NULL`); n != 4 {
		t.Errorf("unsent rows = %d, want 4", n)
	}
}

// A4: one run never sends more than the per-run setting or what is left of
// three quarters of the hourly quota.
func TestPGCronBatchStaysWithinQuota(t *testing.T) {
	cases := []struct {
		name     string
		perHour  int
		perRun   string
		usedLast int
		want     int
	}{
		{"setting caps", 360, `{"alerts_digest_per_run":7}`, 0, 7},
		{"default 50 of 270", 360, `{}`, 0, 50},
		{"quota caps", 40, `{}`, 0, 30},
		{"mails of the last hour count", 360, `{"alerts_digest_per_run":200}`, 250, 20},
		{"quota used up", 360, `{}`, 270, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, mm := cronPG(t, c.perHour)
			e.settings = c.perRun
			for range 60 {
				seedAlert(t, e, alertSeed{status: "pending", created: ago(time.Hour)})
			}
			if c.usedLast > 0 {
				seed(t, e, `INSERT INTO lst_alert_limits (key_hash, kind, day, count) VALUES ($1, 'mail', $3::date, $2)`, alertMailHour(), c.usedLast, now().UTC().Format(time.DateOnly))
			}
			_ = onAlerts(sdk.CronEvent{})
			if len(mm.sent) != c.want {
				t.Errorf("sent %d, want %d", len(mm.sent), c.want)
			}
		})
	}
}

// A5: an alert confirmed over 12 months ago gets one renewal mail and is
// deleted 14 days later unless it was confirmed again.
func TestPGCronRenewalThenDeletion(t *testing.T) {
	e, mm := cronPG(t, 360)
	start := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	clockAt(t, start)
	tok := seedAlert(t, e, alertSeed{confirmed: ago(366 * day), checked: ago(time.Hour), freq: "weekly"})
	kept := seedAlert(t, e, alertSeed{confirmed: ago(364 * day), checked: ago(time.Hour), freq: "weekly"})
	_ = kept
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 1 || !strings.HasPrefix(mm.sent[0].Subject, "Keep your email alert") || !strings.Contains(mm.sent[0].Text, "/alerts/confirm/"+tok) {
		t.Fatalf("mails = %+v", mm.sent)
	}
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 1 {
		t.Errorf("renewal mailed twice: %d", len(mm.sent))
	}
	clockAt(t, start.Add(13*day))
	_ = onAlerts(sdk.CronEvent{})
	if n := count(t, e, `SELECT count(*) FROM lst_alerts`); n != 2 {
		t.Errorf("rows after 13 days = %d, want 2", n)
	}
	clockAt(t, start.Add(14*day+time.Minute))
	_ = onAlerts(sdk.CronEvent{})
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE token = $1`, tok); n != 0 {
		t.Errorf("unrenewed alert kept after 14 days")
	}
}

func TestPGCronConfirmingAgainKeepsAlert(t *testing.T) {
	e, _ := cronPG(t, 360)
	clockAt(t, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	tok := seedAlert(t, e, alertSeed{confirmed: ago(400 * day), checked: ago(time.Hour), freq: "weekly", renewalSent: ago(10 * day)})
	seed(t, e, `UPDATE lst_alerts SET confirmed_at = $1::timestamptz, renewal_sent_at = NULL`, ago(time.Minute))
	_ = onAlerts(sdk.CronEvent{})
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE token = $1`, tok); n != 1 {
		t.Error("re-confirmed alert deleted")
	}
}

// Without the site address nothing is mailed.
func TestPGCronNoOriginSendsNothing(t *testing.T) {
	e, mm := cronPG(t, 360)
	e.entities = nil
	seedAlert(t, e, alertSeed{status: "pending", created: ago(time.Hour)})
	if err := onAlerts(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(mm.sent) != 0 {
		t.Errorf("mails = %d", len(mm.sent))
	}
}

// Every alert mail counts for the hour, one row, however often a mailbox is mailed.
func TestPGCronCountsEachMailOfTheHour(t *testing.T) {
	e, mm := cronPG(t, 360)
	for range 3 {
		seedAlert(t, e, alertSeed{status: "pending", created: ago(time.Hour)})
	}
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 3 {
		t.Fatalf("sent %d", len(mm.sent))
	}
	if n := count(t, e, `SELECT COALESCE(sum(count), 0) FROM lst_alert_limits WHERE kind = 'mail' AND key_hash = $1`, alertMailHour()); n != 3 {
		t.Errorf("counted %d, want 3", n)
	}
}
