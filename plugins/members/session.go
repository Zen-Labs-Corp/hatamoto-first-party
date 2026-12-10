package main

import (
	"encoding/json"
	"net/http"

	"hatamoto.dev/sdk"
)

// sqlSessionInfo is the header state of a signed-in member: the name and how
// many posts they saved.
const sqlSessionInfo = `SELECT jsonb_build_object('name', m.name, 'saved', (SELECT count(*) FROM saved s WHERE s.member_id = m.id)) ` +
	`FROM members m WHERE m.id = $1::bigint`

// serveSession answers GET /session for a theme's header: signed in or not,
// the name and the saved count. Read-only: it never slides the session, sets
// no cookie and logs no event. Never cached: private, no-store. Any error is a
// 503, which a theme treats as signed out.
func serveSession(r sdk.HTTPRequest) sdk.HTTPResponse {
	sess, err := sessionStatus(r.Cookies[sessionCookie])
	if err != nil {
		logWarn("session: read " + hostCode(err))
		return sessionReply(http.StatusServiceUnavailable, nil)
	}
	if sess == nil || sess.Status != "active" {
		return sessionReply(http.StatusOK, map[string]any{"signed_in": false})
	}
	var info struct {
		Name  string `json:"name"`
		Saved int    `json:"saved"`
	}
	if err := dbJSON(sqlSessionInfo, &info, sess.MemberID); err != nil {
		logWarn("session: info " + hostCode(err))
		return sessionReply(http.StatusServiceUnavailable, nil)
	}
	return sessionReply(http.StatusOK, map[string]any{
		"signed_in": true, "name": info.Name, "saved": info.Saved,
		"account_url": pathAccount, "signout_url": pathAccount,
	})
}

// sessionReply sends the answer with the private, no-store header the
// contract asks for (jsonReply sends only no-store). A nil v is the plain
// 503 text, never host text.
func sessionReply(code int, v any) sdk.HTTPResponse {
	body, ct := "try again later", "text/plain; charset=utf-8"
	if v != nil {
		b, _ := json.Marshal(v)
		body, ct = string(b), "application/json; charset=utf-8"
	}
	return sdk.HTTPResponse{Status: code, Body: body, Headers: map[string]string{
		"Content-Type": ct, "Cache-Control": "private, no-store", "Vary": "Cookie",
	}}
}
