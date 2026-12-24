package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"hatamoto.dev/sdk"
)

// The Times tab: a seven day board of every entry with a schedule or a time,
// and the detail of one time. Money (refund total, providers) is for the owner.

const (
	boardEntries = 50
	boardDays    = 7
)

// boardEntriesSQL lists the entries that have a schedule or a time.
const boardEntriesSQL = `SELECT coalesce(jsonb_agg(x.entity_id ORDER BY x.entity_id), '[]'::jsonb)
FROM (SELECT entity_id FROM schedules UNION SELECT entity_id FROM slots ORDER BY entity_id LIMIT $1) x`

// boardTimesSQL reads the times of the entries in $1 (a JSON array) around the
// week starting at $2; the week itself is cut in Go by each time's local date.
// left counts the orders a cancelled time still has to refund or release.
const boardTimesSQL = `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY t.starts_at, t.id), '[]'::jsonb) FROM (
 SELECT s.id, s.entity_id, s.starts_at, s.capacity, s.taken, s.status, coalesce(s.cancel_reason, '') AS cancel_reason,
  coalesce(sc.time_zone, '') AS tz, sc.min_guests, sc.decide_hours,
  (SELECT count(*) FROM orders o WHERE o.slot_id = s.id AND o.status IN ('pending', 'paid', 'confirmed')) AS "left"
 FROM slots s LEFT JOIN schedules sc ON sc.id = coalesce(s.schedule_id, (SELECT min(x.id) FROM schedules x WHERE x.entity_id = s.entity_id))
 WHERE s.entity_id IN (SELECT jsonb_array_elements_text($1::jsonb)) AND s.starts_at >= $2::date - 1 AND s.starts_at < $2::date + 8) t`

type boardTime struct {
	ID        int64     `json:"id"`
	EntityID  string    `json:"entity_id"`
	StartsAt  time.Time `json:"starts_at"`
	Capacity  int       `json:"capacity"`
	Taken     int       `json:"taken"`
	Status    string    `json:"status"`
	Reason    string    `json:"cancel_reason"`
	TZ        string    `json:"tz"`
	MinGuests *int      `json:"min_guests"`
	Left      int       `json:"left"`
}

// timeFlag is what the board says about a time: cancelled, closed, full,
// below_min (an open future time under its minimum) or nothing.
func timeFlag(t boardTime, now time.Time) string {
	switch {
	case t.Status == "cancelled":
		return "cancelled"
	case t.Status == "closed":
		return "closed"
	case t.Taken >= t.Capacity:
		return "full"
	case t.MinGuests != nil && t.StartsAt.After(now) && t.Taken < *t.MinGuests:
		return "below_min"
	}
	return ""
}

// weekStart reads the first day of the board; a bad or empty value is this
// week's Monday.
func weekStart(raw string, now time.Time) time.Time {
	if d, err := time.Parse(dateLayout, raw); err == nil {
		return d
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	return today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
}

// serveTimes answers GET /admin/times?from=&entry=: seven days of times of
// every entry that has a schedule or a time.
func serveTimes(u *sdk.HTTPUser, query map[string][]string) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	now := time.Now()
	from := weekStart(queryValue(query["from"]), now)
	ids := []string{}
	if entry := queryValue(query["entry"]); entry != "" {
		if !idOK(entry) {
			return failReply(http.StatusBadRequest, "bad id")
		}
		ids = append(ids, entry)
	} else if err := dbJSON(boardEntriesSQL, &ids, boardEntries); err != nil {
		return unavailable()
	}
	entries := make([]map[string]any, 0, len(ids))
	byID := map[string]slotEntry{}
	for _, id := range ids {
		e, ok, err := readAnyEntry(id)
		if err != nil {
			return unavailable()
		}
		name := e.Name
		if !ok {
			name = "(not published)"
		}
		var ws []weekly
		if err := dbJSON(schedulesSQL, &ws, id); err != nil {
			return unavailable()
		}
		byID[id] = e
		entries = append(entries, map[string]any{"id": id, "name": name, "weekly": weeklyText(ws)})
	}
	times := []map[string]any{}
	if len(ids) > 0 {
		idsJSON, _ := json.Marshal(ids)
		var rows []boardTime
		if err := dbJSON(boardTimesSQL, &rows, string(idsJSON), from.Format(dateLayout)); err != nil {
			return unavailable()
		}
		last := from.AddDate(0, 0, boardDays-1).Format(dateLayout)
		for _, t := range rows {
			local := t.StartsAt.In(slotZone(slotFacts{TZ: t.TZ}, byID[t.EntityID]))
			day := local.Format(dateLayout)
			if day < from.Format(dateLayout) || day > last {
				continue
			}
			flag := timeFlag(t, now)
			row := map[string]any{"id": t.ID, "entry": t.EntityID, "date": day, "time": local.Format("15:04"),
				"booked": t.Taken, "capacity": t.Capacity, "status": t.Status, "flag": flag}
			if flag == "cancelled" {
				row["left"] = t.Left
				row["reason"] = t.Reason
			}
			times = append(times, row)
		}
	}
	days := make([]map[string]any, boardDays)
	for i := range days {
		d := from.AddDate(0, 0, i)
		days[i] = map[string]any{"date": d.Format(dateLayout), "label": d.Format("Mon 2")}
	}
	return jsonReply(http.StatusOK, map[string]any{
		"from": from.Format(dateLayout), "days": days, "entries": entries, "times": times,
		"window_days": loadSettings().slotWindow(), "hold_keys": holdKeysGranted(),
	})
}

// holdKeysGranted reports whether the owner granted client.key, which the
// per-connection hold limit needs. Admin routes carry no keys, so the grant is
// asked from the host. Unknown (a host error) counts as granted, so the Times
// tab never warns by mistake.
func holdKeysGranted() bool {
	var p sdk.PermissionsResult
	if err := callHost("permissions", struct{}{}, &p); err != nil {
		return true
	}
	return slices.Contains(p.Granted, sdk.PermClientKey)
}

// timeDetailSQL reads one time ($1) with its schedule facts and counts. The
// refund total and providers cover paid orders that went through Stripe or PayPal.
const timeDetailSQL = `SELECT coalesce((SELECT jsonb_build_object('id', s.id, 'entity_id', s.entity_id, 'starts_at', s.starts_at,
  'capacity', s.capacity, 'taken', s.taken, 'status', s.status, 'cancel_reason', coalesce(s.cancel_reason, ''),
  'tz', coalesce(sc.time_zone, ''), 'min_guests', sc.min_guests, 'decide_hours', sc.decide_hours,
  'bookings', (SELECT count(*) FROM orders o WHERE o.slot_id = s.id AND o.status IN ('paid', 'confirmed')),
  'guests', (SELECT coalesce(sum(a.places), 0) FROM attendees a WHERE a.slot_id = s.id AND a.status = 'active'),
  'left', (SELECT count(*) FROM orders o WHERE o.slot_id = s.id AND o.status IN ('pending', 'paid', 'confirmed')),
  'stuck', (SELECT count(*) FROM orders o WHERE o.slot_id = s.id AND o.status = 'paid' AND o.problem = 'refund_failed'),
  'refund_cents', (SELECT coalesce(sum(o.total_cents - o.refunded_cents), 0) FROM orders o
     WHERE o.slot_id = s.id AND o.status = 'paid' AND o.provider IN ('stripe', 'paypal')),
  'providers', (SELECT coalesce(jsonb_agg(DISTINCT o.provider), '[]'::jsonb) FROM orders o
     WHERE o.slot_id = s.id AND o.status = 'paid' AND o.provider IN ('stripe', 'paypal')))
 FROM slots s LEFT JOIN schedules sc ON sc.id = coalesce(s.schedule_id, (SELECT min(x.id) FROM schedules x WHERE x.entity_id = s.entity_id))
 WHERE s.id = $1), 'null'::jsonb)`

type timeDetail struct {
	boardTime
	CancelReason string   `json:"cancel_reason"`
	DecideHours  *int     `json:"decide_hours"`
	Bookings     int      `json:"bookings"`
	Guests       int      `json:"guests"`
	Stuck        int      `json:"stuck"`
	RefundCents  int64    `json:"refund_cents"`
	Providers    []string `json:"providers"`
}

// serveTime answers GET /admin/times/{id}: the facts of one time. Refund
// total and providers are for the owner only.
func serveTime(u *sdk.HTTPUser, rawID string) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	id, ok := parseID(rawID)
	if !ok {
		return failReply(http.StatusBadRequest, "bad id")
	}
	var d *timeDetail
	if err := dbJSON(timeDetailSQL, &d, id); err != nil {
		return unavailable()
	}
	if d == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	e, found, err := readAnyEntry(d.EntityID)
	if err != nil {
		return unavailable()
	}
	if !found {
		e = slotEntry{ID: d.EntityID, Name: "(not published)"}
	}
	loc := slotZone(slotFacts{TZ: d.TZ}, e)
	reply := map[string]any{
		"id": d.ID, "entry": map[string]any{"id": e.ID, "name": e.Name, "url": e.URL},
		"label": timeLabel(d.StartsAt, loc), "zone_city": zoneCity(loc),
		"booked": d.Taken, "capacity": d.Capacity, "status": d.Status, "min_guests": d.MinGuests,
		"bookings": d.Bookings, "guests": d.Guests, "left": d.Left, "stuck": d.Stuck, "cancel_reason": d.CancelReason,
	}
	if d.MinGuests != nil {
		decide := d.StartsAt.Add(-time.Duration(defaultDecide) * time.Hour)
		if d.DecideHours != nil {
			decide = d.StartsAt.Add(-time.Duration(*d.DecideHours) * time.Hour)
		}
		reply["decide_at_label"] = timeLabel(decide, loc)
	}
	if u.Role == "owner" {
		reply["refund_cents"], reply["currency"], reply["providers"] = d.RefundCents, loadSettings().Currency, d.Providers
	}
	return jsonReply(http.StatusOK, reply)
}

type addTimeBody struct {
	Entry    string `json:"entry"`
	Date     string `json:"date"` // YYYY-MM-DD, in the entry's zone
	Time     string `json:"time"` // HH:MM
	Duration int    `json:"duration_minutes"`
	Capacity int    `json:"capacity"`
}

// serveAddTime answers POST /admin/times: one extra time of an entry, outside
// any schedule. The clock is read in the zone of the entry's first schedule,
// else the entry's time zone, else UTC.
func serveAddTime(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	var b addTimeBody
	if msg := decodeBody(r, &b); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	day, err := time.Parse(dateLayout, b.Date)
	if !idOK(b.Entry) || err != nil || !clockRe.MatchString(b.Time) || b.Duration < 1 || b.Duration > 1440 || b.Capacity < 1 || b.Capacity > 100000 {
		return failReply(http.StatusBadRequest, "bad request")
	}
	e, ok, err := readAnyEntry(b.Entry)
	if err != nil {
		return unavailable()
	}
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var tz string
	if err := dbJSON(`SELECT coalesce((SELECT to_jsonb(time_zone) FROM schedules WHERE entity_id = $1 ORDER BY id LIMIT 1), '""'::jsonb)`, &tz, b.Entry); err != nil {
		return unavailable()
	}
	loc := slotZone(slotFacts{TZ: tz}, e)
	var hh, mm int
	_, _ = fmt.Sscanf(b.Time, "%d:%d", &hh, &mm)
	starts := time.Date(day.Year(), day.Month(), day.Day(), hh, mm, 0, 0, loc)
	if !starts.After(time.Now()) {
		return failReply(http.StatusUnprocessableEntity, "pick a time in the future")
	}
	var id *int64
	if err := dbJSON(`WITH i AS (INSERT INTO slots (entity_id, schedule_id, starts_at, ends_at, capacity) VALUES ($1, NULL, $2::timestamptz, $3::timestamptz, $4)
 ON CONFLICT (entity_id, starts_at) DO NOTHING RETURNING id)
SELECT coalesce((SELECT to_jsonb(id) FROM i), 'null'::jsonb)`, &id, b.Entry, starts.UTC().Format(time.RFC3339),
		starts.Add(time.Duration(b.Duration)*time.Minute).UTC().Format(time.RFC3339), b.Capacity); err != nil {
		return unavailable()
	}
	if id == nil {
		return failReply(http.StatusConflict, "there is already a time then")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": *id})
}

// timeEditBody is the body of POST /admin/times/{id}: one of a status or a size.
type timeEditBody struct {
	Status   *string `json:"status"`
	Capacity *int    `json:"capacity"`
}

// serveEditTime answers POST /admin/times/{id}: close or reopen a time
// (status) or change its size (capacity), one of the two per request.
func serveEditTime(r sdk.HTTPRequest, rawID string) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := parseID(rawID)
	if !ok {
		return failReply(http.StatusBadRequest, "bad id")
	}
	var b timeEditBody
	if msg := decodeBody(r, &b); msg != "" || (b.Status == nil) == (b.Capacity == nil) {
		return failReply(http.StatusBadRequest, "bad request")
	}
	if b.Status != nil {
		if *b.Status != "open" && *b.Status != "closed" {
			return failReply(http.StatusBadRequest, "bad request")
		}
		return setTimeStatus(id, *b.Status)
	}
	if *b.Capacity < 1 || *b.Capacity > 100000 {
		return failReply(http.StatusBadRequest, "bad request")
	}
	return setTimeCapacity(id, *b.Capacity)
}

// setTimeStatus closes a time to new bookings or opens it again. A cancelled
// or finished time stays as it is.
func setTimeStatus(id int64, status string) sdk.HTTPResponse {
	n, err := dbExecN(`UPDATE slots SET status = $2 WHERE id = $1 AND status IN ('open','closed') AND ends_at > now()`, id, status)
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		var cur *string
		if err := dbJSON(`SELECT coalesce((SELECT to_jsonb(status) FROM slots WHERE id = $1), 'null'::jsonb)`, &cur, id); err != nil {
			return unavailable()
		}
		if cur == nil {
			return failReply(http.StatusNotFound, "not found")
		}
		return failReply(http.StatusConflict, "this time is cancelled or over")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": status})
}

// setTimeCapacity changes the size of one time. The size cannot go below the
// places already taken (held places count); the guard is in the update itself.
func setTimeCapacity(id int64, capacity int) sdk.HTTPResponse {
	var res *struct {
		OK       bool   `json:"ok"`
		Capacity int    `json:"capacity"`
		Booked   int    `json:"booked"`
		Status   string `json:"status"`
	}
	if err := dbJSON(`WITH u AS (UPDATE slots SET capacity = $2 WHERE id = $1 AND status <> 'cancelled' AND taken <= $2 RETURNING capacity, taken)
SELECT coalesce((SELECT jsonb_build_object('ok', true, 'capacity', capacity, 'booked', taken) FROM u),
  (SELECT jsonb_build_object('ok', false, 'booked', taken, 'status', status) FROM slots WHERE id = $1), 'null'::jsonb)`, &res, id, capacity); err != nil {
		return unavailable()
	}
	switch {
	case res == nil:
		return failReply(http.StatusNotFound, "not found")
	case res.OK:
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "capacity": res.Capacity, "booked": res.Booked})
	case res.Status == "cancelled":
		return failReply(http.StatusConflict, "this time is cancelled")
	}
	return jsonReply(http.StatusConflict, map[string]any{"ok": false, "booked": res.Booked,
		"error": fmt.Sprintf("%d places are booked; the size cannot be below that", res.Booked)})
}
