package main

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// The EU withdrawal: a buyer who did not waive the right may take back a paid
// order within 14 days of paying, from the account page. It is the same full
// refund as the owner's, and ends the access the order granted.

const withdrawalPeriod = 14 * 24 * time.Hour

// sqlWithdrawable lists the member's orders a buyer may still withdraw from.
// $2 is the earliest payment time that still counts.
const sqlWithdrawable = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', o.id, 'title', f.title, 'paid_at', o.paid_at, 'amount_total', o.amount_total, 'currency', o.currency) ORDER BY o.paid_at DESC), '[]'::jsonb) ` +
	`FROM course_orders o JOIN course_offers f ON f.id = o.offer_id WHERE o.member_id = $1::bigint AND o.status = 'paid' AND o.waiver_at IS NULL AND o.paid_at > $2::timestamptz`

type withdrawable struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	PaidAt      time.Time `json:"paid_at"`
	AmountTotal int64     `json:"amount_total"`
	Currency    string    `json:"currency"`
}

// withdrawableOrders reads the member's orders that can still be withdrawn.
func withdrawableOrders(memberID int64) ([]withdrawable, error) {
	var rows []withdrawable
	err := dbJSON(sqlWithdrawable, &rows, memberID, timeArg(now().Add(-withdrawalPeriod)))
	return rows, err
}

// courseWithdrawList is the withdrawal block of the account page. It answers
// nil while courses are off, when the waiver is off, when nothing can be
// withdrawn and on any error, so the page stays as it was.
func courseWithdrawList(memberID int64) []map[string]any {
	cfg, err := loadSettings()
	if err != nil {
		logWarn("account: withdraw " + hostCode(err))
		return nil
	}
	if on, err := courseOn(cfg); err != nil || !on || !cfg.euWaiver() {
		return nil
	}
	rows, err := withdrawableOrders(memberID)
	if err != nil {
		logWarn("account: withdraw " + hostCode(err))
		return nil
	}
	var out []map[string]any
	for _, o := range rows {
		out = append(out, map[string]any{
			"id": o.ID, "title": oneLine(o.Title),
			"until":  o.PaidAt.Add(withdrawalPeriod).UTC().Format(courseDateLayout),
			"amount": formatAmount(o.AmountTotal, o.Currency),
		})
	}
	return out
}

// serveWithdraw answers POST /withdraw: a signed-in member with a CSRF token
// and the ticked confirmation. The order is checked again here, so a form for
// another member's order, a waived or an older one does nothing.
func serveWithdraw(r sdk.HTTPRequest) sdk.HTTPResponse {
	cfg, bad := coursesGuard()
	if bad != nil {
		return *bad
	}
	form, sess, res := memberForm(r, true, false)
	if res != nil {
		return *res
	}
	back := pathAccount
	id, err := strconv.ParseInt(form.Get("order"), 10, 64)
	if err != nil || id <= 0 || form.Get("confirm") != "1" {
		return noticePage(http.StatusBadRequest, "Confirm your withdrawal", "Tick the box to confirm that you withdraw.", back)
	}
	refused := func() sdk.HTTPResponse {
		return noticePage(http.StatusForbidden, "Not possible", "This order can no longer be withdrawn.", back)
	}
	tryLater := func() sdk.HTTPResponse {
		return noticePage(http.StatusServiceUnavailable, "Try again later", "The refund could not be made. Please try again in a moment.", back)
	}
	if !cfg.euWaiver() {
		return refused()
	}
	rows, err := withdrawableOrders(sess.MemberID)
	if err != nil {
		logWarn("withdraw: orders " + hostCode(err))
		return tryLater()
	}
	found := false
	for _, o := range rows {
		found = found || o.ID == id
	}
	if !found {
		return refused()
	}
	switch err := refundOrder(cfg, id, "withdraw"); {
	case errors.Is(err, errNotRefundable):
		return refused()
	case err != nil:
		logWarn("withdraw: refund " + syncReason(err))
		return tryLater()
	}
	return see(back)
}
