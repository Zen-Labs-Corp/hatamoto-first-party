package main

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// Customers are read from the orders: there is no customers table, so there is
// no second copy of an address to keep in step with retention and erase.

const (
	maxEmailChars = 254
	maxCustPage   = 10000 // pages of 50: a bound for the offset
	// maxExportOrders is the most orders one export holds. The answer carries
	// the orders and the CSV, so the cap keeps it under the 1 MiB call limit.
	maxExportOrders = csvBatch
	maxExportBytes  = 300 << 10
	eraseBatches    = 5
)

// sqlCustomers is one page of customers: orders that are numbered and not
// anonymised, grouped by lower-cased address. $1 is a lower-case address
// prefix with LIKE characters escaped (NULL = all), $2 the offset. The rows
// carry no phone, address or order content.
const sqlCustomers = `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY t.last_order DESC, t.email), '[]'::jsonb)
FROM (SELECT lower(o.email) AS email, count(*)::int AS orders,
    COALESCE(sum(COALESCE(o.paid_amount, 0) - o.refunded_amount), 0)::bigint AS spent,
    (array_agg(o.currency ORDER BY o.created_at DESC))[1] AS currency,
    max(o.created_at) AS last_order
  FROM orders o
  WHERE o.anonymised_at IS NULL AND o.number IS NOT NULL AND COALESCE(o.email, '') <> ''
    AND ($1::text IS NULL OR lower(o.email) LIKE $1::text || '%' ESCAPE '\')
  GROUP BY lower(o.email) ORDER BY max(o.created_at) DESC, lower(o.email) LIMIT 51 OFFSET $2::bigint) t`

// sqlCustomerOrdersCSV is a batch of one person's orders after the id in $1, for
// the address $2 (any case). It holds the unpaid checkouts too: their address
// is in checkout_email, and they have no number.
const sqlCustomerOrdersCSV = csvSelectSQL + ` AND o.anonymised_at IS NULL AND (lower(o.email) = lower($2::text) OR lower(o.checkout_email) = lower($2::text))` + csvTailSQL

// sqlCustomerNotes is the staff notes of the numbered orders of the address $1
// (any case), oldest first. Notes may name the buyer, so a data export holds
// them like erase clears them. The staff member who wrote one is left out.
const sqlCustomerNotes = `SELECT COALESCE(jsonb_agg(jsonb_build_object('number', o.number, 'at', e.at, 'text', e.text) ORDER BY e.at, e.text), '[]'::jsonb)
  FROM order_events e JOIN orders o ON o.id = e.order_id
  WHERE e.kind = 'note' AND o.number IS NOT NULL AND o.anonymised_at IS NULL AND lower(o.email) = lower($1::text)`

// exportNote is one staff note of the export.
type exportNote struct {
	Number int64     `json:"number"`
	At     time.Time `json:"at"`
	Text   string    `json:"text"`
}

// customerRow is one customer of the list. Flags are the consents the shop
// holds for the person: cart records none in 0.2, so it is always empty.
type customerRow struct {
	Email     string    `json:"email"`
	Orders    int       `json:"orders"`
	Spent     int64     `json:"spent"`
	Currency  string    `json:"currency"`
	LastOrder time.Time `json:"last_order"`
	Flags     []string  `json:"flags"`
}

// serveCustomers answers GET /admin/customers?q=&page=.
func serveCustomers(r sdk.HTTPRequest) sdk.HTTPResponse {
	var page int64
	if p := firstQuery(r, "page"); p != "" {
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil || n < 0 || n > maxCustPage {
			return failReply(400, "bad request")
		}
		page = n
	}
	var prefix any
	if q := strings.TrimSpace(firstQuery(r, "q")); q != "" {
		if utf8.RuneCountInString(q) > maxSearchChars {
			return failReply(400, "bad request")
		}
		prefix = likeEscaper.Replace(strings.ToLower(q))
	}
	var rows []customerRow
	if err := dbJSON(sqlCustomers, &rows, prefix, page*pageSize); err != nil {
		return unavailable()
	}
	next := int64(0)
	if len(rows) > pageSize {
		rows, next = rows[:pageSize], page+1
	}
	for i := range rows {
		rows[i].Flags = nonNil(rows[i].Flags)
	}
	return jsonReply(200, map[string]any{"ok": true, "rows": nonNil(rows), "next": next})
}

// personEmail checks the address of the export and erase routes: it is
// a body field, never a query, so it stays out of access logs. It returns
// the trimmed address and whether it is usable.
func personEmail(raw string) (string, bool) {
	e := strings.TrimSpace(raw)
	bad := strings.IndexFunc(e, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) }) >= 0
	return e, e != "" && utf8.RuneCountInString(e) <= maxEmailChars && !bad
}

// exportOrder is a row of the export: the CSV row with the order reference.
type exportOrder struct {
	csvOrder
	Ref string `json:"ref"`
}

// serveCustomerExport answers POST /admin/customers/export {"email"} (owner):
// the orders of one person as JSON and as a CSV text for the copy box.
func serveCustomerExport(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var body struct {
		Email string `json:"email"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(400, msg)
	}
	email, ok := personEmail(body.Email)
	if !ok {
		return failReply(400, "Enter the customer's email address.")
	}
	var rows []csvOrder
	if err := dbJSON(sqlCustomerOrdersCSV, &rows, int64(0), email); err != nil {
		return unavailable()
	}
	if len(rows) == 0 {
		return failReply(404, "No orders for that address.")
	}
	if len(rows) >= maxExportOrders {
		var more []csvOrder
		if err := dbJSON(sqlCustomerOrdersCSV, &more, rows[len(rows)-1].ID, email); err != nil {
			return unavailable()
		}
		if len(more) > 0 {
			return csvTooLarge()
		}
	}
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	text, fits, err := ordersCSV(f.OrderPrefix, rows, maxExportBytes)
	switch {
	case err != nil:
		return unavailable()
	case !fits:
		return csvTooLarge()
	}
	var notes []exportNote
	if err := dbJSON(sqlCustomerNotes, &notes, email); err != nil {
		return unavailable()
	}
	orders := make([]exportOrder, len(rows))
	last := rows[0].Created
	for i, o := range rows {
		orders[i] = exportOrder{o, orderRef(f.OrderPrefix, o.Number)}
		if o.Created.After(last) {
			last = o.Created
		}
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "customer": map[string]any{"email": strings.ToLower(email), "orders": len(rows), "last_order": last},
		"orders": orders, "notes": exportNotes(f.OrderPrefix, notes), "csv": text,
	})
}

// exportNotes is the notes with the order reference instead of its number.
func exportNotes(prefix string, notes []exportNote) []map[string]any {
	out := make([]map[string]any, len(notes))
	for i, n := range notes {
		out[i] = map[string]any{"ref": orderRef(prefix, n.Number), "at": n.At, "text": n.Text}
	}
	return out
}

// serveCustomerErase answers POST /admin/customers/erase {"email","confirm"}
// (owner). confirm must repeat the address. Every order of that address is
// anonymised the way retention does it. Only the count is logged.
func serveCustomerErase(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var body struct {
		Email   string `json:"email"`
		Confirm string `json:"confirm"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(400, msg)
	}
	email, ok := personEmail(body.Email)
	if !ok {
		return failReply(400, "Enter the customer's email address.")
	}
	if !strings.EqualFold(strings.TrimSpace(body.Confirm), email) {
		return failReply(400, "Type the address again to confirm.")
	}
	// Before the orders: anonymising clears the subject the mapping is found by.
	if err := dbExec(sqlEraseStripeCustomers, email); err != nil {
		return unavailable()
	}
	at := stamp(now())
	total := 0
	for range eraseBatches {
		var res struct {
			Count int `json:"count"`
		}
		if err := dbJSON(sqlEraseOrders, &res, email, at); err != nil {
			return unavailable()
		}
		total += res.Count
		if res.Count < retainBatch {
			break
		}
	}
	var cards struct {
		Count int `json:"count"`
	}
	if err := dbJSON(sqlEraseCards, &cards, email); err != nil {
		return unavailable()
	}
	if err := dbExec(sqlEraseRecovery, email); err != nil {
		return unavailable()
	}
	logLine("cart: erased " + strconv.Itoa(total) + " orders of one customer")
	return jsonReply(200, map[string]any{"ok": true, "count": total})
}
