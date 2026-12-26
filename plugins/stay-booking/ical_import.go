package main

import (
	"errors"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	icalBudget   = 8 * time.Second // the cron call may run 10 s
	icalFeedsMax = 60              // feeds read per run

	icalHorizonDays = 730 // imported nights run from today to this many days after it
)

func init() {
	guest.OnCron("ical", func(sdk.CronEvent) error {
		runICal(newDeadline(icalBudget))
		return nil
	})
}

// feedRow is a feed that is due.
type feedRow struct {
	ID         int64  `json:"id"`
	RoomTypeID string `json:"room_type_id"`
	URL        string `json:"url"`
}

// runICal syncs the due feeds, oldest first, while there is time. It never
// fails: a feed that is not finished stays due and the next run resumes it.
func runICal(dl deadline) {
	var feeds []feedRow
	if err := dbJSON(`SELECT coalesce(jsonb_agg(to_jsonb(t)), '[]'::jsonb) FROM (
  SELECT id, room_type_id, url FROM stay_ical_feeds WHERE next_due <= now() ORDER BY next_due, id LIMIT $1::int) t`,
		&feeds, icalFeedsMax); err != nil {
		logStep("ical feeds", err)
		return
	}
	if len(feeds) == 0 {
		return
	}
	s, _ := readFlowSettings()
	today := hotelToday(s.Loc)
	for _, f := range feeds {
		if dl.left() < minCallLeftMS {
			return
		}
		if err := syncFeed(f, s.Loc, today, dl); err != nil {
			logStep("ical sync", err)
		}
	}
}

// syncFeed reads one feed and brings its events and nights in line. A failed
// or incomplete read keeps every row and records the reason and counts the
// failure; the third one in a row queues the owner's email (feedFailedSQL). A
// storage error is no failure of the feed: only the reason is kept. A feed
// that runs out of time is left due. Every step can run again.
func syncFeed(f feedRow, loc *time.Location, today string, dl deadline) error {
	reason, _, err := readFeed(f, loc, today, dl)
	if reason != "" {
		return feedFailed(f.ID, reason)
	}
	if err != nil {
		// A database error must not leave "Last sync OK" on the feed. Nothing
		// was released: the release step is the last one and never ran.
		_ = feedNotStored(f.ID)
	}
	return err
}

// readFeed fetches one feed and stores its events. It returns the reason the
// feed could not be read ("" = read, or not reached for lack of time), whether
// it was read to the end (done: the good read is recorded) and a storage
// error. It writes no failure itself.
func readFeed(f feedRow, loc *time.Location, today string, dl deadline) (reason string, done bool, err error) {
	body, reason := fetchICal(f.URL, dl)
	if reason == reasonNoTime {
		return "", false, nil
	}
	if reason != "" {
		return reason, false, nil
	}
	stays, err := parseICalStays(body, loc, today)
	if errors.Is(err, errTooManyEvents) {
		return "the calendar has too many events", false, nil
	}
	if err != nil {
		return "the answer was not a calendar", false, nil
	}
	echo := loadEchoes(f, today)
	var uids []string
	for _, st := range stays {
		if st.Cancelled || st.CheckOut.Format(dateLayout) <= today {
			continue
		}
		win, ok := clampToWindow(st, today)
		if !ok {
			continue
		}
		// Our own export read back: not stored. An event stored before stays
		// whatever its dates (see isEcho).
		if echo.isEcho(st, win) {
			continue
		}
		if dl.left() <= 0 {
			return "", false, nil
		}
		uids = append(uids, st.UID)
		if err := syncEvent(f, st, win); err != nil {
			return "", false, err
		}
	}
	if dl.left() <= 0 {
		return "", false, nil
	}
	// Events that are gone from the feed (or cancelled, or past) release their
	// nights; the nights and clashes follow the event by cascade.
	if uids == nil {
		uids = []string{}
	}
	if err := dbExec(`DELETE FROM stay_ical_events WHERE feed_id = $1
  AND uid NOT IN (SELECT jsonb_array_elements_text($2::jsonb))`, f.ID, uids); err != nil {
		return "", false, err
	}
	if err := dbExec(feedOKSQL, f.ID, len(uids)); err != nil {
		return "", false, err
	}
	return "", true, nil
}

// feedOKSQL records a good read ($1 feed id, $2 events kept): it clears the
// failure count and, when the owner had been told the feed is broken, queues
// the recovered email. The old row is locked first so the mail is queued once
// even when two reads finish together.
const feedOKSQL = `WITH old AS (SELECT id, alerted_at FROM stay_ical_feeds WHERE id = $1 FOR UPDATE),
up AS (UPDATE stay_ical_feeds f SET last_ok_at = now(), last_error = NULL, last_count = $2::int, fail_count = 0, alerted_at = NULL,
  next_due = now() + interval '15 minutes' FROM old WHERE f.id = old.id RETURNING f.id)
INSERT INTO stay_mail_queue (kind, ref_id, payload) SELECT 'owner_feed_recovered', old.id, '' FROM old JOIN up ON up.id = old.id WHERE old.alerted_at IS NOT NULL`

// clampToWindow cuts an event to the import window, today up to the horizon,
// so a long stay already under way, an owner block or a "not available" range
// keeps the nights it still owns. An event that starts at or after the horizon
// has nothing to place and is refused (not an error: the rest of the feed is
// read). today is a YYYY-MM-DD hotel date.
func clampToWindow(st icalStay, today string) (icalStay, bool) {
	t, err := time.ParseInLocation(dateLayout, today, st.CheckIn.Location())
	if err != nil {
		return st, false
	}
	horizon := t.AddDate(0, 0, icalHorizonDays)
	if !st.CheckIn.Before(horizon) {
		return st, false
	}
	if st.CheckIn.Before(t) {
		st.CheckIn = t
	}
	if st.CheckOut.After(horizon) {
		st.CheckOut = horizon
	}
	return st, st.CheckIn.Before(st.CheckOut)
}

// feedFailedSQL records a failed read ($1 feed id, $2 reason, $3 failures in a
// row that make the feed broken). The old row is locked first, so the broken
// email is queued only on the read that sets alerted_at.
const feedFailedSQL = `WITH old AS (SELECT id, alerted_at FROM stay_ical_feeds WHERE id = $1 FOR UPDATE),
up AS (UPDATE stay_ical_feeds f SET last_error = $2, fail_count = f.fail_count + 1, next_due = now() + interval '15 minutes',
    alerted_at = CASE WHEN f.alerted_at IS NULL AND f.fail_count + 1 >= $3::int THEN now() ELSE f.alerted_at END
  FROM old WHERE f.id = old.id RETURNING f.id, f.alerted_at)
INSERT INTO stay_mail_queue (kind, ref_id, payload)
SELECT 'owner_feed_broken', old.id, '' FROM old JOIN up ON up.id = old.id WHERE old.alerted_at IS NULL AND up.alerted_at IS NOT NULL`

// feedFailed records why a feed was not read, counts the failure and keeps its rows.
func feedFailed(id int64, reason string) error {
	return dbExec(feedFailedSQL, id, reason, feedBrokenAfter)
}

// feedNotStored records that a read could not be stored. It is no failure of
// the feed: the count is left alone.
func feedNotStored(id int64) error {
	return dbExec(`UPDATE stay_ical_feeds SET last_error = $2, next_due = now() + interval '15 minutes' WHERE id = $1`,
		id, "the calendar could not be stored")
}

// syncEvent stores one event and places its nights when they are not all
// there: a new event, one whose range grew or whose placement was cut short,
// or one with open clashes (a lapsed hold or a cancelled booking may have freed a night).
// The event row keeps the feed's own dates (the Today page reads them as the
// arrival and departure); win, st cut to the import window, bounds the nights.
func syncEvent(f feedRow, st, win icalStay) error {
	ci, co := st.CheckIn.Format(dateLayout), st.CheckOut.Format(dateLayout)
	in, out := win.CheckIn.Format(dateLayout), win.CheckOut.Format(dateLayout)
	var ev struct {
		ID      int64 `json:"id"`
		New     bool  `json:"new"`
		Placed  int   `json:"placed"`
		Clashes int   `json:"clashes"`
	}
	// The event keeps the nights it still covers; the ones outside its range
	// and their clashes go in the same statement. A range that grows or slides
	// (an event cut at the horizon moves every day) leaves the rest in place,
	// so no night is free for a hold in between.
	if err := dbJSON(`WITH up AS (
  INSERT INTO stay_ical_events (feed_id, uid, summary, check_in, check_out) VALUES ($1, $2, $3, $4::date, $5::date)
  ON CONFLICT (feed_id, uid) DO UPDATE SET summary = EXCLUDED.summary, check_in = EXCLUDED.check_in,
    check_out = EXCLUDED.check_out, seen_at = now()
  RETURNING id, (xmax = 0) AS fresh
), gone AS (
  DELETE FROM stay_nights WHERE ical_event_id IN (SELECT id FROM up) AND (night < $6::date OR night >= $7::date) RETURNING 1
), goneclash AS (
  DELETE FROM stay_ical_clashes WHERE event_id IN (SELECT id FROM up) AND (night < $6::date OR night >= $7::date) RETURNING 1
)
SELECT jsonb_build_object('id', up.id, 'new', up.fresh,
  'placed', (SELECT count(*) FROM stay_nights WHERE ical_event_id = up.id AND night >= $6::date AND night < $7::date),
  'clashes', (SELECT count(*) FROM stay_ical_clashes WHERE event_id = up.id AND night >= $6::date AND night < $7::date))
FROM up`, &ev, f.ID, st.UID, st.Summary, ci, co, in, out); err != nil {
		return err
	}
	if !ev.New && ev.Clashes == 0 && ev.Placed >= win.nights() {
		return nil
	}
	if err := placeEvent(ev.ID, f.RoomTypeID, in, out); err != nil {
		return err
	}
	return recordClashes(ev.ID, in, out)
}

// placeEvent writes the event's missing nights, each on the lowest-id active
// unit of the room type that is free that night and not closed, preferring a
// unit free for the whole stay. Imported nights carry expires_at = 'infinity':
// the live-night rule (booking_id IS NOT NULL OR expires_at > now()) then counts
// them, and no hold takes them over. The conflict clause takes over only the
// night of a lapsed hold, as holdUnitSQL does; a live hold or a booking wins.
const placeEventSQL = `WITH w AS (SELECT $1::text AS rt, $2::date AS ci, $3::date AS co, $4::bigint AS ev),
want AS (
  SELECT w.ci + i AS night FROM w, generate_series(0, (w.co - w.ci) - 1) AS i
  WHERE NOT EXISTS (SELECT 1 FROM stay_nights n WHERE n.ical_event_id = w.ev AND n.night = w.ci + i)
), cand AS (
  SELECT su.id, NOT EXISTS (SELECT 1 FROM stay_nights n, w WHERE n.unit_id = su.id AND n.night >= w.ci AND n.night < w.co
      AND (n.booking_id IS NOT NULL OR n.expires_at > now()) AND n.ical_event_id IS DISTINCT FROM w.ev) AS whole
  FROM stay_units su, w WHERE su.room_type_id = w.rt AND su.active
), pick AS (
  SELECT DISTINCT ON (want.night) cand.id AS unit_id, want.night FROM want JOIN cand
    ON NOT EXISTS (SELECT 1 FROM stay_nights n WHERE n.unit_id = cand.id AND n.night = want.night
         AND (n.booking_id IS NOT NULL OR n.expires_at > now()))
   AND NOT EXISTS (SELECT 1 FROM stay_closed_dates c, stay_units su2 WHERE su2.id = cand.id
         AND c.first_night <= want.night AND c.last_night >= want.night
         AND (c.unit_id = su2.id OR (c.unit_id IS NULL AND (c.room_type_id IS NULL OR c.room_type_id = su2.room_type_id))))
  ORDER BY want.night, cand.whole DESC,
    cand.id IN (SELECT n.unit_id FROM stay_nights n WHERE n.ical_event_id = (SELECT ev FROM w)) DESC, cand.id
)
INSERT INTO stay_nights (unit_id, night, source, ical_event_id, expires_at)
SELECT unit_id, night, 'ical', (SELECT ev FROM w), 'infinity' FROM pick
ON CONFLICT (unit_id, night) DO UPDATE SET hold_id = NULL, booking_id = NULL, source = 'ical',
  ical_event_id = EXCLUDED.ical_event_id, expires_at = 'infinity'
WHERE stay_nights.booking_id IS NULL AND stay_nights.expires_at <= now()`

func placeEvent(eventID int64, roomTypeID, in, out string) error {
	return dbExec(placeEventSQL, roomTypeID, in, out, eventID)
}

// recordClashSQL ($1 event id, $2 first night, $3 end) writes a clash row for
// each night of the event that has no unit. When a night is new as a clash and
// a booking or a live hold owns it on a unit of the event's room type, it
// queues one owner email for the event (nothing while one is pending). Clash
// rows stay while the clash lasts, so a later read of the same clash queues
// nothing. Nights held by another channel event or closed by the owner are no
// booking: no email.
const recordClashSQL = `WITH ins AS (INSERT INTO stay_ical_clashes (event_id, night)
  SELECT $1::bigint, g::date FROM generate_series($2::date, $3::date - 1, interval '1 day') AS s(g)
  WHERE NOT EXISTS (SELECT 1 FROM stay_nights n WHERE n.ical_event_id = $1::bigint AND n.night = g::date)
  ON CONFLICT (event_id, night) DO NOTHING RETURNING night)
INSERT INTO stay_mail_queue (kind, ref_id, payload)
SELECT 'owner_channel_clash', $1::bigint, '' WHERE EXISTS (
  SELECT 1 FROM ins JOIN stay_nights n ON n.night = ins.night
  JOIN stay_units su ON su.id = n.unit_id
  JOIN stay_ical_events e ON e.id = $1::bigint JOIN stay_ical_feeds f ON f.id = e.feed_id AND f.room_type_id = su.room_type_id
  WHERE n.booking_id IS NOT NULL OR (n.hold_id IS NOT NULL AND n.expires_at > now()))
AND NOT EXISTS (SELECT 1 FROM stay_mail_queue WHERE kind = 'owner_channel_clash' AND ref_id = $1::bigint)`

// recordClashes writes a clash row for each night of the event that has no
// unit (queueing the owner email of a new clash over a booking or a live
// hold), and removes the rows of nights that are placed now.
func recordClashes(eventID int64, in, out string) error {
	if err := dbExec(recordClashSQL, eventID, in, out); err != nil {
		return err
	}
	return dbExec(`DELETE FROM stay_ical_clashes c WHERE c.event_id = $1
  AND EXISTS (SELECT 1 FROM stay_nights n WHERE n.ical_event_id = c.event_id AND n.night = c.night)`, eventID)
}
