package main

import (
	"errors"
	"strings"
	"time"
	"unicode"

	"hatamoto.dev/sdk"
)

// The texts of the mails. Plain text, fixed English: the owner may replace the
// subject and the intro of each kind (cb_mail_templates), never the facts and
// the links, which code adds.

// maxSubject is the longest subject sent, in runes.
const maxSubject = 200

// mailKinds are the kinds of cb_mail_templates.
var mailKinds = []string{"signin_link", "booked", "cancelled", "late_cancel", "waitlist_joined", "waitlist_promoted", "reminder", "session_cancelled", "purchase_receipt", "membership_failed", "register_link", "booking_failed_refunded"}

// mailTemplate is the editable part of a mail.
type mailTemplate struct{ Subject, Intro string }

var mailDefaults = map[string]mailTemplate{
	"signin_link":             {"Your sign-in link", "Use this link to sign in. It works once and for {minutes} minutes. If you did not ask for it, ignore this email."},
	"booked":                  {"You're booked: {class}, {when}", "See you there."},
	"cancelled":               {"Cancelled: {class}, {when}", "Your booking is cancelled."},
	"late_cancel":             {"Late cancel: {class}, {when}", "Your booking is cancelled. It was less than the cancel window before class, so it counts as a late cancel."},
	"waitlist_joined":         {"On the waitlist: {class}, {when}", "You're on the waitlist. If a spot opens we book you in and email you."},
	"waitlist_promoted":       {"A spot opened: you're in. {class}, {when}", "A spot opened and we booked you in."},
	"reminder":                {"Tomorrow: {class}, {when}", "A reminder of your class."},
	"session_cancelled":       {"Cancelled: {class}, {when}", "We're sorry: this class had to be cancelled."},
	"purchase_receipt":        {"Receipt: {product}", "Thank you for your purchase."},
	"membership_failed":       {"Payment failed: {product}", "Your membership payment did not go through. Update your card to keep booking."},
	"register_link":           {"Register: {class}, {when}", "Here is the register for your class. Open the link on your phone to mark who is in, late or not there, and add walk-ins. It works for this class only, until the end of its day."},
	"booking_failed_refunded": {"Refunded: {class}, {when}", "Your payment arrived after the desk for {when} was taken, so we refunded it to your card."},
}

// mailFacts is what a mail says. Links are label and absolute URL.
type mailFacts struct {
	Name, Class, When, Room, Instructor, Studio, Sign, Minutes, Product string
	Lines                                                               []string
	// Dates are the days of a desk-day purchase, one fact line each; Arrival
	// is its arrival info, a block of its own. Only the booked mail of a day
	// sets them.
	Dates   []string
	Arrival string
	Links   [][2]string
	// RoomBooking is an hourly room booking: Class holds the room's name and
	// is labelled "Room", and there is no separate Room line.
	RoomBooking bool
	// Day is a desk-day booking: its first fact is labelled "Booking", not "Class".
	Day bool
}

const templatesSQL = `SELECT COALESCE(jsonb_object_agg(kind, jsonb_build_object('subject', subject, 'intro', intro)), '{}'::jsonb) FROM cb_mail_templates`

// loadTemplates returns the text of every kind: the owner's override where
// there is one, the default for an empty or missing field. A database error
// gives the defaults.
func loadTemplates() map[string]mailTemplate {
	out := make(map[string]mailTemplate, len(mailKinds))
	for _, k := range mailKinds {
		out[k] = mailDefaults[k]
	}
	var rows map[string]struct {
		Subject string `json:"subject"`
		Intro   string `json:"intro"`
	}
	if err := dbJSON(templatesSQL, &rows); err != nil {
		logStep("mail templates", err)
		return out
	}
	for _, k := range mailKinds {
		t := out[k]
		if r, ok := rows[k]; ok {
			if r.Subject != "" {
				t.Subject = r.Subject
			}
			if r.Intro != "" {
				t.Intro = r.Intro
			}
		}
		out[k] = t
	}
	return out
}

// plainText trims s and turns control characters into spaces; keepLines lets
// line breaks and tabs stay.
func plainText(s string, keepLines bool) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case keepLines && (r == '\n' || r == '\t'):
			return r
		case r == '\r' && keepLines:
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// composeMail renders one mail of a kind: the subject on one line and the
// text. Placeholders {name} {class} {when} {studio} {minutes} {product} of the template
// take the facts; the facts and the links are added after the intro whatever
// the template says.
func composeMail(kind string, f mailFacts, t mailTemplate) (subject, text string) {
	if t.Subject == "" {
		t.Subject = mailDefaults[kind].Subject
	}
	if t.Intro == "" {
		t.Intro = mailDefaults[kind].Intro
	}
	val := func(s string) string { return plainText(s, false) }
	fill := strings.NewReplacer("{name}", val(f.Name), "{class}", val(f.Class), "{when}", val(f.When),
		"{studio}", val(f.Studio), "{minutes}", val(f.Minutes), "{product}", val(f.Product))
	subject = capRunes(plainText(fill.Replace(t.Subject), false), maxSubject)

	var b strings.Builder
	if name := capRunes(val(f.Name), 120); name != "" {
		b.WriteString("Hi " + name + ",\n\n")
	} else {
		b.WriteString("Hi,\n\n")
	}
	b.WriteString(plainText(fill.Replace(t.Intro), true) + "\n")
	var facts []string
	first := "Class"
	if f.RoomBooking {
		first = "Room"
	} else if f.Day {
		first = "Booking"
	}
	for _, kv := range [][2]string{{first, f.Class}, {"When", f.When}, {"Room", f.Room}, {"Instructor", f.Instructor}} {
		if v := val(kv[1]); v != "" {
			facts = append(facts, kv[0]+": "+v)
		}
	}
	for _, l := range f.Lines {
		if l = val(l); l != "" {
			facts = append(facts, l)
		}
	}
	for _, d := range f.Dates {
		if d = val(d); d != "" {
			facts = append(facts, "Day: "+d)
		}
	}
	if len(facts) > 0 {
		b.WriteString("\n" + strings.Join(facts, "\n") + "\n")
	}
	if arrival := plainText(f.Arrival, true); arrival != "" {
		b.WriteString("\nArrival\n" + arrival + "\n")
	}
	if len(f.Links) > 0 {
		b.WriteString("\n")
		for _, l := range f.Links {
			b.WriteString(val(l[0]) + ": " + val(l[1]) + "\n")
		}
	}
	sign := val(f.Sign)
	if sign == "" {
		sign = val(f.Studio)
	}
	if sign != "" {
		b.WriteString("\n" + sign + "\n")
	}
	return subject, b.String()
}

// sendMail sends one message to one recipient, in plain text. The subject is
// one line.
func sendMail(to, subject, text string) error {
	return callHost(sdk.FnMailSend, map[string]any{
		"to":      []string{to},
		"subject": capRunes(plainText(subject, false), maxSubject),
		"text":    text,
	}, nil)
}

// mailRetryable reports that a failed send is worth trying again later: the
// host's mail quota is used up or the mail service is down.
func mailRetryable(err error) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && (he.Code == sdk.ErrRateLimited || he.Code == sdk.ErrUnavailable)
}

// whenText is a session start as the mails say it: "Mon 8 Dec, 07:00".
func whenText(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("Mon 2 Jan, 15:04")
}
