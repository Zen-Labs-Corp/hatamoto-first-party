package main

import (
	"crypto/hmac"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"hatamoto.dev/sdk"
)

// The register link and the register post. The link of the mail moves the
// token to the site page /register (see register_view.go), whose form posts
// here. No answer, log line or audit row carries the token.

func init() {
	publicRoute("GET /register/{token}", serveRegisterLink)
	publicRoute("POST /register/{token}", serveRegisterSave)
}

var (
	registerKeyRe = regexp.MustCompile(`^m_([abw])([0-9]{1,16})$`)

	// registerMarks maps a form value to the stored mark.
	registerMarks = map[string]string{"in": "present", "late": "late", "no": "absent"}
)

// registerRefused is the one answer for every refused link or post.
func registerRefused() sdk.HTTPResponse {
	return privateNoStore(plain(http.StatusForbidden, "this register link is not valid"))
}

// registerLinkOf verifies the token of the path. A refusal is the answer to give.
func registerLinkOf(r sdk.HTTPRequest) (*registerLink, settings, *sdk.HTTPResponse) {
	s, refuse := publicSettings("register")
	if refuse != nil {
		return nil, s, refuse
	}
	key, err := signingKey()
	if err != nil {
		logStep("register key", err)
		res := privateNoStore(unavailable())
		return nil, s, &res
	}
	link, status := verifyRegisterLink(r.PathValues["token"], s, key)
	switch status {
	case 0:
		return link, s, nil
	case http.StatusServiceUnavailable:
		res := privateNoStore(unavailable())
		return nil, s, &res
	}
	res := registerRefused()
	return nil, s, &res
}

// serveRegisterLink answers GET /register/{token}, the link of the mail: a
// valid token moves to the register page, anything else is refused.
func serveRegisterLink(r sdk.HTTPRequest) sdk.HTTPResponse {
	link, _, refuse := registerLinkOf(r)
	if refuse != nil {
		return *refuse
	}
	return privateNoStore(see303(pathRegister, url.Values{"t": {link.Tok}}))
}

// saveRegisterSQL upserts the marks and adds the walk-in in one statement.
// $1 session, $2 marks [{k, id, mark}], $3 walk-in name ("" for none), $4 walk-in cap. Every
// join re-checks that the booking belongs to the session. Walk-ins are unique
// per session by lower name and at most maxWalkins.
const saveRegisterSQL = `WITH m AS (SELECT x->>'k' AS k, (x->>'id')::bigint AS id, x->>'mark' AS mark FROM jsonb_array_elements($2::jsonb) x),
 ua AS (INSERT INTO cb_register (session_id, booking_id, attendee_id, mark)
   SELECT $1::bigint, a.booking_id, a.id, m.mark FROM m JOIN cb_attendees a ON a.id = m.id JOIN cb_bookings b ON b.id = a.booking_id
   WHERE m.k = 'a' AND b.session_id = $1::bigint AND b.status IN ('booked', 'attended', 'no_show')
   ON CONFLICT (attendee_id) WHERE attendee_id IS NOT NULL DO UPDATE SET mark = EXCLUDED.mark, updated_at = now() RETURNING id),
 ub AS (INSERT INTO cb_register (session_id, booking_id, mark)
   SELECT $1::bigint, b.id, m.mark FROM m JOIN cb_bookings b ON b.id = m.id
   WHERE m.k = 'b' AND b.session_id = $1::bigint AND b.status IN ('booked', 'attended', 'no_show')
     AND NOT EXISTS (SELECT 1 FROM cb_attendees a WHERE a.booking_id = b.id)
   ON CONFLICT (booking_id) WHERE booking_id IS NOT NULL AND attendee_id IS NULL DO UPDATE SET mark = EXCLUDED.mark, updated_at = now() RETURNING id),
 uw AS (UPDATE cb_register r SET mark = m.mark, updated_at = now() FROM m
   WHERE m.k = 'w' AND r.id = m.id AND r.session_id = $1::bigint AND r.walkin_name IS NOT NULL RETURNING r.id),
 iw AS (INSERT INTO cb_register (session_id, walkin_name, mark)
   SELECT $1::bigint, $3::text, 'present' WHERE $3::text <> ''
     AND (SELECT count(*) FROM cb_register w WHERE w.session_id = $1::bigint AND w.walkin_name IS NOT NULL) < $4::bigint
   ON CONFLICT (session_id, lower(walkin_name)) WHERE walkin_name IS NOT NULL DO NOTHING RETURNING id)
INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id, detail)
 VALUES ('system', '', 'register_saved', 'session', $1::bigint, 'register link')`

// registerSaveMark is one mark of a post.
type registerSaveMark struct {
	K    string `json:"k"`
	ID   int64  `json:"id"`
	Mark string `json:"mark"`
}

// serveRegisterSave answers POST /register/{token}: the form rules (Origin
// first), the link, the form token, then every mark key against the rows of
// the token's session. Nothing is written unless all of it passes.
func serveRegisterSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	v, st := parseForm(r, siteOrigin())
	if st != 0 {
		return privateNoStore(plain(st, "not accepted"))
	}
	link, _, refuse := registerLinkOf(r)
	if refuse != nil {
		return *refuse
	}
	if !hmac.Equal([]byte(v.Get("ft")), []byte(registerFormToken(link.Key, link.Tok))) {
		return registerRefused()
	}
	view, err := loadRegisterView(link.Session.ID)
	if err != nil {
		logStep("register rows", err)
		return privateNoStore(unavailable())
	}
	known := make(map[string]bool, len(view.Rows))
	for _, row := range view.Rows {
		known["m_"+row.Key] = true
	}
	marks := []registerSaveMark{}
	for k, vals := range v {
		if len(k) < 2 || k[:2] != "m_" {
			continue
		}
		m := registerKeyRe.FindStringSubmatch(k)
		mark, okMark := registerMarks[v.Get(k)]
		if m == nil || !known[k] || len(vals) != 1 || !okMark {
			return registerRefused()
		}
		id, _ := strconv.ParseInt(m[2], 10, 64)
		marks = append(marks, registerSaveMark{K: m[1], ID: id, Mark: mark})
	}
	walkin := capRunes(plainText(formValue(v, "walkin"), false), 60)
	doc, _ := json.Marshal(marks)
	if err := dbExec(saveRegisterSQL, link.Session.ID, string(doc), walkin, maxWalkins); err != nil {
		logStep("register save", err)
		return privateNoStore(unavailable())
	}
	return privateNoStore(see303(pathRegister, url.Values{"t": {link.Tok}, "step": {"saved"}}))
}
