package main

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// deskRoutes is the one table of the front desk routes (CONTRACT.md section 8).
// body is a well-formed request body for the POST rows. Later desk routes
// append their rows.
type deskRoute struct {
	method, pattern string
	ownerOnly       bool
	body            string
}

var deskRoutes = []deskRoute{
	{"GET", "/admin/today", false, ""},
	{"GET", "/admin/sessions/{id}/roster", false, ""},
	{"POST", "/admin/bookings/{id}/checkin", false, "{}"},
	{"POST", "/admin/bookings/{id}/noshow", false, "{}"},
	{"POST", "/admin/sessions/{id}/walkin", false, `{"customer_id":1}`},
	{"POST", "/admin/bookings/{id}/paid", false, `{"method":"cash"}`},
	{"POST", "/admin/bookings/{id}/cancel", false, `{"waive":false}`},
	{"GET", "/admin/customers", false, ""},
	{"POST", "/admin/customers", false, `{"name":"Lea Example","email":"lea@example.test"}`},
	{"GET", "/admin/customers/{id}", false, ""},
	{"POST", "/admin/customers/{id}/purchases", false, `{"product_id":1,"method":"cash","desk_key":"abcdefgh-12345678"}`},
	{"POST", "/admin/customers/{id}/delete", true, `{"confirm":"delete"}`},
	{"GET", "/admin/exports/customers.csv", true, ""},
}

// deskRequest is a request of user u for the row.
func deskRequest(d deskRoute, u *sdk.HTTPUser) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: d.method, Path: d.pattern, Pattern: d.pattern, User: u, Body: d.body,
		PathValues: map[string]string{"id": "1"}}
}

// TestDeskRoutesGuard (ISC-1): no user or a viewer gets 403 from every desk
// route, and an editor gets 403 from the owner-only ones.
func TestDeskRoutesGuard(t *testing.T) {
	newFakeHost(t)
	for _, d := range deskRoutes {
		for name, u := range map[string]*sdk.HTTPUser{"nobody": nil, "viewer": asViewer} {
			if code, _ := adminRequest(t, deskRequest(d, u)); code != http.StatusForbidden {
				t.Errorf("%s %s as %s: %d, want 403", d.method, d.pattern, name, code)
			}
		}
		if d.ownerOnly {
			if code, _ := adminRequest(t, deskRequest(d, asEditor)); code != http.StatusForbidden {
				t.Errorf("%s %s as editor: %d, want 403", d.method, d.pattern, code)
			}
		}
	}
}

// TestDeskLogsNoPersonalData (ISC-A-1): when the database fails with text that
// holds a name and an address, no desk route logs either.
func TestDeskLogsNoPersonalData(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "Lea Example lea@example.test"}
	}
	for _, d := range deskRoutes {
		adminRequest(t, deskRequest(d, asOwner))
	}
	for _, l := range h.logs {
		if strings.Contains(l, "@") || strings.Contains(l, "Lea") {
			t.Errorf("log %q holds personal data", l)
		}
	}
}

// TestDeskNeverInsertsBookings (ISC-4): bookings are created by bookSQL alone;
// no desk file holds its own INSERT.
func TestDeskNeverInsertsBookings(t *testing.T) {
	var files []string
	for _, pattern := range []string{"walkin.go", "desk*.go", "today_admin.go", "roster_admin.go", "customers_admin.go", "customer_delete.go", "csv.go", "anonymise.go", "retention.go"} {
		m, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		if strings.Contains(strings.ToLower(readFile(t, f)), "insert into cb_bookings") {
			t.Errorf("%s inserts into cb_bookings: use bookSeat", f)
		}
	}
}
