package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

const statusSQL = `SELECT jsonb_build_object('ok', true,
 'forms', (SELECT count(*) FROM pti_forms WHERE NOT starter),
 'live', (SELECT count(*) FROM pti_forms WHERE status = 'live'),
 'starters', (SELECT count(*) FROM pti_forms WHERE starter),
 'consent_texts', (SELECT count(DISTINCT key) FROM pti_consent_texts),
 'person_key', EXISTS (SELECT 1 FROM pti_meta WHERE key = $1))`

// serveStatus is GET /admin/status: what the plugin holds, for the Status
// tab. The manifest limits the route to owner and editor; a request without
// a user is refused here as well. A missing database grant answers 200 with
// db false, never a server error.
func serveStatus(u *sdk.HTTPUser) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	var out map[string]any
	if err := dbJSON(statusSQL, &out, metaPersonKey); err != nil {
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "db": false, "warning": "grantDb"})
	}
	s := loadSettings()
	out["db"] = true
	out["role"] = u.Role
	out["settings"] = map[string]any{
		"guardian_age":      s.GuardianAge,
		"demo_banner":       s.DemoBanner,
		"notify_email_set":  s.NotifyEmail != "",
		"contact_phone_set": s.ContactPhone != "",
	}
	return jsonReply(http.StatusOK, out)
}
