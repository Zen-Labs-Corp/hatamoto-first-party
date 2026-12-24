package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// sqlDeleteVisitor deletes one visitor of a gallery ($1 gallery, $2 visitor). Picks, notes, sends, downloads,
// visits, sessions and the visitor's mail log rows go with it.
const sqlDeleteVisitor = `DELETE FROM cg_visitors WHERE id = $2::bigint AND gallery_id = $1::bigint`

// sqlDeleteData deletes everything personal of one gallery ($1): visitors with all they own, the download and mail
// logs, sessions and door counters. The gallery, its sets and files stay, and its picks open again.
const sqlDeleteData = `WITH v AS (DELETE FROM cg_visitors WHERE gallery_id = $1::bigint),
  d AS (DELETE FROM cg_downloads WHERE gallery_id = $1::bigint),
  m AS (DELETE FROM cg_mail_log WHERE gallery_id = $1::bigint),
  s AS (DELETE FROM cg_sessions WHERE gallery_id = $1::bigint),
  f AS (DELETE FROM cg_door_fails WHERE gallery_id = $1::bigint)
UPDATE cg_galleries SET picks_open = true, updated_at = now() WHERE id = $1::bigint`

// visitorID reads the visitor path value like pathID.
func visitorID(r sdk.HTTPRequest) (int64, bool) {
	return digitsID(r.PathValues["visitor"])
}

// serveDeleteVisitor answers POST /admin/galleries/{id}/visitors/{visitor}/delete, owner only.
func serveDeleteVisitor(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	vid, ok2 := visitorID(r)
	if !ok || !ok2 {
		return notFound()
	}
	n, err := dbExecN(sqlDeleteVisitor, id, vid)
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// serveDeleteData answers POST /admin/galleries/{id}/data/delete, owner only. The gallery stays.
func serveDeleteData(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	n, err := dbExecN(sqlDeleteData, id)
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
