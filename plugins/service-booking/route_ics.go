package main

import (
	"net/http"
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

var icsNameRe = regexp.MustCompile(`[^A-Z0-9-]`)

// serveICS is GET /ics/{token}: the calendar file of one booking. The token is
// the booking's calendar token, which cannot open the manage page. A bad or
// tampered token, a token of another kind, an unknown booking and a booking
// that was never confirmed all answer the same 404.
func serveICS(r sdk.HTTPRequest) sdk.HTTPResponse {
	key, err := hmacSecret()
	if err != nil {
		return unavailable()
	}
	b, ok, err := bookingByToken(key, kindICS, r.PathValues["token"])
	if err != nil {
		return unavailable()
	}
	if !ok || !(b.Status == "confirmed" || b.Status == "arrived" || b.Status == "done" || b.Status == "cancelled") {
		return notFound()
	}
	set := loadSettings() // only the address is read: times are UTC instants
	ref := icsNameRe.ReplaceAllString(strings.ToUpper(b.Ref), "")
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: map[string]string{
		"Content-Type":        "text/calendar; charset=utf-8",
		"Content-Disposition": `attachment; filename="appointment-` + ref + `.ics"`,
		"Cache-Control":       "private, no-store",
	}, Body: writeICS(b, set, icsHost(siteOrigin()), now())}
}
