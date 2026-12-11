package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// maxBodyBytes is the largest JSON body an admin route reads.
const maxBodyBytes = 16 << 10

// serveAdmin answers the admin routes of the contract. It returns false for
// any other pattern; later routes add one case each. The manifest limits each
// route to its roles; every handler refuses a request without a user, and
// owner-only handlers check the role again.
func serveAdmin(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	get := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case get && r.Pattern == "/admin/status":
		return serveStatus(r.User), true
	case get && r.Pattern == "/admin/staff":
		return serveStaffList(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/staff":
		return serveStaffWrite(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/hours":
		return serveHoursWrite(r), true
	case get && r.Pattern == "/admin/resources":
		return serveResourceList(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/resources":
		return serveResourceWrite(r), true
	case get && r.Pattern == "/admin/services":
		return serveServiceList(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/services":
		return serveServiceWrite(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings":
		return servePhoneBook(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/blocks":
		return serveBlockSave(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/blocks/{id}/delete":
		return serveBlockDelete(r), true
	case get && r.Pattern == "/admin/time-off":
		return serveTimeOffList(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/time-off":
		return serveTimeOffWrite(r), true
	case get && r.Pattern == "/admin/day":
		return serveDay(r), true
	case get && r.Pattern == "/admin/bookings/{id}":
		return serveBookingGet(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings/{id}/refund":
		return serveRefund(r), true
	case get && r.Pattern == "/admin/desk":
		return serveDesk(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings/{id}/arrived":
		return serveArrived(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings/{id}/done":
		return serveDone(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings/{id}/paid":
		return servePaid(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings/{id}/no-show":
		return serveNoShow(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings/{id}/move":
		return serveDeskMove(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/bookings/{id}/cancel":
		return serveDeskCancel(r), true
	case get && r.Pattern == "/admin/clients":
		return serveClients(r), true
	case get && r.Pattern == "/admin/clients/{id}":
		return serveClient(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/clients/{id}/notes":
		return serveNoteAdd(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/clients/{id}/tests":
		return serveTestAdd(r), true
	case get && r.Pattern == "/admin/exports/clients.csv":
		return serveClientsCSV(r), true
	case get && r.Pattern == "/admin/exports/bookings.csv":
		return serveBookingsCSV(r), true
	case get && r.Pattern == "/admin/me":
		return serveMe(r.User), true
	case get && r.Pattern == "/admin/vouchers":
		return serveVoucherList(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/vouchers":
		return serveVoucherSell(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/vouchers/{id}/redeem":
		return serveVoucherRedeem(r), true
	case get && r.Pattern == "/admin/exports/vouchers.csv":
		return serveVouchersCSV(r), true
	}
	return sdk.HTTPResponse{}, false
}

// ownerOnly reports whether u is the owner. Routes without a roles key in the
// manifest are owner-only; the handler checks it as well.
func ownerOnly(u *sdk.HTTPUser) bool { return u != nil && u.Role == "owner" }

// pathID reads {id}; ok is false for anything that is not a positive number.
func pathID(r sdk.HTTPRequest) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValues["id"], 10, 64)
	return id, err == nil && id > 0
}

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
