package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"
	"unicode"

	"hatamoto.dev/sdk"
)

const (
	mailBatch  = 10
	mailBudget = 4 * time.Second
	// cronTotalBudget is the whole cron run, under the 10 s on_cron_mail
	// timeout with margin for the last host call.
	cronTotalBudget = 8500 * time.Millisecond
)

// cronSyncLeft is the sync budget of a cron run that started elapsed ago:
// cronSyncBudget at most, what is left of cronTotalBudget otherwise.
func cronSyncLeft(elapsed time.Duration) time.Duration {
	return min(cronSyncBudget, cronTotalBudget-elapsed)
}

// mailCron queues the result mails that became due, sends a few, then drains
// pending entry writes for what time is left. It never fails the run: what is
// left stays queued for the next one.
func mailCron(sdk.CronEvent) error {
	return mailCronFrom(time.Now())
}

// mailCronFrom is mailCron for a run that started at start.
func mailCronFrom(start time.Time) error {
	enqueueDue()
	sendDue(mailBatch, mailBudget)
	left := cronSyncLeft(time.Since(start))
	if left <= 0 {
		return nil
	}
	loc, _ := siteLocation(loadSettings())
	if _, err := syncBatchBudget(sqlStore{}, hostEntities{}, loc, time.Now, left); err != nil {
		logWarn("fixtures: sync failed: " + hostCode(err))
	}
	return nil
}

type queueEntry struct {
	MatchID int64     `json:"match_id"`
	SideID  int64     `json:"side_id"`
	Kind    string    `json:"kind"`
	DueAt   time.Time `json:"due_at"`
}

// enqueueDue queues the due link mails of every recent match, one per side
// with a manager address. The unique key keeps a mail from being queued twice.
func enqueueDue() {
	s := loadSettings()
	loc, _ := siteLocation(s)
	morning, afterHours, days, _ := loadResultSettings()
	var cands []mailCandidate
	if err := dbJSON(sqlMailCandidates, &cands, days); err != nil {
		logWarn("fixtures: mail candidates failed: " + hostCode(err))
		return
	}
	now := time.Now()
	var entries []queueEntry
	for _, c := range cands {
		kinds := mailsToQueue(c.Kickoff, now, loc, s.DefaultDurationMinutes, morning, afterHours, days)
		for _, d := range dueMails(c.Kickoff, loc, s.DefaultDurationMinutes, morning, afterHours) {
			if !contains(kinds, d.Kind) {
				continue
			}
			if c.HomeMail {
				entries = append(entries, queueEntry{c.MatchID, c.HomeSideID, d.Kind, d.Due})
			}
			if c.AwayMail {
				entries = append(entries, queueEntry{c.MatchID, c.AwaySideID, d.Kind, d.Due})
			}
		}
	}
	if len(entries) == 0 {
		return
	}
	body, err := json.Marshal(entries)
	if err != nil {
		return
	}
	if err := dbExec(sqlMailEnqueue, string(body)); err != nil {
		logWarn("fixtures: mail enqueue failed: " + hostCode(err))
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// sendDue claims up to max queued mails and sends them one by one. It stops
// starting new rows after budget; rows not handled are released for the next
// run. A mail is marked sent only after the host accepted it.
func sendDue(max int, budget time.Duration) {
	rows, err := claimMail(max)
	if err != nil {
		logWarn("fixtures: mail claim failed: " + hostCode(err))
		return
	}
	if len(rows) == 0 {
		return
	}
	s := loadSettings()
	loc, _ := siteLocation(s)
	_, _, days, office := loadResultSettings()
	start := time.Now()
	origins := map[string]string{}
	pageOK := lazyBool(resultsPageExists)
	release := func(rest []mailRow) {
		for _, r := range rest {
			mailStep(sqlMailFree, r.ID, "release")
		}
	}
	for i, row := range rows {
		if time.Since(start) > budget {
			release(rows[i:])
			return
		}
		to, skip := mailTarget(row, office)
		if skip {
			mailStep(sqlMailSkip, row.ID, "skip")
			continue
		}
		var subject, text, htmlBody string
		var exp time.Time
		if row.Kind != "received" {
			exp = rowExpiry(row, loc, days, time.Now())
			if !time.Now().Before(exp) {
				mailStep(sqlMailSkip, row.ID, "skip")
				continue
			}
		}
		if row.Kind == "received" {
			subject, text, htmlBody = receivedMail(row, s.MailFromName)
		} else {
			origin, ok := origins[row.EntityID]
			if !ok {
				origin = entityOrigin(row.EntityID)
				origins[row.EntityID] = origin
			}
			if origin == "" {
				mailStep(sqlMailFree, row.ID, "release")
				continue
			}
			key, err := resultKey()
			if err != nil {
				logWarn("fixtures: result key failed: " + hostCode(err))
				release(rows[i:])
				return
			}
			tok := signResult(key, row.MatchID, row.SideID, exp)
			if err := dbExec(sqlUpsertToken, tokenHash(tok), row.MatchID, row.SideID, timeArg(exp)); err != nil {
				logWarn("fixtures: mail token failed: " + hostCode(err))
				mailStep(sqlMailFail, row.ID, "fail")
				continue
			}
			link := origin + "/p/fixtures/r/" + tok
			if pageOK() {
				link = pageLink(origin, tok)
			}
			subject, text, htmlBody = requestMail(row, link, exp, loc, s.MailFromName)
		}
		err := callHost(sdk.FnMailSend, map[string]any{"to": []string{to}, "subject": subject, "text": text, "html": htmlBody}, nil)
		var he *sdk.HostError
		switch {
		case err == nil:
			mailStep(sqlMailSent, row.ID, "sent")
		case errors.As(err, &he) && he.Code == sdk.ErrRateLimited:
			logWarn("fixtures: mail send rate limited")
			release(rows[i:])
			return
		default:
			logWarn("fixtures: mail send failed: " + hostCode(err))
			mailStep(sqlMailFail, row.ID, "fail")
		}
	}
}

// rowExpiry is when the link in a queued mail stops working. A resend is a
// fresh link, so it counts from the later of kick-off and now; the other kinds
// count from the kick-off, and are not sent once that has passed.
func rowExpiry(r mailRow, loc *time.Location, days int, now time.Time) time.Time {
	base := r.Kickoff
	if r.Kind == "resend" && now.After(base) {
		base = now
	}
	return linkExpiry(base, loc, days)
}

// mailTarget is the address a row goes to. skip is true for a mail that has no
// point any more or nowhere to go.
func mailTarget(r mailRow, office string) (to string, skip bool) {
	if r.Kind == "received" {
		return office, office == ""
	}
	if !r.Open || r.State != "scheduled" || r.Email == "" {
		return "", true
	}
	return r.Email, false
}

// mailStep runs one queue status statement; a failure is logged by step only.
func mailStep(sql string, id int64, step string) {
	if err := dbExec(sql, id); err != nil {
		logWarn("fixtures: mail " + step + " failed: " + hostCode(err))
	}
}

// entityOrigin is the site origin as the match entry's url gives it, "" when
// the entry does not exist yet or the host refuses.
func entityOrigin(entityID string) string {
	if entityID == "" {
		return ""
	}
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": entityID}, &e); err != nil {
		return ""
	}
	return originOf(e.URL)
}

// oneLine trims s and turns control characters into spaces.
func oneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

// requestMail is the link mail: the morning one on match day, the "after" one
// (also used for a resend) once the match should be over.
func requestMail(r mailRow, link string, exp time.Time, loc *time.Location, from string) (subject, text, htmlBody string) {
	side, opp := oneLine(r.Side), oneLine(r.Opponent)
	greeting := "Hi,"
	if m := oneLine(r.Manager); m != "" {
		greeting = "Hi " + m + ","
	}
	var lead string
	if r.Kind == "morning" {
		subject = "Result link: " + side + " v " + opp
		lead = side + " play " + opp + " today at " + r.Kickoff.In(loc).Format("15:04") + ". When the match is over, send the score here:"
	} else {
		subject = "How did " + side + " get on?"
		lead = "How did " + side + " get on against " + opp + "? Send the score here:"
	}
	foot := "This link works for this match only and expires on " + exp.In(loc).Format("Monday") + ". The office can correct a score."
	sig := oneLine(from)
	text = greeting + "\n\n" + lead + "\n\n" + link + "\n\n" + foot
	htmlBody = "<p>" + html.EscapeString(greeting) + "</p>\n<p>" + html.EscapeString(lead) + "</p>\n" +
		`<p><a href="` + html.EscapeString(link) + `">` + html.EscapeString(link) + "</a></p>\n<p>" + html.EscapeString(foot) + "</p>\n"
	if sig != "" {
		text += "\n\n" + sig
		htmlBody += "<p>" + html.EscapeString(sig) + "</p>\n"
	}
	return subject, text, htmlBody
}

// receivedMail tells the office a result came in by link. It carries no link
// to the form.
func receivedMail(r mailRow, from string) (subject, text, htmlBody string) {
	home, away := oneLine(r.Home), oneLine(r.Away)
	score := oneLine(r.ScoreText)
	if r.HomeScore != nil && r.AwayScore != nil {
		score = fmt.Sprintf("%d-%d", *r.HomeScore, *r.AwayScore)
	}
	if r.HomeScore != nil && r.AwayScore != nil {
		subject = "Result in: " + home + " " + score + " " + away
	} else {
		subject = "Result in: " + home + " v " + away + " " + score
	}
	lines := []string{home + " v " + away + ": " + score + "."}
	if line := oneLine(r.ReportLine); line != "" {
		lines = append(lines, "Line for the website: "+line)
	}
	lines = append(lines, "Sent by the "+oneLine(r.Side)+" link.")
	var b strings.Builder
	for _, l := range lines {
		b.WriteString("<p>" + html.EscapeString(l) + "</p>\n")
	}
	text = strings.Join(lines, "\n\n")
	htmlBody = b.String()
	if sig := oneLine(from); sig != "" {
		text += "\n\n" + sig
		htmlBody += "<p>" + html.EscapeString(sig) + "</p>\n"
	}
	return subject, text, htmlBody
}

// lazyBool runs f at most once, on first use.
func lazyBool(f func() bool) func() bool {
	var done, v bool
	return func() bool {
		if !done {
			v, done = f(), true
		}
		return v
	}
}
