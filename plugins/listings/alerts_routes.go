package main

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"hatamoto.dev/sdk"
)

// serveAlerts answers the public alerts routes, which carry no user. ok is
// false for any other route. Every unknown, tampered or expired token answers
// the same 404. GET confirm confirms the alert at once. GET manage and GET
// unsubscribe never change an alert, because mail scanners fetch links: they
// only lead to a page. Every other change is a POST, with the view token in the
// field t, or the one-click POST of a mail client with the mail token in the path.
func serveAlerts(r sdk.HTTPRequest) (resp sdk.HTTPResponse, ok bool) {
	switch {
	case r.Method == http.MethodPost && r.Pattern == "/alerts":
		return serveAlertSignup(r), true
	case r.Method == http.MethodGet && r.Pattern == "/alerts/confirm/{token}":
		return serveAlertConfirmLink(r), true
	case r.Method == http.MethodGet && r.Pattern == "/alerts/manage/{token}":
		return serveAlertLink(r, ""), true
	case r.Method == http.MethodGet && r.Pattern == "/alerts/unsubscribe/{token}":
		return serveAlertLink(r, stopPrefix), true
	case r.Method == http.MethodPost && r.Pattern == "/alerts/unsubscribe/{token}":
		return serveOneClick(r), true
	case r.Method == http.MethodPost && r.Pattern == "/alerts/confirm":
		return serveAlertPost(r, confirmAlert), true
	case r.Method == http.MethodPost && r.Pattern == "/alerts/update":
		return serveAlertPost(r, updateAlert), true
	case r.Method == http.MethodPost && r.Pattern == "/alerts/unsubscribe":
		return serveAlertPost(r, unsubscribeAlert), true
	}
	return sdk.HTTPResponse{}, false
}

func notFound() sdk.HTTPResponse { return plain(http.StatusNotFound, "not found") }

// serveAlertConfirmLink is GET /alerts/confirm/{token}: it activates the alert
// of the mail token and lands on the alerts page with the confirmed message.
// It touches pending alerts only: a scanner opening a renewal mail must not
// renew an active alert.
func serveAlertConfirmLink(r sdk.HTTPRequest) sdk.HTTPResponse {
	tok := r.PathValues["token"]
	if !tokenRe.MatchString(tok) {
		return notFound()
	}
	n, err := dbExecN(`UPDATE lst_alerts SET status = 'active', confirmed_at = now(), checked_at = COALESCE(checked_at, now()), renewal_sent_at = NULL
 WHERE token = $1 AND status = 'pending'`, tok)
	switch {
	case err != nil:
		return plain(http.StatusServiceUnavailable, "unavailable")
	case n == 0:
		return notFound()
	}
	return alertsBack(loadSettings(), "confirmed")
}

// serveOneClick is POST /alerts/unsubscribe/{token}, the RFC 8058 one-click
// unsubscribe of a mail client. The mail token in the path is the proof; the
// body (a form or multipart "List-Unsubscribe=One-Click") is not read.
func serveOneClick(r sdk.HTTPRequest) sdk.HTTPResponse {
	tok := r.PathValues["token"]
	if !tokenRe.MatchString(tok) {
		return notFound()
	}
	if len(r.Body) > maxBodyBytes {
		return plain(http.StatusBadRequest, "bad request")
	}
	n, err := dbExecN(`DELETE FROM lst_alerts WHERE token = $1`, tok)
	switch {
	case err != nil:
		return plain(http.StatusServiceUnavailable, "unavailable")
	case n == 0:
		return notFound()
	}
	return plain(http.StatusOK, "unsubscribed")
}

// serveAlertLink is GET /alerts/manage/{token} and /alerts/unsubscribe/{token}:
// it makes a fresh 30 minute view token for the alert of the mail token and
// sends the visitor to the alerts page with it (prefix is stopPrefix for the
// one-button unsubscribe view). The alert itself is not changed.
func serveAlertLink(r sdk.HTTPRequest, prefix string) sdk.HTTPResponse {
	tok := r.PathValues["token"]
	if !tokenRe.MatchString(tok) {
		return notFound()
	}
	view, err := newToken()
	if err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	n, err := dbExecN(`UPDATE lst_alerts SET view_token_hash = $2, view_expires_at = now() + interval '30 minutes' WHERE token = $1`, tok, tokenHash(view))
	switch {
	case err != nil:
		return plain(http.StatusServiceUnavailable, "unavailable")
	case n == 0:
		return notFound()
	}
	return alertsBack(loadSettings(), prefix+view)
}

// alertScope is what a view token proves: one alert and its mailbox.
type alertScope struct {
	ID        int64  `json:"id"`
	EmailHash string `json:"email_hash"`
}

// alertAction changes the alert id of the mailbox in scope and answers.
type alertAction func(s settings, form url.Values, sc alertScope, id int64, view string) sdk.HTTPResponse

// serveAlertPost reads the form, finds the scope of the view token and the
// target alert (the field id, which must share the mailbox, or the alert of the
// token) and runs the action.
func serveAlertPost(r sdk.HTTPRequest, act alertAction) sdk.HTTPResponse {
	form, ok := formBody(r)
	if !ok {
		return plain(http.StatusBadRequest, "bad request")
	}
	view := form.Get("t")
	if !tokenRe.MatchString(view) {
		return notFound()
	}
	var sc alertScope
	err := dbJSON(`SELECT jsonb_build_object('id', id, 'email_hash', email_hash) FROM lst_alerts WHERE view_token_hash = $1 AND view_expires_at > now()`, &sc, tokenHash(view))
	switch {
	case err == errNoRows:
		return notFound()
	case err != nil:
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	id := sc.ID
	if v := form.Get("id"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			return notFound()
		}
		id = n
	}
	return act(loadSettings(), form, sc, id, view)
}

// confirmAlert makes the alert active: the first confirmation, or the renewal.
func confirmAlert(s settings, _ url.Values, sc alertScope, id int64, view string) sdk.HTTPResponse {
	n, err := dbExecN(`UPDATE lst_alerts SET status = 'active', confirmed_at = now(), checked_at = COALESCE(checked_at, now()), renewal_sent_at = NULL
 WHERE id = $1 AND email_hash = $2 AND status IN ('pending', 'active')`, id, sc.EmailHash)
	return alertChanged(s, view, n, err)
}

// updateAlert changes the frequency. The filters are not edited in 0.4.0: a
// visitor saves a new search instead.
func updateAlert(s settings, form url.Values, sc alertScope, id int64, view string) sdk.HTTPResponse {
	freq := form.Get("frequency")
	if !slices.Contains([]string{"instant", "daily", "weekly"}, freq) {
		return plain(http.StatusBadRequest, "bad request")
	}
	n, err := dbExecN(`UPDATE lst_alerts SET frequency = $3 WHERE id = $1 AND email_hash = $2`, id, sc.EmailHash, freq)
	return alertChanged(s, view, n, err)
}

// unsubscribeAlert deletes the alert, or with all=1 every alert of the mailbox.
// The sends of the alerts go with them.
func unsubscribeAlert(s settings, form url.Values, sc alertScope, id int64, _ string) sdk.HTTPResponse {
	var n int64
	var err error
	if form.Get("all") == "1" {
		n, err = dbExecN(`DELETE FROM lst_alerts WHERE email_hash = $1`, sc.EmailHash)
	} else {
		n, err = dbExecN(`DELETE FROM lst_alerts WHERE id = $1 AND email_hash = $2`, id, sc.EmailHash)
	}
	if err == nil && n > 0 {
		return alertsBack(s, "gone")
	}
	return alertChanged(s, "", n, err)
}

func alertChanged(s settings, view string, n int64, err error) sdk.HTTPResponse {
	switch {
	case err != nil:
		return plain(http.StatusServiceUnavailable, "unavailable")
	case n == 0:
		return notFound()
	}
	return alertsBack(s, view)
}
