package main

import (
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	pendingKeep    = 7 * 24 * time.Hour
	renewalGrace   = 14 * 24 * time.Hour
	sendsKeepDays  = 400
	defaultMailRPH = 360 // recipients per hour when the host does not say
)

func init() {
	guest.OnCron("alerts", onAlerts)
}

// stamp is a time as the text a timestamptz parameter takes. The cron reads
// the clock once per decision through now, so tests can fix it.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// onAlerts runs every 15 minutes: prune, then mail within the hourly quota
// (confirm retries, renewals, digests) and a time budget. It never fails the
// job: a step that cannot run is logged and the next run tries again.
func onAlerts(sdk.CronEvent) error {
	deadline := now().Add(passBudget)
	pruneAlerts()
	s, ok := readSettings()
	if !ok {
		logLine("listings: alerts skipped, settings unreadable")
		return nil
	}
	origin := siteOrigin(s)
	if origin == "" {
		logLine("listings: alerts not mailed, the site address is not set")
		return nil
	}
	run := &alertRun{s: s, origin: origin, site: siteName(origin), deadline: deadline, budget: alertBudget(s)}
	run.retryConfirms()
	run.renewals()
	run.digests()
	return nil
}

// pruneAlerts deletes what the retention rules say: unconfirmed alerts after 7
// days, alerts whose renewal mail went unanswered for 14 days (their sends go
// with them), daily limit counters after two days and sent-entry records after
// 400 days.
func pruneAlerts() {
	t := now()
	for _, q := range []struct {
		sql string
		arg string
	}{
		{`DELETE FROM lst_alerts WHERE status = 'pending' AND created_at < $1::timestamptz`, stamp(t.Add(-pendingKeep))},
		{`DELETE FROM lst_alerts WHERE status = 'active' AND renewal_sent_at < $1::timestamptz`, stamp(t.Add(-renewalGrace))},
		{`DELETE FROM lst_alert_limits WHERE day < $1::date`, t.UTC().AddDate(0, 0, -1).Format(time.DateOnly)},
		{`DELETE FROM lst_alert_sends WHERE sent_at < $1::timestamptz`, stamp(t.AddDate(0, 0, -sendsKeepDays))},
	} {
		if err := dbExec(q.sql, q.arg); err != nil {
			logLine("listings: alerts prune failed")
		}
	}
}

// alertMailHour is the key of the counter row for the current hour.
func alertMailHour() string { return now().UTC().Format("2006-01-02T15") }

// countAlertMail counts one alert mail sent in this hour. Every successful
// alert send counts: confirms, renewals and digests alike.
func countAlertMail() {
	if err := dbExec(`INSERT INTO lst_alert_limits (key_hash, kind, day, count) VALUES ($1, 'mail', $2::date, 1)
 ON CONFLICT (kind, key_hash, day) DO UPDATE SET count = lst_alert_limits.count + 1`, alertMailHour(), now().UTC().Format(time.DateOnly)); err != nil {
		logLine("listings: alert mail not counted")
	}
}

// alertRoom is how many more alert mails this hour may send: three quarters
// of the hourly quota less the alert mails already counted for the hour. The
// rest of the quota stays for enquiry mail. It is 0 when the count cannot be
// read.
func alertRoom() int {
	rph := defaultMailRPH
	var p sdk.PermissionsResult
	if err := callHost("permissions", struct{}{}, &p); err == nil && p.Mail != nil && p.Mail.RecipientsPerHour > 0 {
		rph = p.Mail.RecipientsPerHour
	}
	var res struct {
		N int `json:"n"`
	}
	if err := dbJSON(`SELECT jsonb_build_object('n', COALESCE((SELECT sum(count) FROM lst_alert_limits
 WHERE kind = 'mail' AND key_hash = $1), 0))`, &res, alertMailHour()); err != nil {
		logLine("listings: alert mail quota not counted")
		return 0
	}
	return max(0, rph*3/4-res.N)
}

// alertBudget is how many alert mails one run may send: the per-run setting
// or the room left in the hour, whichever is smaller.
func alertBudget(s settings) int {
	return min(s.DigestPerRun, alertRoom())
}

// alertRun is the state of one cron run.
type alertRun struct {
	s        settings
	origin   string
	deadline time.Time
	budget   int
	site     string // the site name for mail subjects and bodies
	stopped  bool   // the mailer refused: nothing more this run
}

func (r *alertRun) canSend() bool {
	return !r.stopped && r.budget > 0 && now().Before(r.deadline)
}

// send mails one message and spends one unit of the budget. A refusal by the
// quota, or no mailer at all, ends the run's sending.
func (r *alertRun) send(m outMail, step string) bool {
	r.budget--
	err := sendMail(m)
	if err == nil {
		countAlertMail()
		return true
	}
	logMailStep(step, err)
	if hostCode(err, sdk.ErrRateLimited) || hostCode(err, sdk.ErrUnavailable) {
		r.stopped = true
	}
	return false
}

// alertRow is an alert as the cron reads it.
type alertRow struct {
	ID        int64        `json:"id"`
	Email     string       `json:"email"`
	Token     string       `json:"token"`
	Frequency string       `json:"frequency"`
	Filters   alertFilters `json:"filters"`
	CheckedAt string       `json:"checked_at"`
}

// ref is the mail view of a row, with the site name of this run.
func (r *alertRun) ref(a alertRow) alertRef {
	x := a.ref()
	x.Site = r.site
	return x
}

func (a alertRow) ref() alertRef {
	return alertRef{Email: a.Email, Token: a.Token, Title: a.Filters.Title, SearchHref: a.Filters.href()}
}

// href is the saved search as a site path with its query; "" when the search
// has no page (the sign-up on the alerts page itself).
func (a alertFilters) href() string {
	p := sitePath(a.Path)
	if p == "" {
		return ""
	}
	v := url.Values{}
	for k, val := range a.Q {
		v.Set(k, val)
	}
	if len(v) == 0 {
		return p
	}
	return p + "?" + v.Encode()
}

// listAlerts reads up to n alerts matching a fixed condition, in order. Both
// come from the code, never from input; args are the condition's parameters.
func listAlerts(cond, order string, n int, args ...any) ([]alertRow, error) {
	var rows []alertRow
	err := dbJSON(`SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'email', email, 'token', token,
 'frequency', frequency, 'filters', filters, 'checked_at', checked_at) ORDER BY `+order+`), '[]'::jsonb)
 FROM (SELECT * FROM lst_alerts WHERE `+cond+` ORDER BY `+order+` LIMIT `+strconv.Itoa(n)+`) a`, &rows, args...)
	return rows, err
}

// retryConfirms sends the confirm mails the quota refused at sign-up.
func (r *alertRun) retryConfirms() {
	if !r.canSend() {
		return
	}
	rows, err := listAlerts(`status = 'pending' AND confirm_sent_at IS NULL`, `created_at, id`, r.budget)
	if err != nil {
		logLine("listings: confirm retries not read")
		return
	}
	for _, a := range rows {
		if !r.canSend() {
			return
		}
		if r.send(alertConfirmMail(r.origin, r.ref(a)), "alert confirm") {
			markSent(`UPDATE lst_alerts SET confirm_sent_at = $2::timestamptz WHERE id = $1`, a.ID)
		}
	}
}

// renewals asks for the yearly confirmation of alerts confirmed over 12 months
// ago, once each. An alert not confirmed again is deleted 14 days after the
// mail by pruneAlerts.
func (r *alertRun) renewals() {
	if !r.canSend() {
		return
	}
	rows, err := listAlerts(`status = 'active' AND confirmed_at < $1::timestamptz AND renewal_sent_at IS NULL`,
		`confirmed_at, id`, r.budget, stamp(now().AddDate(-1, 0, 0)))
	if err != nil {
		logLine("listings: renewals not read")
		return
	}
	for _, a := range rows {
		if !r.canSend() {
			return
		}
		if r.send(renewalMail(r.origin, r.ref(a)), "alert renewal") {
			markSent(`UPDATE lst_alerts SET renewal_sent_at = $2::timestamptz WHERE id = $1`, a.ID)
		}
	}
}

// markSent records the send time of a mail, on the same clock the quota count
// reads.
func markSent(sql string, id int64) {
	if err := dbExec(sql, id, stamp(now())); err != nil {
		logLine("listings: alert send time not stored")
	}
}
