package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

var icsNameRe = regexp.MustCompile(`[^A-Z0-9-]`)

// serveICS is GET /ics/{token}: the calendar file of one booking. The token is
// the booking's calendar token, which cannot open the manage page. Anything
// wrong with the token, and a booking that never was confirmed, answers the same
// 404.
func serveICS(r sdk.HTTPRequest) sdk.HTTPResponse {
	b, ok := bookingByToken(r.PathValues["token"], kindICS)
	if !ok || !(isConfirmed(b.Status) || b.Status == "cancelled") {
		return plain(http.StatusNotFound, "not found")
	}
	s := loadFlowSettings()
	room := ""
	if facts, err := roomFacts([]string{b.RoomTypeID}); err == nil {
		room = facts[b.RoomTypeID].Name
	}
	manage := ""
	if origin := originOf(b.SiteOrigin); origin != "" {
		if key, err := hmacSecret(); err == nil {
			manage = origin + pathManage + "?" + url.Values{qToken: {signCode(key, kindBooking, b.Secret)}}.Encode()
		}
	}
	code := icsNameRe.ReplaceAllString(strings.ToUpper(b.Code), "")
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: map[string]string{
		"Content-Type":        "text/calendar; charset=utf-8",
		"Content-Disposition": `attachment; filename="stay-` + code + `.ics"`,
		"Cache-Control":       "private, no-store",
	}, Body: writeStayICS(*b, s, room, manage, now())}
}
