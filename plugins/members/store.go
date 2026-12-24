package main

import (
	"errors"
	"strings"
	"time"
	"unicode"
)

const (
	tokenTTL   = 15 * time.Minute
	sessionTTL = 30 * 24 * time.Hour
	// slideAfter is how old a session's last renewal must be before a request
	// extends it again.
	slideAfter = time.Hour
	// maxSessionID bounds what a cookie may hold before it is even hashed.
	maxSessionID = 128
	// consentTextVersion names the wording shown next to the signup form; the
	// README quotes it.
	consentTextVersion = "signup-v1"
)

var (
	errUsed    = errors.New("token already used or unknown")
	errExpired = errors.New("token expired")
)

// member is the minimum a handler needs about a member.
type member struct {
	ID      int64     `json:"id"`
	Email   string    `json:"email"`
	Name    string    `json:"name"`
	Status  string    `json:"status"`
	Source  string    `json:"source"`
	Created time.Time `json:"created_at"`
}

// session is a resolved session cookie.
type session struct {
	MemberID int64     `json:"member_id"`
	Email    string    `json:"email"`
	Status   string    `json:"status"`
	CSRF     string    `json:"csrf"`
	Expires  time.Time `json:"expires_at"`
	SlidAt   time.Time `json:"slid_at"`
	Slid     bool      `json:"-"` // the stored expiry was just extended: the cookie must follow
}

// tokenRow is what a consumed sign-in token says.
type tokenRow struct {
	MemberID int64     `json:"member_id"`
	Purpose  string    `json:"purpose"`
	From     string    `json:"from_path"`
	Claim    int64     `json:"claim_id"` // the pending claim a "claim" token attaches
	Created  time.Time `json:"created_at"`
}

const memberCols = `jsonb_build_object('id', id, 'email', email, 'name', name, 'status', status, 'source', source, 'created_at', created_at)`

const sqlMemberByEmail = `SELECT coalesce(jsonb_agg(` + memberCols + `), '[]'::jsonb) FROM members WHERE email = $1`

// joinDefaultLists is a CTE that puts the members just inserted (CTE i, bound to $4)
// on every default list when they are active: they join the moment they become active,
// in the same statement, never on a later sign-in.
const joinDefaultLists = `j AS (INSERT INTO member_segments (member_id, segment_id, created_at) SELECT i.id, g.id, $4::timestamptz FROM i ` +
	`JOIN segments g ON g.kind = 'list' AND g.default_on WHERE i.status = 'active' ON CONFLICT DO NOTHING) `

const sqlInsertPending = `WITH i AS (INSERT INTO members (email, status, source, added_by, created_at, last_active_at, confirmed_at, checkout_ref) ` +
	`VALUES ($1, $2::text, $3, 'form', $4::timestamptz, $4::timestamptz, CASE WHEN $2::text = 'active' THEN $4::timestamptz END, nullif($5::text, '')) ` +
	`ON CONFLICT (email) DO NOTHING RETURNING id, email, name, status, source, created_at), ` +
	joinDefaultLists + `SELECT coalesce(jsonb_agg(` + memberCols + `), '[]'::jsonb) FROM i`

const sqlInsertConsent = `INSERT INTO consents (member_id, kind, text_version, page, how, confirmed, created_at, confirmed_at) ` +
	`VALUES ($1::bigint, $2, $3, $4, $5, $6::boolean, $7::timestamptz, CASE WHEN $6::boolean THEN $7::timestamptz END)`

const sqlInsertToken = `INSERT INTO sign_in_tokens (token_hash, member_id, purpose, from_path, created_at, claim_id) ` +
	`VALUES ($1, $2::bigint, $3, $4, $5::timestamptz, nullif($6::bigint, 0))`

const sqlTakeToken = `WITH t AS (UPDATE sign_in_tokens SET used_at = $2::timestamptz WHERE token_hash = $1 AND used_at IS NULL ` +
	`RETURNING member_id, purpose, from_path, created_at, claim_id) ` +
	`SELECT coalesce(jsonb_agg(jsonb_build_object('member_id', member_id, 'purpose', purpose, 'from_path', from_path, 'created_at', created_at, ` +
	`'claim_id', coalesce(claim_id, 0))), '[]'::jsonb) FROM t`

const sqlConfirmMember = `WITH m AS (UPDATE members SET status = 'active', confirmed_at = $2::timestamptz, last_active_at = $2::timestamptz ` +
	`WHERE id = $1::bigint AND status = 'pending' RETURNING id), ` +
	`c AS (UPDATE consents SET confirmed = true, confirmed_at = $2::timestamptz ` +
	`WHERE member_id IN (SELECT id FROM m) AND kind = 'signup' AND NOT confirmed) ` +
	`INSERT INTO member_segments (member_id, segment_id, created_at) SELECT m.id, g.id, $2::timestamptz FROM m ` +
	`JOIN segments g ON g.kind = 'list' AND g.default_on ON CONFLICT DO NOTHING`

// sqlConfirmEnrolWish runs at every verified sign-in: a newsletter wish that a
// course enrolment recorded for an address nobody had proven becomes a confirmed
// consent and joins the default lists, in one statement. Once confirmed it
// changes nothing. A wish is skipped when the member chose afterwards: a later
// saved preferences form (a prefs consent) or an unsubscribe link (the
// prefs/unsubscribe event) overrides it.
const sqlConfirmEnrolWish = `WITH c AS (UPDATE consents SET confirmed = true, confirmed_at = $2::timestamptz ` +
	`WHERE member_id = $1::bigint AND kind = 'signup' AND how = 'enrol' AND NOT confirmed ` +
	`AND NOT EXISTS (SELECT 1 FROM consents p WHERE p.member_id = consents.member_id AND p.kind = 'prefs' AND p.created_at > consents.created_at) ` +
	`AND NOT EXISTS (SELECT 1 FROM events e WHERE e.member_id = consents.member_id AND e.kind = 'prefs' AND e.ref = 'unsubscribe' AND e.created_at > consents.created_at) ` +
	`RETURNING member_id) ` +
	`INSERT INTO member_segments (member_id, segment_id, created_at) SELECT DISTINCT c.member_id, g.id, $2::timestamptz FROM c ` +
	`JOIN segments g ON g.kind = 'list' AND g.default_on ON CONFLICT DO NOTHING`

const sqlInsertSession = `INSERT INTO sessions (id_hash, member_id, csrf, created_at, expires_at, slid_at) ` +
	`VALUES ($1, $2::bigint, $3, $4::timestamptz, $5::timestamptz, $4::timestamptz)`

const sqlSessionByHash = `SELECT coalesce(jsonb_agg(jsonb_build_object('member_id', s.member_id, 'email', m.email, 'status', m.status, ` +
	`'csrf', s.csrf, 'expires_at', s.expires_at, 'slid_at', s.slid_at)), '[]'::jsonb) ` +
	`FROM sessions s JOIN members m ON m.id = s.member_id WHERE s.id_hash = $1 AND s.expires_at > $2::timestamptz`

const sqlSlideSession = `UPDATE sessions SET expires_at = $2::timestamptz, slid_at = $3::timestamptz WHERE id_hash = $1`

const sqlDeleteSession = `DELETE FROM sessions WHERE id_hash = $1`

// sqlReleaseCheckout runs at the first email-verified sign-in of a member a
// Checkout created: it clears checkout_ref and ends every session the member
// holds, so whoever paid with the address no longer has a way in. For any other
// member it changes nothing.
const sqlReleaseCheckout = `WITH r AS (UPDATE members SET checkout_ref = NULL WHERE id = $1::bigint AND checkout_ref IS NOT NULL RETURNING id) ` +
	`DELETE FROM sessions WHERE member_id = $1::bigint AND EXISTS (SELECT 1 FROM r)`

const sqlTouchMember = `UPDATE members SET last_active_at = $2::timestamptz WHERE id = $1::bigint`

const sqlInsertEvent = `INSERT INTO events (member_id, kind, ref, created_at) VALUES ($1::bigint, $2, $3, $4::timestamptz)`

// normEmail returns the lower-case form of an address that looks deliverable:
// one @, a local part, a domain with a dot, no spaces or control characters.
// It does not reveal anything about the address.
func normEmail(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) < 3 || len(s) > 254 {
		return "", false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(`<>(),;:"\`, r) {
			return "", false
		}
	}
	local, domain, ok := strings.Cut(s, "@")
	if !ok || local == "" || strings.Contains(domain, "@") {
		return "", false
	}
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return "", false
	}
	return s, true
}

// memberByEmail returns the member with that address, or nil.
func memberByEmail(email string) (*member, error) {
	var rows []member
	if err := dbJSON(sqlMemberByEmail, &rows, email); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// insertPending creates a member from a form signup: pending until the
// address is confirmed, or active at once when active is set. It returns nil
// when the address already exists. checkoutRef marks a member created by a
// Checkout session (empty for a form signup).
func insertPending(email, source string, active bool, checkoutRef string) (*member, error) {
	status := "pending"
	if active {
		status = "active"
	}
	var rows []member
	if err := dbJSON(sqlInsertPending, &rows, email, status, source, timeArg(now()), checkoutRef); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// recordConsent writes one consent row: what text version, from which page,
// how, and whether it is already confirmed.
func recordConsent(memberID int64, kind, textVersion, page, how string, confirmed bool) error {
	return dbExec(sqlInsertConsent, memberID, kind, textVersion, page, how, confirmed, timeArg(now()))
}

// newSignInToken stores the hash of a fresh token and returns the token.
func newSignInToken(memberID int64, purpose, from string) (raw string, err error) {
	return storeToken(memberID, purpose, from, 0)
}

// newClaimToken is a token that, when used, attaches one pending claim.
func newClaimToken(memberID, claimID int64) (raw string, err error) {
	return storeToken(memberID, "claim", "", claimID)
}

func storeToken(memberID int64, purpose, from string, claimID int64) (raw string, err error) {
	raw = newToken()
	err = dbExec(sqlInsertToken, hashToken(raw), memberID, purpose, from, timeArg(now()), claimID)
	return raw, err
}

// takeToken consumes a token: the UPDATE only matches an unused row, so two
// requests cannot both win. A token past tokenTTL is consumed and refused.
func takeToken(raw string) (*tokenRow, error) {
	var rows []tokenRow
	if err := dbJSON(sqlTakeToken, &rows, hashToken(raw), timeArg(now())); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errUsed
	}
	if now().Sub(rows[0].Created) > tokenTTL {
		return nil, errExpired
	}
	return &rows[0], nil
}

// confirmMember turns a pending member active and confirms the signup consent.
func confirmMember(id int64) error {
	return dbExec(sqlConfirmMember, id, timeArg(now()))
}

// confirmEnrolWish confirms the newsletter wish an enrolment left unconfirmed.
func confirmEnrolWish(id int64) error {
	return dbExec(sqlConfirmEnrolWish, id, timeArg(now()))
}

// createSession stores a session by hash and returns the cookie value and the
// CSRF token of the forms.
func createSession(memberID int64) (raw, csrf string, err error) {
	raw, csrf = newToken(), newToken()
	t := now()
	err = dbExec(sqlInsertSession, hashToken(raw), memberID, csrf, timeArg(t), timeArg(t.Add(sessionTTL)))
	return raw, csrf, err
}

// sessionStatus resolves a cookie value without writing anything: nil when it
// is empty, too long, unknown or expired.
func sessionStatus(raw string) (*session, error) {
	if raw == "" || len(raw) > maxSessionID {
		return nil, nil
	}
	var rows []session
	if err := dbJSON(sqlSessionByHash, &rows, hashToken(raw), timeArg(now())); err != nil {
		return nil, err
	}
	if len(rows) == 0 || !rows[0].Expires.After(now()) {
		return nil, nil
	}
	return &rows[0], nil
}

// lookupSession is sessionStatus plus the sliding expiry: when the last
// renewal is over an hour old the stored expiry moves out again and Slid is
// set, so the caller re-sends the cookie. The member's last activity moves too.
func lookupSession(raw string) (*session, error) {
	s, err := sessionStatus(raw)
	if err != nil || s == nil {
		return nil, err
	}
	t := now()
	if t.Sub(s.SlidAt) > slideAfter {
		if err := dbExec(sqlSlideSession, hashToken(raw), timeArg(t.Add(sessionTTL)), timeArg(t)); err == nil {
			s.Slid = true
			// A reader who keeps using the site stays active, so retention
			// pruning never removes them. Best effort, once per slide.
			_ = touchMember(s.MemberID)
		}
	}
	return s, nil
}

func deleteSession(raw string) error {
	if raw == "" || len(raw) > maxSessionID {
		return nil
	}
	return dbExec(sqlDeleteSession, hashToken(raw))
}

func touchMember(id int64) error { return dbExec(sqlTouchMember, id, timeArg(now())) }

// logEvent records one account event. It is best effort: a failure is logged
// by step and code and never reaches the caller.
func logEvent(memberID int64, kind, ref string) {
	if len(ref) > 512 {
		ref = ref[:512]
	}
	if err := dbExec(sqlInsertEvent, memberID, kind, ref, timeArg(now())); err != nil {
		logWarn("events: " + hostCode(err))
	}
}
