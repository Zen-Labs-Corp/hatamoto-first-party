package main

import (
	"errors"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	maintainBudget = 8 * time.Second // the cron call may run 10 s
	pruneBatch     = 200
	expireBatch    = 50
	expireCallsMax = 8 * time.Second // spent on provider calls in one run
)

// sqlPruneCarts deletes the carts not changed since $1; their lines go with
// them (ON DELETE CASCADE). The batch bounds the work of one statement.
const sqlPruneCarts = `DELETE FROM carts WHERE id IN (SELECT id FROM carts WHERE updated_at < $1::timestamptz ORDER BY updated_at LIMIT 200)`

func init() {
	guest.OnCron(cronMaintain, func(sdk.CronEvent) error {
		maintain(maintainBudget)
		return nil
	})
}

// maintain is the upkeep: it prunes carts 30 days after their last change,
// releases the holds that ran out and anonymises the orders past the retention
// years. The steps fail on their own. It stops when the budget is used and
// swallows its errors: the next run starts again where this one stopped, and
// the cron never fails.
func maintain(budget time.Duration) {
	deadline := now().Add(budget)
	if err := pruneCarts(func() bool { return !now().Before(deadline) }); err != nil {
		logStep("prune", err)
	}
	if err := expireLapsed(func() bool { return !now().Before(deadline) }); err != nil {
		logStep("expire", err)
	}
	if err := cleanCoupons(func() bool { return !now().Before(deadline) }); err != nil {
		logStep("coupons", err)
	}
	if err := retainOrders(func() bool { return !now().Before(deadline) }); err != nil {
		logStep("retain", err)
	}
	if err := pruneLimits(); err != nil {
		logStep("limits", err)
	}
	if err := pruneGiftFails(); err != nil {
		logStep("gift fails", err)
	}
	if err := refreshStale(func() bool { return !now().Before(deadline) }); err != nil {
		logStep("collections", err)
	}
}

// expireLapsed releases lapsed holds in batches until a batch comes back
// short or over() says the budget is gone, and closes the payment session of
// each order it released. Closing is best effort: a session that stays open
// can no longer sell, because the order is released.
func expireLapsed(over func() bool) error {
	var f flow
	var haveFlow bool
	for !over() {
		res, err := expireHolds(expireBatch)
		if err != nil {
			return err
		}
		if len(res.Sessions) > 0 && !haveFlow {
			haveFlow = true
			if f, err = readFlow(); err != nil {
				logStep("expire settings", err)
			}
		}
		dl := newDeadline(expireCallsMax)
		for _, s := range res.Sessions {
			if over() {
				break
			}
			if err := stripeExpireSessionBy(f, s, dl); err != nil {
				logStep("expire session", err)
			}
		}
		if res.Count < expireBatch {
			return nil
		}
	}
	return nil
}

// couponBatch is how many orders one coupon clean-up pass reads.
const couponBatch = 20

const (
	// sqlCouponsDue lists the orders whose coupons are to be deleted: marked
	// open and no longer held (a held order's session may still be open).
	sqlCouponsDue = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'token', token, 'attempt', session_attempt) ORDER BY id), '[]') FROM (
  SELECT id, token, session_attempt FROM orders WHERE coupon_state = 'open' AND NOT (status = 'pending' AND hold_state = 'held')
  ORDER BY id LIMIT $1) x`
	sqlCouponDone = `UPDATE orders SET coupon_state = 'done', updated_at = $2::timestamptz WHERE id = $1 AND coupon_state = 'open' AND session_attempt = $3
  AND NOT (status = 'pending' AND hold_state = 'held')`
)

// cleanCoupons deletes the Stripe coupon of every session attempt of the orders
// that are no longer held, then marks them done. An order whose delete failed
// stays open for the next run and its error is returned (logged by step only);
// the others go on. It stops when over() says the budget is gone.
func cleanCoupons(over func() bool) error {
	var firstErr error
	var f flow
	var haveFlow bool
	for !over() {
		var due []struct {
			ID      int64  `json:"id"`
			Token   string `json:"token"`
			Attempt int    `json:"attempt"`
		}
		if err := dbJSON(sqlCouponsDue, &due, couponBatch); err != nil {
			return err
		}
		if len(due) == 0 {
			return firstErr
		}
		if !haveFlow {
			haveFlow = true
			var err error
			if f, err = readFlow(); err != nil {
				return err
			}
		}
		dl := newDeadline(expireCallsMax)
		failed := 0
		for _, o := range due {
			if over() {
				return firstErr
			}
			if !validToken(o.Token) {
				failed++
				continue
			}
			var err error
			for a := o.Attempt; a >= 1 && err == nil; a-- {
				err = stripeDeleteCoupon(f, couponID(o.Token, a), dl)
			}
			if err == nil {
				err = dbExec(sqlCouponDone, o.ID, stamp(now()), o.Attempt)
			}
			if err != nil {
				failed++
				if firstErr == nil {
					firstErr = err
				}
			}
		}
		// An order that failed stays open and would come back first: one pass per run.
		if failed > 0 || len(due) < couponBatch {
			return firstErr
		}
	}
	return firstErr
}

// pruneCarts deletes old carts in batches until a batch comes back short,
// over() says the budget is gone. Running it again finds nothing new.
func pruneCarts(over func() bool) error {
	before := stamp(now().Add(-cartTTL))
	for !over() {
		n, err := dbExecN(sqlPruneCarts, before)
		if err != nil {
			return err
		}
		if n < pruneBatch {
			return nil
		}
	}
	return nil
}

// logStep writes one warn line for a failed step: the step name and the host
// error code only, never the message text.
func logStep(step string, err error) {
	code := "error"
	var he *sdk.HostError
	if errors.As(err, &he) {
		code = he.Code
	}
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "cart maintain " + step + " failed: " + code}, nil)
}
