package main

import (
	"strings"

	"hatamoto.dev/sdk"
)

// alertRef is what an alert mail needs from a row.
type alertRef struct {
	Email string
	Token string // the mail token, in every link
	Title string
}

// siteOrigin is scheme and host of the public site, read from the url the host
// gives the alerts page. "" when the site address is not set: mail links need
// an absolute address, so no alert mail is made then.
func siteOrigin(s settings) string {
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": s.AlertsPath}, &e); err != nil {
		return ""
	}
	return originOf(e.URL)
}

// alertConfirmMail asks the visitor to confirm an alert. Nothing else is sent until
// the link is followed.
func alertConfirmMail(origin string, a alertRef) outMail {
	link := origin + "/p/listings/alerts/confirm/" + a.Token
	var b strings.Builder
	b.WriteString("Please confirm your alert: " + a.Title + "\n\n")
	b.WriteString("Confirm: " + link + "\n\n")
	b.WriteString("If this was not you, ignore this message. Nothing is sent until you confirm.\n")
	return outMail{To: a.Email, Subject: "Confirm your alert: " + a.Title, Text: b.String()}
}
