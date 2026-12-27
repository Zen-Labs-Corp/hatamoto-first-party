package main

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("GET /admin/customers", serveCustomers)
	adminRoute("POST /admin/customers", serveCustomerAdd)
	adminRoute("GET /admin/customers/{id}", serveCustomer)
}

// lastVisitExpr is the start of the customer's latest attended class (alias c
// = cb_customers); null when there is none.
const lastVisitExpr = `(SELECT max(b.starts_at) FROM cb_bookings b WHERE b.customer_id = c.id AND b.status = 'attended')`

// membershipExpr is the customer's active or past-due membership as {product,
// status}, null when there is none (alias c = cb_customers).
const membershipExpr = `(SELECT jsonb_build_object('product', p.name, 'status', m.status) FROM cb_memberships m JOIN cb_products p ON p.id = m.product_id
   WHERE m.customer_id = c.id AND m.status IN ('active', 'past_due') ORDER BY m.id DESC LIMIT 1)`

const customersPage = 50

// customersSQL is one page of the customer list, by name then id. $1 search
// pattern (” = everyone; ILIKE with \ as the escape), $2 the id of the last
// row of the page before (0 = the first page), $3 the limit. Anonymised
// customers are never listed.
const customersSQL = `SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY lower(x.name), x.id), '[]'::jsonb) FROM (
 SELECT c.id, c.name, c.email, c.phone, ` + lastVisitExpr + ` AS last_visit, ` + creditsLeftExpr + ` AS credits, ` + membershipExpr + ` AS membership
 FROM cb_customers c
 WHERE c.anonymised_at IS NULL
   AND ($1::text = '' OR c.name ILIKE $1::text ESCAPE '\' OR c.email ILIKE $1::text ESCAPE '\')
   AND ($2::bigint = 0 OR (lower(c.name), c.id) > (SELECT lower(a.name), a.id FROM cb_customers a WHERE a.id = $2::bigint))
 ORDER BY lower(c.name), c.id LIMIT $3::int) x`

// likePattern is the search text as a contains-pattern: trimmed, at most 80
// characters, with \, % and _ taken literally. Empty stays empty.
func likePattern(q string) string {
	q = strings.TrimSpace(q)
	if utf8.RuneCountInString(q) > 80 {
		q = string([]rune(q)[:80])
	}
	if q == "" {
		return ""
	}
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
}

// customerRow is one line of the customer list.
type customerRow struct {
	ID         int64          `json:"id"`
	Name       string         `json:"name"`
	Email      string         `json:"email"`
	Phone      *string        `json:"phone"`
	LastVisit  *string        `json:"last_visit"`
	Credits    int64          `json:"credits"`
	Membership map[string]any `json:"membership"`
}

// serveCustomers is GET /admin/customers?q=&after=: 50 customers a page.
// "more" says there is another page; "after" for it is the id of the last row.
func serveCustomers(r sdk.HTTPRequest) sdk.HTTPResponse {
	var after int64
	if q := r.Query["after"]; len(q) > 0 && q[0] != "" {
		n, err := strconv.ParseInt(q[0], 10, 64)
		if err != nil || n < 1 || n > maxID {
			return badRequest()
		}
		after = n
	}
	search := ""
	if q := r.Query["q"]; len(q) > 0 {
		search = likePattern(q[0])
	}
	s, err := loadSettings()
	if err != nil {
		logStep("customers settings", err)
		return unavailable()
	}
	var rows []customerRow
	if err := dbJSON(customersSQL, &rows, search, after, customersPage+1); err != nil {
		logStep("customers", err)
		return unavailable()
	}
	more := len(rows) > customersPage
	if more {
		rows = rows[:customersPage]
	}
	if rows == nil {
		rows = []customerRow{}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "customers": rows, "more": more, "label_customer": s.LabelCustomer, "timezone": s.Loc.String()})
}

// addCustomerSQL adds a customer the desk knows by name and address. An
// address that already has a row keeps it: only an empty name or phone is
// filled in, and nothing is written to the audit log. No mail is sent; the
// customer signs in when they book online. $1 email, $2 name, $3 phone (” =
// none), $4 email key, $5 actor role, $6 actor id.
const addCustomerSQL = `WITH c AS (INSERT INTO cb_customers (email, name, phone, email_key) VALUES ($1::text, $2::text, NULLIF($3::text, ''), $4::text)
   ON CONFLICT ON CONSTRAINT cb_customers_email_key DO UPDATE SET name = CASE WHEN cb_customers.name = '' THEN EXCLUDED.name ELSE cb_customers.name END,
     phone = COALESCE(cb_customers.phone, EXCLUDED.phone), email_key = COALESCE(cb_customers.email_key, EXCLUDED.email_key)
   RETURNING id, (xmax <> 0) AS existing),
 au AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id) SELECT $5::text, $6::text, 'customer_add', 'customer', id FROM c WHERE NOT existing RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM c), 'existing', (SELECT existing FROM c))`

// serveCustomerAdd is POST /admin/customers {name, email, phone}.
func serveCustomerAdd(r sdk.HTTPRequest) sdk.HTTPResponse {
	var body struct {
		Name  string `json:"name"`
		Email string `json:"email"`
		Phone string `json:"phone"`
	}
	if !decodeBody(r, &body) {
		return badRequest()
	}
	name, phone := strings.TrimSpace(body.Name), strings.TrimSpace(body.Phone)
	email, emailOK := normEmail(body.Email)
	switch {
	case name == "" || !textOK(name, 120, false):
		return failReply(http.StatusBadRequest, "Enter a name of up to 120 characters.")
	case !emailOK:
		return failReply(http.StatusBadRequest, "Enter a valid email address.")
	case !textOK(phone, 40, false):
		return failReply(http.StatusBadRequest, "The phone number is at most 40 characters.")
	}
	key, err := signingKey()
	if err != nil {
		logStep("customer add key", err)
		return unavailable()
	}
	role, user := actor(r)
	var out struct {
		ID       int64 `json:"id"`
		Existing bool  `json:"existing"`
	}
	if err := dbJSON(addCustomerSQL, &out, email, name, phone, emailKey(key, email), role, user); err != nil {
		logStep("customer add", err)
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": out.ID, "existing": out.Existing})
}

// customerSQL is one customer with what the desk needs to serve them: credit
// lots, membership, the last 20 bookings and purchases, and the products it
// may sell at the desk. $1 customer. It is null for an unknown or anonymised
// customer.
const customerSQL = `SELECT (SELECT jsonb_build_object(
 'customer', jsonb_build_object('id', c.id, 'name', c.name, 'email', c.email, 'phone', c.phone, 'created_at', c.created_at,
    'last_visit', ` + lastVisitExpr + `, 'credits', ` + creditsLeftExpr + `),
 'membership', ` + membershipExpr + `,
 'lots', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.expires_at NULLS LAST, x.purchase_id) FROM (
    SELECT k.purchase_id, COALESCE(max(pr.name), '') AS product, sum(k.delta) AS "left", COALESCE(sum(k.delta) FILTER (WHERE k.delta > 0), 0) AS credits,
      min(k.expires_at) FILTER (WHERE k.delta > 0) AS expires_at
    FROM cb_credits k LEFT JOIN cb_purchases pu ON pu.id = k.purchase_id LEFT JOIN cb_products pr ON pr.id = pu.product_id
    WHERE k.customer_id = c.id AND k.kind = 'session' GROUP BY k.purchase_id
    HAVING sum(k.delta) > 0 AND (min(k.expires_at) FILTER (WHERE k.delta > 0) IS NULL OR min(k.expires_at) FILTER (WHERE k.delta > 0) > now())
    ORDER BY 5 NULLS LAST, 1 NULLS LAST LIMIT 50) x), '[]'::jsonb),
 'bookings', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.starts_at DESC) FROM (SELECT b.id, COALESCE(s.class_name, r.name) AS class_name, b.starts_at, b.status, b.source
    FROM cb_bookings b LEFT JOIN cb_sessions s ON s.id = b.session_id LEFT JOIN cb_rooms r ON r.id = b.room_id WHERE b.customer_id = c.id ORDER BY b.starts_at DESC, b.id DESC LIMIT 20) x), '[]'::jsonb),
 'purchases', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.created_at DESC, x.id DESC) FROM (SELECT u.id, COALESCE(p.name, 'Room booking') AS product, u.amount_cents, u.currency, u.method, u.status, u.paid_at, u.created_at
    FROM cb_purchases u LEFT JOIN cb_products p ON p.id = u.product_id WHERE u.customer_id = c.id ORDER BY u.created_at DESC, u.id DESC LIMIT 20) x), '[]'::jsonb),
 'sellable', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.kind, x.price_cents, x.id) FROM (SELECT p.id, p.name, p.kind, p.price_cents, p.currency, p.credits
    FROM cb_products p WHERE p.active AND p.kind IN ('pack', 'intro') AND p.applies_to NOT LIKE 'room:%' ORDER BY p.kind, p.price_cents, p.id LIMIT 50) x), '[]'::jsonb))
 FROM cb_customers c WHERE c.id = $1::bigint AND c.anonymised_at IS NULL)`

// serveCustomer is GET /admin/customers/{id}.
func serveCustomer(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return badRequest()
	}
	var doc map[string]any
	if err := dbJSON(customerSQL, &doc, id); err != nil {
		logStep("customer", err)
		return unavailable()
	}
	if doc == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	s, err := loadSettings()
	if err != nil {
		logStep("customer settings", err) // the page then shows UTC days
	}
	doc["ok"], doc["timezone"] = true, s.Loc.String()
	return jsonReply(http.StatusOK, doc)
}
