package main

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// Cancelling a room booking. The room's own cancel window (cancel_window_hours)
// replaces the setting when it has one. A booking paid by card and cancelled in
// time is due back to the card in full (the same refund as a desk day, keyed on
// the booking); a late cancel is only done when the customer accepted it and
// refunds nothing. A room has no session, so there is no waitlist to promote.

// roomCancelSQL cancels the customer's room booking in one statement. $1
// booking, $2 customer, $3 the setting's window in hours, $4 the customer
// accepted a late cancel. Answers found (the booking is theirs and can still be
// cancelled), done, late_now (the window is over now) and refund_booking (the
// booking id when a card refund is due) and cancelled (the booking id when it
// was cancelled in time: its plan units go back).
const roomCancelSQL = `WITH b AS (SELECT bk.id, (bk.starts_at - make_interval(hours => COALESCE(h.cancel_window_hours, $3::int)) <= now()) AS late,
     (pu.method = 'stripe' AND pu.status = 'paid' AND COALESCE(pu.charged_cents, pu.amount_cents) > 0) AS card, COALESCE(pu.charged_cents, pu.amount_cents) AS amount_cents
   FROM cb_bookings bk LEFT JOIN cb_room_hours h ON h.room_id = bk.room_id LEFT JOIN cb_purchases pu ON pu.id = bk.purchase_id
   WHERE bk.id = $1::bigint AND bk.customer_id = $2::bigint AND bk.room_id IS NOT NULL AND bk.status = 'booked' AND bk.starts_at > now()),
 u AS (UPDATE cb_bookings x SET status = CASE WHEN b.late THEN 'late_cancelled' ELSE 'cancelled' END, cancelled_at = now(), updated_at = now(),
     refund_state = CASE WHEN NOT b.late AND b.card THEN 'due' END, refund_cents = CASE WHEN NOT b.late AND b.card THEN b.amount_cents END
   FROM b WHERE x.id = b.id AND x.status = 'booked' AND (NOT b.late OR $4::boolean) RETURNING x.id, x.status, x.refund_state),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT CASE WHEN u.status = 'late_cancelled' THEN 'late_cancel' ELSE 'cancelled' END, u.id FROM u
   ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM b), 'done', EXISTS (SELECT 1 FROM u), 'late_now', COALESCE((SELECT late FROM b), false),
  'refund_booking', (SELECT id FROM u WHERE refund_state = 'due'),
  'cancelled', COALESCE((SELECT jsonb_agg(id) FROM u WHERE status = 'cancelled'), '[]'::jsonb))`

// peekRoomBooking says the post is a room booking's cancel (it names room_booking
// and no session), only to pick the handler before the form rules are applied.
func peekRoomBooking(r sdk.HTTPRequest) bool {
	if r.BodyB64 != "" || len(r.Body) > maxBodyBytes {
		return false
	}
	v, err := url.ParseQuery(r.Body)
	return err == nil && v.Has("room_booking")
}

// serveRoomCancel is POST /cancel for a room booking: signed in, csrf, the
// booking is the customer's. 303 to /account whatever the outcome; the account
// shows what is true now.
func serveRoomCancel(r sdk.HTTPRequest) sdk.HTTPResponse {
	v, sess, cookies, refuse := customerForm(r, "/account")
	if refuse != nil {
		return *refuse
	}
	id, ok := parseSessionID(v.Get("room_booking"))
	if !ok {
		return plain(http.StatusBadRequest, http.StatusText(http.StatusBadRequest))
	}
	st, err := loadSettings()
	if err != nil {
		logStep("room cancel settings", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	var out struct {
		Found         bool    `json:"found"`
		Done          bool    `json:"done"`
		LateNow       bool    `json:"late_now"`
		RefundBooking *int64  `json:"refund_booking"`
		Cancelled     []int64 `json:"cancelled"`
	}
	if err := dbJSON(roomCancelSQL, &out, id, sess.CustomerID, st.RoomCancelWindowHours, v.Get("late") == "1"); err != nil {
		logStep("room cancel", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	returnAllowances(out.Cancelled)
	if out.Done && out.RefundBooking != nil {
		refundAfterCancel(*out.RefundBooking)
	}
	return see303("/account", nil, cookies...)
}

// accountRoomRule is the account's rule line for a room booking: the last free
// moment, or that cancelling now is late.
func accountRoomRule(late bool, deadline time.Time, loc *time.Location) string {
	if late {
		return "Cancelling now is late: no refund."
	}
	return "Free to cancel until " + deadline.In(loc).Format("Mon 2 Jan 15:04") + "."
}

// roomWhen is "Tue 9 Dec 10:00 to 12:00" in the site's time zone.
func roomWhen(start, end time.Time, loc *time.Location) string {
	return start.In(loc).Format("Mon 2 Jan 15:04") + " to " + end.In(loc).Format("15:04")
}

// roomUpcomingRow fills the account row of a room booking: what and when, the
// rule line and, for a booked one, the inline cancel form. window is the
// room's own cancel window (nil: the room setting's).
func roomUpcomingRow(row map[string]any, id int64, room string, start, end time.Time, status string, window *int, deskPaid bool, s settings, sess *customerSession, key []byte) {
	row["room_booking"] = true
	row["title"] = room + " · " + roomWhen(start, end, s.Loc)
	switch status {
	case "attended":
		row["note"] = "Checked in"
	case "late_cancelled":
		row["note"] = "Late cancel"
	case "booked":
		hours := s.RoomCancelWindowHours
		if window != nil {
			hours = *window
		}
		deadline := start.Add(-time.Duration(hours) * time.Hour)
		late := !time.Now().Before(deadline)
		row["rule"] = accountRoomRule(late, deadline, s.Loc)
		if deskPaid && !late {
			row["paid_note"] = "Paid at the desk: ask us about a refund."
		}
		row["booking"] = strconv.FormatInt(id, 10)
		row["late"] = late
		row["csrf"] = sess.CSRF
		row["ft"] = formToken(key)
	default:
		row["note"] = "Held"
	}
}
