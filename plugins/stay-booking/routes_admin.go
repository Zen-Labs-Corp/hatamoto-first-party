package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

// maxBodyBytes is the largest JSON body an admin route reads.
const maxBodyBytes = 16 << 10

// serveAdmin answers the admin routes of contract section 8 that the booking
// flow and the inventory do not own. It returns false for any other pattern;
// later routes add one case each. The manifest limits each route to its roles;
// every handler refuses a request without a user, and owner-only handlers
// check the role again.
func serveAdmin(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	get := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case get && r.Pattern == "/admin/me":
		return serveMe(r.User), true
	case get && r.Pattern == "/admin/today":
		return serveToday(r.User), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings/{id}/arrived":
		return markStay(r.User, r, "arrived"), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings/{id}/departed":
		return markStay(r.User, r, "departed"), true
	case get && r.Pattern == "/admin/calendar":
		return serveCalendar(r), true
	case get && r.Pattern == "/admin/bookings":
		return serveBookingList(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings":
		return servePhoneBook(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/blocks":
		return serveBlockCreate(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/blocks/{id}/delete":
		return serveBlockDelete(r), true
	case get && r.Pattern == "/admin/bookings/{id}":
		return serveBookingDetail(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings/{id}/notes":
		return serveBookingNote(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings/{id}/move":
		return serveBookingMove(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings/{id}/refund":
		return serveBookingRefund(r), true
	case get && r.Pattern == "/admin/exports/bookings.csv":
		return serveBookingsCSV(r), true
	case get && r.Pattern == "/admin/emails":
		return serveEmailsGet(r.User), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/emails":
		return serveEmailsPost(r), true
	case get && r.Pattern == "/admin/rates":
		return serveRatesGet(r.User), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/rates":
		return serveRatesPost(r), true
	case get && r.Pattern == "/admin/extras":
		return serveExtrasGet(r.User), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/extras":
		return serveExtrasPost(r), true
	case get && r.Pattern == "/admin/channels":
		return serveChannelsGet(r.User), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/channels":
		return serveChannelsPost(r), true
	case get && r.Pattern == "/admin/stayinfo/{room_type}":
		return serveStayInfoGet(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/stayinfo/{room_type}":
		return serveStayInfoPost(r), true
	}
	return sdk.HTTPResponse{}, false
}

// ownerOnly reports whether u is the owner. Routes without a roles key in the
// manifest are owner-only; the handler checks it as well.
func ownerOnly(u *sdk.HTTPUser) bool { return u != nil && u.Role == "owner" }

// decodeBody reads a JSON body of at most 16 KiB into v and refuses unknown
// keys and trailing data. It returns an error message, empty when the body is fine.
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
