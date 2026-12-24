package main

import (
	"hatamoto.dev/sdk"
)

// sqlCounts is true when visitor v's list counts against the limit and may be
// sent: always, unless the gallery g is a client-list gallery (email door with
// a client email) and v is not the client email's visitor. The page and the
// routes share it.
const sqlCounts = `(g.access NOT IN ('email','both') OR g.client_email = '' OR v.email = lower(g.client_email))`

// sqlPicker reads what a pick, note or send post needs. $1 code, $2 sha256 of
// the session cookie (” = none), $3 today (UTC). It answers null for an
// unknown code. session is true for a live session with the gallery's current
// password version; visitor is that session's visitor, null until the first
// pick binds one.
const sqlPicker = `SELECT (SELECT jsonb_build_object('id', g.id, 'access', g.access,
  'closed', g.closed_at IS NOT NULL OR (g.closes_on IS NOT NULL AND g.closes_on < $3::date),
  'closes_on', to_char(g.closes_on, 'YYYY-MM-DD'),
  'picks_open', g.picks_open, 'pick_limit', g.pick_limit,
  'session', x.id IS NOT NULL, 'preview', COALESCE(x.preview, false), 'visitor', x.visitor_id)
FROM cg_galleries g LEFT JOIN cg_sessions x ON x.gallery_id = g.id AND x.token_hash = $2::text
  AND x.expires_at > now() AND x.password_version = g.password_version
WHERE g.code = $1::text)`

// sqlBindVisitor gives a session without a visitor a link visitor (no email)
// and answers the session's visitor id. $1 token hash, $2 gallery id. Two
// posts of one session at once can each create a visitor; only one is bound
// and the other is left empty. The answer is null for the loser, whose caller
// reads the bound id again.
const sqlBindVisitor = `WITH x AS (SELECT id FROM cg_sessions
    WHERE token_hash = $1::text AND gallery_id = $2::bigint AND visitor_id IS NULL AND NOT preview),
  nv AS (INSERT INTO cg_visitors (gallery_id) SELECT $2::bigint FROM x RETURNING id),
  up AS (UPDATE cg_sessions s SET visitor_id = nv.id FROM nv, x
    WHERE s.id = x.id AND s.visitor_id IS NULL RETURNING s.visitor_id)
SELECT to_jsonb((SELECT visitor_id FROM up))`

// sqlSessionVisitor answers the visitor bound to a session. $1 token hash, $2 gallery id.
const sqlSessionVisitor = `SELECT to_jsonb((SELECT visitor_id FROM cg_sessions
  WHERE token_hash = $1::text AND gallery_id = $2::bigint AND NOT preview))`

// pickerGallery is the row sqlPicker answers.
type pickerGallery struct {
	ID        int64   `json:"id"`
	Access    string  `json:"access"`
	Closed    bool    `json:"closed"`
	ClosesOn  *string `json:"closes_on"`
	PicksOpen bool    `json:"picks_open"`
	PickLimit int     `json:"pick_limit"`
	Session   bool    `json:"session"`
	Preview   bool    `json:"preview"`
	Visitor   *int64  `json:"visitor"`
}

// picker is who a pick, note or send post is for.
type picker struct {
	Gallery int64
	Visitor int64
	Code    string
	// Cookie is set when the post opened a session (link galleries have no door).
	Cookie *sdk.SetCookie
}

// reply adds the session cookie, when this post minted one, to res.
func (p picker) reply(res sdk.HTTPResponse) sdk.HTTPResponse {
	if p.Cookie != nil {
		res.SetCookies = append(res.SetCookies, *p.Cookie)
	}
	return res
}

// Refusals of resolvePicker.
const (
	refuseMissing     = "missing"     // unknown gallery
	refuseClosed      = "closed"      // closed or past its closing day
	refusePreview     = "preview"     // owner preview: nothing is written
	refuseDoor        = "door"        // no live session
	refuseUnavailable = "unavailable" // the host failed
)

// resolvePicker finds the gallery and the visitor a post belongs to. The
// refusal is empty when the picker is usable. A link gallery has no door, so
// a post without a session opens one, as the door does for the other modes.
func resolvePicker(r sdk.HTTPRequest, code string) (picker, string) {
	hash := hashIfToken(r.Cookies["s"])
	var g *pickerGallery
	if err := dbJSON(sqlPicker, &g, code, hash, today()); err != nil {
		return picker{}, refuseUnavailable
	}
	switch {
	case g == nil:
		return picker{}, refuseMissing
	case g.Closed:
		return picker{}, refuseClosed
	case g.Session && g.Preview:
		return picker{}, refusePreview
	}
	p := picker{Gallery: g.ID, Code: code}
	if !g.Session {
		if g.Access != "link" {
			return picker{}, refuseDoor
		}
		token, err := newToken() // never reuse the incoming cookie: that would allow session fixation
		if err != nil {
			return picker{}, refuseUnavailable
		}
		expires := sessionExpiry(g.ClosesOn)
		if err := saveSession(token, g.ID, "", expires); err != nil {
			return picker{}, refuseUnavailable
		}
		p.Cookie = &sdk.SetCookie{Name: "s", Value: token, MaxAge: secondsUntil(expires)}
		hash = tokenHash(token)
	} else if g.Visitor != nil {
		p.Visitor = *g.Visitor
		return p, ""
	}
	id, err := bindVisitor(hash, g.ID)
	if err != nil || id == 0 {
		return picker{}, refuseUnavailable
	}
	p.Visitor = id
	return p, ""
}

// bindVisitor returns the visitor of the session, creating a link visitor on
// the first call.
func bindVisitor(hash string, gallery int64) (int64, error) {
	var id *int64
	if err := dbJSON(sqlBindVisitor, &id, hash, gallery); err != nil {
		return 0, err
	}
	if id == nil { // another post of this session bound its visitor first
		if err := dbJSON(sqlSessionVisitor, &id, hash, gallery); err != nil {
			return 0, err
		}
	}
	if id == nil {
		return 0, nil
	}
	return *id, nil
}
