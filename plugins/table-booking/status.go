package main

import (
	"encoding/json"
	"net/http"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("GET /admin/status", serveStatus) }

// serveStatus is GET /admin/status: who is asking, how many setup rows exist
// and the walk-in share the setup page offers as a default. A database error
// is 503: the page then asks for the Database permission.
func serveStatus(r sdk.HTTPRequest) sdk.HTTPResponse {
	var counts map[string]int
	err := dbJSON(`SELECT jsonb_build_object(
 'services', (SELECT count(*) FROM tb_services),
 'areas', (SELECT count(*) FROM tb_areas),
 'tables', (SELECT count(*) FROM tb_tables),
 'combos', (SELECT count(*) FROM tb_combos),
 'closures', (SELECT count(*) FROM tb_closures))`, &counts)
	if err != nil {
		logStep("status", err)
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok":                 true,
		"role":               r.User.Role,
		"counts":             counts,
		"walkin_default_pct": walkinDefault(),
	})
}

// walkinDefault reads walkin_default_pct, failing open to 0.
func walkinDefault() int {
	var raw struct {
		Pct json.Number `json:"walkin_default_pct"`
	}
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return 0
	}
	n, err := raw.Pct.Int64()
	if err != nil || n < 0 || n > 100 {
		return 0
	}
	return int(n)
}
