package main

import (
	"strconv"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnCron("reviews", onReviews)
}

// reviewSweeps are the review retention rules and the rating re-derive, run in
// this order. Every rule uses the database clock and is safe to repeat and to
// run twice at once. Reviews, replies and reports never go while they are live:
// only unconfirmed reviews, decided reports, removed reviews and day counters.
var reviewSweeps = []string{
	// reviews never confirmed: 7 days after they were written (their address goes with them)
	`DELETE FROM lst_reviews WHERE status = 'unconfirmed' AND created_at < now() - interval '7 days'`,
	// decided reports: 12 months after the decision
	`DELETE FROM lst_review_reports WHERE status IN ('kept','removed') AND decided_at < now() - interval '12 months'`,
	// removed reviews: 12 months after the removal (the report trail)
	`DELETE FROM lst_reviews WHERE status = 'removed' AND removed_at < now() - interval '12 months'`,
	// day counters: two days
	`DELETE FROM lst_review_limits WHERE day < current_date - 2`,
	// the rating columns follow the published reviews
	`UPDATE lst_entries e SET rating_avg = x.a, rating_count = x.n FROM (SELECT e2.entity_id, (SELECT round(avg(stars)::numeric,2) FROM lst_reviews WHERE entity_id = e2.entity_id AND status='published') AS a, (SELECT count(*)::int FROM lst_reviews WHERE entity_id = e2.entity_id AND status='published') AS n FROM lst_entries e2) x WHERE x.entity_id = e.entity_id AND (e.rating_avg IS DISTINCT FROM x.a OR e.rating_count <> x.n)`,
}

// onReviews runs every hour. A step that fails is logged by its number and the
// next run tries again; the job never fails.
func onReviews(sdk.CronEvent) error {
	start := now()
	for i, q := range reviewSweeps {
		if now().Sub(start) > sweepBudget {
			return nil
		}
		if err := dbExec(q); err != nil {
			logLine("listings reviews sweep failed: " + strconv.Itoa(i))
		}
	}
	return nil
}
