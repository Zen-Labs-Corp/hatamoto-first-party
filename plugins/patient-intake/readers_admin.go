package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// No args. One jsonb: the readers, and the pending requests of users who are
// not readers.
const sqlReaders = `SELECT jsonb_build_object(
 'readers', coalesce((SELECT jsonb_agg(jsonb_build_object('user_id', user_id, 'added_by', added_by, 'added_at', added_at) ORDER BY added_at, user_id) FROM pti_readers), '[]'::jsonb),
 'requests', coalesce((SELECT jsonb_agg(jsonb_build_object('user_id', q.user_id, 'requested_at', q.requested_at) ORDER BY q.requested_at, q.user_id)
   FROM pti_access_requests q WHERE NOT EXISTS (SELECT 1 FROM pti_readers r WHERE r.user_id = q.user_id)), '[]'::jsonb))`

// $1 user id, $2 added by, $3 now. Adding answers the pending request.
const sqlAddReader = `WITH d AS (DELETE FROM pti_access_requests WHERE user_id = $1)
INSERT INTO pti_readers (user_id, added_by, added_at) VALUES ($1, $2, $3::timestamptz) ON CONFLICT (user_id) DO NOTHING`

// $1 user id. Removes the reader and dismisses a pending request (the Dismiss
// button).
const sqlRemoveReader = `WITH d AS (DELETE FROM pti_access_requests WHERE user_id = $1) DELETE FROM pti_readers WHERE user_id = $1`

// $1 user id, $2 now, $3 to ("" = no mail), $4 subject, $5 body. One pending
// request per user; mail only for a new one, and not while the same request
// (its body names the user) is still queued, so dismiss and ask again cannot
// grow the queue. No dismissal is kept: that would need a column.
const sqlAccessRequest = `WITH i AS (INSERT INTO pti_access_requests (user_id, requested_at) VALUES ($1, $2::timestamptz)
  ON CONFLICT (user_id) DO NOTHING RETURNING user_id)
INSERT INTO pti_mail_queue (kind, "to", subject, body) SELECT 'access_request', $3::text, $4::text, $5::text FROM i WHERE $3::text <> ''
  AND NOT EXISTS (SELECT 1 FROM pti_mail_queue q WHERE q.kind = 'access_request' AND q.body = $5::text)`

// readerBody is the body of POST readers.
type readerBody struct {
	UserID string `json:"user_id"`
}

// serveReaders lists the readers and the pending requests, owner only.
func serveReaders(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var res map[string]any
	if err := dbJSON(sqlReaders, &res); err != nil {
		logLine("readers failed code=" + hostCode(err))
		return unavailable()
	}
	res["ok"], res["owner_id"] = true, r.User.ID
	return jsonReply(http.StatusOK, res)
}

// serveReaderAdd makes a user id a reader, owner only.
func serveReaderAdd(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var b readerBody
	if msg := decodeBody(r, &b, maxBodyBytes); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if !userIDRe.MatchString(b.UserID) {
		return failReply(http.StatusBadRequest, "bad user")
	}
	if err := dbExec(sqlAddReader, b.UserID, r.User.ID, now().UTC().Format(time.RFC3339Nano)); err != nil {
		logLine("reader add failed code=" + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// serveReaderRemove removes a reader or dismisses a request, owner only. It
// is idempotent.
func serveReaderRemove(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	user := r.PathValues["user"]
	if !userIDRe.MatchString(user) {
		return failReply(http.StatusNotFound, "not found")
	}
	if err := dbExec(sqlRemoveReader, user); err != nil {
		logLine("reader remove failed code=" + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// serveAccessRequest stores one request of an editor who is not a reader and
// queues one access_request mail to notify_email when it is set. An owner or
// a reader gets reader: true and nothing is stored.
func serveAccessRequest(r sdk.HTTPRequest) sdk.HTTPResponse {
	u := r.User
	if !staffUser(u) {
		return forbidden()
	}
	reader, err := isReader(u)
	if err != nil {
		logLine("reader check failed code=" + hostCode(err))
		return unavailable()
	}
	if reader {
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "reader": true})
	}
	s := loadSettings()
	subject, body := accessRequestMail(siteTitle(), u.ID)
	if err := dbExec(sqlAccessRequest, u.ID, now().UTC().Format(time.RFC3339Nano), s.NotifyEmail, subject, body); err != nil {
		logLine("access request failed code=" + hostCode(err))
		return unavailable()
	}
	if s.NotifyEmail == "" {
		logLine("access request without notice")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "requested": true})
}
