package main

// Retention of the newsletter tables, in the batched shape of prune.go. Send
// logs go after 13 months and webhook replay ids after 30 days. Suppressions
// are kept until the owner removes them: a bounced or unsubscribed address
// must stay refused. Deleting a member (prune.go) removes its sends and welcome
// with it (ON DELETE CASCADE).
const (
	sqlPruneSends      = `DELETE FROM sends WHERE id IN (SELECT id FROM sends WHERE created_at < $1::timestamptz LIMIT $2::int)`
	sqlPruneHookEvents = `DELETE FROM webhook_events WHERE (provider, event_id) IN (SELECT provider, event_id FROM webhook_events WHERE received_at < $1::timestamptz LIMIT $2::int)`
)
