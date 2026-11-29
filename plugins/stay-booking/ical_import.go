package main

import (
	"errors"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	icalBudget   = 8 * time.Second // the cron call may run 10 s
	icalFeedsMax = 60              // feeds read per run

	icalHorizonDays   = 730 // imported nights stop this many days after today
	icalMaxStayNights = 90  // longer events (a "not available until 2099" block) are skipped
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
// or incomplete read keeps every row and only records the reason. A feed that
// runs out of time is left due. Every step can run again.
func syncFeed(f feedRow, loc *time.Location, today string, dl deadline) error {
	err := readFeed(f, loc, today, dl)
	if err != nil {
		// A database error must not leave "Last sync OK" on the feed. Nothing
		// was released: the release step is the last one and never ran.
		_ = feedFailed(f.ID, "the calendar could not be stored")
	}
	return err
}

func readFeed(f feedRow, loc *time.Location, today string, dl deadline) error {
	body, reason := fetchICal(f.URL, dl)
	if reason == reasonNoTime {
		return nil
	}
	if reason != "" {
		return feedFailed(f.ID, reason)
	}
	stays, err := parseICalStays(body, loc, today)
	if errors.Is(err, errTooManyEvents) {
		return feedFailed(f.ID, "the calendar has too many events")
	}
	if err != nil {
		return feedFailed(f.ID, "the answer was not a calendar")
	}
	var uids []string
	skipped := 0
	for _, st := range stays {
		if st.Cancelled || st.CheckOut.Format(dateLayout) <= today {
			continue
		}
		st, ok := withinLimits(st, today)
		if !ok {
			skipped++
			continue
		}
		if dl.left() <= 0 {
			return nil
		}
		uids = append(uids, st.UID)
		if err := syncEvent(f, st); err != nil {
			return err
		}
	}
	if dl.left() <= 0 {
		return nil
	}
	if skipped > 0 {
		_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "stay-booking ical skipped " + strconv.Itoa(skipped) + " events outside the limits"}, nil)
	}
	// Events that are gone from the feed (or cancelled, or past) release their
	// nights; the nights and clashes follow the event by cascade.
	if uids == nil {
		uids = []string{}
	}
	if err := dbExec(`DELETE FROM stay_ical_events WHERE feed_id = $1
  AND uid NOT IN (SELECT jsonb_array_elements_text($2::jsonb))`, f.ID, uids); err != nil {
		return err
	}
	return dbExec(`UPDATE stay_ical_feeds SET last_ok_at = now(), last_error = NULL, last_count = $2::int,
  next_due = now() + interval '15 minutes' WHERE id = $1`, f.ID, len(uids))
}

// withinLimits keeps an event's nights inside the import window: an event
// longer than icalMaxStayNights, or one that starts beyond the horizon, is
// refused (not an error: the rest of the feed is read), and one that reaches
// past the horizon ends there. today is a YYYY-MM-DD hotel date.
func withinLimits(st icalStay, today string) (icalStay, bool) {
	if daysBetween(st.CheckIn, st.CheckOut) > icalMaxStayNights {
		return st, false
	}
	t, err := time.ParseInLocation(dateLayout, today, st.CheckIn.Location())
	if err != nil {
		return st, false
	}
	horizon := t.AddDate(0, 0, icalHorizonDays)
	if !st.CheckIn.Before(horizon) {
		return st, false
	}
	if st.CheckOut.After(horizon) {
		st.CheckOut = horizon
	}
	return st, true
}

// daysBetween is the number of calendar days from a to b (both midnights).
func daysBetween(a, b time.Time) int {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return int(time.Date(by, bm, bd, 0, 0, 0, 0, time.UTC).Sub(time.Date(ay, am, ad, 0, 0, 0, 0, time.UTC)).Hours() / 24)
}

// feedFailed records why a feed was not read and keeps its rows.
func feedFailed(id int64, reason string) error {
	return dbExec(`UPDATE stay_ical_feeds SET last_error = $2, next_due = now() + interval '15 minutes' WHERE id = $1`, id, reason)
}

// syncEvent stores one event and places its nights when they are not all
// there: a new or moved event, one whose placement was cut short, or one with
// open clashes (a lapsed hold or a cancelled booking may have freed a night).
func syncEvent(f feedRow, st icalStay) error {
	in, out := st.CheckIn.Format(dateLayout), st.CheckOut.Format(dateLayout)
	var ev struct {
		ID      int64 `json:"id"`
		New     bool  `json:"new"`
		Changed bool  `json:"changed"`
		Placed  int   `json:"placed"`
		Clashes int   `json:"clashes"`
	}
	// A moved event drops its old nights and clashes in the same statement.
	if err := dbJSON(`WITH prev AS (
  SELECT id FROM stay_ical_events WHERE feed_id = $1 AND uid = $2
    AND (check_in <> $4::date OR check_out <> $5::date)
), gone AS (
  DELETE FROM stay_nights WHERE ical_event_id IN (SELECT id FROM prev) RETURNING 1
), goneclash AS (
  DELETE FROM stay_ical_clashes WHERE event_id IN (SELECT id FROM prev) RETURNING 1
), up AS (
  INSERT INTO stay_ical_events (feed_id, uid, summary, check_in, check_out) VALUES ($1, $2, $3, $4::date, $5::date)
  ON CONFLICT (feed_id, uid) DO UPDATE SET summary = EXCLUDED.summary, check_in = EXCLUDED.check_in,
    check_out = EXCLUDED.check_out, seen_at = now()
  RETURNING id, (xmax = 0) AS fresh
)
SELECT jsonb_build_object('id', up.id, 'new', up.fresh,
  'changed', EXISTS (SELECT 1 FROM prev),
  'placed', CASE WHEN EXISTS (SELECT 1 FROM prev) THEN 0 ELSE (SELECT count(*) FROM stay_nights WHERE ical_event_id = up.id) END,
  'clashes', CASE WHEN EXISTS (SELECT 1 FROM prev) THEN 0 ELSE (SELECT count(*) FROM stay_ical_clashes WHERE event_id = up.id) END)
FROM up`, &ev, f.ID, st.UID, st.Summary, in, out); err != nil {
		return err
	}
	if !ev.New && !ev.Changed && ev.Clashes == 0 && ev.Placed >= st.nights() {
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
  ORDER BY want.night, cand.whole DESC, cand.id
)
INSERT INTO stay_nights (unit_id, night, source, ical_event_id, expires_at)
SELECT unit_id, night, 'ical', (SELECT ev FROM w), 'infinity' FROM pick
ON CONFLICT (unit_id, night) DO UPDATE SET hold_id = NULL, booking_id = NULL, source = 'ical',
  ical_event_id = EXCLUDED.ical_event_id, expires_at = 'infinity'
WHERE stay_nights.booking_id IS NULL AND stay_nights.expires_at <= now()`

func placeEvent(eventID int64, roomTypeID, in, out string) error {
	return dbExec(placeEventSQL, roomTypeID, in, out, eventID)
}

// recordClashes writes a clash row for each night of the event that has no
// unit, and removes the rows of nights that are placed now.
func recordClashes(eventID int64, in, out string) error {
	if err := dbExec(`INSERT INTO stay_ical_clashes (event_id, night)
SELECT $1::bigint, g::date FROM generate_series($2::date, $3::date - 1, interval '1 day') AS s(g)
WHERE NOT EXISTS (SELECT 1 FROM stay_nights n WHERE n.ical_event_id = $1::bigint AND n.night = g::date)
ON CONFLICT (event_id, night) DO NOTHING`, eventID, in, out); err != nil {
		return err
	}
	return dbExec(`DELETE FROM stay_ical_clashes c WHERE c.event_id = $1
  AND EXISTS (SELECT 1 FROM stay_nights n WHERE n.ical_event_id = c.event_id AND n.night = c.night)`, eventID)
}
