package main

import (
	"strconv"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/class-booking/slots"
)

// openWindow is one opening of a weekday: Day is time.Weekday (0 = Sunday),
// the times are the room's local clock.
type openWindow struct {
	Day    int    `json:"day"`
	Opens  string `json:"opens"`
	Closes string `json:"closes"`
}

// busyRow is a span of a room that is not free; Kind is booking, block or session.
type busyRow struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Kind  string    `json:"kind"`
}

// roomHours is one cb_room_hours row with its room. Busy is only filled by loadRoomDay.
type roomHours struct {
	RoomID            int64        `json:"room_id"`
	Name              string       `json:"name"`
	Capacity          int          `json:"capacity"`
	OpenHours         []openWindow `json:"open_hours"`
	StepMinutes       *int         `json:"step_minutes"`
	MinMinutes        int          `json:"min_minutes"`
	MaxMinutes        int          `json:"max_minutes"`
	BufferMinutes     int          `json:"buffer_minutes"`
	LeadMinutes       int          `json:"lead_minutes"`
	HorizonDays       int          `json:"horizon_days"`
	HourPrice         int64        `json:"hour_price"`
	HalfDayPrice      *int64       `json:"half_day_price"`
	DayPrice          *int64       `json:"day_price"`
	CancelWindowHours *int         `json:"cancel_window_hours"`
	EntryID           *string      `json:"entry_id"`
	HoldSeq           int64        `json:"hold_seq"`
	Busy              []busyRow    `json:"busy"`
}

// rules turns the row into slot rules; a room without its own step takes the setting.
func (h roomHours) rules(s settings) slots.Rules {
	step := s.RoomStepMinutesDefault
	if h.StepMinutes != nil {
		step = *h.StepMinutes
	}
	r := slots.Rules{
		Step: time.Duration(step) * time.Minute, Min: time.Duration(h.MinMinutes) * time.Minute,
		Max: time.Duration(h.MaxMinutes) * time.Minute, Buffer: time.Duration(h.BufferMinutes) * time.Minute,
		Lead: time.Duration(h.LeadMinutes) * time.Minute, HorizonDays: h.HorizonDays,
	}
	for _, w := range h.OpenHours {
		r.Open = append(r.Open, slots.Window{Day: time.Weekday(w.Day), Opens: w.Opens, Closes: w.Closes})
	}
	return r
}

// busy lists the spans that block the room; a booking carries the room buffer.
func (h roomHours) busy() []slots.Busy {
	out := make([]slots.Busy, 0, len(h.Busy))
	for _, b := range h.Busy {
		out = append(out, slots.Busy{Start: b.Start, End: b.End, Buffered: b.Kind == "booking"})
	}
	return out
}

// cancelWindow is the room's free-cancel window, else the setting.
func (h roomHours) cancelWindow(s settings) time.Duration {
	if h.CancelWindowHours != nil {
		return time.Duration(*h.CancelWindowHours) * time.Hour
	}
	return time.Duration(s.RoomCancelWindowHours) * time.Hour
}

// roomHoursCols is the column list of a roomHours document (no busy).
const roomHoursCols = `r.id AS room_id, r.name, r.capacity, h.open_hours, h.step_minutes, h.min_minutes, h.max_minutes,
  h.buffer_minutes, h.lead_minutes, h.horizon_days, h.hour_price, h.half_day_price, h.day_price, h.cancel_window_hours, h.entry_id, h.hold_seq`

// roomDaySQL answers every enabled room (or one, $3 > 0) with the spans that
// can collide with the local day window [$1, $2): live bookings (a held one
// only until its hold lapses), owner blocks and scheduled sessions of the
// same room. The window is widened by 4 hours, the largest buffer. One
// statement, whatever the number of rooms.
const roomDaySQL = `SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.name, x.room_id), '[]'::jsonb) FROM (
  SELECT ` + roomHoursCols + `,
    COALESCE((SELECT jsonb_agg(jsonb_build_object('start', b.s, 'end', b.e, 'kind', b.k) ORDER BY b.s) FROM (
      SELECT bk.starts_at AS s, bk.ends_at AS e, 'booking' AS k FROM cb_bookings bk
        WHERE bk.room_id = r.id AND (bk.status IN ('booked', 'attended', 'no_show') OR (bk.status = 'held' AND bk.hold_expires_at > now()))
          AND bk.starts_at < $2::timestamptz + interval '4 hours' AND bk.ends_at > $1::timestamptz - interval '4 hours'
      UNION ALL
      SELECT bl.starts_at, bl.ends_at, 'block' FROM cb_room_blocks bl
        WHERE bl.room_id = r.id AND bl.starts_at < $2::timestamptz AND bl.ends_at > $1::timestamptz
      UNION ALL
      SELECT se.starts_at, se.ends_at, 'session' FROM cb_sessions se
        WHERE se.room_id = r.id AND se.status = 'scheduled' AND se.starts_at < $2::timestamptz AND se.ends_at > $1::timestamptz
    ) b), '[]'::jsonb) AS busy
  FROM cb_rooms r JOIN cb_room_hours h ON h.room_id = r.id
  WHERE h.enabled AND r.active AND ($3::bigint = 0 OR r.id = $3::bigint)
) x`

// loadRoomDay reads the enabled hourly rooms with their busy spans in [from, to)
// in one statement; roomID > 0 limits it to one room.
func loadRoomDay(from, to time.Time, roomID int64) ([]roomHours, error) {
	var rooms []roomHours
	err := dbJSON(roomDaySQL, &rooms, from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339), roomID)
	return rooms, err
}

// loadRoomHours reads one enabled hourly room without busy spans; nil when the
// room has no enabled row or is not active.
func loadRoomHours(roomID int64) (*roomHours, error) {
	var h *roomHours
	err := dbJSON(`SELECT (SELECT to_jsonb(x) FROM (SELECT `+roomHoursCols+`
    FROM cb_rooms r JOIN cb_room_hours h ON h.room_id = r.id WHERE r.id = $1::bigint AND h.enabled AND r.active) x)`, &h, roomID)
	return h, err
}

// roomByKey resolves the room query key (D6): digits are a room id, else an
// entry id of a linked space, else a space slug. ok is false for an unknown
// room or one without hourly rules; err is a database or host failure.
func roomByKey(v string) (id int64, ok bool, err error) {
	if v == "" || len(v) > 64 {
		return 0, false, nil
	}
	find := func(sql string, arg any) (int64, bool, error) {
		var got *int64
		if err := dbJSON(sql, &got, arg); err != nil || got == nil {
			return 0, false, err
		}
		return *got, true, nil
	}
	if _, convErr := strconv.ParseInt(v, 10, 64); convErr == nil && len(v) <= 18 {
		return find(`SELECT (SELECT room_id FROM cb_room_hours WHERE room_id = $1::bigint)`, v)
	}
	if !entryIDRe.MatchString(v) {
		return 0, false, nil
	}
	const byEntry = `SELECT (SELECT room_id FROM cb_room_hours WHERE entry_id = $1)`
	if id, ok, err := find(byEntry, v); err != nil || ok {
		return id, ok, err
	}
	sp, err := spaceBySlug(v)
	if err != nil || sp == nil || !entryIDRe.MatchString(sp.ID) {
		return 0, false, err
	}
	return find(byEntry, sp.ID)
}
