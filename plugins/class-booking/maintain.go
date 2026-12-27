package main

import (
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// maintainBudget is how long one run may start new work. The budget is only
// checked between statements, so the hook limit (10 s, the manifest's
// on_cron_maintain) must leave room for the statement that starts last: half of
// it.
const maintainBudget = 5 * time.Second

func init() {
	guest.OnCron("maintain", func(sdk.CronEvent) error {
		maintain(maintainBudget)
		return nil
	})
}

// maintain is the hourly upkeep. Each step stops when the budget is used and
// swallows its own error: the next run starts again where this one stopped,
// and the cron never fails (CONTRACT.md section 11). After the timetable come
// pay's steps (old webhook ids, expired credits, products Stripe is behind on,
// subscriptions of deleted accounts) and last the retention of customer data.
func maintain(budget time.Duration) {
	deadline := now().Add(budget)
	over := func() bool { return !now().Before(deadline) }
	if _, err := generateSessions(0, over); err != nil {
		logStep("generate", err)
	}
	if over() {
		return
	}
	pruneWebhookEvents()
	if over() {
		return
	}
	expireCredits()
	if over() {
		return
	}
	resyncProducts(over, deadline)
	if over() {
		return
	}
	endOrphanMemberships(over, deadline)
	if over() {
		return
	}
	st, err := loadSettings()
	if err != nil {
		logStep("retention settings", err)
		return
	}
	if err := retention(st, over); err != nil {
		logStep("retention", err)
	}
	if over() {
		return
	}
	purgeRoomBlocks()
}

// roomBlocksPurgeSQL deletes owner blocks that ended more than 30 days ago, 500
// a run. Bookings are never deleted here: retention_months rules them.
const roomBlocksPurgeSQL = `DELETE FROM cb_room_blocks WHERE id IN (SELECT id FROM cb_room_blocks WHERE ends_at < now() - interval '30 days' ORDER BY id LIMIT 500)`

func purgeRoomBlocks() {
	if err := dbExec(roomBlocksPurgeSQL); err != nil {
		logStep("purge room blocks", err)
	}
}
