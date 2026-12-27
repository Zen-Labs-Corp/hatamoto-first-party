package main

import (
	"net/http"
	"net/url"

	"hatamoto.dev/sdk"
)

func init() {
	publicRoute("GET /account/data", serveAccountData)
	publicRoute("POST /account/delete", serveAccountDelete)
	publicRoute("POST /account/attendees/delete", serveSavedAttendeeDelete)
}

// dataSQL is everything the plugin holds about one customer, as one document,
// every list capped. $1 customer.
const dataSQL = `SELECT jsonb_build_object(
 'customer', (SELECT jsonb_build_object('email', email, 'name', name, 'phone', phone, 'created_at', created_at, 'signed_in_at', signed_in_at)
   FROM cb_customers WHERE id = $1::bigint),
 'bookings', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.starts_at DESC) FROM (SELECT COALESCE(s.class_name, r.name) AS class_name, b.starts_at, b.ends_at, b.status, b.source, b.first_class, b.attendee_count,
     COALESCE((SELECT jsonb_agg(jsonb_build_object('first_name', a.first_name, 'dob', a.dob) ORDER BY a.position) FROM cb_attendees a WHERE a.booking_id = b.id), '[]'::jsonb) AS attendees
   FROM cb_bookings b LEFT JOIN cb_sessions s ON s.id = b.session_id LEFT JOIN cb_rooms r ON r.id = b.room_id WHERE b.customer_id = $1::bigint ORDER BY b.starts_at DESC LIMIT 1000) x), '[]'::jsonb),
 'credits', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.created_at DESC) FROM (SELECT kind, delta, reason, expires_at, created_at
   FROM cb_credits WHERE customer_id = $1::bigint ORDER BY created_at DESC, id DESC LIMIT 1000) x), '[]'::jsonb),
 'purchases', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.created_at DESC) FROM (SELECT COALESCE(p.name, 'Room booking') AS product, u.amount_cents, u.currency, u.method, u.status, u.paid_at, u.created_at
   FROM cb_purchases u LEFT JOIN cb_products p ON p.id = u.product_id WHERE u.customer_id = $1::bigint ORDER BY u.created_at DESC, u.id DESC LIMIT 1000) x), '[]'::jsonb),
 'memberships', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.created_at DESC) FROM (SELECT p.name AS product, m.status, m.current_period_end, m.created_at
   FROM cb_memberships m JOIN cb_products p ON p.id = m.product_id WHERE m.customer_id = $1::bigint ORDER BY m.created_at DESC, m.id DESC LIMIT 1000) x), '[]'::jsonb),
 'terms_acceptances', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.version) FROM (SELECT version, accepted_at
   FROM cb_terms_acceptances WHERE customer_id = $1::bigint ORDER BY version LIMIT 1000) x), '[]'::jsonb),
 'waitlist', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.starts_at) FROM (SELECT s.class_name, s.starts_at, w.created_at, w.attendee_count, w.attendees
   FROM cb_waitlist w JOIN cb_sessions s ON s.id = w.session_id WHERE w.customer_id = $1::bigint ORDER BY s.starts_at LIMIT 1000) x), '[]'::jsonb),
 'saved_attendees', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.created_at, x.first_name) FROM (SELECT first_name, dob, created_at
   FROM cb_saved_attendees WHERE customer_id = $1::bigint ORDER BY created_at, id LIMIT 1000) x), '[]'::jsonb))`

// serveAccountData answers GET /account/data: the signed-in customer's data as
// a JSON download.
func serveAccountData(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, refuse := publicSettings("data")
	if refuse != nil {
		return *refuse
	}
	sess, cookies, err := currentCustomer(r.Cookies[sessionCookieName], lazyVisitor(), s)
	if err != nil {
		logStep("data session", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if sess == nil {
		return signinRedirect(s, "/account")
	}
	var doc map[string]any
	if err := dbJSON(dataSQL, &doc, sess.CustomerID); err != nil {
		logStep("data", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	res := jsonReply(http.StatusOK, doc)
	res.Headers["Content-Disposition"] = `attachment; filename="my-data.json"`
	res.Headers["Cache-Control"] = "private, no-store"
	res.SetCookies = cookies
	return res
}

// deleteSavedAttendeeSQL forgets one saved attendee of a customer; another
// customer's id deletes nothing. Past bookings keep their attendee rows (the
// booking history). $1 saved attendee id, $2 customer.
const deleteSavedAttendeeSQL = `DELETE FROM cb_saved_attendees WHERE id = $1::bigint AND customer_id = $2::bigint`

// serveSavedAttendeeDelete answers POST /account/attendees/delete {id}: the
// signed-in customer forgets one saved attendee, then sees the account again.
func serveSavedAttendeeDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	v, sess, cookies, refuse := customerForm(r, "/account")
	if refuse != nil {
		return *refuse
	}
	if id, ok := parseSessionID(v.Get("id")); ok {
		if err := dbExec(deleteSavedAttendeeSQL, id, sess.CustomerID); err != nil {
			logStep("delete saved attendee", err)
			return plain(http.StatusServiceUnavailable, "try again later")
		}
	}
	return see303("/account", nil, cookies...)
}

// serveAccountDelete answers POST /account/delete: anonymise the signed-in
// customer and end the session. Seats it frees are promoted by the tick cron
// within a minute.
func serveAccountDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	v, sess, cookies, refuse := customerForm(r, "/account")
	if refuse != nil {
		return *refuse
	}
	if v.Get("confirm") != "delete" {
		return see303("/account", nil, cookies...)
	}
	endAccountMemberships(sess.CustomerID)
	if _, err := anonymiseCustomer(sess.CustomerID, "", ""); err != nil {
		logStep("delete account", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	return see303("/signin", url.Values{"step": {"deleted"}}, clearSessionCookie())
}
