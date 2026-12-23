package main

import (
	"net/http"
	"strconv"

	"hatamoto.dev/sdk"
)

const customersPage = 50

// customersSQL lists customers newest first. The join hides a customer with
// no request (an orphan of two concurrent first deliveries never shows).
const customersSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object(
  'id', x.id, 'name', x.name, 'email', x.email, 'phone', x.phone, 'postcode', x.postcode,
  'requests', x.requests, 'last', x.last) ORDER BY x.id DESC), '[]'::jsonb)
FROM (SELECT c.id, c.name, c.email, c.phone, c.postcode, count(r.id) AS requests, max(r.created_at) AS last
  FROM customers c JOIN requests r ON r.customer_id = c.id
  WHERE ($1::bigint = 0 OR c.id < $1::bigint)
  GROUP BY c.id ORDER BY c.id DESC LIMIT 51) x`

type customerRow struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
	Postcode string `json:"postcode"`
	Requests int64  `json:"requests"`
	Last     string `json:"last"`
	// Address, Accepted and OptedOut are filled for the CSV export only.
	Address  string `json:"address,omitempty"`
	Accepted int64  `json:"accepted,omitempty"`
	OptedOut bool   `json:"opted_out,omitempty"`
}

// serveCustomers is GET /admin/customers?after= for owner and editor.
func serveCustomers(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	var after int64
	if v := queryValue(r, "after"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return failReply(http.StatusBadRequest, "bad page")
		}
		after = n
	}
	var items []customerRow
	if err := dbJSON(customersSQL, &items, after); err != nil {
		return unavailable()
	}
	if items == nil {
		items = []customerRow{}
	}
	var next *int64
	if len(items) > customersPage {
		items = items[:customersPage]
		next = &items[customersPage-1].ID
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "items": items, "next": next, "can_export": ownerOnly(r.User),
	})
}
