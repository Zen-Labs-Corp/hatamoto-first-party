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
