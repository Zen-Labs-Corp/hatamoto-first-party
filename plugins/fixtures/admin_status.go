package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

func init() { handle("GET /admin/status", false, serveStatus) }

const sqlStatus = `SELECT jsonb_build_object(` +
	`'pending', (SELECT count(*) FROM fx_matches WHERE sync IN ('create','update','delete')), ` +
	`'errors', (SELECT count(*) FROM fx_matches WHERE sync = 'error'), ` +
	`'running_jobs', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', j.id, 'kind', j.kind) ORDER BY j.id), '[]'::jsonb) ` +
	`FROM fx_jobs j WHERE j.status = 'running'))`

// serveStatus tells the UI who is signed in, the plugin time zone and how much
// match writing is outstanding.
func serveStatus(r sdk.HTTPRequest) sdk.HTTPResponse {
	var st struct {
		Pending     int              `json:"pending"`
		Errors      int              `json:"errors"`
		RunningJobs []map[string]any `json:"running_jobs"`
	}
	if err := dbJSON(sqlStatus, &st); err != nil {
		logWarn("fixtures: status query failed: " + hostCode(err))
		return unavailable()
	}
	if st.RunningJobs == nil {
		st.RunningJobs = []map[string]any{}
	}
	_, tz := siteLocation(loadSettings())
	return jsonReply(http.StatusOK, map[string]any{
		"role": r.User.Role, "timezone": tz,
		"pending": st.Pending, "errors": st.Errors, "running_jobs": st.RunningJobs,
	})
}
