package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// The front desk: what the staff of a studio do at the door. Every desk route
// is for the owner and the editor (a few for the owner alone, checked in the
// handler), and every write is idempotent: a second click answers 200 with
// already: true and changes nothing, so a double click or a retry is safe.

// actor is the role and the user id a desk write records in the audit log.
func actor(r sdk.HTTPRequest) (role, id string) {
	if r.User == nil {
		return "", ""
	}
	return r.User.Role, r.User.ID
}

// markResult is what a guarded desk UPDATE answers: done when this call
// changed the row, found when the row exists, status what it is now.
type markResult struct {
	Done   bool   `json:"done"`
	Found  bool   `json:"found"`
	Status string `json:"status"`
}

// deskMark maps a markResult to the answer: a change is 200, an unknown row
// 404, a row already in the target status 200 with already: true, any other
// status 409 with the conflict text.
func deskMark(res markResult, target, conflict string) sdk.HTTPResponse {
	switch {
	case res.Done:
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": target})
	case !res.Found:
		return failReply(http.StatusNotFound, "not found")
	case res.Status == target:
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": target, "already": true})
	}
	return failReply(http.StatusConflict, conflict)
}

// bookingStatusSQL reads a booking's status in a fresh snapshot.
const bookingStatusSQL = `SELECT to_jsonb((SELECT status FROM cb_bookings WHERE id = $1::bigint))`

// settleMark corrects the status of a mark that changed nothing. A guarded
// UPDATE that waited for a concurrent click re-checks its row, but the status
// the same statement reads back is from before that click; the answer must say
// what the booking is now, or the second click would look like a conflict.
func settleMark(res markResult, booking int64) (markResult, error) {
	if res.Done || !res.Found {
		return res, nil
	}
	var status *string
	if err := dbJSON(bookingStatusSQL, &status, booking); err != nil {
		return res, err
	}
	if status != nil {
		res.Status = *status
	}
	return res, nil
}
