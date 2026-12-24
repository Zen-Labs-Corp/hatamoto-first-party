package main

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// The order screens. Every list is one statement returning one jsonb cell, and
// no list row holds a token, a Stripe id or a cart id.

const (
	tabToPack      = "to_pack"
	tabToCollect   = "to_collect"
	tabShipped     = "shipped"
	tabPartly      = "partly_shipped"
	tabAll         = "all"
	tabWithdrawals = "withdrawals"
	tabNotPaid     = "not_paid"

	// queueLimitText caps a queue tab; the counts stay exact. pageSize is a page
	// of the All and Withdrawals tabs.
	queueLimitText = "200"
	pageSize       = 50

	// eventsLimitText is the newest timeline events an order detail carries.
	eventsLimitText = "200"
)

const (
	// adminRowSQL is the columns of a list row. A collection order shows its
	// pickup place where a delivery shows its rate.
	adminRowSQL = `SELECT o.id, COALESCE(o.number, 0) AS number, o.status, o.hold_state, o.method, COALESCE(o.name, '') AS name,
  COALESCE(o.email, '') AS email, CASE WHEN o.method = 'collection' THEN COALESCE(o.pickup->>'name', '') ELSE o.rate_name END AS rate_name,
  o.currency, COALESCE((SELECT sum(l.qty) FROM order_lines l WHERE l.order_id = o.id), 0)::int AS items,
  COALESCE(o.paid_amount, o.total) AS total, o.refunded_amount AS refunded, o.address_check, o.region, o.paid_at, o.shipped_at, o.tags`

	adminCountsSQL = `jsonb_build_object(
  'to_pack', (SELECT count(*) FROM orders WHERE method = 'delivery' AND status IN ('paid', 'paid_short')),
  'partly_shipped', (SELECT count(*) FROM orders WHERE status = 'partly_shipped'),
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

	sqlTabPartly = `SELECT jsonb_build_object('counts', ` + adminCountsSQL + `, 'rows', COALESCE((SELECT jsonb_agg(to_jsonb(t) ORDER BY t.paid_at, t.id)
  FROM (` + adminRowSQL + ` FROM orders o WHERE o.status = 'partly_shipped'
    ORDER BY o.paid_at, o.id LIMIT ` + queueLimitText + `) t), '[]'::jsonb))`

	// Not paid: the checkouts that ended without payment (expired or cancelled,
	// never paid) of the last 30 days, newest first. They have no paid email, so
	// the row carries the checkout email. The reminder state is that of the newest
	// order of the cart: none, waiting (ticked, not queued yet), queued, sent or
	// unsubscribed. The row holds no token and no cart id. $1 now.
	sqlTabNotPaid = `SELECT jsonb_build_object('counts', ` + adminCountsSQL + `, 'rows', COALESCE((SELECT jsonb_agg(to_jsonb(t) ORDER BY t.created_at DESC, t.id DESC)
  FROM (SELECT o.id, 0 AS number, o.status, o.hold_state, o.method, '' AS name, o.checkout_email AS email, '' AS rate_name, o.currency,
      COALESCE((SELECT sum(l.qty) FROM order_lines l WHERE l.order_id = o.id), 0)::int AS items,
      COALESCE((SELECT string_agg(left(l.name, 60) || CASE WHEN l.variant_label <> '' THEN ', ' || left(l.variant_label, 40) ELSE '' END || ' × ' || l.qty, '; ' ORDER BY l.pos)
        FROM order_lines l WHERE l.order_id = o.id), '') AS item_text,
      o.total AS total, 0 AS refunded, false AS address_check, '' AS region, NULL::timestamptz AS paid_at, NULL::timestamptz AS shipped_at, o.tags, o.created_at,
      CASE WHEN r.unsubscribed_at IS NOT NULL THEN 'unsubscribed' WHEN r.sent_at IS NOT NULL THEN 'sent' WHEN r.id IS NOT NULL THEN 'queued'
        WHEN o.remind_consent_at IS NOT NULL AND o.status = 'expired' AND NOT EXISTS (SELECT 1 FROM orders n WHERE n.cart_id = o.cart_id AND n.id > o.id) THEN 'waiting'
        ELSE '' END AS reminder, r.sent_at AS reminder_sent_at
    FROM orders o LEFT JOIN reminders r ON r.cart_id = o.cart_id AND o.cart_id <> ''
      AND NOT EXISTS (SELECT 1 FROM orders n WHERE n.cart_id = o.cart_id AND n.id > o.id)
    WHERE o.status IN ('expired', 'cancelled') AND o.paid_at IS NULL AND o.created_at >= $1::timestamptz - interval '30 days'
    ORDER BY o.created_at DESC, o.id DESC LIMIT ` + queueLimitText + `) t), '[]'::jsonb))`

	// All: orders with a number, plus the checkouts that hold stock. $1 pages
	// by id. The filters are nullable (NULL = no filter): $2 an order number,
	// $3 a lower-case name or email prefix with LIKE characters escaped,
	// $4 the first and $5 the end (exclusive) of the created_at range,
	// $6 a status, $7 a tag, $8 a discount code (case-folded).
	sqlTabAll = `SELECT jsonb_build_object('counts', ` + adminCountsSQL + `, 'rows', COALESCE((SELECT jsonb_agg(to_jsonb(t) ORDER BY t.id DESC)
  FROM (` + adminRowSQL + ` FROM orders o WHERE (o.number IS NOT NULL OR (o.status = 'pending' AND o.hold_state = 'held'))
    AND ($1::bigint = 0 OR o.id < $1::bigint)
    AND ($2::bigint IS NULL OR o.number = $2::bigint)
    AND ($3::text IS NULL OR lower(COALESCE(o.email, '')) LIKE $3::text || '%' ESCAPE '\' OR lower(COALESCE(o.name, '')) LIKE $3::text || '%' ESCAPE '\')
    AND ($4::timestamptz IS NULL OR o.created_at >= $4::timestamptz)
    AND ($5::timestamptz IS NULL OR o.created_at < $5::timestamptz)
    AND ($6::text IS NULL OR o.status = $6::text)
    AND ($7::text IS NULL OR o.tags @> jsonb_build_array($7::text))
    AND ($8::text IS NULL OR lower(o.discount_code) = lower($8::text))
    ORDER BY o.id DESC LIMIT 51) t), '[]'::jsonb))`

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

	// sqlAdminOrder is an order, its lines (with what shipped and what is left),
	// its parcels, its newest events and its withdrawals as one document.
	sqlAdminOrder = `SELECT COALESCE((SELECT to_jsonb(o) || jsonb_build_object(
  'lines', COALESCE((SELECT jsonb_agg(to_jsonb(l) || jsonb_build_object('shipped', l.shipped, 'left', GREATEST(l.qty - l.restocked - l.shipped, 0)) ORDER BY l.pos)
    FROM (SELECT x.*, COALESCE((SELECT sum((e->>'qty')::int) FROM fulfilments f, jsonb_array_elements(f.lines) e
      WHERE f.order_id = x.order_id AND (e->>'pos')::int = x.pos), 0)::int AS shipped FROM order_lines x WHERE x.order_id = o.id) l), '[]'::jsonb),
  'fulfilments', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', f.id, 'lines', f.lines, 'tracking_url', f.tracking_url,
      'shipped_at', f.shipped_at, 'actor', f.actor) ORDER BY f.id) FROM fulfilments f WHERE f.order_id = o.id), '[]'::jsonb),
  'events', COALESCE((SELECT jsonb_agg(to_jsonb(v) ORDER BY v.at DESC) FROM (SELECT ev.at, ev.actor, ev.kind, ev.text FROM order_events ev
      WHERE ev.order_id = o.id ORDER BY ev.at DESC LIMIT ` + eventsLimitText + `) v), '[]'::jsonb),
  'downloads', COALESCE((SELECT jsonb_agg(jsonb_build_object('pos', d.pos, 'media_id', d.media_id, 'used', d.used, 'started', d.started_at IS NOT NULL, 'max_uses', d.max_uses,
      'until', d.until) ORDER BY d.pos, d.id) FROM downloads d WHERE d.order_id = o.id), '[]'::jsonb),
  'gift_last4', COALESCE((SELECT last4 FROM gift_cards WHERE id = o.giftcard_id), ''),
  'card_net', COALESCE((SELECT -sum(x.delta) FROM gift_card_moves x WHERE x.order_id = o.id AND x.card_id = o.giftcard_id AND x.reason IN ('spend', 'release', 'refund')), 0),
  'card_returned', COALESCE((SELECT sum(x.delta) FROM gift_card_moves x WHERE x.order_id = o.id AND x.card_id = o.giftcard_id AND x.reason = 'refund'), 0),
  'cards_sold', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', g.id, 'last4', g.last4, 'initial', g.initial, 'balance', g.balance, 'disabled', g.disabled_at IS NOT NULL,
      'untouched', g.disabled_at IS NULL AND g.balance = g.initial AND NOT EXISTS (SELECT 1 FROM gift_card_moves x WHERE x.card_id = g.id AND x.reason = 'spend')) ORDER BY g.pos, g.id)
    FROM gift_cards g WHERE g.order_id = o.id), '[]'::jsonb),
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
	Tags         []string       `json:"tags"`
	Withdrawal   *withdrawalRow `json:"withdrawal,omitempty"`

	// The Not paid tab adds these four.
	CreatedAt      *time.Time `json:"created_at,omitempty"`
	ItemText       string     `json:"item_text,omitempty"`
	Reminder       string     `json:"reminder,omitempty"`
	ReminderSentAt *time.Time `json:"reminder_sent_at,omitempty"`
}

// adminLine is an order line with what the owner screens add.
type adminLine struct {
	orderLine
	Restocked    int  `json:"restocked"`
	NoWithdrawal bool `json:"no_withdrawal"`
	Shipped      int  `json:"shipped"`
	Left         int  `json:"left"`
	// Net is what the line cost after its stored share of the discount: the
	// base of a refund by units.
	Net int64 `json:"net"`
}

// adminFulfilment is one parcel of an order.
type adminFulfilment struct {
	ID          int64      `json:"id"`
	Lines       []shipLine `json:"lines"`
	TrackingURL string     `json:"tracking_url"`
	ShippedAt   time.Time  `json:"shipped_at"`
	Actor       string     `json:"actor"`
}

// adminEvent is one line of the order timeline.
type adminEvent struct {
	At    time.Time `json:"at"`
	Actor string    `json:"actor"`
	Kind  string    `json:"kind"`
	Text  string    `json:"text"`
}

// adminOrder is an order as the owner screens read it. The embedded orderView
// is the full row, never sent as it is: detail() picks the fields.
type adminOrder struct {
	orderView
	RefundedAmount int64             `json:"refunded_amount"`
	Note           string            `json:"note"`
	ShippedAt      *time.Time        `json:"shipped_at"`
	ReadyAt        *time.Time        `json:"ready_at"`
	CollectedAt    *time.Time        `json:"collected_at"`
	CancelledAt    *time.Time        `json:"cancelled_at"`
	Lines          []adminLine       `json:"lines"`
	Withdrawals    []withdrawalRow   `json:"withdrawals"`
	Tags           []string          `json:"tags"`
	Fulfilments    []adminFulfilment `json:"fulfilments"`
	Events         []adminEvent      `json:"events"`
	// CardNet is what the order's gift card still holds of it (taken at the
	// hold, not given back yet), CardReturned what was given back by refunds.
	CardNet      int64           `json:"card_net"`
	CardReturned int64           `json:"card_returned"`
	CardsSold    []adminSoldCard `json:"cards_sold"`
}

// adminSoldCard is a gift card the order sold. Untouched means it can still be
// taken back: active, its balance whole and no spend on it.
type adminSoldCard struct {
	ID        int64  `json:"id"`
	Last4     string `json:"last4"`
	Initial   int64  `json:"initial"`
	Balance   int64  `json:"balance"`
	Disabled  bool   `json:"disabled"`
	Untouched bool   `json:"untouched"`
}

// loadAdminOrder reads an order with its lines and withdrawals; nil when
// there is none.
func loadAdminOrder(id int64) (*adminOrder, error) {
	var o *adminOrder
	err := dbJSON(sqlAdminOrder, &o, id)
	if o != nil {
		for i, l := range o.Lines {
			o.Lines[i].Net = max(l.Unit*int64(l.Qty)-l.Discount, 0)
		}
	}
	return o, err
}

// paidSoFar is the amount paid, 0 for an order that was never paid.
func (o *adminOrder) paidSoFar() int64 {
	if o.PaidAmount == nil {
		return 0
	}
	return *o.PaidAmount
}

// canRefund says money is left to give back on an order that took payment,
// on Stripe or on a gift card.
func (o *adminOrder) canRefund(owner bool) bool {
	switch o.Status {
	case "paid", "paid_short", "partly_shipped", "shipped", "ready", "collected":
		return owner && (o.paidSoFar() > o.RefundedAmount || o.CardNet > 0)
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

// orderStatuses are the values orders.status takes, for the status filter.
var orderStatuses = map[string]bool{
	"pending": true, "expired": true, "paid": true, "paid_short": true, "partly_shipped": true,
	"shipped": true, "ready": true, "collected": true, "refunded": true, "cancelled": true,
}

const (
	maxSearchChars = 100
	maxTagChars    = 30
)

// orderFilter is the search of the All tab, as the statement's nullable
// parameters $2..$8 (nil = no filter).
type orderFilter struct {
	number, prefix, from, to, status, tag, code any
}

// orderCodeRe is what a discount code filter may hold: the characters of a code.
var orderCodeRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// likeEscaper escapes the LIKE characters of a search text (ESCAPE '\').
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// parseOrderFilter reads q, from, to, status, tag and code; ok is false for a value
// that is not one. Setting any filter at all is reported in used.
func parseOrderFilter(r sdk.HTTPRequest, orderPrefix string) (fl orderFilter, used, ok bool) {
	if q := strings.TrimSpace(firstQuery(r, "q")); q != "" {
		if utf8.RuneCountInString(q) > maxSearchChars {
			return fl, true, false
		}
		used = true
		rest := q
		if orderPrefix != "" && len(q) >= len(orderPrefix) && strings.EqualFold(q[:len(orderPrefix)], orderPrefix) {
			rest = q[len(orderPrefix):]
		}
		if n, err := strconv.ParseInt(rest, 10, 64); err == nil && n >= 1 && n <= maxPathID && rest != "" && rest[0] != '+' {
			fl.number = n
		} else {
			fl.prefix = likeEscaper.Replace(strings.ToLower(q))
		}
	}
	for _, d := range []struct {
		key  string
		into *any
		add  int
	}{{"from", &fl.from, 0}, {"to", &fl.to, 1}} {
		v := firstQuery(r, d.key)
		if v == "" {
			continue
		}
		used = true
		day, err := time.Parse("2006-01-02", v)
		if err != nil {
			return fl, true, false
		}
		*d.into = stamp(day.AddDate(0, 0, d.add))
	}
	if v := firstQuery(r, "status"); v != "" {
		used = true
		if !orderStatuses[v] {
			return fl, true, false
		}
		fl.status = v
	}
	if v := firstQuery(r, "tag"); v != "" {
		used = true
		if utf8.RuneCountInString(v) > maxTagChars {
			return fl, true, false
		}
		fl.tag = v
	}
	if v := strings.TrimSpace(firstQuery(r, "code")); v != "" {
		used = true
		if len(v) > 32 || !orderCodeRe.MatchString(v) {
			return fl, true, false
		}
		fl.code = v
	}
	return fl, used, true
}

// serveOrders answers GET /admin/orders?tab=&before= and, on the All tab,
// the filters q, from, to, status, tag and code.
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
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	fl, filtered, ok := parseOrderFilter(r, f.OrderPrefix)
	if !ok || (filtered && tab != tabAll) {
		return failReply(400, "bad request")
	}
	var sql string
	var args []any
	paged := false
	switch tab {
	case tabToPack:
		sql = sqlTabToPack
	case tabPartly:
		sql = sqlTabPartly
	case tabToCollect:
		sql = sqlTabToCollect
	case tabShipped:
		sql = sqlTabShipped
	case tabNotPaid:
		sql, args = sqlTabNotPaid, []any{stamp(now())}
	case tabAll:
		sql, paged = sqlTabAll, true
		args = []any{before, fl.number, fl.prefix, fl.from, fl.to, fl.status, fl.tag, fl.code}
	case tabWithdrawals:
		sql, args, paged = sqlTabWithdrawals, []any{before}, true
	default:
		return failReply(400, "bad request")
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
		res.Rows[i].Tags = nonNil(res.Rows[i].Tags)
	}
	if res.Rows == nil {
		res.Rows = []adminRow{}
	}
	return jsonReply(200, map[string]any{"ok": true, "tab": tab, "rows": res.Rows, "counts": res.Counts, "next": next})
}

// nonNil is s, or an empty slice for nil, so JSON holds [] and not null.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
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
		"giftcard_total": o.GiftcardTotal, "giftcard_last4": o.GiftLast4, "card_refundable": o.CardNet,
		"stripe_refundable": max(o.paidSoFar()-o.RefundedAmount, 0), "sold_cards": nonNil(o.CardsSold),
		"discount_code": o.DiscountCode, "discount_total": o.DiscountTotal,
		"tax_included": o.TaxIncluded, "paid_amount": o.PaidAmount, "refunded_amount": o.RefundedAmount,
		"email": o.Email, "name": o.Name, "phone": o.Phone,
		"ship_name": o.ShipName, "ship_line1": o.ShipLine1, "ship_line2": o.ShipLine2, "ship_city": o.ShipCity,
		"ship_state": o.ShipState, "ship_postal_code": o.ShipPostal, "ship_country": o.ShipCountry,
		"tracking_url": o.TrackingURL, "note": o.Note, "created_at": o.CreatedAt, "paid_at": o.PaidAt,
		"shipped_at": o.ShippedAt, "ready_at": o.ReadyAt, "collected_at": o.CollectedAt, "cancelled_at": o.CancelledAt,
		"anonymised": o.AnonymisedAt != nil, "lines": o.Lines, "withdrawals": o.Withdrawals, "downloads": nonNil(o.Downloads),
		"tags": nonNil(o.Tags), "fulfilments": nonNil(o.Fulfilments), "events": nonNil(o.Events),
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

// transitionSQL moves an order one step forward, queues the buyer's mail and
// writes the timeline event in the same statement. $1 is the order id, $2 the
// time, $3 who did it. The condition is the only way in: an order in another
// state changes nothing, so a step never goes back, a second click queues no
// second mail and writes no second event.
func transitionSQL(set, cond, kind string) string {
	return `WITH o AS (
  UPDATE orders SET ` + set + `, updated_at = $2::timestamptz
  WHERE id = $1 AND ` + cond + ` RETURNING id, status
), m AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT '` + kind + `', o.id, '` + kind + `:' || o.id, $2::timestamptz, $2::timestamptz FROM o
  ON CONFLICT (dedupe) DO NOTHING RETURNING 1
), ev AS (
  INSERT INTO order_events (order_id, at, actor, kind, text) SELECT o.id, $2::timestamptz, $3::text, 'status', o.status FROM o RETURNING 1
) SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM o))`
}

var (
	readySQL = transitionSQL("status = 'ready', ready_at = $2::timestamptz",
		"method = 'collection' AND status IN ('paid', 'paid_short')", mailOrderReady)
	collectedSQL = transitionSQL("status = 'collected', collected_at = $2::timestamptz",
		"method = 'collection' AND status IN ('paid', 'paid_short', 'ready')", mailOrderCollected)
)

// shipPartsSQL ships one parcel of a delivery order. $1 order id, $2 now,
// $3 tracking link of this parcel (” for none), $4 the lines JSON
// [{pos, qty}] ([] = every unit still in the shop), $5 who did it.
//
// What is left of a line is qty minus the parcels already out minus the units
// refunded back to stock, never below 0 (a returned unit that had shipped is
// restocked too). The request must fit every line, or nothing changes.
// The order row is updated first and only when it is still the version the
// statement read (xmin): a second ship that raced this one finds a newer row
// after waiting for the lock and changes nothing, so no unit leaves twice.
// The parcel, its mail (one per parcel) and its event follow the update.
// The order is shipped, with shipped_at, once nothing is left; before that it
// is partly_shipped with no shipped_at, so the withdrawal window stays open.
var shipPartsSQL = `WITH o AS (
  SELECT id, xmin::text AS ver FROM orders
  WHERE id = $1 AND method = 'delivery' AND status IN ('paid', 'paid_short', 'partly_shipped')
), rem AS (
  SELECT l.pos, GREATEST(0, l.qty - l.restocked - COALESCE((SELECT sum((e->>'qty')::int) FROM fulfilments f, jsonb_array_elements(f.lines) e
    WHERE f.order_id = l.order_id AND (e->>'pos')::int = l.pos), 0)) AS rest
  FROM order_lines l JOIN o ON l.order_id = o.id
), want AS (
  SELECT r.pos, CASE WHEN jsonb_array_length($4::jsonb) = 0 THEN r.rest ELSE COALESCE(w.qty, 0) END AS qty
  FROM rem r LEFT JOIN jsonb_to_recordset($4::jsonb) AS w(pos int, qty int) ON w.pos = r.pos
), ok AS (
  SELECT COALESCE((SELECT sum(qty) FROM want), 0) > 0
    AND NOT EXISTS (SELECT 1 FROM want w JOIN rem r USING (pos) WHERE w.qty < 0 OR w.qty > r.rest)
    AND NOT EXISTS (SELECT 1 FROM jsonb_to_recordset($4::jsonb) AS x(pos int, qty int) WHERE x.pos NOT IN (SELECT pos FROM rem)) AS v
), done AS (
  SELECT NOT EXISTS (SELECT 1 FROM want w JOIN rem r USING (pos) WHERE r.rest - w.qty > 0) AS all_out
), u AS (
  UPDATE orders SET status = CASE WHEN done.all_out THEN 'shipped' ELSE 'partly_shipped' END,
    shipped_at = CASE WHEN done.all_out THEN $2::timestamptz ELSE NULL END,
    tracking_url = CASE WHEN $3::text <> '' THEN $3::text ELSE orders.tracking_url END,
    updated_at = $2::timestamptz
  FROM o, ok, done
  WHERE orders.id = o.id AND orders.xmin::text = o.ver AND ok.v AND orders.method = 'delivery'
    AND orders.status IN ('paid', 'paid_short', 'partly_shipped')
  RETURNING orders.id, orders.status
), f AS (
  INSERT INTO fulfilments (order_id, lines, tracking_url, shipped_at, actor)
  SELECT u.id, (SELECT jsonb_agg(jsonb_build_object('pos', pos, 'qty', qty) ORDER BY pos) FROM want WHERE qty > 0), $3::text, $2::timestamptz, $5::text FROM u
  RETURNING id, order_id
), m AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT '` + mailOrderShipped + `', f.order_id, '` + mailOrderShipped + `:' || f.order_id || ':' || f.id, $2::timestamptz, $2::timestamptz FROM f
  ON CONFLICT (dedupe) DO NOTHING RETURNING 1
), eq AS (
  INSERT INTO event_queue (name, order_id, ref_id, key, created_at)
  SELECT '` + evShipped + `', f.order_id, f.id, '` + evShipped + `-' || f.order_id || '-' || f.id, $2::timestamptz FROM f
  ON CONFLICT (key) DO NOTHING RETURNING 1
), ev AS (
  INSERT INTO order_events (order_id, at, actor, kind, text) SELECT u.id, $2::timestamptz, $5::text, 'status', u.status || ' parcel ' || f.id FROM u, f RETURNING 1
)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM f), 'status', (SELECT status FROM u), 'fulfilment', (SELECT id FROM f))`

// finishPartsSQL closes a partly shipped order with nothing more to send (the
// rest was refunded without going back to stock). $1 order id, $2 now, $3 who
// did it. The order is shipped at the time of its last parcel, so the
// withdrawal window runs from the last parcel. No parcel, no buyer mail.
const finishPartsSQL = `WITH u AS (
  UPDATE orders SET status = 'shipped', updated_at = $2::timestamptz,
    shipped_at = COALESCE((SELECT max(f.shipped_at) FROM fulfilments f WHERE f.order_id = orders.id), $2::timestamptz)
  WHERE id = $1 AND method = 'delivery' AND status = 'partly_shipped'
  RETURNING id
), ev AS (
  INSERT INTO order_events (order_id, at, actor, kind, text) SELECT u.id, $2::timestamptz, $3::text, 'status', 'shipped' FROM u RETURNING 1
)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM u))`

// maxShipLines is the most lines one ship request may name.
const maxShipLines = 100

// shipLine is units of one order line in a parcel.
type shipLine struct {
	Pos int `json:"pos"`
	Qty int `json:"qty"`
}

// shipped is the answer of shipPartsSQL.
type shipped struct {
	Done       bool    `json:"done"`
	Status     *string `json:"status"`
	Fulfilment *int64  `json:"fulfilment"`
}

// shipParts ships a parcel; Done is false when the order cannot ship these
// quantities (wrong state, nothing left, more than is left, or it changed).
func shipParts(id int64, link string, lines []shipLine, actor string) (shipped, error) {
	if lines == nil {
		lines = []shipLine{}
	}
	list, err := json.Marshal(lines)
	if err != nil {
		return shipped{}, err
	}
	var res shipped
	err = retryDeadlock(func() error {
		res = shipped{}
		return dbJSON(shipPartsSQL, &res, id, stamp(now()), link, string(list), actor)
	})
	return res, err
}

// serveShip answers POST /admin/orders/{id}/ship {"tracking_url", "lines"}.
// lines is optional: without it every unit still in the shop goes.
// {"finish": true} ships no parcel: it closes a partly shipped order.
func serveShip(r sdk.HTTPRequest) sdk.HTTPResponse {
	var body struct {
		TrackingURL string     `json:"tracking_url"`
		Lines       []shipLine `json:"lines"`
		Finish      bool       `json:"finish"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(400, msg)
	}
	if body.Finish {
		if body.TrackingURL != "" || len(body.Lines) > 0 {
			return failReply(400, "Finishing an order takes no tracking link or lines.")
		}
		return finishOrder(r)
	}
	link := strings.TrimSpace(body.TrackingURL)
	if !validTrackingURL(link) {
		return failReply(400, "The tracking link must be an https web address without a user name, up to 500 characters.")
	}
	if len(body.Lines) > maxShipLines {
		return failReply(400, "Too many lines.")
	}
	seen := map[int]bool{}
	for _, l := range body.Lines {
		if l.Pos < 1 || l.Qty < 1 || seen[l.Pos] {
			return failReply(400, "Name each line once, with a quantity of at least 1.")
		}
		seen[l.Pos] = true
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(404, "not found")
	}
	res, err := shipParts(id, link, body.Lines, r.User.ID)
	if err != nil {
		return unavailable()
	}
	if !res.Done {
		return failReply(409, "Those quantities cannot be shipped (already shipped or refunded): reload the order.")
	}
	drainEvents(drainInline)
	return jsonReply(200, map[string]any{"ok": true, "status": res.Status})
}

// finishOrder moves a partly shipped order to shipped with no new parcel.
func finishOrder(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return failReply(404, "not found")
	}
	var res struct {
		Done bool `json:"done"`
	}
	if err := retryDeadlock(func() error { return dbJSON(finishPartsSQL, &res, id, stamp(now()), r.User.ID) }); err != nil {
		return unavailable()
	}
	if !res.Done {
		return failReply(409, "Only a partly shipped order can be finished: reload the order.")
	}
	return jsonReply(200, map[string]any{"ok": true, "status": "shipped"})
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
	return moveOrder(r, sql, status)
}

// moveOrder runs a transition statement for the order in the path.
func moveOrder(r sdk.HTTPRequest, sql, status string) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return failReply(404, "not found")
	}
	var res struct {
		Done bool `json:"done"`
	}
	if err := dbJSON(sql, &res, id, stamp(now()), r.User.ID); err != nil {
		return unavailable()
	}
	if !res.Done {
		return failReply(409, "This order cannot be marked "+status+" now; reload it.")
	}
	return jsonReply(200, map[string]any{"ok": true, "status": status})
}

const (
	// maxBulkShip is the most orders one bulk ship names.
	maxBulkShip = 50
	// bulkShipBudget bounds a bulk ship: the call may run 10 s, so orders not
	// reached by then are answered as skipped.
	bulkShipBudget = 8 * time.Second
)

// serveBulkShip answers POST /admin/orders/ship {"ids":[..]}: it ships every
// unit still in the shop of each order that can ship, with no tracking link,
// and answers which orders shipped and which were skipped (collection orders,
// orders in another state, orders with nothing left, unknown ids).
func serveBulkShip(r sdk.HTTPRequest) sdk.HTTPResponse {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(400, msg)
	}
	if len(body.IDs) < 1 || len(body.IDs) > maxBulkShip {
		return failReply(400, "Select between 1 and 50 orders.")
	}
	seen := map[int64]bool{}
	for _, id := range body.IDs {
		if id < 1 || id > maxPathID || seen[id] {
			return failReply(400, "Name each order once.")
		}
		seen[id] = true
	}
	dl := newDeadline(bulkShipBudget)
	shippedIDs, skipped := []int64{}, []int64{}
	var failed error
	for _, id := range body.IDs {
		if failed != nil || dl.left() <= 0 {
			skipped = append(skipped, id)
			continue
		}
		res, err := shipParts(id, "", nil, r.User.ID)
		switch {
		case err != nil:
			failed = err
			skipped = append(skipped, id)
		case res.Done:
			shippedIDs = append(shippedIDs, id)
		default:
			skipped = append(skipped, id)
		}
	}
	if failed != nil && len(shippedIDs) == 0 {
		return unavailable()
	}
	if len(shippedIDs) > 0 {
		drainEvents(drainInline) // the cron publishes the rest
	}
	return jsonReply(200, map[string]any{"ok": true, "shipped": shippedIDs, "skipped": skipped})
}

// sqlDownloadsReset gives one order line its downloads back: no use counted,
// no link window, and an expiry download_days after the later of the old
// expiry and now. It refuses a refunded, cancelled or anonymised order. $1
// order id, $2 line position, $3 now, $4 download_days, $5 staff user id.
const sqlDownloadsReset = `WITH d AS (
  UPDATE downloads SET used = 0, counted_at = NULL, until = GREATEST(until, $3::timestamptz) + make_interval(days => $4::int)
  WHERE order_id = $1 AND pos = $2::int
    AND EXISTS (SELECT 1 FROM orders WHERE id = $1 AND status NOT IN ('refunded', 'cancelled') AND anonymised_at IS NULL)
  RETURNING 1
), ev AS (
  INSERT INTO order_events (order_id, at, actor, kind, text)
  SELECT $1, $3::timestamptz, $5, 'status', 'downloads reset, line ' || $2::int WHERE EXISTS (SELECT 1 FROM d)
  RETURNING 1
)
SELECT jsonb_build_object('reset', (SELECT count(*) FROM d))`

// serveDownloadsReset answers POST /admin/orders/{id}/downloads/reset
// {"pos"}: owner only. 409 when the line has no download to reset.
func serveDownloadsReset(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(404, "not found")
	}
	var body struct {
		Pos int `json:"pos"`
	}
	if msg := decodeBody(r, &body); msg != "" || body.Pos < 1 || body.Pos > maxLines {
		return failReply(400, "bad request")
	}
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	var res struct {
		Reset int `json:"reset"`
	}
	if err := dbJSON(sqlDownloadsReset, &res, id, body.Pos, stamp(now()), f.DownloadDays, r.User.ID); err != nil {
		logStep("downloads reset", err)
		return unavailable()
	}
	if res.Reset == 0 {
		return failReply(409, "Nothing to reset.")
	}
	return jsonReply(200, map[string]any{"ok": true, "reset": res.Reset})
}
