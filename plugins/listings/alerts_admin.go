package main

import (
	"net/http"
	"regexp"
	"strconv"

	"hatamoto.dev/sdk"
)

var alertIDRe = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)

func isOwner(u *sdk.HTTPUser) bool { return u != nil && u.Role == "owner" }

// alertsAdminSQL answers one jsonb document. Arg: $1 offset. The email is read
// here and masked in Go; no token or hash leaves the database.
const alertsAdminSQL = `SELECT jsonb_build_object(
 'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', x.id, 'email', x.email, 'title', x.filters ->> 'title',
    'frequency', x.frequency, 'status', x.status, 'created_at', x.created_at, 'confirmed_at', x.confirmed_at,
    'last_sent_at', x.last_sent_at) ORDER BY x.created_at DESC, x.id DESC)
  FROM (SELECT * FROM lst_alerts ORDER BY created_at DESC, id DESC LIMIT 50 OFFSET $1::int) x), '[]'::jsonb),
 'total', (SELECT count(*) FROM lst_alerts),
 'counts', jsonb_build_object('pending', (SELECT count(*) FROM lst_alerts WHERE status = 'pending'),
    'active', (SELECT count(*) FROM lst_alerts WHERE status = 'active')))`

// serveAlertsAdmin is GET /admin/alerts, owner only: one page of the alerts
// with the email masked.
func serveAlertsAdmin(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	page := 1
	if p := queryValue(r, "page"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > maxPage {
			return failReply(http.StatusBadRequest, "page must be a number from 1 to "+strconv.Itoa(maxPage))
		}
		page = n
	}
	var out struct {
		Rows   []map[string]any `json:"rows"`
		Total  int              `json:"total"`
		Counts map[string]int   `json:"counts"`
	}
	if err := dbJSON(alertsAdminSQL, &out, (page-1)*perPage); err != nil {
		return unavailable()
	}
	for _, row := range out.Rows {
		email, _ := row["email"].(string)
		row["email"] = maskEmail(email)
	}
	return jsonReply(http.StatusOK, map[string]any{"rows": out.Rows, "total": out.Total, "counts": out.Counts, "page": page, "per_page": perPage})
}

// serveAlertDelete is POST /admin/alerts/{id}/delete, owner only. The alert's
// sends go with it.
func serveAlertDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	id := r.PathValues["id"]
	if !alertIDRe.MatchString(id) {
		return plain(http.StatusNotFound, "not found")
	}
	n, err := dbExecN(`DELETE FROM lst_alerts WHERE id = $1::bigint`, id)
	switch {
	case err != nil:
		return unavailable()
	case n == 0:
		return plain(http.StatusNotFound, "not found")
	}
	return sdk.HTTPResponse{Status: http.StatusNoContent, Headers: map[string]string{"Cache-Control": "no-store"}}
}
