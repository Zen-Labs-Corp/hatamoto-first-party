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
	if err := retainOrders(func() bool { return !now().Before(deadline) }); err != nil {
		logStep("retain", err)
	}
	if err := pruneLimits(); err != nil {
		logStep("limits", err)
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
