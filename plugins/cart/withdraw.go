package main

import (
	"encoding/json"
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// withdrawStatuses are the order statuses a withdrawal can be made from.
var withdrawStatuses = map[string]bool{"paid": true, "paid_short": true, "partly_shipped": true, "shipped": true, "ready": true, "collected": true}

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

// lineWithdrawable says whether the right of withdrawal covers one line. A
// download that has started ends the right for its line.
func lineWithdrawable(o *orderView, l orderLine) bool {
	return !l.NoWithdrawal && !o.downloadStarted(l.Pos)
}

// withdrawableLines are the order lines the right of withdrawal covers.
func withdrawableLines(o *orderView) []orderLine {
	var out []orderLine
	for _, l := range o.Lines {
		if lineWithdrawable(o, l) {
			out = append(out, l)
		}
	}
	return out
}

// withdrawWindow says whether the order may be withdrawn at the given time and
// the last day it is open: until is that day at 00:00 UTC, the date the page
// shows, and the window stays open to the end of that UTC day. The window
// opens at payment. A delivery closes withdrawal_days plus the grace days after
// its last parcel was shipped (shipped_at is set only then), a collection
// withdrawal_days after it was collected, a digital order withdrawal_days
// after payment; before that event it is open with no
// date (until is nil).
func withdrawWindow(o *orderView, f flow, at time.Time) (offered bool, until *time.Time) {
	if !f.withdrawalOn() || o.AnonymisedAt != nil || !withdrawStatuses[o.Status] || o.PaidAt == nil {
		return false, nil
	}
	if len(withdrawableLines(o)) == 0 {
		return false, nil
	}
	var end *time.Time
	switch {
	case o.Method == methodCollection:
		if o.CollectedAt != nil {
			end = lastDay(*o.CollectedAt, f.WithdrawalDays)
		}
	case o.Method == methodDigital:
		end = lastDay(*o.PaidAt, f.WithdrawalDays)
	case o.ShippedAt != nil:
		end = lastDay(*o.ShippedAt, f.WithdrawalDays+f.GraceDays)
	}
	if end != nil && !at.Before(end.AddDate(0, 0, 1)) {
		return false, nil
	}
	return true, end
}

// lastDay is the UTC date, at 00:00, n days after the date of t.
func lastDay(t time.Time, n int) *time.Time {
	y, m, d := t.UTC().Date()
	l := time.Date(y, m, d, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n)
	return &l
}

// sqlWithdraw records one withdrawal. $1 order id, $2 now (the one
// requested_at and mail time), $3 lines JSON. The order CTE refuses a status
// that cannot withdraw and an order that already has a withdrawal (sequential
// repeats), and one whose lines have a download that started (the downloads
// of the lines are locked first, so a click that counts at the same time is
// seen). The withdrawal also closes those downloads. The owner mail row comes next: a concurrent repeat waits on its
// unique dedupe and then inserts nothing, so only one request reaches the
// withdrawals insert. The customer mail row follows the withdrawal.
const sqlWithdraw = `WITH lk AS (
  SELECT d.id, d.started_at FROM downloads d
  WHERE d.order_id = $1 AND d.pos IN (SELECT (x->>'pos')::int FROM jsonb_array_elements($3::jsonb) x) FOR UPDATE
), o AS (
  SELECT id FROM orders WHERE id = $1 AND anonymised_at IS NULL
    AND status IN ('paid','paid_short','partly_shipped','shipped','ready','collected')
    AND NOT EXISTS (SELECT 1 FROM withdrawals w WHERE w.order_id = $1)
    AND NOT EXISTS (SELECT 1 FROM lk WHERE lk.started_at IS NOT NULL)
), g AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT '` + mailOwnerWithdrawal + `', o.id, '` + mailOwnerWithdrawal + `:' || o.id, $2::timestamptz, $2::timestamptz FROM o
  ON CONFLICT (dedupe) DO NOTHING RETURNING order_id
), w AS (
  INSERT INTO withdrawals (order_id, requested_at, status, lines)
  SELECT order_id, $2::timestamptz, 'received', $3::jsonb FROM g RETURNING id
), cl AS (
  UPDATE downloads SET until = LEAST(until, $2::timestamptz) WHERE id IN (SELECT id FROM lk) AND EXISTS (SELECT 1 FROM w) RETURNING 1
), c AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT '` + mailWithdrawalReceived + `', $1, '` + mailWithdrawalReceived + `:' || $1, $2::timestamptz, $2::timestamptz FROM w
  ON CONFLICT (dedupe) DO NOTHING RETURNING 1
)
SELECT jsonb_build_object('id', (SELECT id FROM w), 'closed', (SELECT count(*) FROM cl))`

// orderURL is the order page at one withdrawal step. The token is validated
// hex, so the path is safe to build.
func orderURL(token, step string) string {
	return pathOrder + "?" + qT + "=" + url.QueryEscape(token) + "&" + qW + "=" + step
}

// withdraw answers POST /p/cart/withdraw: the buyer's token names the order,
// the ticked lines are checked against it, and one row is stored. Every answer
// is a 303 back to the order page; no cookies, no message codes.
func withdraw(form url.Values) sdk.HTTPResponse {
	token := form.Get(qT)
	o, err := loadOrderByToken(token) // a malformed token costs no host call
	switch {
	case err != nil:
		return see303(orderURL(token, wError))
	case o == nil:
		return plain(404, "Not found")
	}
	f, err := readFlow()
	if err != nil {
		return see303(orderURL(token, wError))
	}
	existing, err := loadWithdrawal(o.ID)
	if err != nil {
		return see303(orderURL(token, wError))
	}
	if existing != nil {
		return see303(orderURL(token, wDone))
	}
	if offered, _ := withdrawWindow(o, f, now()); !offered {
		return see303(orderURL(token, wConfirm))
	}
	chosen := chosenLines(o, form["line"])
	if len(chosen) == 0 {
		return see303(orderURL(token, wPick))
	}
	lines, err := json.Marshal(chosen)
	if err != nil {
		return see303(orderURL(token, wError))
	}
	var res struct {
		ID *int64 `json:"id"`
	}
	if err := dbJSON(sqlWithdraw, &res, o.ID, stamp(now()), string(lines)); err != nil {
		return see303(orderURL(token, wError))
	}
	// No id: a twin request won the race; the receipt page shows its row.
	return see303(orderURL(token, wDone))
}

// chosenLines are the ticked positions that are real, withdrawable and unique,
// each as a whole line.
func chosenLines(o *orderView, ticked []string) []withdrawnLine {
	qty := map[int]int{}
	for _, l := range withdrawableLines(o) {
		qty[l.Pos] = l.Qty
	}
	seen := map[int]bool{}
	out := []withdrawnLine{}
	for _, v := range ticked {
		pos, err := strconv.Atoi(v)
		q, ok := qty[pos]
		if err != nil || !ok || seen[pos] {
			continue
		}
		seen[pos] = true
		out = append(out, withdrawnLine{Pos: pos, Qty: q})
	}
	return out
}
