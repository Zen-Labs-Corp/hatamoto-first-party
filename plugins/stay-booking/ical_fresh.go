package main

import (
	"time"
)

const (
	freshStale    = 5 * time.Minute // a feed read more recently than this is not read again
	freshPerFeed  = 2 * time.Second // longest one feed may take
	freshBudget   = 6 * time.Second // longest all feeds of one hold may take
	freshFeedsMax = 6               // most feeds read before one hold
)

// staleFeedsSQL lists the feeds of a room type that are not fresh ($1 room
// type id, $2 most feeds): never read, or last read more than freshStale ago,
// oldest first. It also claims each of them: the stay_meta key 'fr:<feed id>'
// is upserted with now() only when its last claim is over freshStale old, and
// only feeds whose claim succeeded are returned. So a feed is read at most once
// per freshStale whatever the outcome, and parallel holds do not both read it.
// Claims of deleted feeds are pruned.
const staleFeedsSQL = `WITH gone AS (DELETE FROM stay_meta m WHERE m.key LIKE 'fr:%' AND NOT EXISTS (
    SELECT 1 FROM stay_ical_feeds f WHERE 'fr:' || f.id = m.key) RETURNING 1),
c AS (SELECT id, room_type_id, url, last_ok_at FROM stay_ical_feeds WHERE room_type_id = $1
    AND (last_ok_at IS NULL OR last_ok_at < now() - interval '5 minutes') ORDER BY last_ok_at NULLS FIRST, id LIMIT $2::int),
claim AS (INSERT INTO stay_meta (key, value) SELECT 'fr:' || id, now()::text FROM c
  ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value WHERE stay_meta.value::timestamptz < now() - interval '5 minutes' RETURNING key)
SELECT COALESCE(jsonb_agg(jsonb_build_object('id', c.id, 'room_type_id', c.room_type_id, 'url', c.url) ORDER BY c.last_ok_at NULLS FIRST, c.id), '[]'::jsonb)
FROM c WHERE 'fr:' || c.id IN (SELECT key FROM claim)`

// freshRead re-reads the stale feeds of one whole-home room type before a hold.
// Each feed gets at most freshPerFeed and all of them freshBudget; a feed that
// fails or is not reached keeps its stored nights and its row is not touched
// (the cron counts failures). One fixed log line is written when anything was
// kept. It never fails: the hold goes on with the stored data.
func freshRead(roomTypeID string, loc *time.Location, today string) {
	var feeds []feedRow
	if err := dbJSON(staleFeedsSQL, &feeds, roomTypeID, freshFeedsMax); err != nil || len(feeds) == 0 {
		return
	}
	all := newDeadline(freshBudget)
	kept := 0
	for _, f := range feeds {
		if all.left() < minCallLeftMS {
			kept++
			continue
		}
		reason, done, err := readFeed(f, loc, today, earlier(all, newDeadline(freshPerFeed)))
		if reason != "" || !done || err != nil {
			kept++
		}
	}
	if kept > 0 {
		logLine("stay-booking fresh read: kept stored data")
	}
}
