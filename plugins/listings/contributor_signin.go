package main

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	signinPerVisitorDay = 10
	signinPerNetworkDay = 100
	signinPerEmailDay   = 5
	signinGlobalDay     = 500 // links a day when the host gives no visitor key
	viewMsgTTL          = 30 * time.Minute
	viewLinkTTL         = 15 * time.Minute
)

func unavailableReply() sdk.HTTPResponse { return plain(http.StatusServiceUnavailable, "unavailable") }

// msgBack redirects to the page of b with a signed status word in t.
func msgBack(key []byte, b back, msg string) sdk.HTTPResponse {
	return seeOther(backURL(b, signView(key, view{K: "msg", M: msg, X: now().Add(viewMsgTTL).Unix()})))
}

// signinLimits counts one sign-in link for the visitor, the network, the
// address and the whole site. under is false when any limit is spent.
func signinLimits(key []byte, r sdk.HTTPRequest, email string, s settings) (under bool, err error) {
	type limit struct {
		kind, value string
		max         int
	}
	limits := []limit{{"email", emailHash(key, email), signinPerEmailDay}}
	if r.AddrKey == "" && r.NetKey == "" {
		// No key from the host: one shared bucket keeps a single client from
		// mailing the whole world.
		limits = append(limits, limit{"glob", "", signinGlobalDay})
	}
	if r.AddrKey != "" {
		limits = append(limits, limit{"addr", r.AddrKey, signinPerVisitorDay})
	}
	if r.NetKey != "" {
		limits = append(limits, limit{"net", r.NetKey, signinPerNetworkDay})
	}
	for _, l := range limits {
		ok, err := limitHit(l.kind, keyedHash(key, "signin-"+l.kind, l.value), l.max)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// signinOrigin is the site origin for the link: read from the page the form was
// on (it exists, it was just rendered and signed), else from the alerts page.
// "" when neither gives an address.
func signinOrigin(s settings, b back) string {
	for _, path := range []string{b.P, alertsPathOf(s)} {
		var e struct {
			URL string `json:"url"`
		}
		if path == "" {
			continue
		}
		if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": path}, &e); err == nil {
			if o := originOf(e.URL); o != "" {
				return o
			}
		}
	}
	return ""
}

// sameSite reports whether a POST comes from a page of this site: its Origin
// header, or its Referer when there is no Origin, must be the site origin. A
// cross-site form, which could otherwise sign a visitor in as someone else
// (login CSRF) or act for them, is refused. No header is refused too: browsers
// send Origin on every form POST.
func sameSite(r sdk.HTTPRequest, origin string) bool {
	from := r.Headers["origin"]
	if from == "" {
		from = originOf(r.Headers["referer"])
	}
	return origin != "" && strings.EqualFold(from, origin)
}

// serveSignin is POST /c/signin: it mails a single-use link. Every refusal that
// depends on the address answers like success.
func serveSignin(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, ok := formBody(r)
	if !ok {
		return plain(http.StatusBadRequest, "bad request")
	}
	key, err := hmacSecret()
	if err != nil {
		return unavailableReply()
	}
	b, ok := readBack(key, form.Get("b"))
	if !ok {
		return plain(http.StatusBadRequest, "bad request")
	}
	email := strings.TrimSpace(form.Get("email"))
	if !validEmail(email) {
		return msgBack(key, b, "sent")
	}
	s := loadSettings()
	origin := signinOrigin(s, b)
	if origin == "" {
		return msgBack(key, b, "unavailable")
	}
	if !sameSite(r, origin) {
		return plain(http.StatusForbidden, "forbidden")
	}
	under, err := signinLimits(key, r, email, s)
	switch {
	case err != nil:
		return unavailableReply()
	case !under:
		return msgBack(key, b, "signin_limit")
	}
	raw, err := newToken()
	if err != nil {
		return unavailableReply()
	}
	err = dbExec(`INSERT INTO lst_signin_tokens (token_hash, email, email_hash, back, expires_at)
VALUES ($1, $2, $3, $4, now() + $5 * interval '1 minute')`,
		tokenHash(raw), email, emailHash(key, email), b.P, s.SigninMinutes)
	if err != nil {
		return unavailableReply()
	}
	if err := sendMail(signinMail(email, origin+contributorLinkBase+raw, s.SigninMinutes)); err != nil {
		logMailStep("sign-in link", err)
	}
	return msgBack(key, b, "sent")
}

// serveLinkCheck is GET /c/link/{token}. It changes nothing: it only sends the
// visitor back to the page with a view token for the link, whose "Finish
// signing in" button posts to /c/link. Unknown, used and expired links answer
// the same 404.
func serveLinkCheck(r sdk.HTTPRequest) sdk.HTTPResponse {
	raw := r.PathValues["token"]
	if !tokenRe.MatchString(raw) {
		return notFound()
	}
	key, err := hmacSecret()
	if err != nil {
		return unavailableReply()
	}
	var row struct {
		Back string `json:"back"`
		Exp  int64  `json:"exp"`
	}
	err = dbJSON(`SELECT jsonb_build_object('back', back, 'exp', extract(epoch FROM expires_at)::bigint)
FROM lst_signin_tokens WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()`, &row, tokenHash(raw))
	switch {
	case err == errNoRows:
		return notFound()
	case err != nil:
		return unavailableReply()
	}
	b := back{P: row.Back}
	if !alertsPathRe.MatchString(b.P) {
		return notFound()
	}
	x := min(row.Exp, now().Add(viewLinkTTL).Unix())
	return seeOther(backURL(b, signView(key, view{K: "link", L: tokenHash(raw), X: x})))
}

// serveLinkConsume is POST /c/link: the one place a sign-in token is spent. The
// view token carries the token hash, never the token.
func serveLinkConsume(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, ok := formBody(r)
	if !ok {
		return plain(http.StatusBadRequest, "bad request")
	}
	key, err := hmacSecret()
	if err != nil {
		return unavailableReply()
	}
	v, ok := readView(key, form.Get("t"))
	if !ok || v.K != "link" || !tokenRe.MatchString(v.L) {
		return notFound()
	}
	// The browser that posts must come from a page of this site, so a link
	// someone else asked for cannot be pushed into a visitor's browser.
	var page string
	switch err := dbJSON(`SELECT to_jsonb(back) FROM lst_signin_tokens WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()`, &page, v.L); {
	case err == errNoRows:
		return notFound()
	case err != nil:
		return unavailableReply()
	}
	if !sameSite(r, signinOrigin(loadSettings(), back{P: page})) {
		return plain(http.StatusForbidden, "forbidden")
	}
	var tok struct {
		Email string `json:"email"`
		Back  string `json:"back"`
	}
	err = dbJSON(`UPDATE lst_signin_tokens SET used_at = now()
WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()
RETURNING jsonb_build_object('email', email, 'back', back)`, &tok, v.L)
	switch {
	case err == errNoRows:
		return notFound()
	case err != nil:
		return unavailableReply()
	}
	var c struct {
		ID int64 `json:"id"`
	}
	err = dbJSON(`INSERT INTO lst_contributors (email, email_hash, last_signin_at) VALUES ($1, $2, now())
ON CONFLICT (email_hash) DO UPDATE SET email = EXCLUDED.email, last_signin_at = now()
RETURNING jsonb_build_object('id', id)`, &c, tok.Email, emailHash(key, tok.Email))
	if err != nil || c.ID == 0 {
		return unavailableReply()
	}
	s := loadSettings()
	sid, err := startSession(c.ID, s.SessionDays)
	if err != nil {
		return unavailableReply()
	}
	resp := msgBack(key, back{P: tok.Back}, "signed_in")
	resp.SetCookies = []sdk.SetCookie{sidCookie(sid, s.SessionDays)}
	return resp
}

// sessionAction runs for a signed-in contributor whose form carried a valid
// CSRF field and answers.
type sessionAction func(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse

// serveSessionPost checks the signed back field, the session and the CSRF
// field c, then runs the action. No valid back field sends the visitor to "/".
func serveSessionPost(r sdk.HTTPRequest, act sessionAction) sdk.HTTPResponse {
	form, ok := formBody(r)
	if !ok {
		return plain(http.StatusBadRequest, "bad request")
	}
	key, err := hmacSecret()
	if err != nil {
		return unavailableReply()
	}
	b, ok := readBack(key, form.Get("b"))
	if !ok {
		return seeOther("/")
	}
	if !sameSite(r, signinOrigin(loadSettings(), b)) {
		return plain(http.StatusForbidden, "forbidden")
	}
	c := sessionOf(r.Cookies)
	if c == nil {
		return msgBack(key, b, "signed_out")
	}
	if !csrfOK(key, c.SidHash, form.Get("c")) {
		return plain(http.StatusBadRequest, "bad request")
	}
	if err := dbExec(`UPDATE lst_sessions SET last_seen_at = now() WHERE sid_hash = $1`, c.SidHash); err != nil {
		return unavailableReply()
	}
	return act(key, b, c, form)
}

func signOut(key []byte, b back, c *contributor, _ url.Values) sdk.HTTPResponse {
	if err := dbExec(`DELETE FROM lst_sessions WHERE sid_hash = $1`, c.SidHash); err != nil {
		return unavailableReply()
	}
	return signedOut(key, b, "signed_out")
}

func signOutAll(key []byte, b back, c *contributor, _ url.Values) sdk.HTTPResponse {
	if err := dbExec(`DELETE FROM lst_sessions WHERE contributor_id = $1`, c.ID); err != nil {
		return unavailableReply()
	}
	return signedOut(key, b, "signed_out")
}

func deleteMe(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
	if form.Get("confirm") != "1" {
		return plain(http.StatusBadRequest, "bad request")
	}
	if err := deleteContributor(c.ID); err != nil {
		return unavailableReply()
	}
	return signedOut(key, b, "deleted")
}

// signedOut answers with the status word and an expired sid cookie.
func signedOut(key []byte, b back, msg string) sdk.HTTPResponse {
	resp := msgBack(key, b, msg)
	resp.SetCookies = []sdk.SetCookie{clearSID()}
	return resp
}

// deleteContributor removes the contributor with its sessions and claims in
// one statement and re-derives claimed for the entries it held. The foreign
// keys do the work: claims and posts cascade. lst_entry_expiry has no
// contributor column, so the entries still expire.
func deleteContributor(id int64) error {
	return dbExec(`WITH c AS (SELECT entity_id FROM lst_claims WHERE contributor_id = $1::bigint AND status = 'approved'),
d AS (DELETE FROM lst_contributors WHERE id = $1::bigint RETURNING id)
UPDATE lst_entries e SET claimed = EXISTS (SELECT 1 FROM lst_claims x WHERE x.entity_id = e.entity_id AND x.status = 'approved' AND x.contributor_id <> $1::bigint)
WHERE e.entity_id IN (SELECT entity_id FROM c)`, id)
}
