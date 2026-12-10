package main

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// This file is the only writer of the stock table. A hold is the order itself
// (orders.hold_state and hold_until), and every change of stock is one
// statement that also moves the order, so a crash or a refused CHECK never
// leaves one without the other. The table's CHECK (reserved >= 0 AND
// reserved <= on_hand) is the guard: a short line makes it abort the whole
// statement, so nothing is held and no order exists.

var (
	// errShort is a cart the stock cannot cover, at reserve time or when a late
	// payment arrives after the hold lapsed.
	errShort = errors.New("not enough stock")
	// errState is an order that is not in the state the call needs.
	errState = errors.New("order is not in the expected state")
	// errCartHeld is a cart that already has a live hold: the other half of a
	// double submit (the orders_one_hold index refused the second one).
	errCartHeld = errors.New("cart already has a hold")
)

// holdLine is one line to hold: the entry's facts at checkout.
type holdLine struct {
	Pos          int    `json:"pos"`
	ProductID    string `json:"product_id"`
	VariantKey   string `json:"variant_key"`
	Name         string `json:"name"`
	VariantLabel string `json:"variant_label"`
	SKU          string `json:"sku"`
	TaxCode      string `json:"tax_code"`
	Unit         int64  `json:"unit"`
	Qty          int    `json:"qty"`
	WeightG      int    `json:"weight_g"`
	// NoWithdrawal is the product's flag at hold time; the order keeps it.
	NoWithdrawal bool `json:"no_withdrawal"`
}

// confirm is one confirmation text the buyer ticked.
type confirm struct {
	Text string `json:"text"`
}

// newOrder is everything reserveOrder writes. Untracked says a line without a
// stock row sells without a limit (new_product_stock = untracked); otherwise
// such a line makes the cart short.
type newOrder struct {
	CartID, Token, Method, Country, Region, Currency string
	ZoneID, PickupID                                 *int64
	RateKey, RateName                                string
	Pickup                                           orderPickup
	Items, Shipping, Total, TaxIncl                  int64
	Confirms                                         []confirm
	HoldUntil                                        time.Time
	Untracked                                        bool
	Lines                                            []holdLine
}

// Every statement that changes stock locks the stock rows it touches in
// (product_id, variant_key) order first, so two carts that share products
// never wait on each other in opposite orders.
const (
	// An untracked stock row (tracked = false) is locked but never changed.
	// reserveSQL: $1 token, $2 cart id, $3 method, $4 zone id, $5 rate key,
	// $6 rate name, $7 pickup id, $8 pickup JSON, $9 country, $10 region,
	// $11 currency, $12 items, $13 shipping, $14 total, $15 tax included,
	// $16 confirms JSON, $17 hold until, $18 now, $19 untracked sales allowed,
	// $20 lines JSON.
	reserveSQL = `WITH v AS (
  SELECT * FROM jsonb_to_recordset($20::jsonb) AS x(pos int, product_id text, variant_key text, name text, variant_label text, sku text, tax_code text, unit bigint, qty int, weight_g int, no_withdrawal boolean)
), need AS (
  SELECT product_id, variant_key, sum(qty)::int AS q FROM v GROUP BY product_id, variant_key
), lk AS (
  SELECT s.product_id, s.variant_key FROM stock s JOIN need USING (product_id, variant_key)
  ORDER BY s.product_id, s.variant_key FOR UPDATE OF s
), r AS (
  UPDATE stock s SET reserved = s.reserved + need.q, updated_at = $18::timestamptz
  FROM need
  WHERE s.product_id = need.product_id AND s.variant_key = need.variant_key
    AND s.tracked AND ($19::boolean OR (SELECT count(*) FROM lk) = (SELECT count(*) FROM need))
  RETURNING s.product_id, s.variant_key
), o AS (
  INSERT INTO orders (token, cart_id, status, hold_state, hold_until, method, zone_id, rate_key, rate_name, pickup_id, pickup,
    country, region, currency, items_total, shipping_total, total, tax_included, confirms, terms_at, created_at, updated_at)
  SELECT $1, $2, 'pending', 'held', $17::timestamptz, $3, $4::bigint, $5, $6, $7::bigint, $8::jsonb,
    $9, $10, $11, $12, $13, $14, $15, $16::jsonb, $18::timestamptz, $18::timestamptz, $18::timestamptz
  WHERE $19::boolean OR (SELECT count(*) FROM lk) = (SELECT count(*) FROM need)
  RETURNING id
), l AS (
  INSERT INTO order_lines (order_id, pos, product_id, variant_key, name, variant_label, sku, unit_amount, qty, tax_code, weight_g, tracked, no_withdrawal)
  SELECT o.id, v.pos, v.product_id, v.variant_key, v.name, v.variant_label, v.sku, v.unit, v.qty, v.tax_code, v.weight_g,
    EXISTS (SELECT 1 FROM r WHERE r.product_id = v.product_id AND r.variant_key = v.variant_key),
    COALESCE(v.no_withdrawal, false)
  FROM o, v
  RETURNING 1
)
SELECT jsonb_build_object('id', (SELECT id FROM o), 'lines', (SELECT count(*) FROM l))`

	releaseSQL = `UPDATE orders SET hold_state = 'released', status = 'expired', updated_at = $3::timestamptz
  WHERE id = $1 AND hold_state = 'held' AND ($2 = '' OR stripe_session_id = $2)
  RETURNING id`

	releaseCartSQL = `UPDATE orders SET hold_state = 'released', status = 'expired', updated_at = $2::timestamptz
  WHERE cart_id = $1 AND status = 'pending' AND hold_state = 'held'
  RETURNING id, stripe_session_id`

	expireSQL = `UPDATE orders SET hold_state = 'released', status = 'expired', updated_at = $1::timestamptz
  FROM (SELECT id FROM orders WHERE hold_state = 'held' AND hold_until <= $1::timestamptz
    ORDER BY hold_until, id LIMIT $2 FOR UPDATE SKIP LOCKED) due
  WHERE orders.id = due.id
  RETURNING orders.id, orders.stripe_session_id`

	// releaseTail frees the tracked units of the orders o released ($%NOW%
	// is the time).
	releaseTail = `, n AS (
  SELECT l.product_id, l.variant_key, sum(l.qty)::int AS q FROM order_lines l JOIN o ON l.order_id = o.id
  WHERE l.tracked GROUP BY l.product_id, l.variant_key
), lk AS (
  SELECT s.product_id, s.variant_key FROM stock s JOIN n USING (product_id, variant_key)
  ORDER BY s.product_id, s.variant_key FOR UPDATE OF s
), r AS (
  UPDATE stock s SET reserved = s.reserved - n.q, updated_at = $%NOW%::timestamptz
  FROM n
  WHERE s.product_id = n.product_id AND s.variant_key = n.variant_key AND s.tracked AND (SELECT count(*) FROM lk) >= 0
  RETURNING 1
)
`

	releasedFlag = `SELECT jsonb_build_object('released', EXISTS (SELECT 1 FROM o))`
	releasedList = `SELECT jsonb_build_object('count', (SELECT count(*) FROM o),
  'sessions', COALESCE((SELECT jsonb_agg(stripe_session_id) FROM o WHERE stripe_session_id IS NOT NULL), '[]'::jsonb))`

	// sellSQL turns a paid order into a sale. A held order moves its units
	// from reserved to sold; an order whose hold lapsed sells directly from
	// on_hand, which the CHECK refuses when the units are gone (errShort).
	// $1 order id, $2 now, $3 payment intent, $4 amount_total, $5 email,
	// $6 name, $7 phone, $8 ship name, $9 line1, $10 line2, $11 city,
	// $12 state, $13 postal code, $14 country, $15 address_check,
	// $16 JSON list of mail kinds.
	sellSQL = `WITH cur AS (
  SELECT id, hold_state AS was FROM orders
  WHERE id = $1 AND hold_state IN ('held', 'released') AND status IN ('pending', 'expired') FOR UPDATE
), o AS (
  UPDATE orders SET status = 'paid', hold_state = 'sold', number = nextval('order_no'), paid_at = $2::timestamptz, updated_at = $2::timestamptz,
    payment_intent = $3, paid_amount = $4, email = $5, name = $6, phone = $7, ship_name = $8, ship_line1 = $9, ship_line2 = $10,
    ship_city = $11, ship_state = $12, ship_postal_code = $13, ship_country = $14, address_check = $15::boolean
  FROM cur WHERE orders.id = cur.id
  RETURNING orders.id, orders.cart_id, cur.was
), n AS (
  SELECT l.product_id, l.variant_key, sum(l.qty)::int AS q FROM order_lines l JOIN o ON l.order_id = o.id
  WHERE l.tracked GROUP BY l.product_id, l.variant_key
), lk AS (
  SELECT s.product_id, s.variant_key FROM stock s JOIN n USING (product_id, variant_key)
  ORDER BY s.product_id, s.variant_key FOR UPDATE OF s
), st AS (
  UPDATE stock s SET on_hand = s.on_hand - n.q, reserved = s.reserved - CASE WHEN o.was = 'held' THEN n.q ELSE 0 END, updated_at = $2::timestamptz
  FROM n, o
  WHERE s.product_id = n.product_id AND s.variant_key = n.variant_key AND s.tracked AND (SELECT count(*) FROM lk) >= 0
  RETURNING 1
), m AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT k, o.id, k || ':' || o.id, $2::timestamptz, $2::timestamptz FROM o, jsonb_array_elements_text($16::jsonb) AS k
  ON CONFLICT (dedupe) DO NOTHING
  RETURNING 1
), c AS (
  DELETE FROM cart_lines WHERE cart_id IN (SELECT cart_id FROM o WHERE was = 'held' AND cart_id <> '')
  RETURNING 1
)
SELECT jsonb_build_object('outcome', (SELECT CASE WHEN was = 'held' THEN 'sold' ELSE 'late_sold' END FROM o))`

	// paidShortSQL records a payment that arrived after the hold lapsed and
	// the units were gone. $1 order id, $2 now, $3 payment intent, $4 amount,
	// $5..$14 as sellSQL $5..$14, $15 address_check, $16 mail kinds.
	paidShortSQL = `WITH o AS (
  UPDATE orders SET status = 'paid_short', hold_state = 'none', number = nextval('order_no'), paid_at = $2::timestamptz, updated_at = $2::timestamptz,
    payment_intent = $3, paid_amount = $4, email = $5, name = $6, phone = $7, ship_name = $8, ship_line1 = $9, ship_line2 = $10,
    ship_city = $11, ship_state = $12, ship_postal_code = $13, ship_country = $14, address_check = $15::boolean
  WHERE id = $1 AND hold_state = 'released' AND status = 'expired'
  RETURNING id
), m AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT k, o.id, k || ':' || o.id, $2::timestamptz, $2::timestamptz FROM o, jsonb_array_elements_text($16::jsonb) AS k
  ON CONFLICT (dedupe) DO NOTHING
  RETURNING 1
)
SELECT jsonb_build_object('changed', EXISTS (SELECT 1 FROM o))`

	reHoldSQL = `WITH cur AS (
  SELECT id FROM orders WHERE id = $1 AND hold_state = 'released' AND status = 'expired' FOR UPDATE
), n AS (
  SELECT l.product_id, l.variant_key, sum(l.qty)::int AS q FROM order_lines l JOIN cur ON l.order_id = cur.id
  WHERE l.tracked GROUP BY l.product_id, l.variant_key
), lk AS (
  SELECT s.product_id, s.variant_key FROM stock s JOIN n USING (product_id, variant_key)
  ORDER BY s.product_id, s.variant_key FOR UPDATE OF s
), r AS (
  UPDATE stock s SET reserved = s.reserved + n.q, updated_at = $3::timestamptz
  FROM n
  WHERE s.product_id = n.product_id AND s.variant_key = n.variant_key AND s.tracked AND (SELECT count(*) FROM lk) >= 0
  RETURNING 1
), o AS (
  UPDATE orders SET status = 'pending', hold_state = 'held', hold_until = $2::timestamptz, updated_at = $3::timestamptz
  FROM cur WHERE orders.id = cur.id
  RETURNING orders.id
)
SELECT jsonb_build_object('held', EXISTS (SELECT 1 FROM o), 'moved', (SELECT count(*) FROM r))`
)

// releaseWith builds a releasing statement: update is the UPDATE that
// releases the orders (named o), nowArg the number of its time argument and
// result the final SELECT.
func releaseWith(update, nowArg, result string) string {
	return "WITH o AS (\n  " + update + "\n)" + strings.Replace(releaseTail, "%NOW%", nowArg, 1) + result
}

var (
	releaseStmt     = releaseWith(releaseSQL, "3", releasedFlag)
	releaseCartStmt = releaseWith(releaseCartSQL, "2", releasedList)
	expireStmt      = releaseWith(expireSQL, "1", releasedList)
)

// hostText is the message of a host error, "" for any other error.
func hostText(err error) string {
	var he *sdk.HostError
	if errors.As(err, &he) {
		return he.Message
	}
	return ""
}

// stockRefused reports the CHECK of the stock table refusing a statement.
func stockRefused(err error) bool {
	m := hostText(err)
	return strings.Contains(m, "check constraint") && strings.Contains(m, "stock")
}

// cartHeld reports the one-hold-per-cart index refusing a second hold.
func cartHeld(err error) bool {
	m := hostText(err)
	return strings.Contains(m, "duplicate key") && strings.Contains(m, "orders_one_hold")
}

// deadlocked reports Postgres picking this statement as a deadlock victim.
func deadlocked(err error) bool { return strings.Contains(hostText(err), "deadlock detected") }

// retryDeadlock runs fn, once more when the first run was a deadlock victim.
// The statement left nothing behind, so the retry is safe.
func retryDeadlock(fn func() error) error {
	err := fn()
	if deadlocked(err) {
		err = fn()
	}
	return err
}

// reserveOrder holds the stock of every line and writes the order and its
// lines, in one statement. A short line (or a line without a stock row when
// untracked sales are off) returns errShort with nothing written.
func reserveOrder(o newOrder) (int64, error) {
	lines := make([]holdLine, len(o.Lines))
	for i, l := range o.Lines {
		l.Pos = i + 1
		lines[i] = l
	}
	linesJSON, err := json.Marshal(lines)
	if err != nil {
		return 0, err
	}
	confirms := o.Confirms
	if confirms == nil {
		confirms = []confirm{}
	}
	confirmsJSON, err := json.Marshal(confirms)
	if err != nil {
		return 0, err
	}
	pickupJSON, err := json.Marshal(o.Pickup)
	if err != nil {
		return 0, err
	}
	var res struct {
		ID *int64 `json:"id"`
	}
	err = retryDeadlock(func() error {
		res.ID = nil
		return dbJSON(reserveSQL, &res, o.Token, o.CartID, o.Method, o.ZoneID, o.RateKey, o.RateName, o.PickupID, string(pickupJSON),
			o.Country, o.Region, o.Currency, o.Items, o.Shipping, o.Total, o.TaxIncl, string(confirmsJSON),
			stamp(o.HoldUntil), stamp(now()), o.Untracked, string(linesJSON))
	})
	switch {
	case stockRefused(err):
		return 0, errShort
	case cartHeld(err):
		return 0, errCartHeld
	case err != nil:
		return 0, err
	case res.ID == nil:
		return 0, errShort
	}
	return *res.ID, nil
}

// releaseHold frees the units of a held order and marks it expired. A session
// id limits it to that session being the order's current one, so an event for
// a replaced session changes nothing; "" releases whatever session is current.
// It reports whether this call released the hold.
func releaseHold(orderID int64, sessionID string) (bool, error) {
	var res struct {
		Released bool `json:"released"`
	}
	err := retryDeadlock(func() error { return dbJSON(releaseStmt, &res, orderID, sessionID, stamp(now())) })
	return res.Released, err
}

// releaseCartPending releases every held pending order of a cart and returns
// the Stripe sessions that were open on them.
func releaseCartPending(cartID string) ([]string, error) {
	var res struct {
		Sessions []string `json:"sessions"`
	}
	err := retryDeadlock(func() error { return dbJSON(releaseCartStmt, &res, cartID, stamp(now())) })
	return res.Sessions, err
}

// expired is what one pass of expireHolds released.
type expired struct {
	Count    int      `json:"count"`
	Sessions []string `json:"sessions"`
}

// expireHolds releases up to limit holds past hold_until, each once: rows
// another run holds are skipped, and a released order never matches again.
func expireHolds(limit int) (expired, error) {
	var res expired
	err := retryDeadlock(func() error { return dbJSON(expireStmt, &res, stamp(now()), limit) })
	return res, err
}

// paidIn is a payment to book: the order it names and what the event carried.
// Lines and totals are never taken from it.
type paidIn struct {
	OrderID                                               int64
	Intent                                                string
	Amount                                                int64
	Email, Name, Phone                                    string
	ShipName, Line1, Line2, City, State, Postal, ShipCtry string
	AddressCheck, OwnerMail                               bool
}

// mailKinds is the queue rows a payment makes. paidShort replaces the new
// order mail of the owner.
func (p paidIn) mailKinds(paidShort bool) string {
	kinds := []string{mailOrderConfirmed}
	if p.OwnerMail {
		if paidShort {
			kinds = append(kinds, mailOwnerPaidShort)
		} else {
			kinds = append(kinds, mailOwnerNewOrder)
		}
		if p.AddressCheck {
			kinds = append(kinds, mailOwnerAddressCheck)
		}
	}
	b, _ := json.Marshal(kinds)
	return string(b)
}

func (p paidIn) args(kinds string) []any {
	return []any{p.OrderID, stamp(now()), p.Intent, p.Amount, p.Email, p.Name, p.Phone, p.ShipName, p.Line1, p.Line2, p.City, p.State, p.Postal, p.ShipCtry, p.AddressCheck, kinds}
}

// Outcomes of sellOrder.
const (
	outcomeSold     = "sold"      // the hold was live
	outcomeLateSold = "late_sold" // the hold had lapsed and the units were free
	outcomeNoop     = "noop"      // already paid, or not an order that can be paid
)

// sellOrder books a payment. errShort means the hold had lapsed and the units
// are gone: the caller then calls markPaidShort.
func sellOrder(p paidIn) (string, error) {
	var res struct {
		Outcome *string `json:"outcome"`
	}
	err := retryDeadlock(func() error { return dbJSON(sellSQL, &res, p.args(p.mailKinds(false))...) })
	switch {
	case stockRefused(err):
		return "", errShort
	case err != nil:
		return "", err
	case res.Outcome == nil:
		return outcomeNoop, nil
	}
	return *res.Outcome, nil
}

// markPaidShort books a payment for units that are gone: status paid_short,
// the owner told once. It reports whether this call changed the order.
func markPaidShort(p paidIn) (bool, error) {
	var res struct {
		Changed bool `json:"changed"`
	}
	err := dbJSON(paidShortSQL, &res, p.args(p.mailKinds(true))...)
	return res.Changed, err
}

// reHold takes the units of a released order again and opens a new hold until
// the given time (the pay step's restart). errShort when they are gone,
// errCartHeld when its cart holds stock for another order, errState when the
// order is not a released one.
func reHold(orderID int64, until time.Time) error {
	var res struct {
		Held bool `json:"held"`
	}
	err := retryDeadlock(func() error { return dbJSON(reHoldSQL, &res, orderID, stamp(until), stamp(now())) })
	switch {
	case stockRefused(err):
		return errShort
	case cartHeld(err):
		return errCartHeld
	case err != nil:
		return err
	case !res.Held:
		return errState
	}
	return nil
}
