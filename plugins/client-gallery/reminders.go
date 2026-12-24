package main

import (
	"time"

	"hatamoto.dev/sdk"
)

// unsubAction is the public path of the unsubscribe routes; the token follows.
const unsubAction = "/p/client-gallery/unsubscribe/"

// Statements of the reminders. Every address is matched by the sha256 of its lower-case form, as the mail log keeps it.
const (
	// sqlReminderGalleries lists open, invited-by-link galleries closing within the window. $1 today, $2 today + the largest reminder day.
	sqlReminderGalleries = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', g.id, 'title', g.title, 'entry_url', g.entry_url,
  'closes_on', to_char(g.closes_on, 'YYYY-MM-DD')) ORDER BY g.closes_on, g.id), '[]'::jsonb)
FROM (SELECT id, title, entry_url, closes_on FROM cg_galleries
  WHERE closed_at IS NULL AND entry_id IS NOT NULL AND closes_on BETWEEN $1::date AND $2::date AND entry_url ~ '^https?://'
  ORDER BY closes_on, id LIMIT 200) g`

	// sqlReminderRecipients lists who still lacks the reminder of this round: email visitors who did not unsubscribe and the
	// invited client unless the client is a visitor too. $1 gallery, $2 days, $3 closes_on. visitor is null for the client.
	sqlReminderRecipients = `SELECT COALESCE(jsonb_agg(to_jsonb(r)), '[]'::jsonb) FROM (
  SELECT visitor, email FROM (
    SELECT v.id AS visitor, v.email AS email FROM cg_visitors v
    WHERE v.gallery_id = $1::bigint AND v.email IS NOT NULL AND v.unsubscribed_at IS NULL
    UNION ALL
    SELECT NULL::bigint, g.client_email FROM cg_galleries g
    WHERE g.id = $1::bigint AND g.invited_at IS NOT NULL AND g.client_email <> ''
      AND NOT EXISTS (SELECT 1 FROM cg_visitors v WHERE v.gallery_id = g.id AND lower(v.email) = lower(g.client_email))
  ) a
  WHERE NOT EXISTS (SELECT 1 FROM cg_mail_log m WHERE m.kind = 'reminder' AND m.gallery_id = $1::bigint
    AND m.reminder_days = $2::int AND m.closes_on = $3::date
    AND m.recipient_hash = encode(sha256(convert_to(lower(a.email), 'UTF8')), 'hex'))
  ORDER BY visitor NULLS FIRST, email LIMIT 100) r`

	// sqlReminderClaim books the reminder before it is sent; the id is null when it is already booked.
	// $1 gallery, $2 visitor (0 = the client), $3 address hash, $4 days, $5 closes_on.
	sqlReminderClaim = `WITH c AS (INSERT INTO cg_mail_log (gallery_id, visitor_id, kind, recipient_hash, reminder_days, closes_on)
  VALUES ($1::bigint, NULLIF($2::bigint, 0), 'reminder', $3::text, $4::int, $5::date)
  ON CONFLICT (gallery_id, recipient_hash, reminder_days, closes_on) WHERE kind = 'reminder' DO NOTHING RETURNING id)
SELECT to_jsonb((SELECT id FROM c))`

	// sqlReminderUnclaim takes a booking back when the mail did not go out. $1 log id.
	sqlReminderUnclaim = `DELETE FROM cg_mail_log WHERE id = $1::bigint`

	// sqlUnsubToken stores the hash of a visitor's unsubscribe token. $1 visitor, $2 hash.
	sqlUnsubToken = `UPDATE cg_visitors SET unsub_token_hash = $2::text WHERE id = $1::bigint`
)

// reminderGallery is a row of sqlReminderGalleries.
type reminderGallery struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	EntryURL string `json:"entry_url"`
	ClosesOn string `json:"closes_on"`
}

// reminderRecipient is a row of sqlReminderRecipients.
type reminderRecipient struct {
	Visitor *int64 `json:"visitor"`
	Email   string `json:"email"`
}

// dueDay is the smallest reminder day that is at least daysLeft; days is sorted descending.
func dueDay(daysLeft int, days []int) (int, bool) {
	best, found := 0, false
	for _, d := range days {
		if d >= daysLeft && (!found || d < best) {
			best, found = d, true
		}
	}
	return best, found
}

// reminderText is the plain-text reminder; link is the unsubscribe link, "" for the client.
func reminderText(g reminderGallery, site, ownerEmail, link string) string {
	text := "The gallery " + g.Title + " is open until " + longDate(&g.ClosesOn) + ". Open it: " + g.EntryURL + "\n" + mailFooter(site, ownerEmail)
	if link != "" {
		text += "\nStop these reminders: " + link + "\n"
	}
	return text
}

// sendReminders mails the reminders of the galleries that close soon, once per address and round.
// A reminder is booked in the mail log before it is sent, so overlapping runs never send twice; a mail
// that fails takes its booking back. It stops when the host's mail quota or the mail service is gone, or at over().
func sendReminders(over func() bool) {
	cfg := loadSettings()
	if len(cfg.ReminderDays) == 0 || over() {
		return
	}
	day, _ := time.Parse(dayLayout, today())
	var galleries []reminderGallery
	last := day.AddDate(0, 0, cfg.ReminderDays[0]).Format(dayLayout)
	if err := dbJSON(sqlReminderGalleries, &galleries, today(), last); err != nil {
		warnLog("reminders failed", err)
		return
	}
	site := ""
	if len(galleries) > 0 {
		site = siteTitle()
	}
	for _, g := range galleries {
		closes, err := time.Parse(dayLayout, g.ClosesOn)
		if err != nil {
			continue
		}
		days, ok := dueDay(int(closes.Sub(day).Hours()/24), cfg.ReminderDays)
		origin := galleryOrigin(g.EntryURL)
		if !ok || origin == "" {
			continue
		}
		var to []reminderRecipient
		if err := dbJSON(sqlReminderRecipients, &to, g.ID, days, g.ClosesOn); err != nil {
			warnLog("reminders failed", err)
			return
		}
		for _, r := range to {
			if over() {
				return
			}
			if stop := remindOne(g, r, days, origin, site, cfg.OwnerEmail); stop {
				return
			}
		}
	}
}

// remindOne books and sends one reminder. It reports true when the run must stop.
func remindOne(g reminderGallery, r reminderRecipient, days int, origin, site, ownerEmail string) bool {
	var visitor int64
	if r.Visitor != nil {
		visitor = *r.Visitor
	}
	var claim *int64
	if err := dbJSON(sqlReminderClaim, &claim, g.ID, visitor, addressHash(r.Email), days, g.ClosesOn); err != nil {
		warnLog("reminder booking failed", err)
		return false
	}
	if claim == nil {
		return false
	}
	unclaim := func() {
		if err := dbExec(sqlReminderUnclaim, *claim); err != nil {
			warnLog("reminder booking not undone", err)
		}
	}
	link := ""
	var headers map[string]string
	if r.Visitor != nil {
		tok, err := newToken()
		if err != nil {
			unclaim()
			return false
		}
		if err := dbExec(sqlUnsubToken, visitor, tokenHash(tok)); err != nil {
			warnLog("unsubscribe token not stored", err)
			unclaim()
			return false
		}
		link = origin + unsubAction + tok
		if origin[:5] == "https" {
			headers = map[string]string{sdk.HeaderListUnsubscribe: "<" + link + ">", sdk.HeaderListUnsubscribePost: sdk.ListUnsubscribeOneClick}
		}
	}
	subject := "Reminder: " + g.Title + " closes on " + longDate(&g.ClosesOn)
	switch code := serviceMail(r.Email, subject, reminderText(g, site, ownerEmail, link), headers); code {
	case "":
	case sdk.ErrRateLimited, sdk.ErrUnavailable:
		unclaim()
		return true
	default:
		unclaim()
	}
	return false
}
