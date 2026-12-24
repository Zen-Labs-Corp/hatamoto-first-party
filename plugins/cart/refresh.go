package main

import (
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// refreshBudget is what one refresh run may spend: the cron call may run 10 s.
const refreshBudget = 8 * time.Second

func init() {
	guest.OnCron(cronRefresh, func(sdk.CronEvent) error {
		refresh(refreshBudget)
		return nil
	})
}

// refresh rebuilds the stored feed, then the missing or stale collection
// caches, on one budget. The feed goes first: a request never builds it. It
// never fails; the next run picks up what this one left.
func refresh(budget time.Duration) {
	dropInstanceCaches()
	deadline := now().Add(budget)
	over := func() bool { return !now().Before(deadline) }
	if err := refreshFeed(over); err != nil {
		logStep("feed", err)
	}
	if err := refreshStale(over); err != nil {
		logStep("collections", err)
	}
}
