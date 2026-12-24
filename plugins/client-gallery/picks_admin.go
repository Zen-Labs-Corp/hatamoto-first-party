package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// sqlOwnerPicks reads the owner's picks view of a gallery. $1 gallery id. It
// answers null for an unknown id. sent is the latest send, with who sent it
// (the client name when that list is the client's, else the visitor's email);
// rows and notes are the current list of that send's visitor, so after a
// reopen they follow the changes. Without a send, sent is null and the lists
// are empty.
var sqlOwnerPicks = `WITH g AS (SELECT * FROM cg_galleries WHERE id = $1::bigint),
  last AS (SELECT s.* FROM cg_sends s WHERE s.gallery_id = $1::bigint ORDER BY s.sent_at DESC, s.id DESC LIMIT 1),
  v AS (SELECT v.* FROM cg_visitors v JOIN last ON last.visitor_id = v.id)
SELECT (SELECT jsonb_build_object('title', g.title, 'picks_open', g.picks_open, 'pick_limit', g.pick_limit,
  'sent', (SELECT jsonb_build_object('by', CASE WHEN ` + sqlCounts + ` AND g.client_name <> '' THEN g.client_name ELSE COALESCE(v.email, '') END,
      'at', to_char(last.sent_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), 'message', last.message, 'count', last.pick_count)
    FROM last, v),
  ` + listParts("(SELECT id FROM v)") + `) FROM g)`

// sqlReopen opens a gallery's picks again after a send. $1 gallery id.
const sqlReopen = `UPDATE cg_galleries SET picks_open = true WHERE id = $1::bigint`

// ownerPicks is the row sqlOwnerPicks answers.
type ownerPicks struct {
	Title     string `json:"title"`
	PicksOpen bool   `json:"picks_open"`
	PickLimit int    `json:"pick_limit"`
	Sent      *struct {
		By      string `json:"by"`
		At      string `json:"at"`
		Message string `json:"message"`
		Count   int    `json:"count"`
	} `json:"sent"`
	Rows  []pickRow `json:"rows"`
	Notes []noteRow `json:"notes"`
}

// loadOwnerPicks reads the picks view of gallery id; the result is nil for an unknown id.
func loadOwnerPicks(id int64) (*ownerPicks, error) {
	var p *ownerPicks
	if err := dbJSON(sqlOwnerPicks, &p, id); err != nil {
		return nil, err
	}
	return p, nil
}

// serveOwnerPicks answers GET /admin/galleries/{id}/picks: the latest send and
// the picks of its list with notes, plus the filter text and the file names to
// copy. There is no route that adds or removes a client's pick.
func serveOwnerPicks(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	p, err := loadOwnerPicks(id)
	if err != nil {
		return unavailable()
	}
	if p == nil {
		return notFound()
	}
	return jsonReply(http.StatusOK, struct {
		OK bool `json:"ok"`
		ownerPicks
		Filter string `json:"filter"`
		Names  string `json:"names"`
	}{true, *p, filterText(p.Rows), namesText(p.Rows)})
}

// serveOwnerPicksCSV answers GET /admin/galleries/{id}/picks.csv: the same
// list as a download.
func serveOwnerPicksCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	p, err := loadOwnerPicks(id)
	if err != nil {
		return unavailable()
	}
	if p == nil {
		return notFound()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: picksCSV(p.Rows), Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="picks.csv"`,
		"Cache-Control":       "no-store",
	}}
}

// serveOwnerReopen answers POST /admin/galleries/{id}/picks/reopen: the
// visitors can change their picks again, and a new send is possible.
func serveOwnerReopen(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	n, err := dbExecN(sqlReopen, id)
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
