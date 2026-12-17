package main

import (
	"errors"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnCron("placements", onPlacements)
}

const (
	placementBudget    = 8 * time.Second // the job's own limit, under the 10 s cron default
	remindersPerRun    = 20
	stripeEventsDays   = 90
	placementKeepYears = 7
)

// Every statement takes the Go clock as $1, never the database clock, so a
// fake clock drives the same SQL in tests. Each is safe to repeat.
const (
	// holds that ran out: the slot is free again. Stripe sessions end by their
	// own expires_at; hold_until is five minutes later.
	expireHoldsSQL = `UPDATE lst_placements SET status = 'cancelled', updated_at = $1::timestamptz
 WHERE status = 'held' AND hold_until < $1::timestamptz`
	// placements past their end
	endPlacementsSQL = `UPDATE lst_placements SET status = 'ended', updated_at = $1::timestamptz
 WHERE status = 'active' AND ends_at <= $1::timestamptz`
	// One reminder per placement, marked before the mail is sent: a mail error
	// never causes a second one. $2 reminder days, $3 the most per run.
	remindSQL = `WITH due AS (SELECT x.id FROM lst_placements x
   WHERE x.status = 'active' AND x.reminded_at IS NULL AND x.ends_at > $1::timestamptz
     AND x.ends_at - make_interval(days => $2::int) <= $1::timestamptz
   ORDER BY x.ends_at LIMIT $3::int FOR UPDATE SKIP LOCKED),
 u AS (UPDATE lst_placements p SET reminded_at = $1::timestamptz FROM due WHERE p.id = due.id
   RETURNING p.id, p.plan_id, p.entity_id, p.contributor_id, p.ends_at)
 SELECT COALESCE(jsonb_agg(jsonb_build_object('id', u.id, 'ends_at', u.ends_at, 'plan', pl.title,
   'entry', coalesce(e.name, u.entity_id), 'email', c.email) ORDER BY u.id), '[]'::jsonb)
 FROM u JOIN lst_plans pl ON pl.id = u.plan_id
 LEFT JOIN lst_entries e ON e.entity_id = u.entity_id
 LEFT JOIN lst_contributors c ON c.id = u.contributor_id`
	// retention
	deleteEventsSQL     = `DELETE FROM lst_stripe_events WHERE received_at < $1::timestamptz - make_interval(days => $2::int)`
	deletePlacementsSQL = `DELETE FROM lst_placements WHERE status IN ('ended', 'refunded', 'cancelled')
 AND coalesce(ends_at, created_at) < $1::timestamptz - make_interval(years => $2::int)`
)

var errSettingsRead = errors.New("settings not read")

// onPlacements runs every five minutes. A step that fails is logged by its
// number and the next run tries again; the job never fails.
func onPlacements(sdk.CronEvent) error {
	start := now()
	at := stamp(start)
	over := func() bool { return now().Sub(start) > placementBudget }
	fail := func(step int) { logLine("listings placements step failed: " + strconv.Itoa(step)) }

	changed := false
	for i, q := range []string{expireHoldsSQL, endPlacementsSQL} {
		if over() {
			return nil
		}
		n, err := dbExecN(q, at)
		if err != nil {
			fail(i + 1)
		}
		changed = changed || n > 0
	}
	if changed {
		dropPlacedCache()
	}
	if over() {
		return nil
	}
	if err := sendReminders(at); err != nil {
		fail(3)
	}
	if over() {
		return nil
	}
	if err := dbExec(deleteEventsSQL, at, stripeEventsDays); err != nil {
		fail(4)
	}
	if err := dbExec(deletePlacementsSQL, at, placementKeepYears); err != nil {
		fail(5)
	}
	ledgerMaintain(at, over, fail)
	return nil
}

// sendReminders marks the placements that end within the reminder window and
// mails their managers. A row without an address is marked and skipped.
func sendReminders(at string) error {
	s, ok := readSettings()
	if !ok {
		return errSettingsRead
	}
	var due []struct {
		ID     int64     `json:"id"`
		EndsAt time.Time `json:"ends_at"`
		Plan   string    `json:"plan"`
		Entry  string    `json:"entry"`
		Email  string    `json:"email"`
	}
	if err := dbJSON(remindSQL, &due, at, s.Place.ReminderDays, remindersPerRun); err != nil {
		return err
	}
	if len(due) == 0 {
		return nil
	}
	origin := siteOrigin(s)
	for _, d := range due {
		if d.Email == "" {
			continue
		}
		if err := sendMail(reminderMail(origin, d.Email, d.Entry, d.Plan, d.EndsAt)); err != nil {
			logMailStep("placement reminder "+strconv.FormatInt(d.ID, 10), err)
		}
	}
	return nil
}
