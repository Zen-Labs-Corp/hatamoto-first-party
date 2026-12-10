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
// and the cron never fails. Later lanes add their steps here (CONTRACT.md
// section 11): retention (desk); pay's steps follow the timetable (old webhook
// ids, expired credits, products Stripe is behind on).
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
}
