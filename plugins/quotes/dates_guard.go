package main

import (
	"errors"
	"time"
)

// The per-date guard. Each db.exec is its own READ COMMITTED transaction, so a
// check inside a statement reads the snapshot taken before any lock wait. The
// guard therefore makes every conflict a key conflict: dates holds one row per
// resource and day over every state (unique index dates_resource_date), and a
// hold or booking writes its own row plus one covered row for each resource it
// covers, in one statement. The pre-check refuses cleanly in the usual case;
// when two statements race, the unique index fails the later one, which
// guardedExec runs once more: its new snapshot sees the winner and refuses.

// guardedExec runs a guarded write. A failure rolls the whole statement back,
// so one more run is safe; it refuses with 0 rows when a winner exists. A
// second error is returned.
func guardedExec(sql string, args ...any) (int64, error) {
	n, err := dbExecN(sql, args...)
	if err != nil {
		n, err = dbExecN(sql, args...)
	}
	return n, err
}

// holdSQL writes the row for $1 and a covered row for every resource it covers.
// $3 is 'held' or 'booked'; $5 and $6 are the quote version and expiry (null
// for a booking). It writes nothing when any of those resources already has a
// row on the day, or when $1 is not a cached resource.
const holdSQL = `WITH nid AS (SELECT nextval('dates_id_seq') AS id),
want AS (
  SELECT $1::text AS resource
  UNION
  SELECT jsonb_array_elements_text(covers) FROM resources_cache WHERE slug = $1::text),
ok AS (
  SELECT 1 WHERE NOT EXISTS (SELECT 1 FROM dates WHERE date = $2::date AND resource IN (SELECT resource FROM want))
    AND EXISTS (SELECT 1 FROM resources_cache WHERE slug = $1::text)),
cov AS (
  INSERT INTO dates (resource, date, state, parent_id, created_at, updated_at)
  SELECT w.resource, $2::date, 'covered', nid.id, $7::timestamptz, $7::timestamptz
  FROM want w, nid, ok WHERE w.resource <> $1::text),
qd AS (
  UPDATE quotes SET date_resource = $1::text, date_on = $2::date, updated_at = $7::timestamptz
  WHERE request_id = $4::bigint AND $3::text = 'held' AND EXISTS (SELECT 1 FROM ok))
INSERT INTO dates (id, resource, date, state, request_id, quote_id, hold_version, expires_at, created_at, updated_at)
SELECT nid.id, $1::text, $2::date, $3::text, $4::bigint, (SELECT id FROM quotes WHERE request_id = $4::bigint),
  $5::int, $6::timestamptz, $7::timestamptz, $7::timestamptz
FROM nid, ok`

// closeSQL closes one resource on a day. A resource that has any row that day
// is left alone.
const closeSQL = `INSERT INTO dates (resource, date, state, created_at, updated_at)
SELECT $1::text, $2::date, 'closed', $3::timestamptz, $3::timestamptz
WHERE NOT EXISTS (SELECT 1 FROM dates WHERE resource = $1::text AND date = $2::date)
  AND EXISTS (SELECT 1 FROM resources_cache WHERE slug = $1::text)`

// closeAllSQL closes every cached resource that is free on a day.
const closeAllSQL = `INSERT INTO dates (resource, date, state, created_at, updated_at)
SELECT slug, $1::date, 'closed', $2::timestamptz, $2::timestamptz FROM resources_cache
ON CONFLICT (resource, date) DO NOTHING`

// extendSQL moves the end of a hold by $2 days and re-arms its reminders.
const extendSQL = `UPDATE dates SET expires_at = expires_at + make_interval(days => $2::int),
  reminded_at = NULL, warned_at = NULL, updated_at = $3::timestamptz
WHERE id = $1::bigint AND state = 'held' AND parent_id IS NULL`

// releaseSQL frees a hold; its covered rows go with it (ON DELETE CASCADE).
const releaseSQL = `DELETE FROM dates WHERE id = $1::bigint AND state = 'held' AND parent_id IS NULL`

// reopenSQL opens a closed date again.
const reopenSQL = `DELETE FROM dates WHERE id = $1::bigint AND state = 'closed'`

// queueAddSQL puts a request last in line for a date; 0 rows when already queued.
const queueAddSQL = `INSERT INTO date_queue (resource, date, request_id, position)
SELECT $1::text, $2::date, $3::bigint, COALESCE(max(position), 0) + 1 FROM date_queue WHERE resource = $1::text AND date = $2::date
ON CONFLICT DO NOTHING`

const queueRemoveSQL = `DELETE FROM date_queue WHERE id = $1::bigint`

// errBadDate is returned for a day that is not a date, is past, or is outside
// the booking window.
var errBadDate = errors.New("date outside the booking window")

// checkDay parses day and refuses a past day and one beyond date_window_months.
func checkDay(s settings, day string) error {
	d, err := time.Parse(dateLayout, day)
	if err != nil || d.Format(dateLayout) != day {
		return errBadDate
	}
	today, _ := time.Parse(dateLayout, siteToday())
	if d.Before(today) || d.After(today.AddDate(0, s.Dates.WindowMonths, 0)) {
		return errBadDate
	}
	return nil
}

// placeHold holds resource on day for a request until expires; version is the
// quote version the hold is for (0 = none). It reports false, with no error,
// when the date is not free for that resource.
func placeHold(s settings, resource, day string, requestID int64, version int, expires time.Time) (bool, error) {
	if !resourceSlugRe.MatchString(resource) || requestID < 1 || expires.IsZero() {
		return false, errBadDate
	}
	if err := checkDay(s, day); err != nil {
		return false, err
	}
	var v any
	if version > 0 {
		v = version
	}
	at := now().UTC().Format(time.RFC3339Nano)
	n, err := guardedExec(holdSQL, resource, day, "held", requestID, v, expires.UTC().Format(time.RFC3339Nano), at)
	return n > 0, err
}

// closeDate closes resource on day; an empty resource closes every free resource.
func closeDate(s settings, resource, day string) (bool, error) {
	if err := checkDay(s, day); err != nil {
		return false, err
	}
	at := now().UTC().Format(time.RFC3339Nano)
	if resource == "" {
		n, err := guardedExec(closeAllSQL, day, at)
		return n > 0, err
	}
	if !resourceSlugRe.MatchString(resource) {
		return false, errBadDate
	}
	n, err := guardedExec(closeSQL, resource, day, at)
	return n > 0, err
}

// extendHold adds days to a hold.
func extendHold(id int64, days int) (bool, error) {
	n, err := dbExecN(extendSQL, id, days, now().UTC().Format(time.RFC3339Nano))
	return n > 0, err
}

// releaseHold frees a hold and its covered rows.
func releaseHold(id int64) (bool, error) {
	n, err := dbExecN(releaseSQL, id)
	return n > 0, err
}

// reopenDate opens a closed date.
func reopenDate(id int64) (bool, error) {
	n, err := dbExecN(reopenSQL, id)
	return n > 0, err
}

// queueAdd puts the request in line for the date.
func queueAdd(resource, day string, requestID int64) (bool, error) {
	n, err := dbExecN(queueAddSQL, resource, day, requestID)
	return n > 0, err
}

// queueRemove takes a request out of the line.
func queueRemove(id int64) (bool, error) {
	n, err := dbExecN(queueRemoveSQL, id)
	return n > 0, err
}
