package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// sentDays is how long a sent form link works, counted from the send.
const sentDays = 14

// sendBody is the body of POST /admin/send: the form slug and who gets it.
type sendBody struct {
	Form  string `json:"form"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

// serveSend sends a live form to a person: it makes the draft, the link and
// the queued mail in one statement. The reply carries neither the token nor
// the link; the cron upkeep sends the mail.
func serveSend(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !staffUser(r.User) {
		return forbidden()
	}
	var b sendBody
	if msg := decodeBody(r, &b, maxBodyBytes); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	b.Email, b.Name = strings.TrimSpace(b.Email), strings.TrimSpace(b.Name)
	switch {
	case len(b.Form) > maxSlugLen || !slugRe.MatchString(b.Form):
		return failReply(http.StatusBadRequest, "choose a form")
	case len(b.Email) > 254 || !emailShapeRe.MatchString(b.Email) || !plainText(b.Email, 254):
		return failReply(http.StatusBadRequest, "enter a valid email address")
	case b.Name == "" || !plainText(b.Name, 200):
		return failReply(http.StatusBadRequest, "enter a name")
	}
	f, err := liveForm(b.Form)
	if err != nil {
		logLine("send: form lookup failed: " + hostCode(err))
		return unavailable()
	}
	if f == nil {
		return failReply(http.StatusNotFound, "form not live")
	}
	origin := siteOrigin()
	if origin == "" {
		return failReply(http.StatusConflict, "Set the site address first")
	}
	ek, err := emailKey(b.Email)
	if err != nil {
		return unavailable()
	}
	tok, err := newToken()
	if err != nil {
		return unavailable()
	}
	link := origin + pathIntake + "?" + url.Values{qToken: {tok}}.Encode()
	subject, body := formLinkMail(siteTitle(), link, loadSettings().ContactPhone, sentDays)
	until := now().UTC().Add(sentDays * 24 * time.Hour)
	if _, err := createSentDraft(f.Form, f.FormVersion, b.Name, b.Email, ek, tokenHash(tok), until, subject, body); err != nil {
		logLine("send: form " + strconv.FormatInt(f.Form, 10) + " not sent: " + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "expires": until.Format(time.RFC3339)})
}
