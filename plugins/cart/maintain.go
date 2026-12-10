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
	pruneBatches   = 5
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

// maintain is the upkeep: it prunes carts 30 days after their last change.
// It stops when the budget is used and swallows its errors: the next run
// starts again where this one stopped, and the cron never fails.
func maintain(budget time.Duration) {
	deadline := now().Add(budget)
	if err := pruneCarts(func() bool { return !now().Before(deadline) }); err != nil {
		logStep("prune", err)
	}
}

// pruneCarts deletes old carts in batches until a batch comes back short,
// the batch limit is reached or over() says the budget is gone. Running it
// again finds nothing new.
func pruneCarts(over func() bool) error {
	before := stamp(now().Add(-cartTTL))
	for range pruneBatches {
		if over() {
			return nil
		}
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
