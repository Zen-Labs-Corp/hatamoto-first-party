package main

import (
	"html"
	"strconv"
)

const contributorLinkBase = "/p/listings/c/link/"

// signinMail is the mail of a sign-in link. It carries no visitor text: it
// goes to an address that has not proven itself yet.
func signinMail(to, link string, minutes int) outMail {
	text := "Use this link to sign in. It works once, for " + strconv.Itoa(minutes) + " minutes. If you did not ask for it, ignore this mail.\n\n" + link + "\n"
	body := `<p>Use this link to sign in. It works once, for ` + strconv.Itoa(minutes) + ` minutes. If you did not ask for it, ignore this mail.</p>` +
		`<p><a href="` + html.EscapeString(link) + `">Sign in</a></p>`
	return outMail{To: to, Subject: "Your sign-in link", Text: text, HTML: body}
}
