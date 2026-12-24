package main

import (
	"strings"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

const accountOrdersShown = 10

// sqlAccountOrders lists the paid, kept orders of a member: by subject, or by
// the verified address (orders placed as a guest before signing up). It reads
// one row more than the page shows: the extra one only says there are more.
const sqlAccountOrders = `SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.paid_at DESC, x.id DESC), '[]'::jsonb) FROM (
  SELECT id, number, token, status, total, currency, paid_at FROM orders
  WHERE number IS NOT NULL AND anonymised_at IS NULL
    AND ((subject <> '' AND subject = $1) OR ($2 <> '' AND (lower(checkout_email) = lower($2) OR lower(email) = lower($2))))
  ORDER BY paid_at DESC, id DESC LIMIT 11) x`

// accountOrder is a row of sqlAccountOrders.
type accountOrder struct {
	ID       int64      `json:"id"`
	Number   int64      `json:"number"`
	Token    string     `json:"token"`
	Status   string     `json:"status"`
	Total    int64      `json:"total"`
	Currency string     `json:"currency"`
	PaidAt   *time.Time `json:"paid_at"`
}

// loadAccountOrders reads the orders of the visitor, newest first, at most 11.
func loadAccountOrders(v visitor) ([]accountOrder, error) {
	var rows []accountOrder
	err := dbJSON(sqlAccountOrders, &rows, v.Subject, v.Email)
	return rows, err
}

// accountPage appends the member's orders to the members account page. The
// identity is only the visitor core reports, never the request. A visitor
// without a subject, a member without orders or any error leaves the page as
// it was.
func accountPage(p sdk.PageContext) sdk.PageContext {
	v := readVisitor()
	if !v.identified() {
		return p
	}
	f, err := readFlow()
	if err != nil {
		return p
	}
	rows, err := loadAccountOrders(v)
	if err != nil || len(rows) == 0 {
		return p
	}
	more := len(rows) > accountOrdersShown
	rows = rows[:min(accountOrdersShown, len(rows))]
	list := make([]map[string]any, len(rows))
	for i, r := range rows {
		date := ""
		if r.PaidAt != nil {
			date = dayText(*r.PaidAt)
		}
		status := statusWord(r.Status)
		if status != "" {
			status = strings.ToUpper(status[:1]) + status[1:]
		}
		list[i] = map[string]any{
			"ref": orderRef(f.OrderPrefix, r.Number), "date_text": date, "status_text": status,
			"total_text": cartmath.Full(r.Total, r.Currency), "token": r.Token,
		}
	}
	c := map[string]any{"heading": "Your orders", "orders": list, "reorder_text": "Reorder"}
	if more {
		c["more_path"] = pathOrders
		c["more_text"] = "Find older orders"
	}
	p.Blocks = append(append([]sdk.Block(nil), p.Blocks...), sdk.Block{ID: accountBlockID, Type: secAccount, Content: c})
	return p
}
