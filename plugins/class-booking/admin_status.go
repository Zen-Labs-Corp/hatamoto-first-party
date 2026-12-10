package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("GET /admin/status", serveStatus) }

// serveStatus is GET /admin/status: who is asking and the settings the admin
// page needs first. tz_is_default lets the page ask the owner to set the zone.
func serveStatus(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := loadSettings()
	if err != nil {
		logStep("status settings", err)
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok":                 true,
		"role":               r.User.Role,
		"timezone":           s.Loc.String(),
		"tz_is_default":      s.tzIsDefault(),
		"booking_opens_days": s.BookingOpensDays,
		"studio_name":        s.StudioName,
		"signin_paused":      signinPaused(),
		"site_url_known":     siteOrigin() != "",
	})
}
