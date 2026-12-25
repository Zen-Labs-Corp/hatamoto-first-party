package main

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// The owner can reword the guest's confirmation and cancellation mails. A text
// replaces the subject and the opening paragraphs; the stay rows, prices,
// links and the hotel's contact stay as the booking flow builds them.

const (
	maxEmailSubject = 200
	maxEmailBody    = 8000
)

// emailKinds are the texts the owner edits. pre_arrival rewords the check-in
// invitation; guide_ready rewords the house guide email of a whole home.
var emailKinds = []string{"confirmation", "cancellation", "pre_arrival",
	"guide_ready", "balance_due", "balance_reminder", "balance_paid", "owner_balance_unpaid",
	"owner_feed_broken", "owner_feed_recovered"}

// emailPlaceholders are the only words a text may use; anything else stays as typed.
var emailPlaceholders = []string{"{guest}", "{room}", "{check_in}", "{check_out}", "{code}", "{link}"}

// mailKindText maps a mail kind of the flow to the text kind that rewords it.
var mailKindText = map[string]string{mailConfirm: "confirmation", mailCancel: "cancellation", mailCheckinInvite: "pre_arrival", mailGuideReady: "guide_ready",
	mailBalanceDue: "balance_due", mailBalanceReminder: "balance_reminder", mailBalancePaid: "balance_paid", mailOwnerBalanceUnpaid: "owner_balance_unpaid",
	mailOwnerFeedBroken: "owner_feed_broken", mailOwnerFeedRecovered: "owner_feed_recovered"}

// defaultEmail is the subject and body used until the owner saves a text.
func defaultEmail(kind string) (subject, body string) {
	switch kind {
	case "confirmation":
		return "Booking confirmed {code}", "Your booking {code} is confirmed."
	case "cancellation":
		return "Booking cancelled {code}", "Your booking {code} is cancelled."
	case "pre_arrival":
		return "Check in online before you arrive {code}",
			"Your stay in {room} starts on {check_in}. Save time at the desk and check in online: {link}"
	case "guide_ready":
		return "Your stay at {room} {code}", "Your stay in {room} starts on {check_in}. Your arrival details and house guide: {link}"
	case "balance_due":
		return "Balance due {code}", "The balance for your stay in {room} from {check_in} is due soon. You can pay it from your booking: {link}"
	case "balance_reminder":
		return "Reminder: balance due {code}", "The balance for your stay in {room} from {check_in} is still open. You can pay it from your booking: {link}"
	case "balance_paid":
		return "Balance received {code}", "Thank you. We received the balance for your stay in {room} from {check_in}."
	case "owner_balance_unpaid":
		return "Balance not paid {code}", "{guest} has not paid the balance for {room} from {check_in} to {check_out}. The guest can still pay from their booking link. Nothing was cancelled."
	case "owner_feed_broken":
		return "Calendar feed failing: {room}", "The calendar feed for {room} could not be read 3 times in a row. We keep the last good data. Check the address on the Channels tab."
	case "owner_feed_recovered":
		return "Calendar feed working again: {room}", "The calendar feed for {room} is read again."
	}
	return "", ""
}

func validEmailKind(kind string) bool {
	for _, k := range emailKinds {
		if k == kind {
			return true
		}
	}
	return false
}

type emailRow struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// storedEmail is the owner's text of a kind. A host error or an empty row is
// "none": a mail never fails because of its text.
func storedEmail(kind string) (emailRow, bool) {
	var row emailRow
	err := dbJSON(`SELECT COALESCE((SELECT jsonb_build_object('subject', subject, 'body', body)
  FROM stay_email_templates WHERE kind = $1), 'null'::jsonb)`, &row, kind)
	return row, err == nil && row.Subject != "" && row.Body != ""
}

// emailText is the subject and body of a kind: the owner's text when saved
// (custom), the default otherwise. vars is read only when a saved text is
// used. Placeholders are replaced in one pass, so a value that looks like a
// placeholder (a guest named "{room}") is never expanded again.
func emailText(kind string, vars func() map[string]string) (subject, body string, custom bool) {
	row, ok := storedEmail(kind)
	if !ok {
		subject, body = defaultEmail(kind)
		return subject, body, false
	}
	pairs := make([]string, 0, 2*len(emailPlaceholders))
	v := vars()
	for _, p := range emailPlaceholders {
		pairs = append(pairs, p, v[strings.Trim(p, "{}")])
	}
	r := strings.NewReplacer(pairs...)
	return plainText(r.Replace(row.Subject), false), r.Replace(row.Body), true
}

// manageLink is the guest's manage page, empty without a site address.
func manageLink(b *bookingView) string {
	origin := originOf(b.SiteOrigin)
	key, err := hmacSecret()
	if origin == "" || err != nil {
		return ""
	}
	return origin + pathManage + "?" + stepState{Token: signCode(key, kindBooking, b.Secret)}.query().Encode()
}

// emailVars are the placeholder values of a booking; fact gives its room entry
// (one lookup per mail, made only when a value is needed).
func emailVars(b *bookingView, fact func() roomFact) map[string]string {
	room := fact().Name
	day := func(d string) string {
		if t, err := time.Parse(dateLayout, d); err == nil {
			return t.Format("2 Jan 2006")
		}
		return d
	}
	return map[string]string{
		"guest": plainText(capRunes(b.GuestName, 80), false), "room": plainText(room, false),
		"check_in": day(b.CheckIn), "check_out": day(b.CheckOut), "code": b.Code, "link": manageLink(b),
	}
}

// withEmailText applies the owner's text of the mail's kind to doc: the
// subject, and the opening paragraphs after the greeting. keep is a sentence
// that stays after the text (the cancellation's refund line).
func withEmailText(kind string, doc mailDoc, b *bookingView, keep string, fact func() roomFact) mailDoc {
	textKind, ok := mailKindText[kind]
	if !ok {
		return doc
	}
	subject, body, custom := emailText(textKind, func() map[string]string {
		v := emailVars(b, fact)
		if (kind == mailCheckinInvite || kind == mailGuideReady) && len(doc.Links) > 0 {
			v["link"] = doc.Links[0][1] // the check-in link (the stay link for the guide), not the manage link
		}
		return v
	})
	if !custom {
		return doc
	}
	doc.Subject = subject
	doc.Lead = append([]string{greeting(b)}, bodyParagraphs(body)...)
	if keep != "" {
		doc.Lead = append(doc.Lead, keep)
	}
	return doc
}

// bodyParagraphs splits an owner's text at blank lines into plain paragraphs.
func bodyParagraphs(body string) []string {
	var out []string
	for _, p := range strings.Split(strings.ReplaceAll(body, "\r", ""), "\n\n") {
		if p = plainText(p, true); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// placeholdersOf are the words the text of a kind may use: the feed emails know {room} only.
func placeholdersOf(kind string) []string {
	if kind == "owner_feed_broken" || kind == "owner_feed_recovered" {
		return []string{"{room}"}
	}
	return emailPlaceholders
}

type emailOut struct {
	Kind         string   `json:"kind"`
	Subject      string   `json:"subject"`
	Body         string   `json:"body"`
	Custom       bool     `json:"custom"`
	Placeholders []string `json:"placeholders"`
}

// serveEmailsGet is GET /admin/emails (owner): the three texts, saved or default.
func serveEmailsGet(u *sdk.HTTPUser) sdk.HTTPResponse {
	if !ownerOnly(u) {
		return forbidden()
	}
	var rows []struct {
		Kind string `json:"kind"`
		emailRow
	}
	if err := dbJSON(`SELECT COALESCE(jsonb_agg(jsonb_build_object('kind', kind, 'subject', subject, 'body', body) ORDER BY kind), '[]'::jsonb)
FROM stay_email_templates`, &rows); err != nil {
		return unavailable()
	}
	out := make([]emailOut, 0, len(emailKinds))
	for _, k := range emailKinds {
		subject, body := defaultEmail(k)
		e := emailOut{Kind: k, Subject: subject, Body: body, Placeholders: placeholdersOf(k)}
		for _, r := range rows {
			if r.Kind == k {
				e.Subject, e.Body, e.Custom = r.Subject, r.Body, true
			}
		}
		out = append(out, e)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "emails": out})
}

// serveEmailsPost is POST /admin/emails (owner): save or reset one text.
func serveEmailsPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var in struct {
		Kind    string `json:"kind"`
		Op      string `json:"op"`
		Subject string `json:"subject"`
		Body    string `json:"body"`
	}
	if msg := decodeBody(r, &in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if !validEmailKind(in.Kind) {
		return failReply(http.StatusNotFound, "unknown text")
	}
	switch in.Op {
	case "reset":
		if err := dbExec(`DELETE FROM stay_email_templates WHERE kind = $1`, in.Kind); err != nil {
			return unavailable()
		}
	case "save":
		subject, body := plainText(in.Subject, false), plainText(in.Body, true)
		if n := utf8.RuneCountInString(subject); n < 1 || n > maxEmailSubject || !utf8.ValidString(subject) {
			return failReply(http.StatusBadRequest, "the subject is 1 to 200 characters")
		}
		if n := utf8.RuneCountInString(body); n < 1 || n > maxEmailBody || !utf8.ValidString(body) {
			return failReply(http.StatusBadRequest, "the text is 1 to 8000 characters")
		}
		if err := dbExec(`INSERT INTO stay_email_templates (kind, subject, body) VALUES ($1, $2, $3)
ON CONFLICT (kind) DO UPDATE SET subject = EXCLUDED.subject, body = EXCLUDED.body, updated_at = now()`,
			in.Kind, subject, body); err != nil {
			return unavailable()
		}
	default:
		return failReply(http.StatusBadRequest, "unknown action")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
