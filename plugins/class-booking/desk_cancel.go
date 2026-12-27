package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("POST /admin/bookings/{id}/cancel", serveDeskCancel) }

// deskBookingSQL reads what a desk cancel needs of a booking, null when there
// is none.
const deskBookingSQL = `SELECT (SELECT jsonb_build_object('session_id', b.session_id, 'customer_id', b.customer_id, 'starts_at', b.starts_at, 'status', b.status)
   FROM cb_bookings b WHERE b.id = $1::bigint AND b.room_id IS NULL)`

// deskBooking is a booking as deskBookingSQL reads it.
type deskBooking struct {
	SessionID  int64     `json:"session_id"`
	CustomerID int64     `json:"customer_id"`
	StartsAt   time.Time `json:"starts_at"`
	Status     string    `json:"status"`
}

func cancelledStatus(s string) bool { return s == "cancelled" || s == "late_cancelled" }

// serveDeskCancel is POST /admin/bookings/{id}/cancel {waive}: staff cancel a
// customer's booking with the rules of the customer's own cancel (cancelSQL),
// and may waive a late cancel: it is then handled as the free rule, so the
// class goes back to a customer who spent one. The audit row comes from
// cancelSQL; the freed place goes to the waitlist.
func serveDeskCancel(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var body struct {
		Waive bool `json:"waive"`
	}
	if !ok || !(emptyBody(r) || decodeBody(r, &body)) {
		return badRequest()
	}
	st, err := loadSettings()
	if err != nil {
		logStep("desk cancel settings", err)
		return unavailable()
	}
	var bk *deskBooking
	if err := dbJSON(deskBookingSQL, &bk, id); err != nil {
		logStep("desk cancel", err)
		return unavailable()
	}
	switch {
	case bk == nil:
		return failReply(http.StatusNotFound, "not found")
	case cancelledStatus(bk.Status):
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": bk.Status, "already": true})
	case bk.Status != "booked":
		return failReply(http.StatusConflict, "This booking cannot be cancelled.")
	}
	rule := st.LateCancelRule
	if body.Waive {
		rule = "free"
	}
	role, user := actor(r)
	late := cancelIsLate(bk.StartsAt, now(), st)
	var out struct {
		Found      bool `json:"found"`
		Done       bool `json:"done"`
		LateNow    bool `json:"late_now"`
		CreditBack bool `json:"credit_back"`
	}
	for range 2 {
		if err := dbJSON(cancelSQL, &out, bk.SessionID, bk.CustomerID, late, st.CancelWindowHours, rule, role, user, body.Waive); err != nil {
			logStep("desk cancel", err)
			return unavailable()
		}
		if !out.Found || out.Done || out.LateNow == late {
			break
		}
		late = out.LateNow // the window passed between reading and cancelling
	}
	if out.Done {
		promoteAfterCancel(bk.SessionID, st)
		status := "cancelled"
		if late && rule == "forfeit" {
			status = "late_cancelled"
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": status, "credit_back": out.CreditBack})
	}
	// Nothing changed: another click got there first, or the class has started.
	if err := dbJSON(deskBookingSQL, &bk, id); err != nil {
		logStep("desk cancel", err)
		return unavailable()
	}
	if bk != nil && cancelledStatus(bk.Status) {
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": bk.Status, "already": true})
	}
	return failReply(http.StatusConflict, "This booking can no longer be cancelled. The class may have started.")
}
