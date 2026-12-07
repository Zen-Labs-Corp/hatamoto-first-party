package main

import (
	"html"
	"net/http"
	"net/url"

	"hatamoto.dev/sdk"
)

// maxUnsubBody caps the body of a one-click POST: the body is not read, only
// bounded.
const maxUnsubBody = 8192

const (
	// sqlUnsubMember finds the member behind a send or welcome code.
	sqlUnsubMember = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', m.id, 'email', m.email)), '[]'::jsonb) FROM members m ` +
		`WHERE m.id IN (SELECT member_id FROM sends WHERE code = $1 UNION SELECT member_id FROM welcomes WHERE code = $1)`
	// sqlSuppressUnsub never turns a bounce or complaint into an unsubscribe.
	sqlSuppressUnsub = `INSERT INTO suppressions (hash, reason, created_at) VALUES ($1, 'unsubscribe', $2::timestamptz) ` +
		`ON CONFLICT (hash) DO UPDATE SET created_at = $2::timestamptz WHERE suppressions.reason = 'unsubscribe'`
	sqlDropLists = `DELETE FROM member_segments WHERE member_id = $1::bigint AND segment_id IN (SELECT id FROM segments WHERE kind = 'list')`
	sqlDropQueue = `UPDATE sends SET state = 'cancelled', reason = 'unsubscribed' WHERE member_id = $1::bigint AND state = 'queued'`
)

// serveUnsubscribe answers GET and POST /unsubscribe. The token in the query is
// the one in the List-Unsubscribe header and the mail footer. A POST unsubscribes
// at once (RFC 8058: a mail provider posts List-Unsubscribe=One-Click, in
// whatever form encoding). A GET never writes on the list token alone: link
// scanners fetch every link, so it shows a page whose link carries a second
// token, and only that link unsubscribes.
func serveUnsubscribe(r sdk.HTTPRequest) sdk.HTTPResponse {
	key, err := nlKey()
	if err != nil {
		logWarn("unsubscribe: key " + hostCode(err))
		return unsubReply(http.StatusServiceUnavailable, "Try again later.")
	}
	tok := first(r.Query["t"])
	code, ok := verifyTok(key, kindListUnsub, tok)
	if !ok {
		return unsubReply(http.StatusNotFound, "This link does not work.")
	}
	if r.Method == http.MethodPost {
		if len(r.Body)+len(r.BodyB64) > maxUnsubBody {
			return unsubReply(http.StatusRequestEntityTooLarge, "Request too large.")
		}
		if err := unsubscribe(key, code); err != nil {
			logWarn("unsubscribe: " + hostCode(err))
			return unsubReply(http.StatusServiceUnavailable, "Try again later.")
		}
		return plainNoStore(http.StatusOK, "unsubscribed")
	}
	if yes := first(r.Query["yes"]); yes != "" {
		if c, ok := verifyTok(key, kindUnsubYes, yes); ok && c == code {
			if err := unsubscribe(key, code); err != nil {
				logWarn("unsubscribe: " + hostCode(err))
				return unsubReply(http.StatusServiceUnavailable, "Try again later.")
			}
			return unsubPage(http.StatusOK, "You are unsubscribed",
				"You will not get any more emails from this site's newsletter. Your membership is unchanged.", "")
		}
		return unsubReply(http.StatusNotFound, "This link does not work.")
	}
	link := "/p/members/unsubscribe?t=" + url.QueryEscape(tok) + "&yes=" + url.QueryEscape(signTok(key, kindUnsubYes, code))
	return unsubPage(http.StatusOK, "Unsubscribe from the newsletter?",
		"Confirm to stop the newsletter emails. Your membership is unchanged.", link)
}

// unsubscribe stops the newsletter for the member behind a send code. The
// suppression goes first, so a later failure still leaves no mail to send. It
// never changes members.status: that gates web access (D29).
func unsubscribe(key []byte, code string) error {
	var m []struct {
		ID    int64  `json:"id"`
		Email string `json:"email"`
	}
	if err := dbJSON(sqlUnsubMember, &m, code); err != nil {
		return err
	}
	if len(m) == 0 {
		// A test mail has no send row: nothing to stop.
		return nil
	}
	if err := dbExec(sqlSuppressUnsub, suppressHash(key, m[0].Email), timeArg(now())); err != nil {
		return err
	}
	if err := dbExec(sqlDropQueue, m[0].ID); err != nil {
		return err
	}
	if err := dbExec(sqlDropLists, m[0].ID); err != nil {
		return err
	}
	logEvent(m[0].ID, "prefs", "unsubscribe")
	return nil
}

func plainNoStore(code int, body string) sdk.HTTPResponse {
	res := plain(code, body)
	res.Headers["Cache-Control"] = "no-store"
	return res
}

func unsubReply(code int, msg string) sdk.HTTPResponse {
	return unsubPage(code, msg, "", "")
}

// unsubPage is the small page of the unsubscribe route: no form and no script
// (plugin pages are sandboxed without both), the confirm step is a link.
func unsubPage(code int, title, text, link string) sdk.HTTPResponse {
	body := `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="robots" content="noindex">` +
		`<meta name="viewport" content="width=device-width,initial-scale=1"><title>` + html.EscapeString(title) + `</title></head>` +
		`<body style="font:16px/1.5 Arial,sans-serif;max-width:32rem;margin:3rem auto;padding:0 1rem"><h1>` + html.EscapeString(title) + `</h1>`
	if text != "" {
		body += `<p>` + html.EscapeString(text) + `</p>`
	}
	if link != "" {
		body += `<p><a href="` + html.EscapeString(link) + `" style="display:inline-block;padding:.6rem 1rem;background:#0b57d0;color:#fff;text-decoration:none">Unsubscribe</a></p>`
	}
	body += `</body></html>`
	return sdk.HTTPResponse{Status: code, Body: body, Headers: map[string]string{
		"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store",
	}}
}
