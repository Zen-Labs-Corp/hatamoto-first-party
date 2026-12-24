package main

import (
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

// sqlInviteGallery reads what an invite needs. $1 id, $2 today (UTC). One row:
// the gallery as JSON, or null.
const sqlInviteGallery = `SELECT (SELECT jsonb_build_object('title', g.title, 'client_email', g.client_email, 'entry_id', g.entry_id,
  'entry_url', g.entry_url, 'access', g.access, 'password_hash', g.password_hash, 'closes_on', to_char(g.closes_on, 'YYYY-MM-DD'),
  'closed', g.closed_at IS NOT NULL OR (g.closes_on IS NOT NULL AND g.closes_on < $2::date))
FROM cg_galleries g WHERE g.id = $1::bigint)`

// sqlInvited marks the invite as sent. $1 id.
const sqlInvited = `UPDATE cg_galleries SET invited_at = now() WHERE id = $1::bigint`

// inviteInput is the invite body. The password is checked against the stored
// hash and used only in the mail text; it is never stored or logged.
type inviteInput struct {
	IncludePassword bool   `json:"include_password"`
	Password        string `json:"password"`
}

// inviteGallery is the row sqlInviteGallery answers.
type inviteGallery struct {
	Title        string  `json:"title"`
	ClientEmail  string  `json:"client_email"`
	EntryID      *string `json:"entry_id"`
	EntryURL     string  `json:"entry_url"`
	Access       string  `json:"access"`
	PasswordHash *string `json:"password_hash"`
	ClosesOn     *string `json:"closes_on"`
	Closed       bool    `json:"closed"`
}

// inviteText is the plain-text invite; password is "" when it is left out.
func inviteText(g inviteGallery, password, site, ownerEmail string) string {
	var b strings.Builder
	b.WriteString("Your gallery is ready. Open it: " + g.EntryURL + "\n")
	if password != "" {
		b.WriteString("Password: " + password + "\n")
	}
	if d := longDate(g.ClosesOn); d != "" {
		b.WriteString("Open until " + d + ".\n")
	}
	b.WriteString(mailFooter(site, ownerEmail))
	return b.String()
}

// serveInvite answers POST /admin/galleries/{id}/invite: it mails the client
// the gallery link, the closing date and, when ticked and right, the password.
func serveInvite(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var in inviteInput
	if msg := decodeBody(r, &in); msg != "" {
		return badRequest(msg)
	}
	var g *inviteGallery
	if err := dbJSON(sqlInviteGallery, &g, id, today()); err != nil {
		return unavailable()
	}
	if g != nil && g.EntryID != nil && !isAbsoluteURL(g.EntryURL) {
		g.EntryURL = refreshEntryURL(id, *g.EntryID)
	}
	switch {
	case g == nil:
		return notFound()
	case g.Closed:
		return unprocessable("This gallery is closed. Reopen it first.")
	case !looksLikeEmail(g.ClientEmail):
		return unprocessable("Add the client's email first.")
	case g.EntryID == nil || galleryOrigin(g.EntryURL) == "":
		return unprocessable("The invite needs the full gallery address. Set the site address in Settings.")
	}
	password := ""
	if in.IncludePassword {
		if (g.Access != "password" && g.Access != "both") || g.PasswordHash == nil || !checkSecret(*g.PasswordHash, in.Password) {
			return unprocessable("That is not the gallery password.")
		}
		password = in.Password
	}
	text := inviteText(*g, password, siteTitle(), loadSettings().OwnerEmail)
	switch code := serviceMail(g.ClientEmail, mailSubject("Your gallery: ", g.Title, ""), text, nil); code {
	case "":
	case sdk.ErrRateLimited:
		return failReply(http.StatusTooManyRequests, "The site's mail limit is reached. Try again in an hour.")
	default:
		return failReply(http.StatusServiceUnavailable, "The mail could not be sent. Check the site's mail settings.")
	}
	if err := dbExec(sqlInvited, id); err != nil {
		warnLog("invite time not stored", err)
	}
	logMail(id, 0, mailKindInvite, g.ClientEmail)
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "invited_at": now().UTC().Format("2006-01-02T15:04:05Z")})
}
