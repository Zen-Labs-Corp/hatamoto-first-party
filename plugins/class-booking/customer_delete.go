package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("POST /admin/customers/{id}/delete", serveCustomerDelete) }

// customerStateSQL says whether a customer is anonymised already: null when
// there is no such customer.
const customerStateSQL = `SELECT to_jsonb((SELECT anonymised_at IS NOT NULL FROM cb_customers WHERE id = $1::bigint))`

// serveCustomerDelete is POST /admin/customers/{id}/delete {confirm: "delete"}
// (owner only): the customer is anonymised at once, with the statement the
// customer's own delete and the retention job use. Their Stripe subscriptions
// are ended first, so a deleted customer stops paying; what the delete flow
// could not finish, the hourly upkeep retries. Finance rows stay. The places it
// frees go to the waitlist within a minute.
func serveCustomerDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !owner(r) {
		return forbidden()
	}
	id, ok := pathID(r)
	var body struct {
		Confirm string `json:"confirm"`
	}
	if !ok || !decodeBody(r, &body) || body.Confirm != "delete" {
		return badRequest()
	}
	var gone *bool
	if err := dbJSON(customerStateSQL, &gone, id); err != nil {
		logStep("customer delete", err)
		return unavailable()
	}
	switch {
	case gone == nil:
		return failReply(http.StatusNotFound, "not found")
	case *gone:
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "already": true})
	}
	endAccountMemberships(id)
	role, user := actor(r)
	res, err := anonymiseCustomer(id, role, user)
	if err != nil {
		logStep("customer delete", err)
		return unavailable()
	}
	if res.Done == 0 { // another click got there first
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "already": true})
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "cancelled": res.Cancelled})
}
