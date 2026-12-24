package main

import "hatamoto.dev/sdk"

const (
	sqlSweepTokens = `DELETE FROM purchase_tokens WHERE expires_at <= now()`
	sqlSweepEvents = `DELETE FROM review_events WHERE expires_at <= now()`
)

// sweepExpired deletes expired review tokens and event keys. Best effort: an
// error leaves them for the next sweep. Called for every received event, the
// only way rows are added, so the tables stay bounded without a cron.
func sweepExpired() {
	_ = dbExec(sqlSweepTokens)
	_ = dbExec(sqlSweepEvents)
}

// onEntityDeleted removes the votes, the review tokens and the stored path of a deleted entity.
// It fails open: a database error is not a hook failure.
func onEntityDeleted(ev sdk.EntityEvent) error {
	if !isUUID(ev.ID) {
		return nil
	}
	if err := dbExec(`DELETE FROM votes WHERE entity_id = $1::uuid`, ev.ID); err != nil {
		return nil
	}
	_ = dbExec(`DELETE FROM pages WHERE entity_id = $1::uuid`, ev.ID)
	_ = dbExec(`DELETE FROM purchase_tokens WHERE product_id = $1::uuid`, ev.ID)
	return nil
}
