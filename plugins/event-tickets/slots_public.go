package main

import (
	"encoding/json"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// GET /slots/{entry}: the open times of one entry with places left, for the
// Book a time island. It answers from the slots and schedules tables only,
// never from orders or attendees, so it carries no buyer data and may be shared
// for a few seconds. The cache is never trusted: holdSlot checks again.

const (
	slotsMaxAge  = "public, max-age=30"
	slotsMaxSpan = 62 // days
	slotsDefSpan = 31
	dateLayout   = "2006-01-02"
)

type slotDay struct {
	Date   string `json:"date"`
	Left   int    `json:"places_left"`
	Status string `json:"status"`
}

type slotTime struct {
	ID       int64     `json:"id"`
	Time     string    `json:"time"`
	StartsAt time.Time `json:"starts_at"`
	Minutes  int       `json:"minutes"`
	Left     int       `json:"places_left"`
	Status   string    `json:"status"`
	WholeOK  bool      `json:"whole_ok"`
	MinParty int       `json:"min_party"`
	MaxParty int       `json:"max_party"`
	Types    []int64   `json:"types"`
	Notice   int       `json:"notice_hours"`
}

// slotsFrom is the sellable-times filter shared by the day and time statements:
// $1 entry, $2 and $3 the UTC bounds, $4 the sale window in days.
const slotsFrom = ` FROM slots s LEFT JOIN schedules sc ON sc.id = coalesce(s.schedule_id, (SELECT min(x.id) FROM schedules x WHERE x.entity_id = s.entity_id))
 WHERE s.entity_id = $1 AND s.status = 'open' AND s.starts_at >= $2 AND s.starts_at < $3
 AND s.starts_at > now() + make_interval(hours => coalesce(sc.notice_hours, 0))
 AND s.starts_at <= now() + make_interval(days => $4)`

// slotDaysSQL counts the places of each local day; $5 is the zone name.
const slotDaysSQL = `SELECT coalesce(jsonb_agg(jsonb_build_object('date', d, 'places_left', l, 'capacity', c) ORDER BY d), '[]'::jsonb) FROM (
 SELECT to_char(s.starts_at AT TIME ZONE $5, 'YYYY-MM-DD') AS d, sum(greatest(s.capacity - s.taken, 0))::int AS l, sum(s.capacity)::int AS c` +
	slotsFrom + ` GROUP BY 1) t`

// slotTimesSQL lists the times of one local day.
const slotTimesSQL = `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY t.starts_at), '[]'::jsonb) FROM (
 SELECT s.id, s.starts_at, (extract(epoch FROM s.ends_at - s.starts_at) / 60)::int AS minutes, greatest(s.capacity - s.taken, 0) AS places_left,
 (s.taken = 0) AS whole_ok, coalesce(sc.min_party, 1) AS min_party, coalesce(sc.max_party, 10) AS max_party,
 coalesce(sc.notice_hours, 0) AS notice_hours, (SELECT jsonb_agg(st.type_id ORDER BY st.type_id) FROM slot_types st WHERE st.slot_id = s.id) AS types` +
	slotsFrom + ` ORDER BY s.starts_at LIMIT 200) t`

// serveSlots answers GET /slots/{entry}.
func serveSlots(entryID string, query map[string][]string) sdk.HTTPResponse {
	if !idOK(entryID) {
		return failReply(http.StatusNotFound, "not found")
	}
	e, found, err := readSlotEntry(entryID)
	if err != nil {
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	if !found {
		return failReply(http.StatusNotFound, "not found")
	}
	var tz string
	if err := dbJSON(`SELECT to_jsonb(coalesce((SELECT time_zone FROM schedules WHERE entity_id = $1 ORDER BY id LIMIT 1), ''))`, &tz, entryID); err != nil {
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	loc := slotZone(slotFacts{TZ: tz}, e)
	from, to, day, ok := slotSpan(query, loc, now())
	if !ok {
		return failReply(http.StatusBadRequest, "bad dates")
	}
	window := loadSettings().slotWindow()
	days, err := slotDays(entryID, loc, from, to, window)
	if err != nil {
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	if day == "" {
		for _, d := range days {
			if d.Left > 0 {
				day = d.Date
				break
			}
		}
	}
	times := []slotTime{}
	if day != "" {
		if times, err = slotTimes(entryID, loc, day, window); err != nil {
			return failReply(http.StatusServiceUnavailable, laterError)
		}
	}
	body, _ := json.Marshal(map[string]any{"ok": true, "zone": loc.String(), "city": zoneCity(loc),
		"from": from.Format(dateLayout), "to": to.Format(dateLayout), "days": days, "day": day, "times": times,
		"meeting_point": meetJSON(e.Meet)})
	return sdk.HTTPResponse{
		Status:  http.StatusOK,
		Headers: map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": slotsMaxAge},
		Body:    string(body),
	}
}

// slotSpan reads from, to and day (local dates in loc). Defaults: from is today,
// to is from + 31 days. day is empty unless given and inside [from, to).
// ok is false for a malformed date, an empty or reversed span or one over 62 days.
func slotSpan(query map[string][]string, loc *time.Location, at time.Time) (from, to time.Time, day string, ok bool) {
	parse := func(key string) (time.Time, bool, bool) {
		v := queryValue(query[key])
		if v == "" {
			return time.Time{}, false, true
		}
		d, err := time.ParseInLocation(dateLayout, v, loc)
		return d, true, err == nil
	}
	local := at.In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	from, given, good := parse("from")
	if !good {
		return
	}
	if !given {
		from = today
	}
	to, given, good = parse("to")
	if !good {
		return
	}
	if !given {
		to = from.AddDate(0, 0, slotsDefSpan)
	}
	if !to.After(from) || to.After(from.AddDate(0, 0, slotsMaxSpan)) {
		return
	}
	d, given, good := parse("day")
	if !good {
		return
	}
	if given && !d.Before(from) && d.Before(to) {
		day = d.Format(dateLayout)
	}
	return from, to, day, true
}

// slotDays is the places left of each local day of [from, to) that has a sellable time.
func slotDays(entryID string, loc *time.Location, from, to time.Time, window int) ([]slotDay, error) {
	var rows []struct {
		Date     string `json:"date"`
		Left     int    `json:"places_left"`
		Capacity int    `json:"capacity"`
	}
	if err := dbJSON(slotDaysSQL, &rows, entryID, from.UTC(), to.UTC(), window, loc.String()); err != nil {
		return nil, err
	}
	out := make([]slotDay, 0, len(rows))
	for _, r := range rows {
		status := "open"
		switch {
		case r.Left == 0:
			status = "full"
		case r.Left*5 <= r.Capacity:
			status = "few"
		}
		out = append(out, slotDay{Date: r.Date, Left: r.Left, Status: status})
	}
	return out, nil
}

// slotTimes lists the sellable times of one local day (YYYY-MM-DD in loc).
func slotTimes(entryID string, loc *time.Location, day string, window int) ([]slotTime, error) {
	start, err := time.ParseInLocation(dateLayout, day, loc)
	if err != nil {
		return nil, err
	}
	out := []slotTime{}
	if err := dbJSON(slotTimesSQL, &out, entryID, start.UTC(), start.AddDate(0, 0, 1).UTC(), window); err != nil {
		return nil, err
	}
	for i := range out {
		t := &out[i]
		t.StartsAt = t.StartsAt.In(loc)
		t.Time = t.StartsAt.Format("15:04")
		t.Status = "open"
		if t.Left == 0 {
			t.Status = "full"
		}
	}
	return out, nil
}

// meetJSON is the meeting point as the island shows it, nil when the entry has none.
func meetJSON(m meetPoint) map[string]string {
	if m.empty() {
		return nil
	}
	return map[string]string{"name": m.Name, "address": m.Address, "directions": m.Directions, "map_url": m.mapURL()}
}
