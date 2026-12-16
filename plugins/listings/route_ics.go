package main

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const routeICS = "/ics/{token}"

// serveICS is GET /ics/{token}: the calendar file of one confirmed
// appointment. The route is public; the signed token is the only credential.
// Anything wrong with the token, and an enquiry that is not booked, answers
// the same 404; an expired token answers 410 only after its MAC is right.
func serveICS(r sdk.HTTPRequest) sdk.HTTPResponse {
	tok := r.PathValues["token"]
	if !icsTokenRe.MatchString(tok) {
		return plain(http.StatusNotFound, "not found")
	}
	key, err := hmacSecret()
	if err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	id, expired, ok := verifyICS(key, tok)
	switch {
	case !ok:
		return plain(http.StatusNotFound, "not found")
	case expired:
		return plain(http.StatusGone, "link expired")
	}
	var row struct {
		Status      string         `json:"status"`
		ConfirmedAt *time.Time     `json:"confirmed_at"`
		Name        string         `json:"name"`
		Kind        string         `json:"kind"`
		Facets      map[string]any `json:"facets"`
	}
	err = dbJSON(`SELECT jsonb_build_object('status', e.status, 'kind', e.kind, 'confirmed_at', e.confirmed_at, 'name', COALESCE(li.name, ''),
 'facets', COALESCE(li.facets, '{}'::jsonb)) FROM lst_enquiries e LEFT JOIN lst_entries li ON li.entity_id = e.entity_id WHERE e.id = $1::bigint`, &row, strconv.FormatInt(id, 10))
	switch {
	case err == errNoRows:
		return plain(http.StatusNotFound, "not found")
	case err != nil:
		return plain(http.StatusServiceUnavailable, "unavailable")
	case row.Status != "booked" || row.ConfirmedAt == nil:
		return plain(http.StatusNotFound, "not found")
	}
	s := loadSettings()
	var where []string
	for _, k := range []string{"address_line_attr", "town_attr", "postcode_attr"} {
		if v := plainText(attrText(row.Facets[s.attr(k)]), false); v != "" {
			where = append(where, v)
		}
	}
	label := s.VisitLabel
	if row.Kind != "" && row.Kind != kindViewing {
		label = kindLabel(s, row.Kind)
	}
	body := writeAppointmentICS(id, *row.ConfirmedAt, label, plainText(row.Name, false), strings.Join(where, ", "), now())
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: map[string]string{
		"Content-Type":        "text/calendar; charset=utf-8",
		"Content-Disposition": `attachment; filename="appointment-` + strconv.FormatInt(id, 10) + `.ics"`,
		"Cache-Control":       "private, no-store",
	}, Body: body}
}
