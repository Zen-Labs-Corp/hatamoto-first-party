package main

import (
	"html"
	"strconv"
)

const (
	reviewConfirmBase = "/p/listings/r/confirm/"
	reviewManageBase  = "/p/listings/r/manage/"
)

// reviewConfirmMail asks the reviewer to confirm. It holds both links but not
// the review text: it goes to an address that has not proven itself yet.
func reviewConfirmMail(to, entryName, confirmURL, manageURL string, hours int) outMail {
	name := plainText(entryName, false)
	h := strconv.Itoa(hours)
	text := "Confirm your review of " + name + ": " + confirmURL + "\n\nThe link works for " + h + " hours. " +
		"To edit or delete your review later, use this link: " + manageURL + "\n\nIf you did not write a review, ignore this mail.\n"
	body := `<p>Confirm your review of ` + html.EscapeString(name) + `: <a href="` + html.EscapeString(confirmURL) + `">Confirm my review</a></p>` +
		`<p>The link works for ` + h + ` hours.</p>` +
		`<p>To edit or delete your review later, use <a href="` + html.EscapeString(manageURL) + `">this link</a>.</p>` +
		`<p>If you did not write a review, ignore this mail.</p>`
	return outMail{To: to, Subject: "Confirm your review of " + name, Text: text, HTML: body}
}

// ownerReviewMail tells the site owner that a review waits for a check. It
// carries no review text and no reviewer address.
func ownerReviewMail(to, entryName string) outMail {
	name := plainText(entryName, false)
	line := "A review of " + name + " waits for your check. Open the Reviews tab of the Listings admin page."
	return outMail{To: to, Subject: "A review waits for your check", Text: line + "\n", HTML: "<p>" + html.EscapeString(line) + "</p>"}
}

// reportAckMail tells a reporter that the report arrived and what happens next.
func reportAckMail(to, entryName string) outMail {
	name := plainText(entryName, false)
	line := "We received your report about a review of " + name + ". The site owner decides and will email you the decision with the reasons."
	return outMail{To: to, Subject: "We received your report", Text: line + "\n", HTML: "<p>" + html.EscapeString(line) + "</p>"}
}

// ownerReportMail tells the site owner that a report waits. It carries no
// reporter address and no report text.
func ownerReportMail(to string) outMail {
	line := "A report waits for your decision. Open the Reports tab of the Listings admin page."
	return outMail{To: to, Subject: "A report waits for your decision", Text: line + "\n", HTML: "<p>" + html.EscapeString(line) + "</p>"}
}

// reviewRemovedMail is the statement of reasons to a reviewer whose held review
// the site owner did not publish. The reasons are the owner's words.
func reviewRemovedMail(to, entryName, reasons string) outMail {
	name := plainText(entryName, false)
	reasons = plainText(reasons, true)
	text := "Your review of " + name + " was not published.\n\nThe reason: " + reasons + "\n"
	body := `<p>Your review of ` + html.EscapeString(name) + ` was not published.</p><p>The reason: ` + html.EscapeString(reasons) + `</p>`
	return outMail{To: to, Subject: "Your review was not published", Text: text, HTML: body}
}

// reportDecisionMail tells the reporter and the author what the site owner
// decided about a report and why. status is "kept" or "removed"; the reasons
// are the owner's words. It names neither party's address.
func reportDecisionMail(to, entryName, status, reasons, target string) outMail {
	name := plainText(entryName, false)
	subject := "Decision on a report about a review of " + name
	about := "a review of " + name
	reasons = plainText(reasons, true)
	what := "it stays as it is"
	if status == "removed" {
		what = "it was removed"
	}
	if target == "reply" {
		about = "a reply to a review of " + name
		subject = "Decision on a report about a reply to a review of " + name
	}
	line := "The site owner decided on the report about " + about + ": " + what + "."
	text := line + "\n\nThe reasons: " + reasons + "\n"
	body := "<p>" + html.EscapeString(line) + "</p><p>The reasons: " + html.EscapeString(reasons) + "</p>"
	return outMail{To: to, Subject: subject, Text: text, HTML: body}
}

// proofRequestMail asks a reviewer for something that shows the visit. The
// host allows no Reply-To, so the owner's address, when set, is in the text.
// It names no reporter.
func proofRequestMail(to, entryName, message, ownerEmail, target string) outMail {
	name := plainText(entryName, false)
	subject := "Please show your visit to " + name
	line := "Someone reported your review of " + name + ". Please reply to this email with something that shows your visit (for example a receipt). The site owner decides."
	if target == "reply" {
		subject = "A report about your reply on " + name
		line = "Someone reported your reply to a review of " + name + ". Please reply to this email with your side. The site owner decides."
	}
	if ownerEmail != "" {
		line += " You can also write to " + ownerEmail + "."
	}
	message = plainText(message, true)
	text := line + "\n"
	body := "<p>" + html.EscapeString(line) + "</p>"
	if message != "" {
		text += "\nMessage from the site owner: " + message + "\n"
		body += "<p>Message from the site owner: " + html.EscapeString(message) + "</p>"
	}
	return outMail{To: to, Subject: subject, Text: text, HTML: body}
}
