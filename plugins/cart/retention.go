package main

const (
	retainBatch   = 200 // orders anonymised by one statement
	retainBatches = 5   // statements in one run
)

// anonymiseSQL is what both the retention run and an erase do to the orders
// of a due CTE (a statement's first part). It clears what identifies the buyer
// and where the order went, the free text of a withdrawal, the tracking link of
// each parcel, the text of staff notes and the tags (staff type the buyer's name
// there), the member's access subject (and its Stripe customer mapping, unless the member still
// has an order that is not anonymised), the email typed at checkout and the email hash of a once-per-email
// discount use (the use row stays: it keeps counting), the recipient address
// and the message of the gift cards the orders sold (the card rows and their
// moves stay: they are the ledger), and it deletes (not anonymises) the
// checkout reminder of each order's cart and its review request and tokens; lines, amounts, dates, the countries and
// the payment intent stay for the books. $2 is the stamp. Rows already anonymised are never due, so a second run
// changes nothing.
const anonymiseSQL = `, w AS (
  UPDATE withdrawals SET reason = '' FROM due WHERE withdrawals.order_id = due.id AND withdrawals.reason <> '' RETURNING 1
), p AS (
  UPDATE fulfilments SET tracking_url = '' FROM due WHERE fulfilments.order_id = due.id AND fulfilments.tracking_url <> '' RETURNING 1
), g AS (
  UPDATE gift_cards SET recipient_email = '', message = '' FROM due WHERE gift_cards.order_id = due.id AND (gift_cards.recipient_email <> '' OR gift_cards.message <> '') RETURNING 1
), n AS (
  UPDATE order_events SET text = '' FROM due WHERE order_events.order_id = due.id AND order_events.kind = 'note' AND order_events.text <> '' RETURNING 1
), d AS (
  UPDATE discount_uses SET email_hash = NULL FROM due WHERE discount_uses.order_id = due.id AND discount_uses.email_hash IS NOT NULL RETURNING 1
), rm AS (
  DELETE FROM reminders WHERE cart_id IN (SELECT cart_id FROM orders WHERE id IN (SELECT id FROM due) AND cart_id <> '') RETURNING 1
), rv AS (
  DELETE FROM review_requests WHERE order_id IN (SELECT id FROM due) RETURNING 1
), rt AS (
  DELETE FROM review_tokens WHERE order_id IN (SELECT id FROM due) RETURNING 1
), sc AS (
  DELETE FROM stripe_customers s WHERE s.subject IN (SELECT subject FROM orders WHERE id IN (SELECT id FROM due) AND subject <> '')
    AND NOT EXISTS (SELECT 1 FROM orders x WHERE x.subject = s.subject AND x.anonymised_at IS NULL AND x.id NOT IN (SELECT id FROM due)) RETURNING 1
), u AS (
  UPDATE orders SET subject = '', email = '', checkout_email = '', name = '', phone = '', ship_name = '', ship_line1 = '', ship_line2 = '', ship_city = '',
    ship_state = '', ship_postal_code = '', region = '', note = '', tracking_url = '', stripe_session_url = '', tags = '[]'::jsonb,
    anonymised_at = $2::timestamptz, updated_at = $2::timestamptz
  FROM due WHERE orders.id = due.id RETURNING 1
)
SELECT jsonb_build_object('count', (SELECT count(*) FROM u))`

// sqlEraseStripeCustomers deletes the Stripe customer mappings of the member
// subjects of the person with the address $1 (any case). Cart never deletes
// the customer at Stripe: that side is the owner's.
const sqlEraseStripeCustomers = `DELETE FROM stripe_customers WHERE subject IN (SELECT subject FROM orders WHERE subject <> '' AND (lower(email) = lower($1::text) OR lower(checkout_email) = lower($1::text)))`

// sqlRetainOrders anonymises one batch of orders created before $1 (the
// retention cut-off) and stamps them $2. SKIP LOCKED leaves an order that a
// payment or a request holds for the next run.
const sqlRetainOrders = `WITH due AS (
  SELECT id FROM orders WHERE anonymised_at IS NULL AND created_at < $1::timestamptz
  ORDER BY id LIMIT 200 FOR UPDATE SKIP LOCKED
)` + anonymiseSQL

// sqlEraseOrders anonymises one batch of the orders of the person with the
// address $1 (any case) and stamps them $2, the same way retention does. It
// waits for an order a request holds instead of skipping it: the owner asked.
const sqlEraseOrders = `WITH due AS (
  SELECT id FROM orders WHERE anonymised_at IS NULL AND (lower(email) = lower($1::text) OR lower(checkout_email) = lower($1::text))
  ORDER BY id LIMIT 200 FOR UPDATE
)` + anonymiseSQL

// sqlRetainStaffCards clears the recipient address and the message of the gift
// cards staff issued before $1 (the retention cut-off): no order owns them.
// The rows and their moves stay.
const sqlRetainStaffCards = `WITH c AS (
  UPDATE gift_cards SET recipient_email = '', message = ''
  WHERE order_id IS NULL AND created_at < $1::timestamptz AND (recipient_email <> '' OR message <> '') RETURNING 1
)
SELECT jsonb_build_object('count', (SELECT count(*) FROM c))`

// sqlEraseCards clears the recipient address and the message of the gift cards
// sent to the address $1 (any case), whoever sold them.
const sqlEraseCards = `WITH c AS (
  UPDATE gift_cards SET recipient_email = '', message = ''
  WHERE lower(recipient_email) = lower($1::text) RETURNING 1
)
SELECT jsonb_build_object('count', (SELECT count(*) FROM c))`

// sqlEraseRecovery deletes the checkout reminders and the stock alerts of the
// address $1 (any case), whether sent, unsubscribed or pending.
const sqlEraseRecovery = `WITH r AS (DELETE FROM reminders WHERE lower(email) = lower($1::text) RETURNING 1)
DELETE FROM stock_alerts WHERE lower(email) = lower($1::text)`

// retainOrders anonymises the orders older than retention_years in batches,
// at most retainBatches per run, and stops when a batch comes back short or
// over() says the budget is gone. The next run goes on where this one stopped.
// The gift cards staff issued get the same cut-off.
func retainOrders(over func() bool) error {
	f, err := readFlow()
	if err != nil {
		return err
	}
	at := now().UTC()
	cut := stamp(at.AddDate(-f.RetentionYears, 0, 0))
	var cards struct {
		Count int `json:"count"`
	}
	if err := dbJSON(sqlRetainStaffCards, &cards, cut); err != nil {
		return err
	}
	for range retainBatches {
		if over() {
			return nil
		}
		var res struct {
			Count int `json:"count"`
		}
		if err := dbJSON(sqlRetainOrders, &res, cut, stamp(at)); err != nil {
			return err
		}
		if res.Count < retainBatch {
			return nil
		}
	}
	return nil
}
