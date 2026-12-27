package main

import (
	"errors"
	"time"

	"hatamoto.dev/sdk"
)

// The customer's sign-in: an emailed one-time link buys a session cookie.
// Only the hash of a link token or of a session id is stored.

const (
	sessionCookieName = "s"
	sessionMaxAge     = 30 * 24 * 3600
	// maxSessionID bounds the cookie value that is looked up at all.
	maxSessionID = 128
	// slideAfter is how old a session's last use is before it is renewed.
	slideAfter = time.Hour
)

// requestLinkSQL keeps the customer (a new address gets a row, a known one is
// left as it is) and one sign-in token in one statement, so a known and an
// unknown address do the same work. $1 email, $2 token hash, $3 next, $4
// minutes, $5 the email key (emailKey). It returns the id of the token row.
const requestLinkSQL = `WITH c AS (INSERT INTO cb_customers (email, email_key) VALUES ($1::text, $5::text) ` +
	`ON CONFLICT ON CONSTRAINT cb_customers_email_key DO UPDATE SET email = EXCLUDED.email, email_key = COALESCE(cb_customers.email_key, EXCLUDED.email_key) RETURNING id), ` +
	`t AS (INSERT INTO cb_signin_tokens (token_hash, customer_id, next, expires_at) ` +
	`SELECT $2::text, id, $3::text, now() + make_interval(mins => $4::int) FROM c RETURNING id) ` +
	`SELECT to_jsonb((SELECT id FROM t))`

// verifySQL consumes a link (also an expired one) and, when it was valid and
// the customer is not anonymised, opens a session. $1 link hash, $2 new
// session hash.
const verifySQL = `WITH t AS (DELETE FROM cb_signin_tokens WHERE token_hash = $1::text RETURNING customer_id, next, expires_at), ` +
	`c AS (UPDATE cb_customers SET signed_in_at = COALESCE(signed_in_at, now()), last_seen_at = now() ` +
	`WHERE id = (SELECT customer_id FROM t) AND (SELECT expires_at FROM t) > now() AND anonymised_at IS NULL RETURNING id), ` +
	`a AS (INSERT INTO cb_auth_sessions (token_hash, customer_id, expires_at) ` +
	`SELECT $2::text, id, now() + interval '30 days' FROM c RETURNING id) ` +
	`SELECT jsonb_build_object('ok', EXISTS (SELECT 1 FROM a), ` +
	`'next', COALESCE((SELECT next FROM t WHERE EXISTS (SELECT 1 FROM a)), ''))`

// sessionSQL finds a live session by the hash of its cookie. $1 hash.
const sessionSQL = `SELECT (SELECT jsonb_build_object('id', a.id, 'customer_id', c.id, 'email', c.email, 'name', c.name, ` +
	`'last_used_at', a.last_used_at) FROM cb_auth_sessions a JOIN cb_customers c ON c.id = a.customer_id ` +
	`WHERE a.token_hash = $1::text AND a.expires_at > now() AND c.anonymised_at IS NULL)`

const slideSQL = `UPDATE cb_auth_sessions SET last_used_at = now(), expires_at = now() + interval '30 days' ` +
	`WHERE id = $1::bigint AND last_used_at < now() - interval '1 hour'`

const signoutSQL = `DELETE FROM cb_auth_sessions WHERE token_hash = $1::text`

var errNoLink = errors.New("no sign-in link stored")

// customerSession is who a request is signed in as.
type customerSession struct {
	ID         int64
	CustomerID int64
	Email      string
	Name       string
	// Hash is the stored hash of the cookie value; CSRF is the value the
	// forms of this session carry.
	Hash string
	CSRF string
	// Level and Tiers are the visitor's, read from the access provider in
	// site mode; an own-mode session has neither (a public visitor).
	Level string
	Tiers []string
}

// requestLink stores a sign-in token for the address (creating its customer
// row when new) and returns the raw token for the mail.
func requestLink(email, next string, minutes int) (raw string, err error) {
	raw = newToken()
	key, err := signingKey()
	if err != nil {
		return "", err
	}
	var id *int64
	if err := dbJSON(requestLinkSQL, &id, email, hashToken(raw), next, minutes, emailKey(key, email)); err != nil {
		return "", err
	}
	if id == nil {
		return "", errNoLink
	}
	return raw, nil
}

// verifyLink consumes a sign-in link. ok is false for a link that is unknown,
// used, expired or of an anonymised customer; otherwise sessionRaw is the new
// cookie value and next where the visitor was going.
func verifyLink(raw string) (sessionRaw, next string, ok bool, err error) {
	sessionRaw = newToken()
	var res struct {
		OK   bool   `json:"ok"`
		Next string `json:"next"`
	}
	if err := dbJSON(verifySQL, &res, hashToken(raw), hashToken(sessionRaw)); err != nil {
		return "", "", false, err
	}
	if !res.OK {
		return "", "", false, nil
	}
	return sessionRaw, res.Next, true, nil
}

// currentSession resolves the cookie value: nil for none, a long or an
// unknown one (without a host call for the first two). The cookies are to be
// set on the answer: the renewed session cookie when the session slid.
func currentSession(cookie string) (*customerSession, []sdk.SetCookie, error) {
	if cookie == "" || len(cookie) > maxSessionID {
		return nil, nil, nil
	}
	hash := hashToken(cookie)
	var row *struct {
		ID         int64     `json:"id"`
		CustomerID int64     `json:"customer_id"`
		Email      string    `json:"email"`
		Name       string    `json:"name"`
		LastUsedAt time.Time `json:"last_used_at"`
	}
	if err := dbJSON(sessionSQL, &row, hash); err != nil {
		return nil, nil, err
	}
	if row == nil {
		return nil, nil, nil
	}
	key, err := signingKey()
	if err != nil {
		return nil, nil, err
	}
	s := &customerSession{ID: row.ID, CustomerID: row.CustomerID, Email: row.Email, Name: row.Name, Hash: hash, CSRF: csrfFor(key, hash)}
	var cookies []sdk.SetCookie
	if now().Sub(row.LastUsedAt) > slideAfter {
		if n, err := dbExecN(slideSQL, row.ID); err == nil && n > 0 {
			cookies = append(cookies, sessionCookie(cookie))
		}
	}
	return s, cookies, nil
}

// siteIdentity is set by currentCustomer when a request was identified through
// the site's sign-in. servePublic reads it to mark the answer private. It is
// reset per request; one wasm instance answers one request at a time.
var siteIdentity bool

// currentCustomer is who a request is from. In own mode it is currentSession:
// the cookie of this plugin. In site mode the cookie is ignored and the
// customer is the one the site's access provider reports (vis reads it on
// first use); no cookies are set. The own-mode path makes no visitor call.
func currentCustomer(cookie string, vis func() visitor, s settings) (*customerSession, []sdk.SetCookie, error) {
	if !s.siteSignin() {
		return currentSession(cookie)
	}
	siteIdentity = true
	v := vis()
	if !v.identified() {
		return nil, nil, nil
	}
	key, err := signingKey()
	if err != nil {
		return nil, nil, err
	}
	sess, err := siteSession(v, key)
	return sess, nil, err
}

// endSession deletes the session of a cookie value.
func endSession(raw string) error {
	if raw == "" || len(raw) > maxSessionID {
		return nil
	}
	return dbExec(signoutSQL, hashToken(raw))
}

func sessionCookie(raw string) sdk.SetCookie {
	return sdk.SetCookie{Name: sessionCookieName, Value: raw, MaxAge: sessionMaxAge, Path: "/"}
}

// clearSessionCookie overwrites the cookie: the host cannot delete one, and
// rejects a negative max_age.
func clearSessionCookie() sdk.SetCookie {
	return sdk.SetCookie{Name: sessionCookieName, Value: "", MaxAge: 1, Path: "/"}
}
