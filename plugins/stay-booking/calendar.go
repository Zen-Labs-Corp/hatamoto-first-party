package main

import (
	"net/http"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// maxCalendarDays is the longest window the calendar answers.
const maxCalendarDays = 62

// calBar is a stretch of one unit's row: First is the first night, End the
// morning after the last (both clipped to the window). Source is direct (a
// booking or a hold), ical (a channel reservation) or block (closed dates).
type calBar struct {
	First     string `json:"first"`
	End       string `json:"end"`
	Source    string `json:"source"`
	Label     string `json:"label"`
	BookingID int64  `json:"booking_id,omitempty"`
	BlockID   int64  `json:"block_id,omitempty"`
	Clash     bool   `json:"clash"`
	Held      bool   `json:"held"`
}

type calUnit struct {
	ID       int64    `json:"id"`
	Label    string   `json:"label"`
	RoomType string   `json:"room_type"`
	Bars     []calBar `json:"bars"`
}

// balanceSum is the banner above the calendar: how many bookings still owe a
// balance and how much, in the site currency.
type balanceSum struct {
	Count    int    `json:"count"`
	Cents    int64  `json:"cents"`
	Currency string `json:"currency"`
}

// balanceDueSQL counts the bookings that owe a balance and sums the amounts.
// It takes no argument; the predicate is the one of the "Balance due" filter.
const balanceDueSQL = `SELECT jsonb_build_object('count', count(*), 'cents', COALESCE(sum(b.balance_cents), 0))
FROM stay_bookings b WHERE ` + balanceOwedSQL

type calReply struct {
	OK       bool      `json:"ok"`
	From     string    `json:"from"`
	Days     int       `json:"days"`
	Units    []calUnit `json:"units"`
	NextUnit int64     `json:"next_unit"` // 0 = no more units; pass it as unit_after
	// BalanceDue is set only when some booking owes a balance, so a hotel
	// reply is unchanged.
	BalanceDue *balanceSum `json:"balance_due,omitempty"`
}

// unitsPerPage keeps a page under 1000 bars and well under the 1 MiB answer.
func unitsPerPage(days int) int { return max(1, min(60, 1000/days)) }

// calendarSQL ($1 first day, $2 days, $3 unit_after, $4 units per page) is the
// whole page in one jsonb cell. A night is drawn only when it is live
// (booking_id IS NOT NULL OR expires_at > now()): a lapsed hold lingers until
// the maintenance job and is not a bar. Nights of one booking, hold or
// imported reservation on one unit are one bar. A clash flag marks an imported
// bar whose reservation could not be placed everywhere, and a direct bar on a
// room type with an unplaced reservation on the same nights.
const calendarSQL = `WITH w AS (SELECT $1::date AS f, $1::date + $2::int AS e),
cand AS (SELECT su.id, su.label, su.room_type_id, COALESCE(rt.name, su.room_type_id) AS rt_name
  FROM stay_units su LEFT JOIN stay_room_types rt ON rt.id = su.room_type_id
  WHERE su.active AND ($3::bigint = 0 OR (su.room_type_id, su.id) > (SELECT c.room_type_id, c.id FROM stay_units c WHERE c.id = $3::bigint))
  ORDER BY su.room_type_id, su.id LIMIT $4::int + 1),
pg AS (SELECT * FROM cand ORDER BY room_type_id, id LIMIT $4::int),
isl AS (SELECT n.unit_id, COALESCE(n.booking_id, n.hold_id, n.ical_event_id) AS ref, n.source,
    (n.booking_id IS NULL AND n.ical_event_id IS NULL) AS is_hold, min(n.night) AS a, max(n.night) + 1 AS z
  FROM stay_nights n, w
  WHERE n.unit_id IN (SELECT id FROM pg) AND n.night >= w.f AND n.night < w.e
    AND (n.booking_id IS NOT NULL OR n.expires_at > now())
  GROUP BY n.unit_id, COALESCE(n.booking_id, n.hold_id, n.ical_event_id), n.source, (n.booking_id IS NULL AND n.ical_event_id IS NULL)),
bars AS (
  SELECT i.unit_id, i.a, jsonb_build_object('first', i.a, 'end', i.z,
      'source', CASE WHEN i.source = 'ical' THEN 'ical' ELSE 'direct' END,
      'label', CASE WHEN i.source = 'ical' THEN COALESCE(f.channel, '') WHEN i.is_hold THEN 'held'
                    ELSE COALESCE(NULLIF(regexp_replace(trim(b.guest_name), '^.*\s+', ''), ''), b.code, '') END,
      'booking_id', CASE WHEN i.source = 'direct' AND NOT i.is_hold THEN i.ref END,
      'held', i.is_hold,
      'clash', CASE WHEN i.source = 'ical' THEN EXISTS (SELECT 1 FROM stay_ical_clashes k WHERE k.event_id = i.ref)
        ELSE EXISTS (SELECT 1 FROM stay_ical_clashes k JOIN stay_ical_events ke ON ke.id = k.event_id
                     JOIN stay_ical_feeds kf ON kf.id = ke.feed_id
                     WHERE kf.room_type_id = p.room_type_id AND k.night >= i.a AND k.night < i.z) END) AS bar
  FROM isl i JOIN pg p ON p.id = i.unit_id
  LEFT JOIN stay_bookings b ON b.id = i.ref AND i.source = 'direct' AND NOT i.is_hold
  LEFT JOIN stay_ical_events ev ON ev.id = i.ref AND i.source = 'ical'
  LEFT JOIN stay_ical_feeds f ON f.id = ev.feed_id
  UNION ALL
  SELECT p.id, GREATEST(c.first_night, w.f), jsonb_build_object('first', GREATEST(c.first_night, w.f),
      'end', LEAST(c.last_night + 1, w.e), 'source', 'block', 'label', COALESCE(NULLIF(c.note, ''), 'Closed'),
      'block_id', c.id, 'held', false, 'clash', false)
  FROM pg p CROSS JOIN w JOIN stay_closed_dates c ON c.first_night < w.e AND c.last_night >= w.f
    AND (c.unit_id = p.id OR (c.unit_id IS NULL AND (c.room_type_id IS NULL OR c.room_type_id = p.room_type_id))))
SELECT jsonb_build_object(
  'units', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', p.id, 'label', p.label, 'room_type', p.rt_name,
      'bars', COALESCE((SELECT jsonb_agg(x.bar ORDER BY x.a) FROM bars x WHERE x.unit_id = p.id), '[]'::jsonb))
      ORDER BY p.room_type_id, p.id) FROM pg p), '[]'::jsonb),
  'next_unit', CASE WHEN (SELECT count(*) FROM cand) > $4::int
    THEN (SELECT id FROM pg ORDER BY room_type_id DESC, id DESC LIMIT 1) ELSE 0 END)`

// serveCalendar is GET /admin/calendar for owner and editor: one row per
// active unit with the bars of the window, paged by unit.
func serveCalendar(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	days := 14
	if v := queryValue(r, "days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxCalendarDays {
			return failReply(http.StatusBadRequest, "days is 1 to 62")
		}
		days = n
	}
	var after int64
	if v := queryValue(r, "unit_after"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return failReply(http.StatusBadRequest, "bad unit_after")
		}
		after = n
	}
	from := queryValue(r, "from")
	if from == "" {
		s, _ := readFlowSettings()
		from = hotelToday(s.Loc)
	}
	if d, err := time.Parse(dateLayout, from); err != nil || d.Year() < 2000 || d.Year() > 2100 {
		return failReply(http.StatusBadRequest, "from is YYYY-MM-DD")
	}
	out := calReply{OK: true, From: from, Days: days}
	var cell struct {
		Units    []calUnit `json:"units"`
		NextUnit int64     `json:"next_unit"`
	}
	if err := dbJSON(calendarSQL, &cell, from, days, after, unitsPerPage(days)); err != nil {
		return unavailable()
	}
	out.Units, out.NextUnit = cell.Units, cell.NextUnit
	if out.Units == nil {
		out.Units = []calUnit{}
	}
	for i := range out.Units {
		u := &out.Units[i]
		if u.Bars == nil {
			u.Bars = []calBar{}
		}
		for j := range u.Bars {
			if u.Bars[j].Source == "ical" {
				u.Bars[j].Label = channelLabel(u.Bars[j].Label)
			}
		}
	}
	out.BalanceDue = owedBalances()
	return jsonReply(http.StatusOK, out)
}

// owedBalances is the banner sum, or nil when nothing is owed or the read
// fails: the banner never fails the calendar.
func owedBalances() *balanceSum {
	var sum balanceSum
	if err := dbJSON(balanceDueSQL, &sum); err != nil || sum.Count == 0 {
		return nil
	}
	sum.Currency = loadFlowSettings().Base.Currency
	return &sum
}
