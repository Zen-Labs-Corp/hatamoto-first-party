package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// codeShape is the 10-character gallery code of the entry address.
var codeShape = regexp.MustCompile(`^[a-z0-9]{10}$`)

// servePublic answers the public routes this part builds. It returns false for
// any other pattern.
func servePublic(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	if r.Method == http.MethodGet && r.Pattern == "/unsubscribe/{token}" {
		return serveUnsubConfirm(r), true
	}
	if r.Method != http.MethodPost {
		return sdk.HTTPResponse{}, false
	}
	switch r.Pattern {
	case "/unsubscribe/{token}":
		return serveUnsub(r), true
	case "/door/{code}":
		return serveDoor(r), true
	case "/find":
		return serveFind(r), true
	case "/pick/{code}":
		return servePick(r), true
	case "/note/{code}":
		return serveNote(r), true
	case "/send/{code}":
		return serveSend(r), true
	case "/download/{code}":
		return serveDownload(r), true
	}
	return sdk.HTTPResponse{}, false
}

// sqlDoorGallery reads what the door needs. $1 code, $2 today (UTC). It
// answers null for an unknown code.
const sqlDoorGallery = `SELECT jsonb_build_object('id', g.id, 'access', g.access, 'password_hash', g.password_hash,
  'closes_on', to_char(g.closes_on, 'YYYY-MM-DD'),
  'closed', g.closed_at IS NOT NULL OR (g.closes_on IS NOT NULL AND g.closes_on < $2::date))
FROM cg_galleries g WHERE g.code = $1`

// doorGallery is the row sqlDoorGallery answers.
type doorGallery struct {
	ID           int64   `json:"id"`
	Access       string  `json:"access"`
	PasswordHash *string `json:"password_hash"`
	ClosesOn     *string `json:"closes_on"`
	Closed       bool    `json:"closed"`
}

// serveDoor answers POST /door/{code}: a right answer gets a session cookie, a
// wrong one or a locked door a redirect with view=wrong or view=wait. It never
// writes an error text and never renders a page (the route sandbox has no
// page CSP). Attempts are counted before argon2 runs.
func serveDoor(r sdk.HTTPRequest) sdk.HTTPResponse {
	code := r.PathValues["code"]
	if !codeShape.MatchString(code) {
		return plain(http.StatusNotFound, "not found")
	}
	form, status := parseForm(r)
	if status != 0 {
		return plain(status, "bad request")
	}
	home := "/g/" + code
	back := func(view string) sdk.HTTPResponse {
		if view == "" {
			return see303(home, nil)
		}
		return see303(home, url.Values{"view": {view}})
	}
	var g *doorGallery
	if err := dbJSON(sqlDoorGallery, &g, code, today()); err != nil || g == nil {
		return back("")
	}
	if g.Closed || g.Access == "link" {
		return back("")
	}
	email := ""
	if g.Access == "email" || g.Access == "both" {
		email = strings.ToLower(formValue(form, "email"))
		if !looksLikeEmail(email) {
			return back("wrong")
		}
	}
	if g.Access == "password" || g.Access == "both" {
		password := form.Get("password")
		if password == "" || len(password) > 128 || g.PasswordHash == nil {
			return back("wrong")
		}
		scope := visitorScope(r.AddrKey)
		ok, err := reserveAttempt(g.ID, "password", scope)
		if err != nil {
			return back("")
		}
		if !ok {
			return back("wait")
		}
		if !checkSecret(*g.PasswordHash, password) {
			return back("wrong")
		}
		_ = refundAttempt(g.ID, "password", scope)
	}
	token, err := newToken() // never reuse the incoming cookie: that would allow session fixation
	if err != nil {
		return back("")
	}
	expires := sessionExpiry(g.ClosesOn)
	if err := saveSession(token, g.ID, email, expires); err != nil {
		return back("")
	}
	res := back("")
	res.SetCookies = []sdk.SetCookie{{Name: "s", Value: token, MaxAge: secondsUntil(expires)}}
	return res
}

// secondsUntil is the whole seconds from now to t, at least 1.
func secondsUntil(t time.Time) int {
	return max(1, int(t.Sub(now()).Seconds()))
}
