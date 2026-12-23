package main

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The mail the plugin queues. Neither a subject nor a body holds an answer,
// the form name or a flag; a subject holds no name either (CONTRACT section
// 14). The recipient is the only personal detail, and it is not text.

// oneLine drops control characters, collapses white space and cuts to max
// runes.
func oneLine(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max])
	}
	return s
}

// receiptMail is the receipt a person gets after sending a form: it says the
// form arrived and that the answers are not in the mail. site is the site
// title, phone the contact phone; either may be empty.
func receiptMail(site, phone string) (subject, body string) {
	subject = "Your form was received"
	if site = oneLine(site, 80); site != "" {
		subject = "Your form is with " + site
	}
	body = "Thank you. We received your form.\n\nYour answers are not in this email. They are stored encrypted, and only the team can read them."
	if phone = oneLine(phone, 40); phone != "" {
		body += "\n\nSomething to add? Call " + phone + "."
	}
	return subject, body + "\n"
}

// formLinkMail is the mail of a sent form: it says only that the site sent a
// form, with the link and how long it works. It takes no name and no form
// title on purpose.
func formLinkMail(site, link, phone string, days int) (subject, body string) {
	subject, who := "A form to fill in", "We"
	if site = oneLine(site, 80); site != "" {
		subject, who = "A form from "+site, site
	}
	body = who + " sent you a form to fill in before your visit.\n\nOpen it here:\n" + link +
		"\n\nThe link works for " + strconv.Itoa(days) + " days. Your answers are stored encrypted, and only the team can read them."
	if phone = oneLine(phone, 40); phone != "" {
		body += "\n\nQuestions? Call " + phone + "."
	}
	return subject, body + "\n"
}

// staffNotice is the notice that a form came in. The subject names the
// appointment time when there is one; the body names the person by first
// initial and last word (D9) and says where to read the form.
func staffNotice(name string, when *time.Time, loc *time.Location) (subject, body string) {
	subject, body = "New form", "New form"
	if who := oneLine(shortName(name), 60); who != "" {
		body += " from " + who
	}
	if when != nil {
		w := whenText(*when, loc)
		subject += " for " + w
		body += " for " + w
	}
	return subject, body + ".\n\nOpen Forms in your site admin to read it.\n"
}

// accessRequestMail is the mail to notify_email when an editor asks to read
// forms. It names the team member by user id (the host gives no name) and
// holds no answers.
func accessRequestMail(site, userID string) (subject, body string) {
	where := "the site"
	if site = oneLine(site, 80); site != "" {
		where = site
	}
	subject = "Request to read forms"
	body = "A team member asked to read filled-in forms on " + where + ".\n\nUser id: " + oneLine(userID, 64) +
		"\n\nAdd them or dismiss the request in the site admin: Plugins > Forms > Readers.\n\nThis email holds no answers.\n"
	return subject, body
}
