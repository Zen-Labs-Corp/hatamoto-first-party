package main

const (
	retainBatch   = 200 // orders anonymised by one statement
	retainBatches = 5   // statements in one run
)

// anonymiseSQL is what both the retention run and an erase do to the orders
// of a due CTE (a statement's first part). It clears what identifies the buyer
// and where the order went, the free text of a withdrawal, the tracking link of
// each parcel, the text of staff notes and the tags (staff type the buyer's name
// there), the email typed at checkout and the email hash of a once-per-email
// discount use (the use row stays: it keeps counting); lines, amounts, dates,
// the countries and the payment intent stay for the books.
// $2 is the stamp. Rows already anonymised are never due, so a second run
// changes nothing.
const anonymiseSQL = `, w AS (
  UPDATE withdrawals SET reason = '' FROM due WHERE withdrawals.order_id = due.id AND withdrawals.reason <> '' RETURNING 1
), p AS (
  UPDATE fulfilments SET tracking_url = '' FROM due WHERE fulfilments.order_id = due.id AND fulfilments.tracking_url <> '' RETURNING 1
), n AS (
  UPDATE order_events SET text = '' FROM due WHERE order_events.order_id = due.id AND order_events.kind = 'note' AND order_events.text <> '' RETURNING 1
), d AS (
  UPDATE discount_uses SET email_hash = NULL FROM due WHERE discount_uses.order_id = due.id AND discount_uses.email_hash IS NOT NULL RETURNING 1
), u AS (
  UPDATE orders SET email = '', checkout_email = '', name = '', phone = '', ship_name = '', ship_line1 = '', ship_line2 = '', ship_city = '',
    ship_state = '', ship_postal_code = '', region = '', note = '', tracking_url = '', stripe_session_url = '', tags = '[]'::jsonb,
    anonymised_at = $2::timestamptz, updated_at = $2::timestamptz
  FROM due WHERE orders.id = due.id RETURNING 1
)
SELECT jsonb_build_object('count', (SELECT count(*) FROM u))`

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

// retainOrders anonymises the orders older than retention_years in batches,
// at most retainBatches per run, and stops when a batch comes back short or
// over() says the budget is gone. The next run goes on where this one stopped.
func retainOrders(over func() bool) error {
	f, err := readFlow()
	if err != nil {
		return err
	}
	at := now().UTC()
	cut := stamp(at.AddDate(-f.RetentionYears, 0, 0))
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
