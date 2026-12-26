package main

import (
	"strconv"
	"strings"
	"time"
)

const (
	freshStale     = 5 * time.Minute  // a feed read more recently than this is not read again
	freshPerFeed   = 2 * time.Second  // longest one feed may take
	freshBudget    = 2 * time.Second  // longest all feeds of one hold may take
	freshFeedsMax  = 6                // most feeds read before one hold
	freshSlots     = 2                // most fresh reads of one site at once
	freshSlotLease = 10 * time.Second // a slot not released is free again after this
)

// A fresh read holds one plugin instance for as long as its fetches take, and
// instances are few, so the time and the number of readers are both bounded:
// one hold spends at most freshBudget on feeds (a fetch is one synchronous host
// call, so feeds are read one after the other), and at most freshSlots holds of
// a site read at once. The slots are two lease rows in stay_meta ('fs:1',
// 'fs:2', value = claim time) because instances share no memory. A hold that
// finds no free slot reads nothing and holds on the stored data, unless
// another request is reading a feed of the room type right now (freshReadingSQL).

// staleFeedsSQL lists the feeds of a room type that are not fresh ($1 room
// type id, $2 most feeds): never read, or last read more than freshStale ago,
// oldest first. It also takes a slot (only when there is such a feed) and
// claims each feed: the stay_meta key 'fr:<feed id>' is upserted with now() only
// when its last claim is over freshStale old, and only feeds whose claim
// succeeded are returned. So a feed is read at most once per freshStale
// whatever the outcome, and parallel holds do not both read it. The answer is
// {"slot","stamp","feeds","busy"}: slot is null when none was taken, busy is
// true when there were stale feeds but no free slot. Claims of deleted feeds
// are pruned.
const staleFeedsSQL = `WITH gone AS (DELETE FROM stay_meta m WHERE m.key LIKE 'fr:%' AND NOT EXISTS (
    SELECT 1 FROM stay_ical_feeds f WHERE 'fr:' || f.id = m.key) RETURNING 1),
c AS (SELECT id, room_type_id, url, last_ok_at FROM stay_ical_feeds f WHERE room_type_id = $1
    AND (last_ok_at IS NULL OR last_ok_at < now() - interval '5 minutes')
    AND NOT EXISTS (SELECT 1 FROM stay_meta m WHERE m.key = 'fr:' || f.id
      AND CASE WHEN m.key = 'fr:' || f.id THEN m.value::timestamptz >= now() - interval '5 minutes' ELSE false END)
    ORDER BY last_ok_at NULLS FIRST, id LIMIT $2::int),
free AS (SELECT k FROM unnest(ARRAY['fs:1', 'fs:2']) k WHERE EXISTS (SELECT 1 FROM c)
    AND NOT EXISTS (SELECT 1 FROM stay_meta m WHERE m.key = k
      AND CASE WHEN m.key = k THEN m.value::timestamptz >= now() - interval '10 seconds' ELSE false END)
    ORDER BY random() LIMIT 1),
slot AS (INSERT INTO stay_meta (key, value) SELECT k, now()::text FROM free
  ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value WHERE stay_meta.value::timestamptz < now() - interval '10 seconds' RETURNING key, value),
claim AS (INSERT INTO stay_meta (key, value) SELECT 'fr:' || id, now()::text FROM c WHERE EXISTS (SELECT 1 FROM slot)
  ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value WHERE stay_meta.value::timestamptz < now() - interval '5 minutes' RETURNING key)
SELECT jsonb_build_object('slot', (SELECT key FROM slot), 'stamp', (SELECT value FROM slot),
  'busy', EXISTS (SELECT 1 FROM c) AND NOT EXISTS (SELECT 1 FROM slot),
  'feeds', COALESCE(jsonb_agg(jsonb_build_object('id', c.id, 'room_type_id', c.room_type_id, 'url', c.url) ORDER BY c.last_ok_at NULLS FIRST, c.id)
    FILTER (WHERE 'fr:' || c.id IN (SELECT key FROM claim)), '[]'::jsonb))
FROM c`

// releaseFreshSQL frees the slot ($1 key, $2 stamp: only our own claim) and
// drops the claims of the feeds that were not reached ($3 array literal of
// feed ids), so the next hold reads them.
const releaseFreshSQL = `DELETE FROM stay_meta WHERE (key = $1 AND value = $2) OR key IN (SELECT 'fr:' || x FROM unnest($3::bigint[]) x)`

// freshReadingSQL ($1 room type id) tells whether a feed of the room type is
// being read by another request: its claim is younger than 5 seconds and no
// good read landed since the claim. It is its own statement so that it sees a
// claim the concurrent claimer committed after staleFeedsSQL took its snapshot.
const freshReadingSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM stay_ical_feeds f JOIN stay_meta m ON m.key = 'fr:' || f.id
  WHERE f.room_type_id = $1 AND CASE WHEN m.key = 'fr:' || f.id THEN m.value::timestamptz >= now() - interval '5 seconds'
    AND (f.last_ok_at IS NULL OR f.last_ok_at < m.value::timestamptz) ELSE false END))`

// freshClaim is the answer of staleFeedsSQL.
type freshClaim struct {
	Slot  string    `json:"slot"` // "" when no slot was taken
	Stamp string    `json:"stamp"`
	Busy  bool      `json:"busy"`
	Feeds []feedRow `json:"feeds"`
}

// freshRead re-reads the stale feeds of one whole-home room type before a hold.
// All feeds together get at most freshBudget, each at most freshPerFeed, and
// only while a site slot is free. A feed that fails keeps its stored nights, its
// row is not touched (the cron counts failures) and its claim stays; a feed not
// reached for lack of time is un-claimed. One fixed log line is written when
// anything was kept. It never fails: the hold goes on with the stored data. It
// returns true only when this request read nothing and another request is
// reading a feed of the room type right now, so the hold should step aside.
func freshRead(roomTypeID string, loc *time.Location, today string) (reading bool) {
	var c freshClaim
	if err := dbJSON(staleFeedsSQL, &c, roomTypeID, freshFeedsMax); err != nil {
		return false
	}
	if c.Slot == "" {
		if c.Busy {
			logLine("stay-booking fresh read: kept stored data")
		}
		return feedBeingRead(roomTypeID) // this request reads nothing
	}
	all := newDeadline(freshBudget)
	kept := 0
	var unreached []string
	for _, f := range c.Feeds {
		if all.left() < minCallLeftMS {
			kept++
			unreached = append(unreached, strconv.FormatInt(f.ID, 10))
			continue
		}
		reason, done, err := readFeed(f, loc, today, earlier(all, newDeadline(freshPerFeed)))
		if reason != "" || !done || err != nil {
			kept++
		}
	}
	_ = dbExec(releaseFreshSQL, c.Slot, c.Stamp, "{"+strings.Join(unreached, ",")+"}")
	if kept > 0 {
		logLine("stay-booking fresh read: kept stored data")
	}
	// A slot taken but every claim lost to a concurrent request: nothing was read here.
	return len(c.Feeds) == 0 && feedBeingRead(roomTypeID)
}

// feedBeingRead reports whether another request is reading a feed of the room
// type now (freshReadingSQL). An error reads as false: the hold goes on with
// the stored data.
func feedBeingRead(roomTypeID string) bool {
	var reading bool
	if err := dbJSON(freshReadingSQL, &reading, roomTypeID); err != nil {
		return false
	}
	return reading
}
