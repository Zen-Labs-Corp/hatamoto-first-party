package main

import (
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// $1 consent key of the news tick (consentNews). One jsonb array: the people
// whose latest news consent is ticked.
const sqlNewsOptins = `SELECT coalesce(jsonb_agg(jsonb_build_object('name', p.name, 'email', p.email, 'signed_at', n.signed_at) ORDER BY p.name, p.id), '[]'::jsonb)
FROM (SELECT DISTINCT ON (c.person) c.person, c.marketing, c.signed_at FROM pti_consents c WHERE c.text_key = $1
      ORDER BY c.person, c.signed_at DESC) n
JOIN pti_people p ON p.id = n.person WHERE n.marketing`

// optin is one person who ticked the news box.
type optin struct {
	Name     string    `json:"name"`
	Email    string    `json:"email"`
	SignedAt time.Time `json:"signed_at"`
}

// optinText is one line per person: "Name <email>", or the name alone without
// an email.
func optinText(list []optin) string {
	var b strings.Builder
	for _, o := range list {
		b.WriteString(o.Name)
		if o.Email != "" {
			b.WriteString(" <" + o.Email + ">")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// serveNewsOptins lists name and email of the people whose latest news
// consent is ticked, owner only. No answer is read, so nothing is logged (the
// access log's action set is closed).
func serveNewsOptins(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	list := []optin{}
	if err := dbJSON(sqlNewsOptins, &list, consentNews); err != nil {
		logLine("news opt-ins failed code=" + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "people": list, "text": optinText(list)})
}
