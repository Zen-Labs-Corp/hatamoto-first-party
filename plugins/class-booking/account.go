package main

import (
	"net/http"
	"net/url"

	"hatamoto.dev/sdk"
)

func init() {
	publicRoute("GET /account/data", serveAccountData)
	publicRoute("POST /account/delete", serveAccountDelete)
}

// dataSQL is everything the plugin holds about one customer, as one document,
// every list capped. $1 customer.
const dataSQL = `SELECT jsonb_build_object(
 'customer', (SELECT jsonb_build_object('email', email, 'name', name, 'phone', phone, 'created_at', created_at, 'signed_in_at', signed_in_at)
   FROM cb_customers WHERE id = $1::bigint),
 'bookings', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.starts_at DESC) FROM (SELECT s.class_name, b.starts_at, b.status, b.source, b.first_class
   FROM cb_bookings b JOIN cb_sessions s ON s.id = b.session_id WHERE b.customer_id = $1::bigint ORDER BY b.starts_at DESC LIMIT 1000) x), '[]'::jsonb),
 'credits', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.created_at DESC) FROM (SELECT delta, reason, expires_at, created_at
   FROM cb_credits WHERE customer_id = $1::bigint ORDER BY created_at DESC, id DESC LIMIT 1000) x), '[]'::jsonb),
 'purchases', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.created_at DESC) FROM (SELECT p.name AS product, u.amount_cents, u.currency, u.method, u.status, u.paid_at, u.created_at
   FROM cb_purchases u JOIN cb_products p ON p.id = u.product_id WHERE u.customer_id = $1::bigint ORDER BY u.created_at DESC, u.id DESC LIMIT 1000) x), '[]'::jsonb),
 'memberships', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.created_at DESC) FROM (SELECT p.name AS product, m.status, m.current_period_end, m.created_at
   FROM cb_memberships m JOIN cb_products p ON p.id = m.product_id WHERE m.customer_id = $1::bigint ORDER BY m.created_at DESC, m.id DESC LIMIT 1000) x), '[]'::jsonb),
 'terms_acceptances', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.version) FROM (SELECT version, accepted_at
   FROM cb_terms_acceptances WHERE customer_id = $1::bigint ORDER BY version LIMIT 1000) x), '[]'::jsonb),
 'waitlist', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.starts_at) FROM (SELECT s.class_name, s.starts_at, w.created_at
   FROM cb_waitlist w JOIN cb_sessions s ON s.id = w.session_id WHERE w.customer_id = $1::bigint ORDER BY s.starts_at LIMIT 1000) x), '[]'::jsonb))`

// deleteSQL anonymises a customer: name, address, phone and payment id go, future bookings
// are cancelled, the waitlist, sessions and sign-in links are dropped. Credits,
// purchases, memberships, terms acceptances and past bookings stay (the
// finance and legal record) and keep pointing at the anonymised row. The
// email key stays only when the customer used the intro offer, so it cannot be
// bought again with the same address. $1 and $2 customer. The Stripe subscriptions are cancelled first (endAccountMemberships).
const deleteSQL = `WITH c AS (UPDATE cb_customers SET email = 'deleted-' || id || '@invalid', name = '', phone = NULL, stripe_customer_id = NULL, anonymised_at = now(),
   email_key = CASE WHEN ` + introUsedSQL + ` THEN email_key END
   WHERE id = $1::bigint AND anonymised_at IS NULL RETURNING id),
 b AS (UPDATE cb_bookings SET status = 'cancelled', cancelled_at = now(), updated_at = now()
   WHERE customer_id IN (SELECT id FROM c) AND status IN ('held', 'booked') AND starts_at > now() RETURNING id),
 w AS (DELETE FROM cb_waitlist WHERE customer_id IN (SELECT id FROM c) RETURNING id),
 a AS (DELETE FROM cb_auth_sessions WHERE customer_id IN (SELECT id FROM c) RETURNING id),
 t AS (DELETE FROM cb_signin_tokens WHERE customer_id IN (SELECT id FROM c) RETURNING id)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM c), 'cancelled', (SELECT count(*) FROM b))`

// serveAccountData answers GET /account/data: the signed-in customer's data as
// a JSON download.
func serveAccountData(r sdk.HTTPRequest) sdk.HTTPResponse {
	sess, cookies, err := currentSession(r.Cookies[sessionCookieName])
	if err != nil {
		logStep("data session", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if sess == nil {
		return see303("/signin", url.Values{"next": {"/account"}})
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
	if err := dbJSON(deleteSQL, &struct{}{}, sess.CustomerID, sess.CustomerID); err != nil {
		logStep("delete account", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	return see303("/", nil, clearSessionCookie())
}
