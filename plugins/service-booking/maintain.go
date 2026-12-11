package main

import (
	"errors"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	maintainBudget = 8 * time.Second // the cron call may run 10 s
	expireBatch    = 50
	expireBatches  = 5
)

func init() {
	guest.OnCron("maintain", func(sdk.CronEvent) error {
		maintain(maintainBudget)
		return nil
	})
}

// maintain is the hourly upkeep. Each step stops when the budget is used and
// swallows its own errors: the next run starts again where this one stopped,
// and the cron never fails.
func maintain(budget time.Duration) {
	end := now().Add(budget)
	over := func() bool { return !now().Before(end) }
	if err := expireStep(over); err != nil {
		logStep("expire", err)
	}
	if err := expireHeld(over); err != nil {
		logStep("held", err)
	}
	if !over() {
		if err := syncEntries(); err != nil {
			logStep("entries", err)
		}
	}
	if !over() { // refunds that did not go through when the booking was cancelled
		if err := runRefunds(deadline(end), 0); err != nil {
			logStep("refunds", err)
		}
	}
	if !over() {
		if err := pruneWebhookEvents(); err != nil {
			logStep("events", err)
		}
	}
	if !over() {
		if err := deskRetention(over); err != nil {
			logStep("retention", err)
		}
	}
	if !over() {
		if err := pruneVouchers(over); err != nil {
			logStep("vouchers", err)
		}
	}
}

// webhookEventKeep is how long handled event ids are kept: Stripe retries an
// event for three days at most.
const webhookEventKeep = "30 days"

// pruneWebhookEvents deletes up to one batch of old handled events.
func pruneWebhookEvents() error {
	return dbExec(`DELETE FROM sbk_webhook_events WHERE event_id IN (
 SELECT event_id FROM sbk_webhook_events WHERE received_at < now() - interval '` + webhookEventKeep + `' ORDER BY received_at LIMIT 500)`)
}

// logStep writes one warn line for a failed step: the step name and the host
// error code only, never the message text.
func logStep(step string, err error) {
	code := "error"
	var he *sdk.HostError
	if errors.As(err, &he) {
		code = he.Code
	}
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "service-booking maintain " + step + " failed: " + code}, nil)
}

// releaseLapsed deletes up to limit lapsed holds and their cells in one
// statement and returns how many holds it released. Rows another run has
// locked are skipped, so two runs never wait for each other; a cell that
// carries a booking or a block is not the hold's to delete. Running it again
// finds nothing new.
func releaseLapsed(limit int) (int64, error) {
	var res struct {
		Released int64 `json:"released"`
		Cells    int64 `json:"cells"`
	}
	err := dbJSON(`WITH d AS (DELETE FROM sbk_holds WHERE id IN (
    SELECT id FROM sbk_holds WHERE expires_at <= now() ORDER BY expires_at LIMIT $1::int FOR UPDATE SKIP LOCKED) RETURNING id),
 n AS (DELETE FROM sbk_cells WHERE hold_id IN (SELECT id FROM d) AND booking_id IS NULL AND block_id IS NULL RETURNING 1)
SELECT jsonb_build_object('released', (SELECT count(*) FROM d), 'cells', (SELECT count(*) FROM n))`, &res, limit)
	return res.Released, err
}

// expireStep releases lapsed holds in batches while over() is false. A host
// error ends it and is returned; so does a short batch.
func expireStep(over func() bool) error {
	for range expireBatches {
		if over() {
			return nil
		}
		n, err := releaseLapsed(expireBatch)
		if err != nil || n < expireBatch {
			return err
		}
	}
	return nil
}
