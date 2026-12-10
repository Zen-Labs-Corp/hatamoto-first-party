package main

import (
	"encoding/json"
	"net/http"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnHTTP(serve) }

// serve answers the admin routes. It never returns a Go error and never puts
// host or database error text in a body. Core mounts GET routes, which also
// match HEAD, and drops the body of a HEAD answer itself. The manifest limits
// every route to owner and editor; a request without a user is refused here
// as well.
func serve(r sdk.HTTPRequest) (sdk.HTTPResponse, error) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return plain(http.StatusNotFound, "not found"), nil
	}
	var handler func(sdk.HTTPRequest) sdk.HTTPResponse
	switch r.Pattern {
	case "/admin/status":
		handler = serveStatus
	case "/admin/inventory":
		handler = serveInventory
	case "/admin/inventory.csv":
		handler = serveInventoryCSV
	default:
		return plain(http.StatusNotFound, "not found"), nil
	}
	if r.User == nil {
		return forbidden(), nil
	}
	return handler(r), nil
}

// serveStatus reports the size of the index and the state of the reconcile. A
// kv failure leaves those fields null; a database failure is a 503.
func serveStatus(sdk.HTTPRequest) sdk.HTTPResponse {
	var indexed struct {
		N int64 `json:"n"`
	}
	if err := dbJSON(`SELECT jsonb_build_object('n', (SELECT count(*) FROM lst_entries))`, &indexed); err != nil {
		return unavailable()
	}
	s := loadSettings()
	out := map[string]any{
		"indexed":         indexed.N,
		"last_reconciled": nil,
		"pass_running":    nil,
		"schema_slugs":    s.SchemaSlugs,
		"currency":        s.Currency,
	}
	var st passState
	if found, err := kvGet(keyCursor, &st); err == nil {
		out["pass_running"] = found && st.Active
		if st.LastCompleteAt != "" {
			out["last_reconciled"] = st.LastCompleteAt
		}
	}
	return jsonReply(http.StatusOK, out)
}

func plain(code int, body string) sdk.HTTPResponse {
	return sdk.HTTPResponse{
		Status:  code,
		Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"},
		Body:    body,
	}
}

func jsonReply(code int, v any) sdk.HTTPResponse {
	b, _ := json.Marshal(v)
	return sdk.HTTPResponse{
		Status:  code,
		Headers: map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store"},
		Body:    string(b),
	}
}

// failReply is the body of every JSON error.
func failReply(code int, msg string) sdk.HTTPResponse {
	return jsonReply(code, map[string]any{"ok": false, "error": msg})
}

func forbidden() sdk.HTTPResponse   { return failReply(http.StatusForbidden, "not allowed") }
func unavailable() sdk.HTTPResponse { return failReply(http.StatusServiceUnavailable, "unavailable") }
