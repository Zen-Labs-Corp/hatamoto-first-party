package main

import (
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// The order screens. Every list is one statement returning one jsonb cell, and
// no list row holds a token, a Stripe id or a cart id.

const (
	tabToPack      = "to_pack"
	tabToCollect   = "to_collect"
	tabShipped     = "shipped"
	tabAll         = "all"
	tabWithdrawals = "withdrawals"

	// queueLimitText caps a queue tab; the counts stay exact. pageSize is a page
	// of the All and Withdrawals tabs.
	queueLimitText = "200"
	pageSize       = 50
)

const (
	// adminRowSQL is the columns of a list row. A collection order shows its
	// pickup place where a delivery shows its rate.
	adminRowSQL = `SELECT o.id, COALESCE(o.number, 0) AS number, o.status, o.hold_state, o.method, COALESCE(o.name, '') AS name,
  COALESCE(o.email, '') AS email, CASE WHEN o.method = 'collection' THEN COALESCE(o.pickup->>'name', '') ELSE o.rate_name END AS rate_name,
  o.currency, COALESCE((SELECT sum(l.qty) FROM order_lines l WHERE l.order_id = o.id), 0)::int AS items,
  COALESCE(o.paid_amount, o.total) AS total, o.refunded_amount AS refunded, o.address_check, o.region, o.paid_at, o.shipped_at`

	adminCountsSQL = `jsonb_build_object(
  'to_pack', (SELECT count(*) FROM orders WHERE method = 'delivery' AND status IN ('paid', 'paid_short')),
  'to_collect', (SELECT count(*) FROM orders WHERE method = 'collection' AND status IN ('paid', 'paid_short', 'ready')),
  'withdrawals', (SELECT count(*) FROM withdrawals WHERE status = 'received'))`

	// A queue list takes no argument; the paged lists take $1 = the id or
	// request time to page before (0 = from the top).
	sqlTabToPack = `SELECT jsonb_build_object('counts', ` + adminCountsSQL + `, 'rows', COALESCE((SELECT jsonb_agg(to_jsonb(t) ORDER BY t.address_check DESC, t.paid_at, t.id)
  FROM (` + adminRowSQL + ` FROM orders o WHERE o.method = 'delivery' AND o.status IN ('paid', 'paid_short')
    ORDER BY o.address_check DESC, o.paid_at, o.id LIMIT ` + queueLimitText + `) t), '[]'::jsonb))`

	sqlTabToCollect = `SELECT jsonb_build_object('counts', ` + adminCountsSQL + `, 'rows', COALESCE((SELECT jsonb_agg(to_jsonb(t) ORDER BY t.address_check DESC, t.paid_at, t.id)
  FROM (` + adminRowSQL + ` FROM orders o WHERE o.method = 'collection' AND o.status IN ('paid', 'paid_short', 'ready')
    ORDER BY o.address_check DESC, o.paid_at, o.id LIMIT ` + queueLimitText + `) t), '[]'::jsonb))`

	sqlTabShipped = `SELECT jsonb_build_object('counts', ` + adminCountsSQL + `, 'rows', COALESCE((SELECT jsonb_agg(to_jsonb(t) ORDER BY t.shipped_at DESC, t.id DESC)
  FROM (` + adminRowSQL + ` FROM orders o WHERE o.status = 'shipped'
    ORDER BY o.shipped_at DESC, o.id DESC LIMIT ` + queueLimitText + `) t), '[]'::jsonb))`

	// All: orders with a number, plus the checkouts that hold stock.
	sqlTabAll = `SELECT jsonb_build_object('counts', ` + adminCountsSQL + `, 'rows', COALESCE((SELECT jsonb_agg(to_jsonb(t) ORDER BY t.id DESC)
  FROM (` + adminRowSQL + ` FROM orders o WHERE (o.number IS NOT NULL OR (o.status = 'pending' AND o.hold_state = 'held'))
    AND ($1::bigint = 0 OR o.id < $1::bigint) ORDER BY o.id DESC LIMIT 51) t), '[]'::jsonb))`

	// adminWithdrawnSQL is the withdrawn lines of withdrawals alias w: the stored
	// [{"pos","qty"}] (CONTRACT.md § 15) with the name of each order line added.
	adminWithdrawnSQL = `COALESCE((SELECT jsonb_agg(jsonb_build_object('pos', x.pos, 'qty', x.qty, 'name', COALESCE(l.name, ''),
      'variant_label', COALESCE(l.variant_label, '')) ORDER BY x.pos)
    FROM jsonb_to_recordset(w.lines) AS x(pos int, qty int) LEFT JOIN order_lines l ON l.order_id = w.order_id AND l.pos = x.pos), '[]'::jsonb)`

	// Withdrawals: $1 pages by withdrawal id.
	sqlTabWithdrawals = `SELECT jsonb_build_object('counts', ` + adminCountsSQL + `, 'rows', COALESCE((SELECT jsonb_agg(to_jsonb(t) ORDER BY t.wid DESC)
  FROM (` + adminRowSQL + `, w.id AS wid, jsonb_build_object('id', w.id, 'requested_at', w.requested_at, 'status', w.status,
      'lines', ` + adminWithdrawnSQL + `, 'reason', w.reason, 'handled_at', w.handled_at) AS withdrawal
    FROM withdrawals w JOIN orders o ON o.id = w.order_id WHERE ($1::bigint = 0 OR w.id < $1::bigint) ORDER BY w.id DESC LIMIT 51) t), '[]'::jsonb))`

	// sqlAdminOrder is an order, its lines and its withdrawals as one document.
	sqlAdminOrder = `SELECT COALESCE((SELECT to_jsonb(o) || jsonb_build_object(
  'lines', COALESCE((SELECT jsonb_agg(to_jsonb(l) ORDER BY l.pos) FROM order_lines l WHERE l.order_id = o.id), '[]'::jsonb),
  'withdrawals', COALESCE((SELECT jsonb_agg(to_jsonb(w) || jsonb_build_object('lines', ` + adminWithdrawnSQL + `) ORDER BY w.id) FROM withdrawals w WHERE w.order_id = o.id), '[]'::jsonb))
FROM orders o WHERE o.id = $1), 'null'::jsonb)`
)

// withdrawalRow is a withdrawal notice of a buyer.
type withdrawalRow struct {
	ID          int64          `json:"id"`
	RequestedAt time.Time      `json:"requested_at"`
	Status      string         `json:"status"`
	Lines       []withdrawnRow `json:"lines"`
	Reason      string         `json:"reason"`
	HandledAt   *time.Time     `json:"handled_at"`
}

// withdrawnRow is one withdrawn order line: Pos and Qty as stored, the name
// read from the order line.
type withdrawnRow struct {
	Pos          int    `json:"pos"`
	Qty          int    `json:"qty"`
	Name         string `json:"name"`
	VariantLabel string `json:"variant_label"`
}

// adminRow is one line of an order list. Ref is "" for a checkout still open.
type adminRow struct {
	ID           int64          `json:"id"`
	Number       int64          `json:"number"`
	Ref          string         `json:"ref"`
	Status       string         `json:"status"`
	HoldState    string         `json:"hold_state"`
	Method       string         `json:"method"`
	Name         string         `json:"name"`
	Email        string         `json:"email"`
	RateName     string         `json:"rate_name"`
	Currency     string         `json:"currency"`
	Items        int            `json:"items"`
	Total        int64          `json:"total"`
	Refunded     int64          `json:"refunded"`
	AddressCheck bool           `json:"address_check"`
	Region       string         `json:"region"`
	PaidAt       *time.Time     `json:"paid_at"`
	ShippedAt    *time.Time     `json:"shipped_at"`
	Withdrawal   *withdrawalRow `json:"withdrawal,omitempty"`
}

// adminLine is an order line with what the owner screens add.
type adminLine struct {
	orderLine
	Restocked    int  `json:"restocked"`
	NoWithdrawal bool `json:"no_withdrawal"`
}

// adminOrder is an order as the owner screens read it. The embedded orderView
// is the full row, never sent as it is: detail() picks the fields.
type adminOrder struct {
	orderView
	RefundedAmount int64           `json:"refunded_amount"`
	Note           string          `json:"note"`
	ShippedAt      *time.Time      `json:"shipped_at"`
	ReadyAt        *time.Time      `json:"ready_at"`
	CollectedAt    *time.Time      `json:"collected_at"`
	CancelledAt    *time.Time      `json:"cancelled_at"`
	Lines          []adminLine     `json:"lines"`
	Withdrawals    []withdrawalRow `json:"withdrawals"`
}

// loadAdminOrder reads an order with its lines and withdrawals; nil when
// there is none.
func loadAdminOrder(id int64) (*adminOrder, error) {
	var o *adminOrder
	err := dbJSON(sqlAdminOrder, &o, id)
	return o, err
}

// paidSoFar is the amount paid, 0 for an order that was never paid.
func (o *adminOrder) paidSoFar() int64 {
	if o.PaidAmount == nil {
		return 0
	}
	return *o.PaidAmount
}

// canRefund says money is left to give back on an order that took payment.
func (o *adminOrder) canRefund(owner bool) bool {
	switch o.Status {
	case "paid", "paid_short", "shipped", "ready", "collected":
		return owner && o.paidSoFar() > o.RefundedAmount
	}
	return false
}

// canCancel says the order is in a state a cancel accepts (cancel handler).
func (o *adminOrder) canCancel(owner bool) bool {
	if !owner {
		return false
	}
	switch o.Status {
	case "paid", "paid_short", "ready", "refunded":
		return true
	case "pending":
		return o.HoldState == "held"
	}
	return false
}

// orderRef is the number a buyer and the owner talk about, "" before payment.
func orderRef(prefix string, number int64) string {
	if number == 0 {
		return ""
	}
	return prefix + strconv.FormatInt(number, 10)
}

// serveOrders answers GET /admin/orders?tab=&before=.
func serveOrders(r sdk.HTTPRequest) sdk.HTTPResponse {
	tab := firstQuery(r, "tab")
	if tab == "" {
		tab = tabToPack
	}
	var before int64
	if b := firstQuery(r, "before"); b != "" {
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n < 1 || n > maxPathID {
			return failReply(400, "bad request")
		}
		before = n
	}
	var sql string
	var args []any
	paged := false
	switch tab {
	case tabToPack:
		sql = sqlTabToPack
	case tabToCollect:
		sql = sqlTabToCollect
	case tabShipped:
		sql = sqlTabShipped
	case tabAll:
		sql, args, paged = sqlTabAll, []any{before}, true
	case tabWithdrawals:
		sql, args, paged = sqlTabWithdrawals, []any{before}, true
	default:
		return failReply(400, "bad request")
	}
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	var res struct {
		Counts map[string]int64 `json:"counts"`
		Rows   []adminRow       `json:"rows"`
	}
	if err := dbJSON(sql, &res, args...); err != nil {
		return unavailable()
	}
	var next int64
	if paged && len(res.Rows) > pageSize {
		res.Rows = res.Rows[:pageSize]
		last := res.Rows[pageSize-1]
		next = last.ID
		if tab == tabWithdrawals {
			next = last.Withdrawal.ID
		}
	}
	for i := range res.Rows {
		res.Rows[i].Ref = orderRef(f.OrderPrefix, res.Rows[i].Number)
	}
	if res.Rows == nil {
		res.Rows = []adminRow{}
	}
	return jsonReply(200, map[string]any{"ok": true, "tab": tab, "rows": res.Rows, "counts": res.Counts, "next": next})
}

// firstQuery is the first value of a query parameter.
func firstQuery(r sdk.HTTPRequest, key string) string {
	if v := r.Query[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// detail is the order as the screen reads it: the fields a person acts on,
// never the token, a Stripe id or the cart.
func (o *adminOrder) detail(ref string, owner bool) map[string]any {
	return map[string]any{
		"id": o.ID, "number": o.Number, "ref": ref, "status": o.Status, "hold_state": o.HoldState, "method": o.Method,
		"rate_name": o.RateName, "pickup": o.Pickup, "country": o.Country, "region": o.Region, "address_check": o.AddressCheck,
		"currency": o.Currency, "items_total": o.ItemsTotal, "shipping_total": o.ShippingTotal, "total": o.Total,
		"tax_included": o.TaxIncluded, "paid_amount": o.PaidAmount, "refunded_amount": o.RefundedAmount,
		"email": o.Email, "name": o.Name, "phone": o.Phone,
		"ship_name": o.ShipName, "ship_line1": o.ShipLine1, "ship_line2": o.ShipLine2, "ship_city": o.ShipCity,
		"ship_state": o.ShipState, "ship_postal_code": o.ShipPostal, "ship_country": o.ShipCountry,
		"tracking_url": o.TrackingURL, "note": o.Note, "created_at": o.CreatedAt, "paid_at": o.PaidAt,
		"shipped_at": o.ShippedAt, "ready_at": o.ReadyAt, "collected_at": o.CollectedAt, "cancelled_at": o.CancelledAt,
		"anonymised": o.AnonymisedAt != nil, "lines": o.Lines, "withdrawals": o.Withdrawals,
		"can_refund": o.canRefund(owner), "can_cancel": o.canCancel(owner),
	}
}

// serveOrder answers GET /admin/orders/{id}.
func serveOrder(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return failReply(404, "not found")
	}
	o, err := loadAdminOrder(id)
	if err != nil {
		return unavailable()
	}
	if o == nil {
		return failReply(404, "not found")
	}
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	d := o.detail(orderRef(f.OrderPrefix, o.Number), ownerOnly(r.User))
	d["ok"] = true
	return jsonReply(200, d)
}

// transitionSQL moves an order one step forward and queues the buyer's mail
// in the same statement. $1 is the order id, $2 the time; set may use $3. The
// condition is the only way in: an order in another state changes nothing, so
// a step never goes back and a second click queues no second mail.
func transitionSQL(set, cond, kind string) string {
	return `WITH o AS (
  UPDATE orders SET ` + set + `, updated_at = $2::timestamptz
  WHERE id = $1 AND ` + cond + ` RETURNING id
), m AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT '` + kind + `', o.id, '` + kind + `:' || o.id, $2::timestamptz, $2::timestamptz FROM o
  ON CONFLICT (dedupe) DO NOTHING RETURNING 1
) SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM o))`
}

var (
	shipSQL = transitionSQL("status = 'shipped', shipped_at = $2::timestamptz, tracking_url = $3",
		"method = 'delivery' AND status IN ('paid', 'paid_short')", mailOrderShipped)
	readySQL = transitionSQL("status = 'ready', ready_at = $2::timestamptz",
		"method = 'collection' AND status IN ('paid', 'paid_short')", mailOrderReady)
	collectedSQL = transitionSQL("status = 'collected', collected_at = $2::timestamptz",
		"method = 'collection' AND status IN ('paid', 'paid_short', 'ready')", mailOrderCollected)
)

// serveShip answers POST /admin/orders/{id}/ship {"tracking_url"}.
func serveShip(r sdk.HTTPRequest) sdk.HTTPResponse {
	var body struct {
		TrackingURL string `json:"tracking_url"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(400, msg)
	}
	link := strings.TrimSpace(body.TrackingURL)
	if !validTrackingURL(link) {
		return failReply(400, "The tracking link must be a web address (http or https), up to 500 characters.")
	}
	return moveOrder(r, shipSQL, "shipped", []any{link})
}

// serveReady answers POST /admin/orders/{id}/ready.
func serveReady(r sdk.HTTPRequest) sdk.HTTPResponse { return serveStep(r, readySQL, "ready") }

// serveCollected answers POST /admin/orders/{id}/collected.
func serveCollected(r sdk.HTTPRequest) sdk.HTTPResponse {
	return serveStep(r, collectedSQL, "collected")
}

// serveStep is a step with no input: the body is empty or {}.
func serveStep(r sdk.HTTPRequest, sql, status string) sdk.HTTPResponse {
	if strings.TrimSpace(r.Body) != "" {
		var none struct{}
		if msg := decodeBody(r, &none); msg != "" {
			return failReply(400, msg)
		}
	}
	return moveOrder(r, sql, status, nil)
}

// moveOrder runs a transition statement for the order in the path.
func moveOrder(r sdk.HTTPRequest, sql, status string, extra []any) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return failReply(404, "not found")
	}
	var res struct {
		Done bool `json:"done"`
	}
	if err := dbJSON(sql, &res, append([]any{id, stamp(now())}, extra...)...); err != nil {
		return unavailable()
	}
	if !res.Done {
		return failReply(409, "This order cannot be marked "+status+" now; reload it.")
	}
	return jsonReply(200, map[string]any{"ok": true, "status": status})
}
