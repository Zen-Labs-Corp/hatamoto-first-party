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
	deadline := now().Add(budget)
	over := func() bool { return !now().Before(deadline) }
	if err := expireHeldBookings(over); err != nil {
		logStep("held", err)
	}
	if err := expireStep(over); err != nil {
		logStep("expire", err)
	}
	if !over() {
		if err := syncRooms(); err != nil {
			logStep("rooms", err)
		}
	}
	if !over() {
		if err := pruneOldBookings(loadFlowSettings().Base.RetentionBookingDays, over); err != nil {
			logStep("prune", err)
		}
	}
	if !over() {
		if err := checkinRetention(over); err != nil {
			logStep("checkin", err)
		}
	}
	if !over() {
		if err := alertUnpaidBalances(); err != nil {
			logStep("balance", err)
		}
	}
}

// logStep writes one warn line for a failed step: the step name and the host
// error code only, never the message text.
func logStep(step string, err error) {
	code := "error"
	var he *sdk.HostError
	if errors.As(err, &he) {
		code = he.Code
	}
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "stay-booking maintain " + step + " failed: " + code}, nil)
}

// releaseLapsed deletes up to limit lapsed holds and their unbooked nights in
// one statement and returns how many holds it released. Rows another run has
// locked are skipped, so two runs never wait for each other; a night that
// carries a booking is never deleted. Running it again finds nothing new.
func releaseLapsed(limit int) (int64, error) {
	var res struct {
		Released int64 `json:"released"`
		Nights   int64 `json:"nights"`
	}
	err := dbJSON(`WITH d AS (DELETE FROM stay_holds WHERE id IN (
    SELECT id FROM stay_holds WHERE expires_at <= now() ORDER BY expires_at LIMIT $1::int FOR UPDATE SKIP LOCKED) RETURNING id),
 n AS (DELETE FROM stay_nights WHERE hold_id IN (SELECT id FROM d) AND booking_id IS NULL RETURNING 1)
SELECT jsonb_build_object('released', (SELECT count(*) FROM d), 'nights', (SELECT count(*) FROM n))`, &res, limit)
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
