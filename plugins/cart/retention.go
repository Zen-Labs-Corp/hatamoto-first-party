package main

const (
	retainBatch   = 200 // orders anonymised by one statement
	retainBatches = 5   // statements in one run
)

// sqlRetainOrders anonymises one batch of orders created before $1 (the
// retention cut-off) and stamps them $2. It clears what identifies the buyer
// and where the order went, and the free text of a withdrawal; lines, amounts,
// dates, the countries and the payment intent stay for the books. Rows that
// are already anonymised are never selected, so a second run changes nothing,
// and SKIP LOCKED leaves an order that a payment or a request holds for the
// next run.
const sqlRetainOrders = `WITH due AS (
  SELECT id FROM orders WHERE anonymised_at IS NULL AND created_at < $1::timestamptz
  ORDER BY id LIMIT 200 FOR UPDATE SKIP LOCKED
), w AS (
  UPDATE withdrawals SET reason = '' FROM due WHERE withdrawals.order_id = due.id AND withdrawals.reason <> '' RETURNING 1
), u AS (
  UPDATE orders SET email = '', name = '', phone = '', ship_name = '', ship_line1 = '', ship_line2 = '', ship_city = '',
    ship_state = '', ship_postal_code = '', region = '', note = '', tracking_url = '', stripe_session_url = '',
    anonymised_at = $2::timestamptz, updated_at = $2::timestamptz
  FROM due WHERE orders.id = due.id RETURNING 1
)
SELECT jsonb_build_object('count', (SELECT count(*) FROM u))`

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
