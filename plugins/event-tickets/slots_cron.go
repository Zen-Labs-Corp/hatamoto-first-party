package main

import (
	"time"
)

const (
	slotBudget     = 3 * time.Second // of the cron call, before the upkeep steps
	slotDueBatch   = 50              // schedules looked at per run
	slotCleanBatch = 500
	slotCleanLoops = 5
)

// maintainCron is the hourly job: the slot steps first, then the upkeep with
// what is left of its budget.
func maintainCron() {
	start := now()
	// Without the settings the window and the alert address are only guesses:
	// the slot steps wait for the next run, the upkeep goes on.
	if s, err := loadSettingsErr(); err == nil {
		slotsStep(s, slotBudget)
	}
	maintain(maintainBudget - now().Sub(start))
}

// slotsStep makes the coming slots and clears the unused old ones, stopping
// when the budget is used. Every error is swallowed: the next run goes on.
func slotsStep(s settings, budget time.Duration) {
	deadline := now().Add(budget)
	over := func() bool { return !now().Before(deadline) }
	materialiseSlots(s.slotWindow(), over)
	cleanSlots(over)
	judgeMinimum(s.AlertEmail, over)
}

// materialiseSlots fills the schedules that are due, least filled first, up to
// window days ahead. A schedule filled to its end date is not due. A schedule with an unknown zone is skipped.
func materialiseSlots(window int, over func() bool) {
	var due []struct {
		ID int64  `json:"id"`
		TZ string `json:"tz"`
	}
	err := dbJSON(`SELECT coalesce(jsonb_agg(jsonb_build_object('id', id, 'tz', time_zone) ORDER BY filled_until NULLS FIRST, id), '[]'::jsonb)
FROM (SELECT id, time_zone, filled_until FROM schedules WHERE filled_until IS NULL OR filled_until < least(coalesce(ends_on, 'infinity'::date), current_date + $1::int - 1)
      ORDER BY filled_until NULLS FIRST, id LIMIT $2) x`, &due, window, slotDueBatch)
	if err != nil {
		return
	}
	for _, d := range due {
		if over() {
			return
		}
		if _, err := time.LoadLocation(d.TZ); err != nil {
			continue
		}
		_, _ = materialiseSchedule(d.ID, window)
	}
}

// materialiseSchedule makes the slots of one schedule from the day it was
// filled up to window days ahead, in one statement. A time that exists is left
// as it is (ON CONFLICT), so booked slots are never touched. inserted is the
// number of new slots; a schedule another run holds is skipped.
func materialiseSchedule(id int64, window int) (inserted int, err error) {
	var res struct {
		Inserted int `json:"inserted"`
	}
	err = dbJSON(`WITH sc AS (SELECT s.*, (now() AT TIME ZONE s.time_zone)::date AS today FROM schedules s WHERE s.id = $1 FOR UPDATE SKIP LOCKED),
 rng AS (SELECT sc.id, greatest(sc.starts_on, sc.today, coalesce(sc.filled_until - 1, sc.today)) AS d0,
        least(coalesce(sc.ends_on, sc.today + $2::int), sc.today + $2::int) AS d1 FROM sc),
 d AS (SELECT sc.*, g::date AS day FROM sc JOIN rng ON rng.id = sc.id, generate_series(rng.d0, rng.d1, interval '1 day') AS g),
 tm AS (SELECT d.entity_id, d.id, d.time_zone, d.duration_minutes, d.capacity, (d.day + (t->>'at')::time) AS local
    FROM d, jsonb_array_elements(d.times) AS t
    WHERE extract(isodow FROM d.day)::int = ANY (CASE WHEN t ? 'weekdays'
            THEN ARRAY(SELECT jsonb_array_elements_text(t->'weekdays')::int) ELSE d.weekdays::int[] END)
      AND NOT (d.day = ANY (d.closed_dates))),
 ins AS (INSERT INTO slots (entity_id, schedule_id, starts_at, ends_at, capacity)
    SELECT entity_id, id, local AT TIME ZONE time_zone, (local AT TIME ZONE time_zone) + make_interval(mins => duration_minutes), capacity
    FROM tm WHERE local AT TIME ZONE time_zone > now()
    ON CONFLICT (entity_id, starts_at) DO NOTHING RETURNING id),
 u AS (UPDATE schedules SET filled_until = rng.d1 FROM rng WHERE schedules.id = rng.id RETURNING schedules.id)
SELECT jsonb_build_object('inserted', (SELECT count(*) FROM ins), 'done', (SELECT count(*) FROM u))`, &res, id, window)
	return res.Inserted, err
}

// cleanSlots deletes slots that ended over a week ago and never had an order,
// an attendee or a place taken. A slot with an order is never deleted.
func cleanSlots(over func() bool) {
	for range slotCleanLoops {
		if over() {
			return
		}
		n, err := dbExecN(`DELETE FROM slots WHERE id IN (SELECT s.id FROM slots s WHERE s.ends_at < now() - interval '7 days' AND s.taken = 0
    AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.slot_id = s.id) AND NOT EXISTS (SELECT 1 FROM attendees a WHERE a.slot_id = s.id)
    AND $1::int > 0 LIMIT $2)`, 1, slotCleanBatch)
		if err != nil || n < slotCleanBatch {
			return
		}
	}
}
