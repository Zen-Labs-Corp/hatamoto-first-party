package main

import (
	"hatamoto.dev/sdk"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func init() { publicRoute("POST /cancel", serveCancel) }

// cancelIsLate reports that a cancel at the given time is inside the cancel
// window. A window of 0 hours is never late before the class starts.
func cancelIsLate(start, at time.Time, s settings) bool {
	return !at.Before(start.Add(-s.cancelWindow()))
}

// cancelDeadline is the last moment a cancel is free.
func cancelDeadline(start time.Time, s settings) time.Time {
	return start.Add(-s.cancelWindow())
}

// cancelText says what a cancel costs, for the cancel screen. The screen and
// POST /cancel use cancelIsLate, so they never disagree. source is the source
// of the booking (credit, membership, included, desk); unlimited is for a membership
// without an allowance, whose late cancel is only noted.
func cancelText(late bool, source string, unlimited bool, s settings, start time.Time) string {
	if !late {
		return "You can cancel free of charge until " + cancelDeadline(start, s).In(s.Loc).Format("Mon 15:04") + "."
	}
	hours := strconv.Itoa(s.CancelWindowHours) + " hours"
	if s.CancelWindowHours == 1 {
		hours = "1 hour"
	}
	lead := "It's less than " + hours + " before class, "
	switch {
	case s.LateCancelRule == "free":
		return lead + "but late cancels are free here."
	case source == "membership" && unlimited:
		return lead + "so this counts as a late cancel. Nothing is charged."
	case source == "membership":
		return lead + "so this counts as a late cancel and uses one class from your membership."
	case source == "credit":
		return lead + "so this counts as a late cancel and your credit is not returned."
	}
	return lead + "so this counts as a late cancel."
}

// cancelSQL cancels the customer's booking of a session in one statement. A
// cancel outside the window, or inside it with the free rule, is "cancelled"
// and a booking that spent credits (a credit or a card booking) gets back what
// it spent, one per attendee (same lot and expiry; an included booking spent
// none, so nothing comes back); a late
// cancel with the forfeit rule is "late_cancelled" and writes no ledger row (a
// limited membership counts it, an unlimited one only notes it). The cancel
// only happens when the lateness the customer was shown is still true ($3).
// $1 session, $2 customer, $3 expected late, $4 window hours, $5 rule, $6
// actor role (” for the customer's own cancel: no audit row), $7 actor id, $8
// waived (the desk cancelled with the rule set to free; the audit row says so).
const cancelSQL = `WITH b AS (SELECT id, starts_at, (starts_at - make_interval(hours => $4::int) <= now()) AS late FROM cb_bookings
   WHERE session_id = $1::bigint AND customer_id = $2::bigint AND status = 'booked' AND starts_at > now()),
 u AS (UPDATE cb_bookings x SET status = CASE WHEN b.late AND $5::text = 'forfeit' THEN 'late_cancelled' ELSE 'cancelled' END,
     cancelled_at = now(), updated_at = now()
   FROM b WHERE x.id = b.id AND x.status = 'booked' AND b.late = $3::boolean RETURNING x.id, x.status, x.source, x.purchase_id),
 k AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, booking_id, expires_at)
   SELECT $2::bigint, -(SELECT sum(d.delta) FROM cb_credits d WHERE d.booking_id = u.id AND d.kind = 'session' AND d.reason = 'booking'), 'cancel', u.purchase_id, u.id, (SELECT c.expires_at FROM cb_credits c WHERE c.booking_id = u.id AND c.kind = 'session' AND c.reason = 'booking' LIMIT 1)
   FROM u WHERE EXISTS (SELECT 1 FROM cb_credits d WHERE d.booking_id = u.id AND d.kind = 'session' AND d.reason = 'booking') AND u.status = 'cancelled'
     AND NOT EXISTS (SELECT 1 FROM cb_purchases pu WHERE pu.id = u.purchase_id AND pu.status = 'refunded') RETURNING id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT CASE WHEN u.status = 'late_cancelled' THEN 'late_cancel' ELSE 'cancelled' END, u.id FROM u
   ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id),
 au AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id, detail)
   SELECT $6::text, $7::text, 'booking_cancel', 'booking', u.id, CASE WHEN $8::boolean THEN 'waived' ELSE '' END FROM u WHERE $6::text <> '' RETURNING id)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM b), 'done', EXISTS (SELECT 1 FROM u), 'late_now', COALESCE((SELECT late FROM b), false),
  'credit_back', EXISTS (SELECT 1 FROM k))`

// promoteAfterCancel gives the places a cancel freed to the waitlist.
func promoteAfterCancel(sessionID int64, s settings) {
	promoteSession(sessionID, s, promoteAfterCancelMax)
}

// promoteAfterCancelMax is how many places a request promotes at most; the
// tick cron does the rest.
const promoteAfterCancelMax = 3

// serveCancel answers POST /cancel. The form carries the lateness the screen
// showed; when it no longer holds nothing changes and the screen is shown
// again.
func serveCancel(r sdk.HTTPRequest) sdk.HTTPResponse {
	if peekRoomBooking(r) {
		return serveRoomCancel(r)
	}
	v, sess, cookies, id, refuse := bookingPost(r, "cancel")
	if refuse != nil {
		return *refuse
	}
	st, err := loadSettings()
	if err != nil {
		logStep("cancel settings", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	late := strings.TrimSpace(v.Get("late")) == "1"
	st, day, err := windowFor(id, st)
	if err != nil {
		logStep("cancel window", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	sql := cancelSQL
	if day {
		sql = dayCancelSQL
	}
	var out struct {
		Found         bool    `json:"found"`
		Done          bool    `json:"done"`
		LateNow       bool    `json:"late_now"`
		RefundBooking *int64  `json:"refund_booking"`
		Cancelled     []int64 `json:"cancelled"`
	}
	if err := dbJSON(sql, &out, id, sess.CustomerID, late, st.CancelWindowHours, st.LateCancelRule, "", "", false); err != nil {
		logStep("cancel", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	switch {
	case !out.Found:
		return see303("/account", nil, cookies...)
	case out.LateNow != late:
		return seeBook(id, "cancel", cookies)
	case out.Done:
		returnAllowances(out.Cancelled)
		if out.RefundBooking != nil {
			refundAfterCancel(*out.RefundBooking)
		}
		promoteAfterCancel(id, st)
	}
	return see303("/account", nil, cookies...)
}
