package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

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
	get := r.Method == http.MethodGet || r.Method == http.MethodHead
	post := r.Method == http.MethodPost
	// The calendar file is public: it carries no user and is answered before
	// the user check.
	if get && r.Pattern == routeICS {
		return serveICS(r), nil
	}
	if get && r.Pattern == routeOut {
		return serveOut(r), nil
	}
	if get && r.Pattern == routeFeed {
		return serveFeed(r), nil
	}
	if get && r.Pattern == routePayment {
		return servePayment(r), nil
	}
	if resp, ok := serveAlerts(r); ok {
		return resp, nil
	}
	if resp, ok := serveContributors(r); ok {
		return resp, nil
	}
	if resp, ok := servePlacements(r); ok {
		return resp, nil
	}
	if resp, ok := serveReviews(r); ok {
		return resp, nil
	}
	var handler func(sdk.HTTPRequest) sdk.HTTPResponse
	switch {
	case get && r.Pattern == "/admin/status":
		handler = serveStatus
	case get && r.Pattern == "/admin/inventory":
		handler = serveInventory
	case get && r.Pattern == "/admin/inventory.csv":
		handler = serveInventoryCSV
	case get && r.Pattern == "/admin/enquiries":
		handler = serveEnquiries
	case get && r.Pattern == "/admin/enquiries.csv":
		handler = serveEnquiriesCSV
	case get && r.Pattern == "/admin/geocode":
		handler = serveGeocode
	case post && r.Pattern == "/admin/geocode/{id}":
		handler = serveGeocodeQueue
	case get && r.Pattern == "/admin/alerts":
		handler = serveAlertsAdmin
	case post && r.Pattern == "/admin/alerts/{id}/delete":
		handler = serveAlertDelete
	case get && r.Pattern == "/admin/claims":
		handler = serveClaimsAdmin
	case post && r.Pattern == "/admin/claims/{id}/{action}":
		handler = serveClaimAction
	case get && r.Pattern == "/admin/suggestions":
		handler = serveSuggestionsAdmin
	case post && r.Pattern == "/admin/suggestions/{id}/{action}":
		handler = serveSuggestionAction
	case get && r.Pattern == "/admin/submissions":
		handler = serveSubmissionsAdmin
	case post && r.Pattern == "/admin/submissions/{id}/{action}":
		handler = serveSubmissionsAction
	case get && r.Pattern == "/admin/reviews":
		handler = serveReviewsAdmin
	case post && r.Pattern == "/admin/reviews/{id}/{action}":
		handler = serveReviewAction
	case get && r.Pattern == "/admin/reports":
		handler = serveReportsAdmin
	case post && r.Pattern == "/admin/reports/{id}/{action}":
		handler = serveReportAction
	case get && r.Pattern == "/admin/contributors":
		handler = serveContributorsAdmin
	case post && r.Pattern == "/admin/contributors/{id}/{action}":
		handler = serveContributorAction
	case post && r.Pattern == "/admin/enquiries/{id}/status":
		handler = serveEnquiryStatus
	case post && r.Pattern == "/admin/enquiries/{id}/confirm":
		handler = serveEnquiryConfirm
	default:
		return plain(http.StatusNotFound, "not found"), nil
	}
	if r.User == nil {
		return forbidden(), nil
	}
	return handler(r), nil
}

// maxBodyBytes caps a JSON request body.
const maxBodyBytes = 16 << 10

// decodeBody reads a JSON body of at most 16 KiB into v and refuses unknown
// keys and trailing data. It returns an error message, empty when the body is
// fine.
func decodeBody(r sdk.HTTPRequest, v any) string {
	if r.BodyB64 != "" || len(r.Body) > maxBodyBytes {
		return "bad request"
	}
	dec := json.NewDecoder(strings.NewReader(r.Body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return "bad request"
	}
	if _, err := dec.Token(); err != io.EOF {
		return "bad request"
	}
	return ""
}

// staff reports whether u may work the inbox: the owner or an editor.
func staff(u *sdk.HTTPUser) bool { return u != nil && (u.Role == "owner" || u.Role == "editor") }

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
