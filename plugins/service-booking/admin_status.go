package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// serveStatus is GET /admin/status: what the plugin holds, for the Status tab.
// The manifest limits the route to owner and editor; a request without a user
// is refused here as well. It first syncs the entries when the window is due,
// so a service or person created through the CLI shows within one request.
func serveStatus(u *sdk.HTTPUser) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	syncEntriesIfDue()
	var out map[string]any
	err := dbJSON(`SELECT jsonb_build_object('ok', true,
 'staff', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', id, 'name', name, 'linked', entry_id IS NOT NULL,
     'active', active, 'bookable', bookable) ORDER BY sort, name, id)
   FROM (SELECT * FROM sbk_staff ORDER BY sort, name, id LIMIT 200) s), '[]'::jsonb),
 'services', COALESCE((SELECT jsonb_agg(jsonb_build_object('service_id', service_id, 'name', name,
     'duration_minutes', duration_minutes, 'active', active, 'bookable_online', bookable_online)
     ORDER BY sort, name, service_id)
   FROM (SELECT * FROM sbk_services ORDER BY sort, name, service_id LIMIT 200) v), '[]'::jsonb),
 'resources', (SELECT count(*) FROM sbk_resources WHERE active),
 'upcoming_bookings', (SELECT count(*) FROM sbk_bookings WHERE starts_at >= now() AND status IN ('confirmed', 'arrived')),
 'live_holds', (SELECT count(*) FROM sbk_holds WHERE expires_at > now()),
 'synced_at', (SELECT value FROM sbk_meta WHERE key = 'entries_synced_at'))`, &out)
	if err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, out)
}
