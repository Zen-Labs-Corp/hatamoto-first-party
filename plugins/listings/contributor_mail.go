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

// claimCodeMail carries a six digit code to the address a claim is checked at.
func claimCodeMail(to, entryName, code string, minutes int) outMail {
	name := plainText(entryName, false)
	text := "Your code to claim " + name + ": " + code + "\n\nIt works for " + strconv.Itoa(minutes) + " minutes. If you did not ask for it, ignore this mail.\n"
	body := `<p>Your code to claim ` + html.EscapeString(name) + `: <strong>` + code + `</strong></p>` +
		`<p>It works for ` + strconv.Itoa(minutes) + ` minutes. If you did not ask for it, ignore this mail.</p>`
	return outMail{To: to, Subject: "Your claim code", Text: text, HTML: body}
}

// ownerClaimMail tells the site owner that a claim waits for a manual check. It
// carries no text the claimant typed.
func ownerClaimMail(to, entryName string) outMail {
	name := plainText(entryName, false)
	text := "A claim for " + name + " waits for your check. Open the Claims tab of the Listings admin page to decide.\n"
	body := `<p>A claim for ` + html.EscapeString(name) + ` waits for your check. Open the Claims tab of the Listings admin page to decide.</p>`
	return outMail{To: to, Subject: "A claim waits for your check", Text: text, HTML: body}
}

// managerClaimMail tells a current manager that someone else asked to manage the
// entry. It names no one: the site owner decides.
func managerClaimMail(to, entryName string) outMail {
	name := plainText(entryName, false)
	text := "Someone asked to manage " + name + ". The site owner decides.\n"
	body := `<p>Someone asked to manage ` + html.EscapeString(name) + `. The site owner decides.</p>`
	return outMail{To: to, Subject: "A request to manage " + name, Text: text, HTML: body}
}

// decisionMail tells a claimant what the owner decided. It is neutral and
// carries no note.
func decisionMail(to, entryName, status string) outMail {
	name := plainText(entryName, false)
	if name == "" {
		name = "the entry"
	}
	what := map[string]string{"approved": "approved", "rejected": "declined", "revoked": "ended"}[status]
	line := "Your claim on " + name + " was " + what + "."
	return outMail{To: to, Subject: "Your claim was " + what, Text: line + "\n", HTML: "<p>" + html.EscapeString(line) + "</p>"}
}

// ownerSuggestMail tells the site owner that a suggested change waits. It names
// the entry and carries no text the contributor typed.
func ownerSuggestMail(to, entryName string) outMail {
	name := plainText(entryName, false)
	text := "A suggested change to " + name + " waits for your check. Open the Edits tab of the Listings admin page.\n"
	body := `<p>A suggested change to ` + html.EscapeString(name) + ` waits for your check. Open the Edits tab of the Listings admin page.</p>`
	return outMail{To: to, Subject: "A suggested change waits", Text: text, HTML: body}
}

// ownerSubmitMail tells the site owner that a new entry waits. It carries no
// text the visitor typed.
func ownerSubmitMail(to string) outMail {
	text := "A new entry waits for your check. Open the Submissions tab of the Listings admin page.\n"
	body := "<p>A new entry waits for your check. Open the Submissions tab of the Listings admin page.</p>"
	return outMail{To: to, Subject: "A new entry waits", Text: text, HTML: body}
}

// liveMail tells a manager that the suggested changes are published.
func liveMail(to, entryName string) outMail {
	name := plainText(entryName, false)
	line := "Your changes to " + name + " are live."
	return outMail{To: to, Subject: "Your changes to " + name + " are live", Text: line + "\n", HTML: "<p>" + html.EscapeString(line) + "</p>"}
}

// declinedMail tells a manager that the suggested changes were not published
// and why. The note is the owner's text, escaped in the HTML part.
func declinedMail(to, entryName, note string) outMail {
	name := plainText(entryName, false)
	note = plainText(note, true)
	text := "Your changes to " + name + " were not published: " + note + "\n"
	body := "<p>Your changes to " + html.EscapeString(name) + " were not published: " + html.EscapeString(note) + "</p>"
	return outMail{To: to, Subject: "Your changes to " + name + " were not published", Text: text, HTML: body}
}

// bizDeclinedMail tells the sender that a proposed entry was not added and why.
// The note is the owner's text, escaped in the HTML part.
func bizDeclinedMail(to, name, note string) outMail {
	name = plainText(name, false)
	note = plainText(note, true)
	text := name + " was not added: " + note + "\n"
	body := "<p>" + html.EscapeString(name) + " was not added: " + html.EscapeString(note) + "</p>"
	return outMail{To: to, Subject: "Your suggested entry was not added", Text: text, HTML: body}
}

// bizListedMail tells the sender that a proposed entry is listed and managed by them.
func bizListedMail(to, name string) outMail {
	name = plainText(name, false)
	line := name + " is now listed. You manage it."
	return outMail{To: to, Subject: name + " is now listed", Text: line + "\n", HTML: "<p>" + html.EscapeString(line) + "</p>"}
}
