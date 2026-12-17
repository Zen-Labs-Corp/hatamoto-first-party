package main

import (
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

// servePlacements answers the placement routes; ok is false for any other
// route. Admin routes are owner only (manifest roles and isOwner here): they
// move money, so editors get no access.
func servePlacements(r sdk.HTTPRequest) (resp sdk.HTTPResponse, ok bool) {
	switch {
	case r.Method == http.MethodPost && r.Pattern == "/checkout":
		return serveSessionPost(r, checkoutAction), true
	case r.Method == http.MethodPost && r.Pattern == "/stripe/webhook":
		return serveStripeWebhook(r), true
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.Pattern == "/checkout/return":
		return serveCheckoutReturnAny(r), true
	}
	if !strings.HasPrefix(r.Pattern, "/admin/plans") && !strings.HasPrefix(r.Pattern, "/admin/placements") {
		return sdk.HTTPResponse{}, false
	}
	if !isOwner(r.User) {
		return forbidden(), true
	}
	get := r.Method == http.MethodGet || r.Method == http.MethodHead
	post := r.Method == http.MethodPost
	switch {
	case get && r.Pattern == "/admin/plans" && isLedgerAdmin(r):
		return serveLedgerPlans(r), true
	case post && r.Pattern == "/admin/plans" && isLedgerAdmin(r):
		return serveLedgerPlanSave(r), true
	case get && r.Pattern == "/admin/placements" && isLedgerAdmin(r):
		return serveLedgerSales(r), true
	case get && r.Pattern == "/admin/placements.csv" && isLedgerAdmin(r):
		return serveLedgerCSV(r), true
	case get && r.Pattern == "/admin/plans":
		return servePlansAdmin(r), true
	case post && r.Pattern == "/admin/plans":
		return servePlanSave(r), true
	case get && r.Pattern == "/admin/placements":
		return servePlacementsAdmin(r), true
	case get && r.Pattern == "/admin/placements.csv":
		return servePlacementsCSV(r), true
	case post && r.Pattern == "/admin/placements":
		return servePlacementComp(r), true
	case post && r.Pattern == "/admin/placements/{id}/{action}":
		return servePlacementAction(r), true
	}
	return plain(http.StatusNotFound, "not found"), true
}
