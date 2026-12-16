package main

import (
	"html"
	"time"
)

// reminderMail tells a manager that a paid placement is about to end. It names
// the entry, the plan and the end date, and says plainly that nothing renews
// by itself. origin is the site address, "" when it is not known; there is no
// token or personal link in the mail.
func reminderMail(origin, to, entry, plan string, ends time.Time) outMail {
	entry, plan = plainText(entry, false), plainText(plan, false)
	date := ends.UTC().Format("2 January")
	line := "The featured spot of " + entry + " (" + plan + ") ends on " + date + ". It does not renew by itself."
	again := "To book it again after it ends, sign in on the site and choose a featured spot."
	text := line + "\n" + again + "\n"
	body := "<p>" + html.EscapeString(line) + "</p><p>" + html.EscapeString(again) + "</p>"
	if origin != "" {
		text += origin + "/\n"
		body += `<p><a href="` + html.EscapeString(origin) + `/">` + html.EscapeString(origin) + `/</a></p>`
	}
	return outMail{To: to, Subject: "Your featured spot ends on " + date, Text: text, HTML: body}
}
