package main

import (
	"net/http"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// todayRow is one line of the Today lists. Channel is set for an arrival
// imported from a channel calendar: it has no guest name, no code and no
// balance (the channel collects it).
type todayRow struct {
	ID           int64  `json:"id,omitempty"`
	Code         string `json:"code"`
	Guest        string `json:"guest"`
	Room         string `json:"room"`
	ArrivalTime  string `json:"arrival_time"`
	Checkin      string `json:"check_in"`
	Until        string `json:"check_out"`
	Nights       int    `json:"nights"`
	Source       string `json:"source"`
	Status       string `json:"status"`
	Currency     string `json:"currency"`
	Balance      int64  `json:"balance_cents"`
	Channel      string `json:"channel"`
	CheckinState string `json:"checkin,omitempty"`     // checkinState; Arrivals only, empty for a channel row
	CheckinURL   string `json:"checkin_url,omitempty"` // the finished link only; Arrivals of direct bookings
}

// clashRow is a stretch of an imported reservation that could not be placed
// because a booking holds the room type's units, for example
// "Balcony: Booking.com 14-16 Mar overlaps Ito (direct)".
type clashRow struct {
	Room    string `json:"room"`
	Channel string `json:"channel"`
	First   string `json:"first"`
	End     string `json:"end"`
	Other   string `json:"other"`
	Text    string `json:"text"`
}

type todayReply struct {
	OK           bool       `json:"ok"`
	Date         string     `json:"date"`
	Arriving     int        `json:"arriving"`
	CheckedIn    int        `json:"checked_in"`
	Leaving      int        `json:"leaving"`
	InHouse      int        `json:"in_house"`
	OccupancyPct int        `json:"occupancy_pct"`
	Arrivals     []todayRow `json:"arrivals"`
	Departures   []todayRow `json:"departures"`
	Staying      []todayRow `json:"staying"`
	Clashes      []clashRow `json:"clashes"`
}

// occupancyPct is occupied of active units as a whole percent, half up.
func occupancyPct(occupied, active int) int {
	if active == 0 {
		return 0
	}
	return (occupied*200 + active) / (2 * active)
}

// checkinState is the online check-in state shown per arrival, from the
// status checkinStatusFor reads (none, partial or done).
func checkinState(started, done bool) string {
	switch {
	case done:
		return "done"
	case started:
		return "half_done"
	}
	return "not_started"
}

// channelLabels name the channels a feed is filed under.
var channelLabels = map[string]string{
	"booking": "Booking.com", "airbnb": "Airbnb", "expedia": "Expedia",
	"vrbo": "Vrbo", "google": "Google", "outlook": "Outlook", "icloud": "iCloud", "other": "Channel",
}

func channelLabel(code string) string {
	if l, ok := channelLabels[code]; ok {
		return l
	}
	return "Channel"
}

// todayLimit bounds each list; the reply stays far below 1 MiB.
const todayLimit = 300

// bookingRowSQL builds a todayRow for booking b; its joins are in todayFrom.
const bookingRowSQL = `jsonb_build_object('id', b.id, 'code', b.code, 'guest', b.guest_name,
  'room', trim(COALESCE(u.label || ' ', '') || COALESCE(rt.name, '')), 'arrival_time', b.arrival_time,
  'check_in', b.check_in, 'check_out', b.check_out, 'nights', b.check_out - b.check_in,
  'source', b.source, 'status', b.status, 'currency', b.currency, 'balance_cents', b.balance_cents, 'channel', '')`

const todayFrom = `FROM stay_bookings b LEFT JOIN stay_units u ON u.id = b.unit_id
  LEFT JOIN stay_room_types rt ON rt.id = b.room_type_id`

// todaySQL ($1 the hotel's date) is every figure and list of the Today page.
// Arriving: confirmed or arrived with check-in today. Leaving: check-out
// today. In house: arrived and inside the stay, plus confirmed bookings that
// started earlier and were never marked arrived. Occupied tonight counts
// units with a live night (booking_id IS NOT NULL OR expires_at > now(); an
// imported night has expires_at = 'infinity').
var todaySQL = `SELECT jsonb_build_object(
 'occupied', (SELECT count(DISTINCT n.unit_id) FROM stay_nights n JOIN stay_units su ON su.id = n.unit_id AND su.active
    WHERE n.night = $1::date AND (n.booking_id IS NOT NULL OR n.expires_at > now())),
 'active', (SELECT count(*) FROM stay_units WHERE active),
 'arrivals', (SELECT COALESCE(jsonb_agg(r ORDER BY ord, id), '[]'::jsonb) FROM (
    SELECT ` + bookingRowSQL + ` AS r, 0 AS ord, b.id ` + todayFrom + `
      WHERE b.status IN ('confirmed', 'arrived') AND b.check_in = $1::date
    UNION ALL
    SELECT jsonb_build_object('id', 0, 'code', '', 'guest', '', 'room', trim(COALESCE(
        (SELECT su.label FROM stay_nights n JOIN stay_units su ON su.id = n.unit_id
          WHERE n.ical_event_id = e.id ORDER BY n.night LIMIT 1) || ' ', '') || rt.name),
      'arrival_time', '', 'check_in', e.check_in, 'check_out', e.check_out, 'nights', e.check_out - e.check_in,
      'source', 'ical', 'status', 'confirmed', 'currency', '', 'balance_cents', 0, 'channel', f.channel), 1, e.id
      FROM stay_ical_events e JOIN stay_ical_feeds f ON f.id = e.feed_id
      JOIN stay_room_types rt ON rt.id = f.room_type_id WHERE e.check_in = $1::date
    ORDER BY 2, 3 LIMIT ` + strconv.Itoa(todayLimit) + `) a(r, ord, id)),
 'departures', (SELECT COALESCE(jsonb_agg(` + bookingRowSQL + ` ORDER BY b.id), '[]'::jsonb) FROM (
    SELECT b2.* FROM stay_bookings b2 WHERE b2.status IN ('confirmed', 'arrived', 'departed') AND b2.check_out = $1::date
    ORDER BY b2.id LIMIT ` + strconv.Itoa(todayLimit) + `) b
    LEFT JOIN stay_units u ON u.id = b.unit_id LEFT JOIN stay_room_types rt ON rt.id = b.room_type_id),
 'staying', (SELECT COALESCE(jsonb_agg(` + bookingRowSQL + ` ORDER BY b.id), '[]'::jsonb) FROM (
    SELECT b2.* FROM stay_bookings b2 WHERE b2.check_in <= $1::date AND b2.check_out > $1::date
      AND (b2.status = 'arrived' OR (b2.status = 'confirmed' AND b2.check_in < $1::date))
    ORDER BY b2.id LIMIT ` + strconv.Itoa(todayLimit) + `) b
    LEFT JOIN stay_units u ON u.id = b.unit_id LEFT JOIN stay_room_types rt ON rt.id = b.room_type_id))`

// clashesSQL ($1 the hotel's date) lists imported reservations that overlap a
// booking, one row per event and booking.
const clashesSQL = `SELECT COALESCE(jsonb_agg(c ORDER BY first, event_id, booking_id), '[]'::jsonb) FROM (
  SELECT jsonb_build_object('room', rt.name, 'channel', f.channel, 'first', min(k.night), 'end', max(k.night) + 1,
      'other', COALESCE(b.guest_name, ''), 'other_source', COALESCE(b.source, '')) AS c,
    min(k.night) AS first, e.id AS event_id, b.id AS booking_id
  FROM stay_ical_clashes k JOIN stay_ical_events e ON e.id = k.event_id
  JOIN stay_ical_feeds f ON f.id = e.feed_id JOIN stay_room_types rt ON rt.id = f.room_type_id
  LEFT JOIN stay_nights n ON n.night = k.night AND n.booking_id IS NOT NULL
    AND n.unit_id IN (SELECT su.id FROM stay_units su WHERE su.room_type_id = rt.id)
  LEFT JOIN stay_bookings b ON b.id = n.booking_id
  WHERE k.night >= $1::date
  GROUP BY e.id, rt.name, f.channel, b.id, b.guest_name, b.source
  ORDER BY min(k.night), e.id, b.id LIMIT 50) x`

// dayRange formats the nights [first, end) as "14-16 Mar" or "28 Feb-2 Mar".
func dayRange(first, end string) string {
	a, err1 := time.Parse(dateLayout, first)
	b, err2 := time.Parse(dateLayout, end)
	if err1 != nil || err2 != nil {
		return first + "-" + end
	}
	if a.Month() == b.Month() && a.Year() == b.Year() {
		return strconv.Itoa(a.Day()) + "-" + strconv.Itoa(b.Day()) + " " + b.Format("Jan")
	}
	return a.Format("2 Jan") + "-" + b.Format("2 Jan")
}

// clashText reads "Balcony: Booking.com 14-16 Mar overlaps Ito (direct)".
func clashText(c clashRow) string {
	s := c.Room + ": " + c.Channel + " " + dayRange(c.First, c.End) + " overlaps "
	if c.Other == "" {
		return s + "another booking"
	}
	return s + c.Other
}

// serveToday is GET /admin/today for owner and editor.
func serveToday(u *sdk.HTTPUser) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	s, _ := readFlowSettings()
	today := hotelToday(s.Loc)
	var raw struct {
		Occupied   int        `json:"occupied"`
		Active     int        `json:"active"`
		Arrivals   []todayRow `json:"arrivals"`
		Departures []todayRow `json:"departures"`
		Staying    []todayRow `json:"staying"`
	}
	if err := dbJSON(todaySQL, &raw, today); err != nil {
		return unavailable()
	}
	var clashes []struct {
		clashRow
		OtherSource string `json:"other_source"`
	}
	if err := dbJSON(clashesSQL, &clashes, today); err != nil {
		return unavailable()
	}
	out := todayReply{
		OK: true, Date: today, OccupancyPct: occupancyPct(raw.Occupied, raw.Active),
		Arrivals: orEmpty(raw.Arrivals), Departures: orEmpty(raw.Departures), Staying: orEmpty(raw.Staying),
		Clashes: []clashRow{}, Leaving: len(raw.Departures), InHouse: len(raw.Staying), Arriving: len(raw.Arrivals),
	}
	var ids []int64
	for _, a := range out.Arrivals {
		if a.Channel == "" {
			ids = append(ids, a.ID)
		}
	}
	status, err := checkinStatusFor(ids)
	if err != nil {
		return unavailable()
	}
	// Fail open: a failed lookup only leaves the check-in links unset.
	var secrets map[int64]secretRow
	l := newCheckinLinker(today)
	if l.on && len(ids) > 0 {
		secrets, _ = checkinSecrets(ids)
	}
	for i := range out.Arrivals {
		a := &out.Arrivals[i]
		if a.Channel != "" {
			a.Channel = channelLabel(a.Channel)
		} else {
			st := status[a.ID]
			a.CheckinState = checkinState(st == ckPartial || st == ckDone, st == ckDone)
			if r, ok := secrets[a.ID]; ok {
				a.CheckinURL = l.url(r.Secret, r.Status, r.CheckOut, r.Origin)
			}
		}
		if a.Status == "arrived" {
			out.CheckedIn++
		}
	}
	for _, c := range clashes {
		row := c.clashRow
		row.Channel = channelLabel(row.Channel)
		if row.Other != "" && c.OtherSource != "" {
			row.Other += " (" + c.OtherSource + ")"
		}
		row.Text = clashText(row)
		out.Clashes = append(out.Clashes, row)
	}
	return jsonReply(http.StatusOK, out)
}

func orEmpty(rows []todayRow) []todayRow {
	if rows == nil {
		return []todayRow{}
	}
	return rows
}

// markStay is POST /admin/bookings/{id}/arrived and /departed. A repeat of
// the same mark answers 200; any other state answers 409.
func markStay(u *sdk.HTTPUser, r sdk.HTTPRequest, to string) sdk.HTTPResponse {
	refusal := "not a confirmed booking for today"
	if to == "departed" {
		refusal = "not a booking that is in house"
	}
	if u == nil {
		return forbidden()
	}
	id, err := strconv.ParseInt(r.PathValues["id"], 10, 64)
	if err != nil || id < 1 {
		return failReply(http.StatusNotFound, "not found")
	}
	var n int64
	if to == "arrived" {
		s, _ := readFlowSettings()
		n, err = dbExecN(`UPDATE stay_bookings SET status = 'arrived', updated_at = now()
WHERE id = $1 AND status = 'confirmed' AND check_in <= $2::date`, id, hotelToday(s.Loc))
	} else {
		n, err = dbExecN(`UPDATE stay_bookings SET status = 'departed', updated_at = now()
WHERE id = $1 AND status IN ('arrived', 'confirmed')`, id)
	}
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		var status *string
		if err := dbJSON(`SELECT to_jsonb((SELECT status FROM stay_bookings WHERE id = $1))`, &status, id); err != nil {
			return unavailable()
		}
		switch {
		case status == nil:
			return failReply(http.StatusNotFound, "not found")
		case *status != to:
			return failReply(http.StatusConflict, refusal)
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": to})
}
