package main

import (
	"strconv"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnCron("contributors", onContributors)
}

// sweepBudget is how long one run of the contributors job may take.
const sweepBudget = 20 * time.Second

// contributorSweeps are the retention rules, run in this order. Every rule uses
// the database clock and is safe to repeat and to run twice at once.
// Claims in the owner queue (waiting) are kept until decided.
var contributorSweeps = []string{
	// sign-in tokens and codes: 24 hours after they expired
	`DELETE FROM lst_signin_tokens WHERE expires_at < now() - interval '24 hours'`,
	`DELETE FROM lst_claim_codes WHERE expires_at < now() - interval '24 hours'`,
	// sessions: when they expire
	`DELETE FROM lst_sessions WHERE expires_at < now()`,
	// notes: 30 days after the decision
	`DELETE FROM lst_claim_notes n USING lst_claims c WHERE c.id = n.claim_id AND c.decided_at < now() - interval '30 days'`,
	// ended claims: 30 days after the decision; unanswered ones 30 days after the last change
	`DELETE FROM lst_claims WHERE status IN ('rejected', 'revoked') AND decided_at < now() - interval '30 days'`,
	`DELETE FROM lst_claims WHERE status = 'pending' AND updated_at < now() - interval '30 days'`,
	// suggestions: 90 days after the decision; submissions: 30 days after published or declined.
	// Open and sent rows wait for the owner and are never deleted by age.
	`DELETE FROM lst_suggestions WHERE status IN ('published', 'declined') AND decided_at < now() - interval '90 days'`,
	`DELETE FROM lst_submissions WHERE status IN ('published', 'declined') AND decided_at < now() - interval '30 days'`,
	// staged submissions the owner never decided: declined after 30 days, so they cannot link later
	`UPDATE lst_submissions SET status = 'declined', decided_at = now(), decided_by = 'expired' WHERE status = 'sent' AND sent_at < now() - interval '30 days'`,
	// accounts with no claim left and nothing waiting, 30 days after the last sign-in
	`DELETE FROM lst_contributors c WHERE NOT EXISTS (SELECT 1 FROM lst_claims WHERE contributor_id = c.id)
 AND NOT EXISTS (SELECT 1 FROM lst_suggestions WHERE contributor_id = c.id AND status IN ('open', 'sent'))
 AND NOT EXISTS (SELECT 1 FROM lst_submissions WHERE contributor_id = c.id AND status IN ('open', 'sent'))
 AND COALESCE(c.last_signin_at, c.created_at) < now() - interval '30 days'`,
	// the claimed mark follows the approved claims
	`UPDATE lst_entries e SET claimed = x.v FROM (SELECT e2.entity_id, EXISTS (SELECT 1 FROM lst_claims WHERE entity_id = e2.entity_id AND status = 'approved') AS v FROM lst_entries e2) x WHERE x.entity_id = e.entity_id AND e.claimed IS DISTINCT FROM x.v`,
}

// onContributors runs every hour. A step that fails is logged by its number and
// the next run tries again; the job never fails.
func onContributors(sdk.CronEvent) error {
	start := now()
	for i, q := range contributorSweeps {
		if now().Sub(start) > sweepBudget {
			return nil
		}
		if err := dbExec(q); err != nil {
			logLine("listings contributors sweep failed: " + strconv.Itoa(i))
		}
	}
	return nil
}
