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

// feedShare is the part of the budget the feed build may use; the rest is left
// for the collection caches, so a feed that never fits cannot starve them.
const feedShare = 2

// refresh rebuilds the stored feed within half the budget, then the missing or
// stale collection caches within all of it. The feed goes first: a request
// never builds it. It never fails; the next run picks up what this one left.
func refresh(budget time.Duration) {
	dropInstanceCaches()
	start := now()
	deadline := start.Add(budget)
	feedDeadline := start.Add(budget / feedShare)
	over := func() bool { return !now().Before(deadline) }
	feedOver := func() bool { return !now().Before(feedDeadline) }
	if err := refreshFeed(feedOver); err != nil {
		logStep("feed", err)
	}
	if feedOver() {
		logLine("cart refresh feed step out of time")
	}
	if err := refreshStale(over); err != nil {
		logStep("collections", err)
	}
}
