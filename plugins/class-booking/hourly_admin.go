package main

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/class-booking/slots"
	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("POST /admin/rooms/{id}/hours", serveRoomHoursSave)
}

// roomHoursIn is the body of POST /admin/rooms/{id}/hours. A price left out
// keeps the stored one; half_day_price and day_price null remove that cap
// (an editor may not change any price).
type roomHoursIn struct {
	Enabled           bool         `json:"enabled"`
	OpenHours         []openWindow `json:"open_hours"`
	StepMinutes       *int         `json:"step_minutes"`
	MinMinutes        int          `json:"min_minutes"`
	MaxMinutes        int          `json:"max_minutes"`
	BufferMinutes     int          `json:"buffer_minutes"`
	LeadMinutes       int          `json:"lead_minutes"`
	HorizonDays       int          `json:"horizon_days"`
	HourPrice         *int64       `json:"hour_price"`
	HalfDayPrice      *int64       `json:"half_day_price"`
	DayPrice          *int64       `json:"day_price"`
	CancelWindowHours *int         `json:"cancel_window_hours"`
	EntryID           *string      `json:"entry_id"`
}

// roomHoursStoredSQL reads whether the room exists and its stored prices.
const roomHoursStoredSQL = `SELECT jsonb_build_object('exists', EXISTS (SELECT 1 FROM cb_rooms WHERE id = $1::bigint),
  'hour_price', COALESCE((SELECT hour_price FROM cb_room_hours WHERE room_id = $1::bigint), 0),
  'half_day_price', (SELECT half_day_price FROM cb_room_hours WHERE room_id = $1::bigint),
  'day_price', (SELECT day_price FROM cb_room_hours WHERE room_id = $1::bigint))`

// roomHoursSaveSQL upserts the rules of one room. The hold_seq bump moves the
// race guard of every hold and block statement that read the old rules.
const roomHoursSaveSQL = `INSERT INTO cb_room_hours (room_id, enabled, open_hours, step_minutes, min_minutes, max_minutes, buffer_minutes,
  lead_minutes, horizon_days, hour_price, half_day_price, day_price, cancel_window_hours, entry_id)
VALUES ($1::bigint, $2::boolean, $3::jsonb, $4::integer, $5::integer, $6::integer, $7::integer, $8::integer, $9::integer,
  $10::integer, $11::integer, $12::integer, $13::integer, NULLIF($14::text, ''))
ON CONFLICT (room_id) DO UPDATE SET enabled = EXCLUDED.enabled, open_hours = EXCLUDED.open_hours, step_minutes = EXCLUDED.step_minutes,
  min_minutes = EXCLUDED.min_minutes, max_minutes = EXCLUDED.max_minutes, buffer_minutes = EXCLUDED.buffer_minutes,
  lead_minutes = EXCLUDED.lead_minutes, horizon_days = EXCLUDED.horizon_days, hour_price = EXCLUDED.hour_price,
  half_day_price = EXCLUDED.half_day_price, day_price = EXCLUDED.day_price, cancel_window_hours = EXCLUDED.cancel_window_hours,
  entry_id = EXCLUDED.entry_id, hold_seq = cb_room_hours.hold_seq + 1, updated_at = now()`

// validOpenHours reports whether the windows are at most 21, on days 0 to 6,
// with HH:MM times where each opens before it closes.
func validOpenHours(ws []openWindow) bool {
	if len(ws) > 21 {
		return false
	}
	for _, w := range ws {
		oh, om, ok1 := slots.ParseHM(w.Opens)
		ch, cm, ok2 := slots.ParseHM(w.Closes)
		if w.Day < 0 || w.Day > 6 || !ok1 || !ok2 || oh*60+om >= ch*60+cm {
			return false
		}
	}
	return true
}

// roomMinChargeCents is the least an online room booking may cost: below it
// Stripe refuses the Checkout, and a free room would show a price of nothing.
const roomMinChargeCents = 50

func validPrice(p *int64) bool { return p == nil || (*p >= 0 && *p <= maxPriceCents) }

// serveRoomHoursSave is POST /admin/rooms/{id}/hours: an upsert of the room's
// hourly rules. Only the owner changes a price (403 otherwise).
func serveRoomHoursSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var in roomHoursIn
	if !ok || !decodeBody(r, &in) {
		return badRequest()
	}
	if !validOpenHours(in.OpenHours) {
		return failReply(http.StatusBadRequest, "Each opening needs a day from 0 to 6 and an opening time before the closing time, at most 21 in all.")
	}
	if in.StepMinutes != nil && *in.StepMinutes != 15 && *in.StepMinutes != 30 && *in.StepMinutes != 60 {
		return failReply(http.StatusBadRequest, "The step is 15, 30 or 60 minutes.")
	}
	if !validPrice(in.HourPrice) || !validPrice(in.HalfDayPrice) || !validPrice(in.DayPrice) {
		return failReply(http.StatusBadRequest, "A price is a whole number of cents.")
	}
	entry := ""
	if in.EntryID != nil && *in.EntryID != "" {
		entry = *in.EntryID
		if !entryIDRe.MatchString(entry) {
			return failReply(http.StatusBadRequest, "That space entry does not exist.")
		}
		sp, err := getSpace(entry)
		if err != nil {
			logStep("room hours entry", err)
			return unavailable()
		}
		if sp == nil {
			return failReply(http.StatusBadRequest, "That space entry does not exist.")
		}
	}
	var stored struct {
		Exists       bool   `json:"exists"`
		HourPrice    int64  `json:"hour_price"`
		HalfDayPrice *int64 `json:"half_day_price"`
		DayPrice     *int64 `json:"day_price"`
	}
	if err := dbJSON(roomHoursStoredSQL, &stored, id); err != nil {
		logStep("room hours stored", err)
		return unavailable()
	}
	if !stored.Exists {
		return failReply(http.StatusNotFound, "not found")
	}
	hour, half, day := stored.HourPrice, stored.HalfDayPrice, stored.DayPrice
	if in.HourPrice != nil {
		hour = *in.HourPrice
	}
	if owner(r) {
		half, day = in.HalfDayPrice, in.DayPrice
	} else if hour != stored.HourPrice || !samePrice(in.HalfDayPrice, half) || !samePrice(in.DayPrice, day) {
		return failReply(http.StatusForbidden, "Only the owner can change prices.")
	}
	if in.Enabled && slots.Price(time.Duration(in.MinMinutes)*time.Minute, hour, half, day) < roomMinChargeCents {
		return failReply(http.StatusBadRequest, "Set a price first: the shortest booking must cost at least 0.50, the least a card payment can take.")
	}
	if in.OpenHours == nil {
		in.OpenHours = []openWindow{}
	}
	windows, _ := json.Marshal(in.OpenHours)
	if err := dbExec(roomHoursSaveSQL, id, in.Enabled, string(windows), in.StepMinutes, in.MinMinutes, in.MaxMinutes,
		in.BufferMinutes, in.LeadMinutes, in.HorizonDays, hour, half, day, in.CancelWindowHours, entry); err != nil {
		return writeError(err)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// samePrice reports whether a sent price may stand beside the stored one: left
// out (null) or equal.
func samePrice(sent, stored *int64) bool { return sent == nil || (stored != nil && *sent == *stored) }
