package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"time"

	"hatamoto.dev/sdk"
)

// Limits of a schedule; the database checks (migrations/007_slots.sql) are the
// floor, these are the caps the editor keeps to.
const (
	maxSchedTimes  = 48
	maxClosedDates = 366
	maxNoticeHours = 720
	maxDecideHours = 720
	maxPartyCap    = 100
	defaultDecide  = 24 // hours before the start, when a minimum is set and none is given
)

var clockRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// schedTime is one time of day of a schedule; Weekdays narrows the schedule's
// own weekdays for this time (ISO, Monday 1).
type schedTime struct {
	At       string `json:"at"`
	Weekdays []int  `json:"weekdays,omitempty"`
}

// scheduleBody is a schedule as the owner edits it and as it is read back.
type scheduleBody struct {
	ID          int64       `json:"id"`
	Entry       string      `json:"entry"`
	StartsOn    string      `json:"starts_on"` // YYYY-MM-DD
	EndsOn      string      `json:"ends_on"`   // YYYY-MM-DD, empty = open
	Weekdays    []int       `json:"weekdays"`
	Times       []schedTime `json:"times"`
	Duration    int         `json:"duration_minutes"`
	Capacity    int         `json:"capacity"`
	Closed      []string    `json:"closed_dates"`
	TimeZone    string      `json:"time_zone"`
	Notice      int         `json:"notice_hours"`
	MinParty    int         `json:"min_party"`
	MaxParty    *int        `json:"max_party"`
	MinGuests   *int        `json:"min_guests"`
	DecideHours *int        `json:"decide_hours"`
}

// validWeekdays checks ISO weekdays and returns them sorted and without duplicates.
func validWeekdays(in []int) ([]int, bool) {
	out := slices.Clone(in)
	for _, d := range out {
		if d < 1 || d > 7 {
			return nil, false
		}
	}
	slices.Sort(out)
	return slices.Compact(out), true
}

// validSchedule checks the body, fills the defaults and cleans the lists in
// place. It returns "" when the schedule is fine, else a fixed message for the owner.
func validSchedule(b *scheduleBody) string {
	if !idOK(b.Entry) || b.ID < 0 {
		return "Pick an entry."
	}
	start, err := time.Parse(dateLayout, b.StartsOn)
	if err != nil {
		return "Give the first day as a date."
	}
	if b.EndsOn != "" {
		end, err := time.Parse(dateLayout, b.EndsOn)
		if err != nil {
			return "Give the last day as a date, or leave it empty."
		}
		if end.Before(start) {
			return "The last day is before the first day."
		}
	}
	if len(b.Weekdays) == 0 {
		return "Pick at least one weekday."
	}
	days, ok := validWeekdays(b.Weekdays)
	if !ok {
		return "Weekdays are 1 (Monday) to 7 (Sunday)."
	}
	b.Weekdays = days
	if len(b.Times) == 0 || len(b.Times) > maxSchedTimes {
		return "Give between 1 and 48 times of day."
	}
	seen := map[string]bool{}
	for i, t := range b.Times {
		if !clockRe.MatchString(t.At) {
			return "A time of day is written HH:MM, from 00:00 to 23:59."
		}
		if seen[t.At] {
			return "A time of day is listed twice."
		}
		seen[t.At] = true
		if t.Weekdays != nil {
			wd, ok := validWeekdays(t.Weekdays)
			if !ok || len(wd) == 0 {
				return "Weekdays of a time are 1 (Monday) to 7 (Sunday)."
			}
			b.Times[i].Weekdays = wd
		}
	}
	if b.Duration < 1 || b.Duration > 1440 {
		return "The length is between 1 minute and 24 hours."
	}
	if b.Capacity < 1 || b.Capacity > 100000 {
		return "The size is between 1 and 100000 places."
	}
	if len(b.Closed) > maxClosedDates {
		return "Too many closed days."
	}
	for _, d := range b.Closed {
		if _, err := time.Parse(dateLayout, d); err != nil {
			return "A closed day is not a date."
		}
	}
	if n := len(b.TimeZone); n < 1 || n > 64 || b.TimeZone == "Local" {
		return "Pick a time zone."
	}
	if _, err := time.LoadLocation(b.TimeZone); err != nil {
		return "Pick a time zone."
	}
	if b.Notice < 0 || b.Notice > maxNoticeHours {
		return "Notice is between 0 and 720 hours."
	}
	if b.MinParty < 0 {
		return "The smallest group is at least 1."
	}
	if b.MinParty == 0 {
		b.MinParty = 1
	}
	if b.MaxParty != nil && (*b.MaxParty < 1 || *b.MaxParty > maxPartyCap || *b.MaxParty < b.MinParty) {
		return "The largest group is between the smallest group and 100."
	}
	if b.MinGuests != nil && (*b.MinGuests < 1 || *b.MinGuests > b.Capacity) {
		return "The minimum is between 1 and the size."
	}
	if b.DecideHours != nil && (*b.DecideHours < 0 || *b.DecideHours > maxDecideHours) {
		return "Decision time is between 0 and 720 hours."
	}
	if b.MinGuests != nil && b.DecideHours == nil {
		d := defaultDecide
		b.DecideHours = &d
	}
	return ""
}

// fitsSchedule reports whether a time starting at t is one the schedule makes
// (the rule of materialiseSchedule): its local date lies in the season and is
// not closed, and one time of day matches on an allowed weekday.
func fitsSchedule(b scheduleBody, loc *time.Location, t time.Time) bool {
	local := t.In(loc)
	day := local.Format(dateLayout)
	if day < b.StartsOn || (b.EndsOn != "" && day > b.EndsOn) || slices.Contains(b.Closed, day) {
		return false
	}
	clock := local.Format("15:04")
	wd := int(local.Weekday())
	if wd == 0 {
		wd = 7
	}
	for _, st := range b.Times {
		if st.At != clock {
			continue
		}
		days := b.Weekdays
		if st.Weekdays != nil {
			days = st.Weekdays
		}
		if slices.Contains(days, wd) {
			return true
		}
	}
	return false
}

// timeLabel is a time as the owner reads it: "Thu 10 Apr 2027, 18:00" in its zone.
func timeLabel(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("Mon 2 Jan 2006, 15:04")
}

// schedulesSelect reads the schedules of one entry ($1) as scheduleBody documents.
const schedulesSelect = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', id, 'entry', entity_id,
  'starts_on', to_char(starts_on, 'YYYY-MM-DD'), 'ends_on', coalesce(to_char(ends_on, 'YYYY-MM-DD'), ''),
  'weekdays', to_jsonb(weekdays), 'times', times, 'duration_minutes', duration_minutes, 'capacity', capacity,
  'closed_dates', coalesce((SELECT jsonb_agg(to_char(d, 'YYYY-MM-DD') ORDER BY d) FROM unnest(closed_dates) d), '[]'::jsonb),
  'time_zone', time_zone, 'notice_hours', notice_hours, 'min_party', min_party, 'max_party', max_party,
  'min_guests', min_guests, 'decide_hours', decide_hours) ORDER BY id), '[]'::jsonb)
FROM schedules WHERE entity_id = $1`

// bookedTimesSQL lists the future times of the schedules of one entry ($1)
// that hold bookings: a place taken or a live order.
const bookedTimesSQL = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', s.id, 'schedule_id', s.schedule_id, 'starts_at', s.starts_at, 'booked', s.taken)), '[]'::jsonb)
FROM (SELECT * FROM slots s WHERE s.entity_id = $1 AND s.schedule_id IS NOT NULL AND s.starts_at > now() AND s.status <> 'cancelled'
  AND (s.taken > 0 OR EXISTS (SELECT 1 FROM orders o WHERE o.slot_id = s.id AND o.status IN ('pending','paid','confirmed')))
  ORDER BY s.starts_at LIMIT 500) s`

// needsYou is a booked time that the schedule, as saved, no longer makes.
type needsYou struct {
	ID         int64  `json:"id"`
	Label      string `json:"label"`
	Booked     int    `json:"booked"`
	ScheduleID int64  `json:"schedule_id"`
}

// schedulesReply is the answer of the schedule routes for one entry.
func schedulesReply(e slotEntry) (map[string]any, error) {
	list := []scheduleBody{}
	if err := dbJSON(schedulesSelect, &list, e.ID); err != nil {
		return nil, err
	}
	var booked []struct {
		ID         int64     `json:"id"`
		ScheduleID int64     `json:"schedule_id"`
		StartsAt   time.Time `json:"starts_at"`
		Booked     int       `json:"booked"`
	}
	if err := dbJSON(bookedTimesSQL, &booked, e.ID); err != nil {
		return nil, err
	}
	needs := []needsYou{}
	for _, b := range booked {
		i := slices.IndexFunc(list, func(sc scheduleBody) bool { return sc.ID == b.ScheduleID })
		if i < 0 {
			continue
		}
		loc, err := time.LoadLocation(list[i].TimeZone)
		if err != nil {
			loc = time.UTC
		}
		if !fitsSchedule(list[i], loc, b.StartsAt) {
			needs = append(needs, needsYou{ID: b.ID, Label: timeLabel(b.StartsAt, loc), Booked: b.Booked, ScheduleID: b.ScheduleID})
		}
	}
	return map[string]any{
		"entry":     map[string]any{"id": e.ID, "name": e.Name, "url": e.URL, "schema_slug": e.SchemaSlug, "time_zone": e.TimeZone},
		"schedules": list, "needs_you": needs, "window_days": loadSettings().slotWindow(),
	}, nil
}

// serveSchedules answers GET /admin/schedules?entry=: the schedules of one
// entry and the booked times they no longer make. With type= (and q=) it
// answers the entry picker instead: the route budget of a manifest is small.
func serveSchedules(u *sdk.HTTPUser, query map[string][]string) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	if _, picker := query["type"]; picker {
		return serveEntryChoices(u, query)
	}
	id := queryValue(query["entry"])
	if !idOK(id) {
		return failReply(http.StatusBadRequest, "bad id")
	}
	e, ok, err := readAnyEntry(id)
	if err != nil {
		return unavailable()
	}
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	reply, err := schedulesReply(e)
	if err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, reply)
}

// serveSaveSchedule answers POST /admin/schedules: add a schedule, or change
// the one named by id. Future open times of the schedule that have no booking
// are made again; a time with a booking is never touched.
func serveSaveSchedule(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	var b scheduleBody
	if msg := decodeBody(r, &b); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if msg := validSchedule(&b); msg != "" {
		return failReply(http.StatusUnprocessableEntity, msg)
	}
	e, ok, err := readAnyEntry(b.Entry)
	if err != nil {
		return unavailable()
	}
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	weekdays, _ := json.Marshal(b.Weekdays)
	times, _ := json.Marshal(b.Times)
	if b.Closed == nil {
		b.Closed = []string{}
	}
	closed, _ := json.Marshal(b.Closed)
	var end any
	if b.EndsOn != "" {
		end = b.EndsOn
	}
	id := b.ID
	if id == 0 {
		err = dbJSON(`WITH i AS (INSERT INTO schedules (entity_id, starts_on, ends_on, weekdays, times, duration_minutes, capacity, closed_dates,
  time_zone, notice_hours, min_party, max_party, min_guests, decide_hours, filled_until)
 VALUES ($1, $2::date, $3::date, ARRAY(SELECT jsonb_array_elements_text($4::jsonb)::smallint), $5::jsonb, $6, $7,
  ARRAY(SELECT jsonb_array_elements_text($8::jsonb)::date), $9, $10, $11, $12, $13, $14, NULL) RETURNING id)
SELECT to_jsonb(id) FROM i`, &id, b.Entry, b.StartsOn, end, string(weekdays), string(times), b.Duration, b.Capacity, string(closed),
			b.TimeZone, b.Notice, b.MinParty, b.MaxParty, b.MinGuests, b.DecideHours)
	} else {
		var n int64
		n, err = dbExecN(`UPDATE schedules SET starts_on = $3::date, ends_on = $4::date, weekdays = ARRAY(SELECT jsonb_array_elements_text($5::jsonb)::smallint),
 times = $6::jsonb, duration_minutes = $7, capacity = $8, closed_dates = ARRAY(SELECT jsonb_array_elements_text($9::jsonb)::date),
 time_zone = $10, notice_hours = $11, min_party = $12, max_party = $13, min_guests = $14, decide_hours = $15, filled_until = NULL
WHERE id = $1 AND entity_id = $2`, id, b.Entry, b.StartsOn, end, string(weekdays), string(times), b.Duration, b.Capacity, string(closed),
			b.TimeZone, b.Notice, b.MinParty, b.MaxParty, b.MinGuests, b.DecideHours)
		if err == nil && n == 0 {
			return failReply(http.StatusNotFound, "not found")
		}
	}
	if err != nil {
		return unavailable()
	}
	// The cron fills again when this stays undone (filled_until is NULL).
	if err := dbExec(`DELETE FROM slots s WHERE s.schedule_id = $1 AND s.starts_at > now() AND s.status = 'open' AND s.taken = 0
 AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.slot_id = s.id) AND NOT EXISTS (SELECT 1 FROM attendees a WHERE a.slot_id = s.id)`, id); err != nil {
		return unavailable()
	}
	if _, err := materialiseSchedule(id, loadSettings().slotWindow()); err != nil {
		return unavailable()
	}
	reply, err := schedulesReply(e)
	if err != nil {
		return unavailable()
	}
	reply["ok"], reply["id"] = true, id
	return jsonReply(http.StatusOK, reply)
}

// serveEntryChoices answers GET /admin/schedules?type=&q=: published entries of
// one content type, for the entry picker, and whether each has times.
func serveEntryChoices(u *sdk.HTTPUser, query map[string][]string) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	typ := queryValue(query["type"])
	if !slugRe.MatchString(typ) {
		return jsonReply(http.StatusOK, map[string]any{"entries": []any{}})
	}
	args := map[string]any{"schema_slug": typ, "status": "published", "limit": entriesListSize}
	if q, ok := cleanText(queryValue(query["q"]), 80); ok && q != "" {
		args["search"] = q
	}
	var list struct {
		Items []entityDTO `json:"items"`
	}
	if err := callHost(sdk.FnEntitiesList, args, &list); err != nil {
		var he *sdk.HostError
		if errors.As(err, &he) && (he.Code == sdk.ErrNotFound || he.Code == sdk.ErrInvalidArgument) { // no such type
			return jsonReply(http.StatusOK, map[string]any{"entries": []any{}})
		}
		return unavailable()
	}
	var ids []string
	for _, e := range list.Items {
		if idOK(e.ID) && e.Status == "published" {
			ids = append(ids, e.ID)
		}
	}
	scheduled := []string{}
	if len(ids) > 0 {
		idsJSON, _ := json.Marshal(ids)
		if err := dbJSON(`SELECT coalesce(jsonb_agg(i.id), '[]'::jsonb) FROM (SELECT jsonb_array_elements_text($1::jsonb) AS id) i
 WHERE EXISTS (SELECT 1 FROM schedules z WHERE z.entity_id = i.id) OR EXISTS (SELECT 1 FROM slots z WHERE z.entity_id = i.id)`, &scheduled, string(idsJSON)); err != nil {
			return unavailable()
		}
	}
	entries := []map[string]any{}
	for _, e := range list.Items {
		if idOK(e.ID) && e.Status == "published" {
			entries = append(entries, map[string]any{"id": e.ID, "name": e.Name, "scheduled": slices.Contains(scheduled, e.ID)})
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"entries": entries})
}
