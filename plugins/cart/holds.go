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
	// errDiscountUsed is a discount the hold statement refused: used up, or
	// already used by this email. Nothing was written.
	errDiscountUsed = errors.New("discount is used up")
	// errGiftUsed is a gift card whose balance no longer covers the part the
	// hold takes: the gift_cards CHECK refused the statement, nothing was written.
	errGiftUsed = errors.New("gift card balance is used up")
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
	// Oversell is the variant's rule at hold time: "continue" sells past the
	// free units, anything else (including "") is deny.
	Oversell string `json:"oversell"`
	// Discount is the line's share of the order's items discount (largest remainder).
	Discount int64 `json:"discount"`
	// Gift marks a gift card line: the hold writes one inactive card per unit.
	// GiftSendAt is when the code goes out (RFC 3339 UTC), empty at payment.
	Gift       bool   `json:"gift"`
	GiftTo     string `json:"gift_to"`
	GiftMsg    string `json:"gift_msg"`
	GiftSendAt string `json:"gift_send_at"`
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
	Subject                                          string // the access subject of a signed-in buyer, "" for a guest
	ZoneID, PickupID                                 *int64
	RateKey, RateName                                string
	Pickup                                           orderPickup
	Items, Shipping, Total, TaxIncl                  int64
	DiscountID                                       *int64 // nil without a discount
	DiscountCode, CheckoutEmail, EmailHash           string // EmailHash only for a once-per-email discount
	DiscountTotal                                    int64
	GiftcardID                                       *int64 // nil without a gift card
	GiftcardTotal                                    int64  // the card's part of the total, taken by the hold
	Confirms                                         []confirm
	HoldUntil                                        time.Time
	Untracked                                        bool
	DigitalConsent                                   bool // the buyer ticked the digital content consent
	RemindConsent                                    bool // the buyer ticked the one reminder box
	ReviewConsent, NewsConsent                       bool // the review request and newsletter ticks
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
	// $20 lines JSON, $21 discount id (NULL without one), $22 discount code,
	// $23 discount total, $24 checkout email, $25 email hash ('' is NULL),
	// $26 digital consent time ('' is NULL), $27 gift card id (NULL without
	// one), $28 the card's part of the total, $29 the reminder consent time ('' is NULL).
	// The card part is taken by gt, an UPDATE that is not guarded by the balance:
	// it subtracts, and the CHECK (balance >= 0) of gift_cards aborts the whole
	// statement on an overdraft, as a deny stock line does, so a refused card
	// writes no stock, no discount use and no order. gt runs after the stock
	// rows are locked and only when the discount was taken, so a refused
	// discount never touches the card; ok does not wait for gt, so a gated-out
	// gt leaves no discount increment behind.
	// A gift card line writes one gift_cards row per unit in gc: no code hash and
	// balance 0, so the card is inactive until payment (the code is minted when
	// it is sent). $11 is its currency and $18 its creation time and, for a line
	// without a send time, its send time.
	// A discount is taken by the guarded UPDATE du: it re-checks the latest
	// version of the row after the lock, so 20 parallel holds on a one-use code
	// give one winner (a count of discount_uses would not see a concurrent
	// insert under READ COMMITTED). du waits for lk, so stock rows are locked
	// before the discount row, as in every release. A refused discount writes
	// no stock, no order and no line. A continue line the free units cover is held like a deny
	// line. One they do not cover holds nothing and is marked back-ordered; its
	// stock row stays as it is. A deny line over the free units still trips the
	// CHECK of the stock table, which aborts the whole statement.
	reserveSQL = `WITH v AS (
  SELECT * FROM jsonb_to_recordset($20::jsonb) AS x(pos int, product_id text, variant_key text, name text, variant_label text, sku text, tax_code text, unit bigint, qty int, weight_g int, no_withdrawal boolean, oversell text, discount bigint, gift boolean, gift_to text, gift_msg text, gift_send_at text)
), need AS (
  SELECT product_id, variant_key, sum(qty)::int AS q, COALESCE(bool_or(oversell = 'continue'), false) AS cont FROM v GROUP BY product_id, variant_key
), lk AS (
  SELECT s.product_id, s.variant_key FROM stock s JOIN need USING (product_id, variant_key)
  ORDER BY s.product_id, s.variant_key FOR UPDATE OF s
), stk AS (
  SELECT (SELECT count(*) FROM lk) >= 0 AND ($19::boolean OR NOT EXISTS (
    SELECT 1 FROM need WHERE NOT need.cont AND NOT EXISTS (
      SELECT 1 FROM lk WHERE lk.product_id = need.product_id AND lk.variant_key = need.variant_key))) AS go
), du AS (
  UPDATE discounts d SET uses = d.uses + 1
  WHERE d.id = $21::bigint AND (d.max_uses = 0 OR d.uses < d.max_uses) AND (SELECT go FROM stk)
  RETURNING d.id
), ok AS (
  SELECT (SELECT go FROM stk) AND ($21::bigint IS NULL OR EXISTS (SELECT 1 FROM du)) AS go
), gt AS (
  UPDATE gift_cards g SET balance = g.balance - $28::bigint
  WHERE g.id = $27::bigint AND $28::bigint > 0 AND (SELECT go FROM ok)
  RETURNING g.id
), r AS (
  UPDATE stock s SET reserved = s.reserved + need.q, updated_at = $18::timestamptz
  FROM need
  WHERE s.product_id = need.product_id AND s.variant_key = need.variant_key
    AND s.tracked AND (SELECT go FROM ok)
    AND (NOT need.cont OR s.on_hand - s.reserved >= need.q)
  RETURNING s.product_id, s.variant_key
), o AS (
  INSERT INTO orders (token, cart_id, status, hold_state, hold_until, method, zone_id, rate_key, rate_name, pickup_id, pickup,
    country, region, currency, items_total, shipping_total, total, tax_included, confirms, terms_at, created_at, updated_at,
    discount_id, discount_code, discount_total, checkout_email, digital_consent_at, giftcard_id, giftcard_total, remind_consent_at, review_consent_at, news_consent_at, subject)
  SELECT $1, $2, 'pending', 'held', $17::timestamptz, $3, $4::bigint, $5, $6, $7::bigint, $8::jsonb,
    $9, $10, $11, $12, $13, $14, $15, $16::jsonb, $18::timestamptz, $18::timestamptz, $18::timestamptz,
    $21::bigint, $22, $23::bigint, $24, NULLIF($26, '')::timestamptz,
    $27::bigint, COALESCE($28::bigint, 0), NULLIF($29, '')::timestamptz, NULLIF($30, '')::timestamptz, NULLIF($31, '')::timestamptz, $32
  WHERE (SELECT go FROM ok)
  RETURNING id
), l AS (
  INSERT INTO order_lines (order_id, pos, product_id, variant_key, name, variant_label, sku, unit_amount, qty, tax_code, weight_g, tracked, no_withdrawal, backordered, discount)
  SELECT o.id, v.pos, v.product_id, v.variant_key, v.name, v.variant_label, v.sku, v.unit, v.qty, v.tax_code, v.weight_g,
    EXISTS (SELECT 1 FROM r WHERE r.product_id = v.product_id AND r.variant_key = v.variant_key),
    COALESCE(v.no_withdrawal, false),
    COALESCE(v.oversell = 'continue', false)
      AND NOT EXISTS (SELECT 1 FROM r WHERE r.product_id = v.product_id AND r.variant_key = v.variant_key)
      AND (EXISTS (SELECT 1 FROM stock s WHERE s.product_id = v.product_id AND s.variant_key = v.variant_key AND s.tracked)
        OR (NOT $19::boolean AND NOT EXISTS (SELECT 1 FROM stock s WHERE s.product_id = v.product_id AND s.variant_key = v.variant_key))),
    COALESCE(v.discount, 0)
  FROM o, v
  RETURNING 1
), gc AS (
  INSERT INTO gift_cards (initial, balance, currency, order_id, pos, recipient_email, message, send_at, created_at)
  SELECT v.unit, 0, $11, o.id, v.pos, COALESCE(v.gift_to, ''), COALESCE(v.gift_msg, ''),
    COALESCE(NULLIF(v.gift_send_at, '')::timestamptz, $18::timestamptz), $18::timestamptz
  FROM o, v CROSS JOIN generate_series(1, v.qty) WHERE v.gift
  RETURNING 1
), dw AS (
  INSERT INTO discount_uses (order_id, discount_id, email_hash)
  SELECT o.id, $21::bigint, NULLIF($25, '') FROM o WHERE $21::bigint IS NOT NULL
  RETURNING 1
), gtm AS (
  INSERT INTO gift_card_moves (card_id, order_id, delta, reason, at)
  SELECT gt.id, o.id, -$28::bigint, 'spend', $18::timestamptz FROM gt, o
  RETURNING 1
)
SELECT jsonb_build_object('id', (SELECT id FROM o), 'lines', (SELECT count(*) FROM l),
  'discount', ($21::bigint IS NULL OR EXISTS (SELECT 1 FROM du) OR NOT (SELECT go FROM stk)))`

	releaseSQL = `UPDATE orders SET hold_state = 'released', status = 'expired', updated_at = $3::timestamptz
  WHERE id = $1 AND hold_state = 'held' AND ($2 = '' OR stripe_session_id = $2)
  RETURNING id, giftcard_id, giftcard_total`

	// cancelHeldSQL is the owner cancelling a checkout that holds stock: $1
	// order id, $2 now, $3 the Stripe session the caller expired (empty when the
	// order had none). It cancels only that session's checkout: a buyer who
	// opened a new one meanwhile keeps it. The units go back in the same statement.
	cancelHeldSQL = `UPDATE orders SET hold_state = 'released', status = 'cancelled', cancelled_at = $2::timestamptz, updated_at = $2::timestamptz
  WHERE id = $1 AND status = 'pending' AND hold_state = 'held' AND stripe_session_id IS NOT DISTINCT FROM NULLIF($3::text, '')
  RETURNING id, giftcard_id, giftcard_total`

	releaseCartSQL = `UPDATE orders SET hold_state = 'released', status = 'expired', updated_at = $2::timestamptz
  WHERE cart_id = $1 AND status = 'pending' AND hold_state = 'held'
  RETURNING id, stripe_session_id, giftcard_id, giftcard_total`

	expireSQL = `UPDATE orders SET hold_state = 'released', status = 'expired', updated_at = $1::timestamptz
  FROM (SELECT id FROM orders WHERE hold_state = 'held' AND hold_until <= $1::timestamptz
    ORDER BY hold_until, id LIMIT $2 FOR UPDATE SKIP LOCKED) due
  WHERE orders.id = due.id
  RETURNING orders.id, orders.stripe_session_id, orders.giftcard_id, orders.giftcard_total`

	// releaseTail frees the tracked units of the orders o released ($%NOW%
	// is the time) and gives their discount uses back: the use row goes and
	// discounts.uses drops, after the stock rows are locked (as in reserveSQL).
	// The card part each order took goes back to its card the same way, one
	// release move per order, with the parts of one batch added per card. A
	// released order never matches the releasing UPDATE again, so a part goes
	// back once.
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
), du AS (
  DELETE FROM discount_uses x USING o WHERE x.order_id = o.id RETURNING x.discount_id
), dd AS (
  UPDATE discounts d SET uses = GREATEST(d.uses - c.n, 0)
  FROM (SELECT discount_id, count(*)::int AS n FROM du GROUP BY discount_id) c
  WHERE d.id = c.discount_id AND (SELECT count(*) FROM lk) >= 0
  RETURNING 1
), gr AS (
  UPDATE gift_cards g SET balance = g.balance + c.amt
  FROM (SELECT giftcard_id, sum(giftcard_total) AS amt FROM o WHERE giftcard_total > 0 GROUP BY giftcard_id) c
  WHERE g.id = c.giftcard_id AND (SELECT count(*) FROM lk) >= 0
  RETURNING g.id
), grm AS (
  INSERT INTO gift_card_moves (card_id, order_id, delta, reason, at)
  SELECT o.giftcard_id, o.id, o.giftcard_total, 'release', $%NOW%::timestamptz
  FROM o WHERE o.giftcard_total > 0 AND EXISTS (SELECT 1 FROM gr WHERE gr.id = o.giftcard_id)
  RETURNING 1
)
`

	releasedFlag = `SELECT jsonb_build_object('released', EXISTS (SELECT 1 FROM o))`
	releasedList = `SELECT jsonb_build_object('count', (SELECT count(*) FROM o),
  'sessions', COALESCE((SELECT jsonb_agg(stripe_session_id) FROM o WHERE stripe_session_id IS NOT NULL), '[]'::jsonb))`

	// sellSQL turns a paid order into a sale. A held order moves its units
	// from reserved to sold; an order whose hold lapsed sells directly from
	// on_hand, which the CHECK refuses when the units are gone (errShort).
	// $1 order id, $2 now, $3 payment intent ('' for an order a gift card pays
	// whole: its event says so), $4 amount_total, $5 email, $6 name, $7 phone, $8 ship name, $9 line1, $10 line2, $11 city,
	// $12 state, $13 postal code, $14 country, $15 address_check,
	// $16 JSON list of mail kinds, $17 email hash ('' is NULL), $18 download
	// limit, $19 download days, $20 gift card validity in months (0 never
	// expires). A gift card of the order is activated in the same statement: its
	// balance becomes its initial amount, one sale move is written and its send
	// mail is queued for its send time (the code is minted when it is sent); a
	// card that has a sale move is left alone, so a replay changes nothing. A
	// digital line mints one downloads row per file
	// (at most 5) in the same statement and queues download_ready when it did;
	// token_hash is the hash of dlToken, computed here the same way. A paid order
	// keeps its discount use; when the hold had lapsed the use was given back
	// and is taken again without the cap: the money is already taken (plan D3).
	// The same holds for the card part of a lapsed hold: gt takes it again with no
	// balance guard, and the CHECK of gift_cards aborts the statement when the
	// balance is gone (the caller books paid_short, which takes nothing from the card).
	sellSQL = `WITH cur AS (
  SELECT id, hold_state AS was FROM orders
  WHERE id = $1 AND hold_state IN ('held', 'released') AND status IN ('pending', 'expired') FOR UPDATE
), o AS (
  UPDATE orders SET status = 'paid', hold_state = 'sold', number = nextval('order_no'), paid_at = $2::timestamptz, updated_at = $2::timestamptz,
    payment_intent = $3, paid_amount = $4, email = $5, name = $6, phone = $7, ship_name = $8, ship_line1 = $9, ship_line2 = $10,
    ship_city = $11, ship_state = $12, ship_postal_code = $13, ship_country = $14, address_check = $15::boolean
  FROM cur WHERE orders.id = cur.id
  RETURNING orders.id, orders.cart_id, orders.number, orders.discount_id, orders.token, orders.giftcard_id, orders.giftcard_total, cur.was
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
  RETURNING s.product_id, s.variant_key
), du AS (
  INSERT INTO discount_uses (order_id, discount_id, email_hash)
  SELECT o.id, o.discount_id, NULLIF($17, '') FROM o WHERE o.discount_id IS NOT NULL
  ON CONFLICT DO NOTHING
  RETURNING discount_id
), dc AS (
  UPDATE discounts d SET uses = d.uses + c.n
  FROM (SELECT discount_id, count(*)::int AS n FROM du GROUP BY discount_id) c
  WHERE d.id = c.discount_id AND (SELECT count(*) FROM lk) >= 0
  RETURNING 1
), gt AS (
  UPDATE gift_cards g SET balance = g.balance - o.giftcard_total FROM o
  WHERE g.id = o.giftcard_id AND o.giftcard_total > 0 AND o.was = 'released' AND (SELECT count(*) FROM lk) >= 0
  RETURNING g.id, o.id AS order_id, o.giftcard_total AS amt
), gtm AS (
  INSERT INTO gift_card_moves (card_id, order_id, delta, reason, at)
  SELECT id, order_id, -amt, 'spend', $2::timestamptz FROM gt
  RETURNING 1
), mv AS (
  INSERT INTO stock_moves (product_id, variant_key, delta, reason, ref, actor, at)
  SELECT st.product_id, st.variant_key, -n.q, 'sale', (SELECT number FROM o)::text, 'system', $2::timestamptz
  FROM st JOIN n ON n.product_id = st.product_id AND n.variant_key = st.variant_key
  RETURNING 1
), dl AS (
  INSERT INTO downloads (order_id, pos, media_id, token_hash, max_uses, until)
  SELECT o.id, l.pos, f.media_id,
    encode(sha256(convert_to(left(encode(sha256(convert_to('cart-dl:' || o.token || ':' || l.pos || ':' || f.media_id, 'UTF8')), 'hex'), 32), 'UTF8')), 'hex'),
    $18::int, $2::timestamptz + make_interval(days => $19::int)
  FROM o JOIN order_lines l ON l.order_id = o.id
  JOIN variants v ON v.product_id = l.product_id AND v.key = l.variant_key AND v.kind = 'digital'
  CROSS JOIN LATERAL jsonb_array_elements_text(v.files) WITH ORDINALITY AS f(media_id, n)
  WHERE f.n <= 5
  ON CONFLICT (order_id, pos, media_id) DO NOTHING
  RETURNING 1
), m AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT k.k, o.id, k.k || ':' || o.id, $2::timestamptz, $2::timestamptz
  FROM o, (SELECT jsonb_array_elements_text($16::jsonb) UNION ALL SELECT 'download_ready' WHERE EXISTS (SELECT 1 FROM dl)) AS k(k)
  ON CONFLICT (dedupe) DO NOTHING
  RETURNING 1
), ga AS (
  UPDATE gift_cards g SET balance = g.initial,
    expires_at = CASE WHEN $20::int > 0 THEN $2::timestamptz + make_interval(months => $20::int) END
  FROM o WHERE g.order_id = o.id AND g.balance = 0
    AND NOT EXISTS (SELECT 1 FROM gift_card_moves x WHERE x.card_id = g.id AND x.reason = 'sale')
  RETURNING g.id, g.initial, g.send_at, g.order_id
), gm AS (
  INSERT INTO gift_card_moves (card_id, order_id, delta, reason, at)
  SELECT id, order_id, initial, 'sale', $2::timestamptz FROM ga
  RETURNING 1
), gq AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT 'gift_card_sent', ga.order_id, 'gift_card_sent:' || ga.order_id || ':' || ga.id, GREATEST(ga.send_at, $2::timestamptz), $2::timestamptz FROM ga
  UNION ALL
  SELECT 'gift_card_receipt', o.id, 'gift_card_receipt:' || o.id, $2::timestamptz, $2::timestamptz FROM o WHERE EXISTS (SELECT 1 FROM ga)
  ON CONFLICT (dedupe) DO NOTHING
  RETURNING 1
), eq AS (
  INSERT INTO event_queue (name, order_id, ref_id, key, created_at)
  SELECT '` + evPurchase + `', o.id, 1, '` + evPurchase + `-' || o.id || '-1', $2::timestamptz FROM o
  ON CONFLICT (key) DO NOTHING
  RETURNING 1
), ev AS (
  INSERT INTO order_events (order_id, at, actor, kind, text) SELECT o.id, $2::timestamptz, CASE WHEN $3 = '' THEN 'system' ELSE 'stripe' END, 'payment',
    CASE WHEN $3 = '' THEN 'paid by gift card ' || o.giftcard_total ELSE 'paid ' || $4::bigint END FROM o
  RETURNING 1
), c AS (
  DELETE FROM cart_lines WHERE cart_id IN (SELECT cart_id FROM o WHERE was = 'held' AND cart_id <> '')
  RETURNING 1
), rm AS (
  DELETE FROM reminders WHERE cart_id IN (SELECT cart_id FROM o WHERE cart_id <> '') AND unsubscribed_at IS NULL
  RETURNING 1
)
SELECT jsonb_build_object('outcome', (SELECT CASE WHEN was = 'held' THEN 'sold' ELSE 'late_sold' END FROM o))`

	// paidShortSQL records a payment that arrived after the hold lapsed and
	// the units were gone. $1 order id, $2 now, $3 payment intent, $4 amount,
	// $5..$14 as sellSQL $5..$14, $15 address_check, $16 mail kinds, $17 email
	// hash, $18, $19 and $20 as sellSQL (downloads are minted and gift cards activated the same way). The discount use is booked like a late sale.
	paidShortSQL = `WITH o AS (
  UPDATE orders SET status = 'paid_short', hold_state = 'none', number = nextval('order_no'), paid_at = $2::timestamptz, updated_at = $2::timestamptz,
    payment_intent = $3, paid_amount = $4, email = $5, name = $6, phone = $7, ship_name = $8, ship_line1 = $9, ship_line2 = $10,
    ship_city = $11, ship_state = $12, ship_postal_code = $13, ship_country = $14, address_check = $15::boolean
  WHERE id = $1 AND hold_state = 'released' AND status = 'expired'
  RETURNING id, token, cart_id, discount_id, giftcard_total
), du AS (
  INSERT INTO discount_uses (order_id, discount_id, email_hash)
  SELECT o.id, o.discount_id, NULLIF($17, '') FROM o WHERE o.discount_id IS NOT NULL
  ON CONFLICT DO NOTHING
  RETURNING discount_id
), dc AS (
  UPDATE discounts d SET uses = d.uses + c.n
  FROM (SELECT discount_id, count(*)::int AS n FROM du GROUP BY discount_id) c
  WHERE d.id = c.discount_id
  RETURNING 1
), dl AS (
  INSERT INTO downloads (order_id, pos, media_id, token_hash, max_uses, until)
  SELECT o.id, l.pos, f.media_id,
    encode(sha256(convert_to(left(encode(sha256(convert_to('cart-dl:' || o.token || ':' || l.pos || ':' || f.media_id, 'UTF8')), 'hex'), 32), 'UTF8')), 'hex'),
    $18::int, $2::timestamptz + make_interval(days => $19::int)
  FROM o JOIN order_lines l ON l.order_id = o.id
  JOIN variants v ON v.product_id = l.product_id AND v.key = l.variant_key AND v.kind = 'digital'
  CROSS JOIN LATERAL jsonb_array_elements_text(v.files) WITH ORDINALITY AS f(media_id, n)
  WHERE f.n <= 5
  ON CONFLICT (order_id, pos, media_id) DO NOTHING
  RETURNING 1
), m AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT k.k, o.id, k.k || ':' || o.id, $2::timestamptz, $2::timestamptz
  FROM o, (SELECT jsonb_array_elements_text($16::jsonb) UNION ALL SELECT 'download_ready' WHERE EXISTS (SELECT 1 FROM dl)) AS k(k)
  ON CONFLICT (dedupe) DO NOTHING
  RETURNING 1
), ga AS (
  UPDATE gift_cards g SET balance = g.initial,
    expires_at = CASE WHEN $20::int > 0 THEN $2::timestamptz + make_interval(months => $20::int) END
  FROM o WHERE g.order_id = o.id AND o.giftcard_total = 0 AND g.balance = 0
    AND NOT EXISTS (SELECT 1 FROM gift_card_moves x WHERE x.card_id = g.id AND x.reason = 'sale')
  RETURNING g.id, g.initial, g.send_at, g.order_id
), gm AS (
  INSERT INTO gift_card_moves (card_id, order_id, delta, reason, at)
  SELECT id, order_id, initial, 'sale', $2::timestamptz FROM ga
  RETURNING 1
), gq AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT 'gift_card_sent', ga.order_id, 'gift_card_sent:' || ga.order_id || ':' || ga.id, GREATEST(ga.send_at, $2::timestamptz), $2::timestamptz FROM ga
  UNION ALL
  SELECT 'gift_card_receipt', o.id, 'gift_card_receipt:' || o.id, $2::timestamptz, $2::timestamptz FROM o WHERE EXISTS (SELECT 1 FROM ga)
  ON CONFLICT (dedupe) DO NOTHING
  RETURNING 1
), eq AS (
  INSERT INTO event_queue (name, order_id, ref_id, key, created_at)
  SELECT '` + evPurchase + `', o.id, 1, '` + evPurchase + `-' || o.id || '-1', $2::timestamptz FROM o
  ON CONFLICT (key) DO NOTHING
  RETURNING 1
), ev AS (
  INSERT INTO order_events (order_id, at, actor, kind, text) SELECT o.id, $2::timestamptz, 'stripe', 'payment', 'paid ' || $4::bigint FROM o
  RETURNING 1
), rm AS (
  DELETE FROM reminders WHERE cart_id IN (SELECT cart_id FROM o WHERE cart_id <> '') AND unsubscribed_at IS NULL
  RETURNING 1
)
SELECT jsonb_build_object('changed', EXISTS (SELECT 1 FROM o))`

	// reHoldSQL: $1 order id, $2 hold until, $3 now, $4 email hash ('' is NULL).
	// An order with a discount takes its use again under the same guarded
	// UPDATE as reserveSQL; when the guard refuses, nothing changes. An order
	// with a card part takes it again the way reserveSQL does: gt subtracts
	// after the stock rows are locked and once the discount was taken, and the
	// CHECK of gift_cards aborts the statement on an overdraft.
	reHoldSQL = `WITH cur AS (
  SELECT id, discount_id, giftcard_id, giftcard_total FROM orders WHERE id = $1 AND hold_state = 'released' AND status = 'expired' FOR UPDATE
), n AS (
  SELECT l.product_id, l.variant_key, sum(l.qty)::int AS q, COALESCE(bool_or(va.oversell = 'continue'), false) AS cont
  FROM order_lines l JOIN cur ON l.order_id = cur.id
  LEFT JOIN variants va ON va.product_id = l.product_id AND va.key = l.variant_key
  WHERE l.tracked GROUP BY l.product_id, l.variant_key
), lk AS (
  SELECT s.product_id, s.variant_key FROM stock s JOIN n USING (product_id, variant_key)
  ORDER BY s.product_id, s.variant_key FOR UPDATE OF s
), du AS (
  UPDATE discounts d SET uses = d.uses + 1 FROM cur
  WHERE d.id = cur.discount_id AND (d.max_uses = 0 OR d.uses < d.max_uses) AND (SELECT count(*) FROM lk) >= 0
  RETURNING d.id
), ok AS (
  SELECT cur.discount_id IS NULL OR EXISTS (SELECT 1 FROM du) AS go FROM cur
), gt AS (
  UPDATE gift_cards g SET balance = g.balance - cur.giftcard_total FROM cur
  WHERE g.id = cur.giftcard_id AND cur.giftcard_total > 0 AND (SELECT count(*) FROM lk) >= 0 AND (SELECT go FROM ok)
  RETURNING g.id, cur.id AS order_id, cur.giftcard_total AS amt
), r AS (
  UPDATE stock s SET reserved = s.reserved + n.q, updated_at = $3::timestamptz
  FROM n
  WHERE s.product_id = n.product_id AND s.variant_key = n.variant_key AND s.tracked AND (SELECT count(*) FROM lk) >= 0
    AND (SELECT go FROM ok)
    AND (NOT n.cont OR s.on_hand - s.reserved >= n.q)
  RETURNING s.product_id, s.variant_key
), u AS (
  UPDATE order_lines l SET tracked = EXISTS (SELECT 1 FROM r WHERE r.product_id = l.product_id AND r.variant_key = l.variant_key),
    backordered = l.backordered OR (
      EXISTS (SELECT 1 FROM variants va WHERE va.product_id = l.product_id AND va.key = l.variant_key AND va.oversell = 'continue')
      AND NOT EXISTS (SELECT 1 FROM r WHERE r.product_id = l.product_id AND r.variant_key = l.variant_key)
      AND EXISTS (SELECT 1 FROM stock s WHERE s.product_id = l.product_id AND s.variant_key = l.variant_key AND s.tracked))
  FROM cur WHERE l.order_id = cur.id AND l.tracked AND (SELECT go FROM ok)
), o AS (
  UPDATE orders SET status = 'pending', hold_state = 'held', hold_until = $2::timestamptz, updated_at = $3::timestamptz
  FROM cur WHERE orders.id = cur.id AND (SELECT go FROM ok)
  RETURNING orders.id
), dw AS (
  INSERT INTO discount_uses (order_id, discount_id, email_hash)
  SELECT o.id, cur.discount_id, NULLIF($4, '') FROM o JOIN cur ON cur.id = o.id WHERE cur.discount_id IS NOT NULL
  RETURNING 1
), gtm AS (
  INSERT INTO gift_card_moves (card_id, order_id, delta, reason, at)
  SELECT id, order_id, -amt, 'spend', $3::timestamptz FROM gt
  RETURNING 1
)
SELECT jsonb_build_object('held', EXISTS (SELECT 1 FROM o), 'moved', (SELECT count(*) FROM r),
  'discount', COALESCE((SELECT go FROM ok), true))`
)

// releaseWith builds a releasing statement: update is the UPDATE that
// releases the orders (named o), nowArg the number of its time argument and
// result the final SELECT.
func releaseWith(update, nowArg, result string) string {
	return "WITH o AS (\n  " + update + "\n)" + strings.ReplaceAll(releaseTail, "%NOW%", nowArg) + result
}

var (
	releaseStmt     = releaseWith(releaseSQL, "3", releasedFlag)
	cancelHeldStmt  = releaseWith(cancelHeldSQL, "2", releasedFlag)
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

// giftRefused reports the CHECK of the gift_cards table refusing a statement:
// the card's balance no longer covers the part to take.
func giftRefused(err error) bool {
	m := hostText(err)
	return strings.Contains(m, "check constraint") && strings.Contains(m, "gift_cards")
}

// stockRefused reports the CHECK of the stock table refusing a statement.
func stockRefused(err error) bool {
	m := hostText(err)
	return strings.Contains(m, "check constraint") && strings.Contains(m, "stock")
}

// discountOnceRefused reports the unique index (discount_id, email_hash)
// refusing a second use of a once-per-email discount.
func discountOnceRefused(err error) bool {
	m := hostText(err)
	return strings.Contains(m, "duplicate key") && strings.Contains(m, "discount_uses_once")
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
	consentAt := ""
	if o.DigitalConsent {
		consentAt = stamp(now())
	}
	remindAt := ""
	if o.RemindConsent {
		remindAt = stamp(now())
	}
	reviewAt, newsAt := "", ""
	if o.ReviewConsent {
		reviewAt = stamp(now())
	}
	if o.NewsConsent {
		newsAt = stamp(now())
	}
	var res struct {
		ID       *int64 `json:"id"`
		Discount *bool  `json:"discount"`
	}
	err = retryDeadlock(func() error {
		res.ID, res.Discount = nil, nil
		return dbJSON(reserveSQL, &res, o.Token, o.CartID, o.Method, o.ZoneID, o.RateKey, o.RateName, o.PickupID, string(pickupJSON),
			o.Country, o.Region, o.Currency, o.Items, o.Shipping, o.Total, o.TaxIncl, string(confirmsJSON),
			stamp(o.HoldUntil), stamp(now()), o.Untracked, string(linesJSON),
			o.DiscountID, o.DiscountCode, o.DiscountTotal, o.CheckoutEmail, o.EmailHash, consentAt, o.GiftcardID, o.GiftcardTotal, remindAt, reviewAt, newsAt, o.Subject)
	})
	switch {
	case discountOnceRefused(err):
		return 0, errDiscountUsed
	case stockRefused(err):
		return 0, errShort
	case giftRefused(err):
		return 0, errGiftUsed
	case cartHeld(err):
		return 0, errCartHeld
	case err != nil:
		return 0, err
	case res.ID == nil && res.Discount != nil && !*res.Discount:
		return 0, errDiscountUsed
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

// cancelHeld cancels a held checkout and frees its units, when it still
// carries session (the one the caller expired). It reports whether this call
// did it.
func cancelHeld(orderID int64, session string) (bool, error) {
	var res struct {
		Released bool `json:"released"`
	}
	err := retryDeadlock(func() error { return dbJSON(cancelHeldStmt, &res, orderID, stamp(now()), session) })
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
	EmailHash                                             string // only for a once-per-email discount
	DownloadLimit, DownloadDays                           int    // what a digital line mints
	ExpiryMonths                                          int    // validity of a gift card, 0 for none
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
	return []any{p.OrderID, stamp(now()), p.Intent, p.Amount, p.Email, p.Name, p.Phone, p.ShipName, p.Line1, p.Line2, p.City, p.State, p.Postal, p.ShipCtry, p.AddressCheck, kinds, p.EmailHash, p.DownloadLimit, p.DownloadDays, p.ExpiryMonths}
}

// Outcomes of sellOrder.
const (
	outcomeSold     = "sold"      // the hold was live
	outcomeLateSold = "late_sold" // the hold had lapsed and the units were free
	outcomeNoop     = "noop"      // already paid, or not an order that can be paid
)

// sellOrder books a payment. errShort means the hold had lapsed and the units
// or the card balance are gone: the caller then calls markPaidShort.
func sellOrder(p paidIn) (string, error) {
	outcome, err := bookSale(p)
	if err == nil && outcome != outcomeNoop {
		drainEvents(drainInline)
	}
	return outcome, err
}

// bookSale is sellOrder without the drain, for a caller that still has a host
// call to make: an emit is dropped when the call fails after it, so the drain
// goes last.
func bookSale(p paidIn) (string, error) {
	var res struct {
		Outcome *string `json:"outcome"`
	}
	err := retryDeadlock(func() error { return dbJSON(sellSQL, &res, p.args(p.mailKinds(false))...) })
	switch {
	case stockRefused(err), giftRefused(err):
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
	if err == nil && res.Changed {
		drainEvents(drainInline)
	}
	return res.Changed, err
}

// reHold takes the units of a released order again and opens a new hold until
// the given time (the pay step's restart). errShort when they are gone,
// errCartHeld when its cart holds stock for another order, errState when the
// order is not a released one, errDiscountUsed when the order's discount has
// been used up meanwhile, errGiftUsed when the order's gift card no longer covers
// its part. emailHash is the order's hash for a once-per-email
// discount, "" otherwise.
func reHold(orderID int64, until time.Time, emailHash string) error {
	var res struct {
		Held     bool  `json:"held"`
		Discount *bool `json:"discount"`
	}
	err := retryDeadlock(func() error {
		res.Held, res.Discount = false, nil
		return dbJSON(reHoldSQL, &res, orderID, stamp(until), stamp(now()), emailHash)
	})
	switch {
	case discountOnceRefused(err):
		return errDiscountUsed
	case stockRefused(err):
		return errShort
	case giftRefused(err):
		return errGiftUsed
	case cartHeld(err):
		return errCartHeld
	case err != nil:
		return err
	case res.Discount != nil && !*res.Discount:
		return errDiscountUsed
	case !res.Held:
		return errState
	}
	return nil
}

// settleSQL records a refund and/or a cancel of a paid order in one statement:
// the order (money, status), the units that go back to stock, and the buyer's
// mail. The guard refunded_amount = $2 is the state the caller read before it
// asked Stripe, so two settles of the same state cannot both apply. Units only
// go back for a sold order (a paid_short order never took any) and only for
// tracked lines, at most what the line sold and has not restocked yet (the
// CHECK of order_lines); the stock rows are locked in key order like every
// other stock statement.
//
// $1 order id, $2 refunded_amount before, $3 amount refunded now (0 for a
// cancel with nothing left to give back), $4 now, $5 restock JSON
// [{pos, qty}], $6 cancel, $7 mail kind, $8 the Stripe refund id (empty when
// nothing was refunded), $9 actor (also written on the restock move of each
// key that changed), $10 the part given back to the order's gift card, $11 what
// the card was given back for this order before (the guard, the sum of its
// refund moves), $12 the sold gift card ids to take back (JSON), $13 whether all
// sold gift cards of the order must go. What the card still holds in the order
// is what its spend, release and refund moves leave; $10 never exceeds it.
// refunded_amount stays the Stripe part only. A sold card is taken back
// (disabled) only while it is untouched: balance still the initial one and no
// spend; a requested card that is used refuses the whole statement. The
// untouched sold cards of an order that ends refunded or cancelled go too.
// A cancel needs everything paid, on Stripe and on the card, to be refunded
// after this statement. The refunds row and the timeline event are
// written by the same statement, so a refused guard leaves neither. A refund
// that makes the order refunded, and a cancel, close its downloads (until is
// at most $4); a partial refund leaves them open.
const settleSQL = `WITH want AS (
  SELECT pos, sum(qty)::int AS qty FROM jsonb_to_recordset($5::jsonb) AS x(pos int, qty int) GROUP BY pos
), fin AS (
  SELECT (SELECT status FROM orders WHERE id = $1::bigint) = 'partly_shipped' AND NOT EXISTS (
    SELECT 1 FROM order_lines l WHERE l.order_id = $1::bigint AND GREATEST(0, l.qty - l.restocked
      - CASE WHEN l.tracked AND (SELECT hold_state FROM orders WHERE id = $1::bigint) = 'sold' THEN COALESCE((SELECT w.qty FROM want w WHERE w.pos = l.pos), 0) ELSE 0 END
      - COALESCE((SELECT sum((e->>'qty')::int) FROM fulfilments f, jsonb_array_elements(f.lines) e WHERE f.order_id = l.order_id AND (e->>'pos')::int = l.pos), 0)) > 0) AS v
), o AS (
  UPDATE orders SET refunded_amount = refunded_amount + $3::bigint,
    status = CASE WHEN $6::boolean THEN 'cancelled' WHEN refunded_amount + $3::bigint = COALESCE(paid_amount, 0) AND (SELECT -COALESCE(sum(x.delta), 0) FROM gift_card_moves x WHERE x.order_id = orders.id AND x.card_id = orders.giftcard_id AND x.reason IN ('spend', 'release', 'refund')) - $10::bigint = 0 THEN 'refunded' WHEN fin.v THEN 'shipped' ELSE status END,
    shipped_at = CASE WHEN NOT $6::boolean AND NOT (refunded_amount + $3::bigint = COALESCE(paid_amount, 0) AND (SELECT -COALESCE(sum(x.delta), 0) FROM gift_card_moves x WHERE x.order_id = orders.id AND x.card_id = orders.giftcard_id AND x.reason IN ('spend', 'release', 'refund')) - $10::bigint = 0) AND fin.v
      THEN COALESCE((SELECT max(f.shipped_at) FROM fulfilments f WHERE f.order_id = orders.id), $4::timestamptz) ELSE shipped_at END,
    cancelled_at = CASE WHEN $6::boolean THEN $4::timestamptz ELSE cancelled_at END, updated_at = $4::timestamptz
  FROM fin
  WHERE id = $1::bigint AND refunded_amount = $2::bigint AND refunded_amount + $3::bigint <= COALESCE(paid_amount, 0)
    AND (SELECT COALESCE(sum(x.delta), 0) FROM gift_card_moves x WHERE x.order_id = orders.id AND x.card_id = orders.giftcard_id AND x.reason = 'refund') = $11::bigint AND $10::bigint <= (SELECT -COALESCE(sum(x.delta), 0) FROM gift_card_moves x WHERE x.order_id = orders.id AND x.card_id = orders.giftcard_id AND x.reason IN ('spend', 'release', 'refund'))
    AND NOT EXISTS (SELECT 1 FROM gift_cards g WHERE g.order_id = orders.id AND (g.id IN (SELECT jsonb_array_elements_text($12::jsonb)::bigint) OR $13::boolean)
      AND g.disabled_at IS NULL AND (g.balance <> g.initial OR EXISTS (SELECT 1 FROM gift_card_moves x WHERE x.card_id = g.id AND x.reason = 'spend')))
    AND (($6::boolean AND status IN ('paid', 'paid_short', 'ready', 'refunded') AND refunded_amount + $3::bigint = COALESCE(paid_amount, 0) AND (SELECT -COALESCE(sum(x.delta), 0) FROM gift_card_moves x WHERE x.order_id = orders.id AND x.card_id = orders.giftcard_id AND x.reason IN ('spend', 'release', 'refund')) - $10::bigint = 0)
      OR (NOT $6::boolean AND ($3::bigint > 0 OR $10::bigint > 0) AND status IN ('paid', 'paid_short', 'partly_shipped', 'shipped', 'ready', 'collected')))
  RETURNING id, number, status, hold_state, refunded_amount, giftcard_id
), gcr AS (
  UPDATE gift_cards g SET balance = g.balance + $10::bigint FROM o WHERE g.id = o.giftcard_id AND $10::bigint > 0
  RETURNING g.id
), gcm AS (
  INSERT INTO gift_card_moves (card_id, order_id, delta, reason, at)
  SELECT gcr.id, o.id, $10::bigint, 'refund', $4::timestamptz FROM gcr, o
  RETURNING 1
), tb AS (
  UPDATE gift_cards g SET disabled_at = $4::timestamptz FROM o
  WHERE g.order_id = o.id AND g.disabled_at IS NULL AND g.balance = g.initial
    AND (g.id IN (SELECT jsonb_array_elements_text($12::jsonb)::bigint) OR $13::boolean OR o.status IN ('refunded', 'cancelled'))
    AND NOT EXISTS (SELECT 1 FROM gift_card_moves x WHERE x.card_id = g.id AND x.reason = 'spend')
  RETURNING g.id
), rl AS (
  UPDATE order_lines l SET restocked = l.restocked + want.qty FROM want, o
  WHERE l.order_id = o.id AND l.pos = want.pos AND o.hold_state = 'sold' AND l.tracked AND want.qty > 0
  RETURNING l.product_id, l.variant_key, want.qty
), n AS (
  SELECT product_id, variant_key, sum(qty)::int AS q FROM rl GROUP BY product_id, variant_key
), lk AS (
  SELECT s.product_id, s.variant_key FROM stock s JOIN n USING (product_id, variant_key)
  ORDER BY s.product_id, s.variant_key FOR UPDATE OF s
), st AS (
  UPDATE stock s SET on_hand = s.on_hand + n.q, updated_at = $4::timestamptz FROM n
  WHERE s.product_id = n.product_id AND s.variant_key = n.variant_key AND s.tracked AND (SELECT count(*) FROM lk) >= 0
  RETURNING s.product_id, s.variant_key
), mv AS (
  INSERT INTO stock_moves (product_id, variant_key, delta, reason, ref, actor, at)
  SELECT st.product_id, st.variant_key, n.q, 'restock', COALESCE((SELECT number FROM o)::text, ''), $9::text, $4::timestamptz
  FROM st JOIN n ON n.product_id = st.product_id AND n.variant_key = st.variant_key
  RETURNING 1
), m AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT $7::text, o.id, $7::text || ':' || o.id || CASE WHEN $7::text = 'order_refunded' THEN ':' || (o.refunded_amount + $11::bigint + $10::bigint) ELSE '' END,
    $4::timestamptz, $4::timestamptz FROM o
  ON CONFLICT (dedupe) DO NOTHING
  RETURNING 1
), rf AS (
  INSERT INTO refunds (order_id, amount, stripe_refund_id, source, lines, restocked)
  SELECT o.id, $3::bigint, NULLIF($8::text, ''), 'admin', $5::jsonb, (SELECT COALESCE(sum(qty), 0) FROM rl) FROM o WHERE $3::bigint > 0
  ON CONFLICT (stripe_refund_id) DO NOTHING
  RETURNING id, order_id
), eq AS (
  INSERT INTO event_queue (name, order_id, ref_id, key, created_at)
  SELECT '` + evRefunded + `', rf.order_id, rf.id, '` + evRefunded + `-' || rf.order_id || '-' || rf.id, $4::timestamptz FROM rf
  ON CONFLICT (key) DO NOTHING RETURNING 1
), ev AS (
  INSERT INTO order_events (order_id, at, actor, kind, text)
  SELECT o.id, $4::timestamptz, $9::text, CASE WHEN $6::boolean THEN 'status' ELSE 'refund' END,
    CASE WHEN $6::boolean THEN 'cancelled' WHEN $10::bigint > 0 THEN 'refunded ' || $3::bigint || ', gift card ' || $10::bigint ELSE 'refunded ' || $3::bigint END FROM o
  RETURNING 1
), evs AS (
  INSERT INTO order_events (order_id, at, actor, kind, text)
  SELECT o.id, $4::timestamptz, $9::text, 'status', 'shipped' FROM o, fin WHERE fin.v AND o.status = 'shipped'
  RETURNING 1
), rv AS (
  UPDATE downloads d SET until = LEAST(d.until, $4::timestamptz)
  FROM o WHERE d.order_id = o.id AND o.status IN ('refunded', 'cancelled')
  RETURNING 1
)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM o), 'status', (SELECT status FROM o),
  'refunded_amount', (SELECT refunded_amount FROM o), 'restocked', (SELECT COALESCE(sum(qty), 0) FROM rl),
  'card_refunded', (SELECT COALESCE(sum($10::bigint), 0) FROM gcr), 'cards_disabled', (SELECT count(*) FROM tb))`

// restockLine is the units of one order line that go back to stock.
type restockLine struct {
	Pos int `json:"pos"`
	Qty int `json:"qty"`
}

// settled is what settleSQL did. Done is false when the order was not in the
// state the caller read (nothing changed).
type settled struct {
	Done           bool    `json:"done"`
	Status         *string `json:"status"`
	RefundedAmount int64   `json:"refunded_amount"`
	Restocked      int     `json:"restocked"`
	CardRefunded   int64   `json:"card_refunded"`
	CardsDisabled  int     `json:"cards_disabled"`
}

// settle books a refund (amount > 0) and/or a cancel after Stripe has
// answered, putting the restock lines back on the shelf in the same statement.
// before is the order's refunded_amount as read before the Stripe call;
// refundID is the id Stripe gave that refund and actor the staff user. card is
// the part given back to the order's gift card and cardBefore what the card was
// given back for this order before; cards lists the sold gift cards to take
// back and allCards says all of them must go.
func settle(id, before, amount int64, restock []restockLine, cancel bool, kind, refundID, actor string, card, cardBefore int64, cards []int64, allCards bool) (settled, error) {
	if cards == nil {
		cards = []int64{}
	}
	ids, err := json.Marshal(cards)
	if err != nil {
		return settled{}, err
	}
	if restock == nil {
		restock = []restockLine{}
	}
	list, err := json.Marshal(restock)
	if err != nil {
		return settled{}, err
	}
	var res settled
	err = retryDeadlock(func() error {
		res = settled{}
		return dbJSON(settleSQL, &res, id, before, amount, stamp(now()), string(list), cancel, kind, refundID, actor, card, cardBefore, string(ids), allCards)
	})
	return res, err
}

// digitalStockCTE is the CTE of saveVariantsSQL that gives a variant saved as
// digital or gift card an untracked stock row when it has none, so a download or a
// gift card is never sold out. It lives here because only this file writes stock. It reads the
// CTEs up and r of the statement it joins: $1 product, $3 now.
const digitalStockCTE = `st AS (
  INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at)
  SELECT $1, up.key, 0, 0, false, $3::timestamptz FROM up JOIN r ON r.key = up.key WHERE r.kind IN ('digital', 'gift_card')
  ON CONFLICT (product_id, variant_key) DO NOTHING RETURNING 1)`

// setStockSQL sets one variant's on-hand count or its tracking. $1 product,
// $2 variant, $3 on_hand, $4 tracked, $5 was (NULL = the screen saw no row), $6 now,
// $7 the staff user id. It changes nothing when the row moved since the screen
// read it, or when the change would drop on_hand below the units held in open
// checkouts. A tracked save that changes on_hand writes one count move with the
// difference, in the same statement.
const setStockSQL = `WITH cur AS (
  SELECT on_hand, reserved FROM stock WHERE product_id = $1 AND variant_key = $2 FOR UPDATE
), ins AS (
  INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at)
  SELECT $1, $2, CASE WHEN $4::boolean THEN $3::int ELSE 0 END, 0, $4::boolean, $6::timestamptz
  WHERE NOT EXISTS (SELECT 1 FROM cur) AND $5::int IS NULL
  ON CONFLICT (product_id, variant_key) DO NOTHING RETURNING 1
), up AS (
  UPDATE stock s SET on_hand = CASE WHEN $4::boolean THEN $3::int ELSE s.on_hand END, tracked = $4::boolean, updated_at = $6::timestamptz
  FROM cur WHERE s.product_id = $1 AND s.variant_key = $2 AND cur.on_hand = $5::int
    AND CASE WHEN $4::boolean THEN $3::int >= cur.reserved ELSE cur.reserved = 0 END
  RETURNING 1
), mv AS (
  INSERT INTO stock_moves (product_id, variant_key, delta, reason, ref, actor, at)
  SELECT $1, $2, $3::int - COALESCE((SELECT on_hand FROM cur), 0), 'count', '', $7::text, $6::timestamptz
  WHERE $4::boolean AND (EXISTS (SELECT 1 FROM ins) OR EXISTS (SELECT 1 FROM up))
    AND $3::int <> COALESCE((SELECT on_hand FROM cur), 0)
  RETURNING 1
) SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM ins) OR EXISTS (SELECT 1 FROM up),
  'existed', EXISTS (SELECT 1 FROM cur), 'on_hand', (SELECT on_hand FROM cur), 'reserved', COALESCE((SELECT reserved FROM cur), 0))`

// stockResult is what setStockSQL saw: whether it wrote, and the row it found.
type stockResult struct {
	Done     bool `json:"done"`
	Existed  bool `json:"existed"`
	OnHand   *int `json:"on_hand"`
	Reserved int  `json:"reserved"`
}

// setStock sets the on-hand count of one variant (track) or stops tracking it.
// was is the count the screen showed, nil when it showed no row; actor is the
// staff user id. A deadlock victim runs once more.
func setStock(productID, key string, onHand int, track bool, was *int, actor string) (stockResult, error) {
	var res stockResult
	var wasArg any
	if was != nil {
		wasArg = *was
	}
	err := retryDeadlock(func() error {
		res = stockResult{}
		return dbJSON(setStockSQL, &res, productID, key, onHand, track, wasArg, stamp(now()), actor)
	})
	return res, err
}
