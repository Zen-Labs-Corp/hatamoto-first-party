package main

import "time"

// withdrawStatuses are the order statuses a withdrawal can be made from.
var withdrawStatuses = map[string]bool{"paid": true, "paid_short": true, "shipped": true, "ready": true, "collected": true}

const day = 24 * time.Hour

// withdrawal is the stored request of one order.
type withdrawal struct {
	ID          int64           `json:"id"`
	RequestedAt time.Time       `json:"requested_at"`
	Status      string          `json:"status"`
	Lines       []withdrawnLine `json:"lines"`
}

// withdrawnLine is one order line the buyer withdrew, whole.
type withdrawnLine struct {
	Pos int `json:"pos"`
	Qty int `json:"qty"`
}

// sqlWithdrawalOf reads the latest withdrawal of an order, null when none.
const sqlWithdrawalOf = `SELECT COALESCE((SELECT to_jsonb(w) FROM withdrawals w WHERE w.order_id = $1 ORDER BY w.id DESC LIMIT 1), 'null'::jsonb)`

// loadWithdrawal reads the latest withdrawal of an order; nil when there is none.
func loadWithdrawal(orderID int64) (*withdrawal, error) {
	var w *withdrawal
	err := dbJSON(sqlWithdrawalOf, &w, orderID)
	return w, err
}

// receiptTime is a stored instant as the buyer reads it. The store keeps UTC
// and a route knows no site time zone, so the zone is part of the text.
func receiptTime(t time.Time) string {
	return t.UTC().Format("2 Jan 2006 at 15:04") + " UTC"
}

// withdrawableLines are the order lines the right of withdrawal covers.
func withdrawableLines(o *orderView) []orderLine {
	var out []orderLine
	for _, l := range o.Lines {
		if !l.NoWithdrawal {
			out = append(out, l)
		}
	}
	return out
}

// withdrawWindow says whether the order may be withdrawn at the given time and
// when the window closes. The window opens at payment. A delivery closes
// withdrawal_days plus the grace days after it was shipped, a collection
// withdrawal_days after it was collected; before that event it is open with no
// date (until is nil).
func withdrawWindow(o *orderView, f flow, at time.Time) (offered bool, until *time.Time) {
	if !f.withdrawalOn() || o.AnonymisedAt != nil || !withdrawStatuses[o.Status] || o.PaidAt == nil {
		return false, nil
	}
	if len(withdrawableLines(o)) == 0 {
		return false, nil
	}
	var end *time.Time
	if o.Method == methodCollection {
		if o.CollectedAt != nil {
			t := o.CollectedAt.Add(time.Duration(f.WithdrawalDays) * day)
			end = &t
		}
	} else if o.ShippedAt != nil {
		t := o.ShippedAt.Add(time.Duration(f.WithdrawalDays+f.GraceDays) * day)
		end = &t
	}
	if end != nil && at.After(*end) {
		return false, nil
	}
	return true, end
}
