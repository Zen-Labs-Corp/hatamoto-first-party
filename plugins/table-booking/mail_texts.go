package main

import (
	"fmt"
	"html"
	"net/url"
	"strings"
)

const (
	mailConfirm  = "confirm"
	mailChange   = "change"
	mailCancel   = "cancel"
	mailReminder = "reminder"
	mailOwner    = "owner"
)

// mailLinks are the absolute links of a guest mail. They are empty when the
// sealed manage secret cannot be opened or the site origin is unknown; the
// text then sends the guest to the link in their confirmation email.
type mailLinks struct{ Manage, Calendar string }

// linksFor opens the sealed secret of the booking and builds the links.
func linksFor(b *bookingView, origin string) mailLinks {
	if origin == "" {
		return mailLinks{}
	}
	tok, ok := open(b.TokenSealed, fmt.Sprintf("tok:%d", b.ID))
	if !ok || !tokenRe.MatchString(tok) {
		return mailLinks{}
	}
	key, err := hmacKey()
	if err != nil {
		return mailLinks{}
	}
	return mailLinks{
		Manage:   origin + pathManage + "?" + url.Values{"t": {tok}}.Encode(),
		Calendar: origin + "/p/table-booking/ics/" + icsToken(key, tok),
	}
}

const noLinkText = "Please use the link in your confirmation email to change or cancel."

// when is "Friday 15 January 2027 at 20:15" in the venue's time zone.
func whenText(b *bookingView, s engineSettings) string {
	return b.Starts().In(s.Loc).Format("Monday 2 January 2006 [at] 15:04")
}

// firstName is the first word of a name, "" for none.
func firstName(name string) string {
	first, _, _ := strings.Cut(plainText(name, false), " ")
	return first
}

// compose builds one mail: the subject, the text and the html. Every value
// that came from a guest goes through plainText; the html is escaped. The
// owner mail carries no dietary note, and no mail carries one.
func compose(kind string, b *bookingView, s engineSettings, origin string) (subject, text, htmlBody string) {
	venue := plainText(s.Venue, false)
	at := ""
	if venue != "" {
		at = " at " + venue
	}
	when := strings.Replace(whenText(b, s), "[at]", "at", 1)
	facts := []string{"Booking " + b.Ref, when, fmt.Sprintf("%d guests", b.Party)}
	if b.AreaName != "" {
		facts = append(facts, plainText(b.AreaName, false))
	}
	hello := "Hi"
	if f := firstName(b.Name); f != "" {
		hello += " " + f
	}
	l := linksFor(b, origin)
	var lines []string
	switch kind {
	case mailConfirm:
		subject = "Your table" + at + " is booked"
		lines = append(lines, hello+",", "", "Your table is booked.", "")
	case mailChange:
		subject = "Your booking" + at + " was changed"
		lines = append(lines, hello+",", "", "Your booking was changed. These are the new details.", "")
	case mailReminder:
		subject = "Are you still coming" + at + "?"
		lines = append(lines, hello+",", "", "A reminder of your booking. If your plans changed, please let us know so we can offer the table to someone else.", "")
	case mailCancel:
		subject = "Your booking" + at + " was cancelled"
		lines = append(lines, hello+",", "", "Your booking was cancelled.", "")
	case mailOwner:
		state := "New or changed booking"
		if b.Status == "cancelled" {
			state = "Cancelled booking"
		}
		subject = state + " " + b.Ref
		lines = append(lines, state+".", "")
		facts = append(facts, "Guest: "+plainText(b.Name, false))
		if p := plainText(b.Phone, false); p != "" {
			facts = append(facts, "Phone: "+p)
		}
		if e := plainText(b.Email, false); e != "" {
			facts = append(facts, "Email: "+e)
		}
		if o := plainText(b.Occasion, false); o != "" {
			facts = append(facts, "Occasion: "+o)
		}
	}
	lines = append(lines, facts...)
	if kind == mailConfirm || kind == mailChange || kind == mailReminder {
		lines = append(lines, "")
		if l.Manage != "" {
			lines = append(lines, "Change or cancel: "+l.Manage)
			if kind != mailReminder {
				lines = append(lines, "Add to calendar: "+l.Calendar)
			}
		} else {
			lines = append(lines, noLinkText)
		}
		if s.Address != "" {
			lines = append(lines, "", "Getting here: "+plainText(s.Address, false))
		}
	}
	if kind != mailOwner {
		if contact := contactLine(s); contact != "" {
			lines = append(lines, "", contact)
		}
	}
	text = strings.Join(lines, "\n")
	return subject, text, htmlOf(lines)
}

// contactLine is "Questions? Call 555 0100 or write to a@b.c".
func contactLine(s engineSettings) string {
	var parts []string
	if p := plainText(s.Phone, false); p != "" {
		parts = append(parts, "call "+p)
	}
	if e := plainText(s.Contact, false); e != "" {
		parts = append(parts, "write to "+e)
	}
	if len(parts) == 0 {
		return ""
	}
	return "Questions? Please " + strings.Join(parts, " or ") + "."
}

// linkLabels are the lines the plugin builds itself that carry a link. Only
// these become anchors: any other line may hold guest text, which is never
// linked.
var linkLabels = map[string]bool{"Change or cancel": true, "Add to calendar": true}

// htmlOf is the text as escaped paragraphs; a line of linkLabels with a link
// becomes an anchor.
func htmlOf(lines []string) string {
	var b strings.Builder
	for _, ln := range lines {
		if ln == "" {
			continue
		}
		label, link, ok := strings.Cut(ln, ": ")
		if ok && linkLabels[label] && strings.HasPrefix(link, "https://") && !strings.ContainsAny(link, " \"<>") {
			b.WriteString("<p>" + html.EscapeString(label) + `: <a href="` + html.EscapeString(link) + `">` + html.EscapeString(link) + "</a></p>\n")
			continue
		}
		b.WriteString("<p>" + html.EscapeString(ln) + "</p>\n")
	}
	return b.String()
}

// wanted reports whether a mail of the kind still makes sense for the
// booking's status.
func wanted(kind string, b *bookingView) bool {
	if kind == mailCancel {
		return b.Status == "cancelled"
	}
	if kind == mailOwner {
		return b.Status == "confirmed" || b.Status == "cancelled"
	}
	return b.Status == "confirmed"
}
