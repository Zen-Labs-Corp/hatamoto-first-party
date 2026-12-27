package main

import "strconv"

// takenExpr counts the places a session has given away: the attendees of its
// live bookings (a booking without named attendees is one place); alias
// s = cb_sessions. One definition for the whole plugin: the schedule, booking and checkout
// reuse it, never copy it.
const takenExpr = `(SELECT COALESCE(sum(b.attendee_count), 0) FROM cb_bookings b WHERE b.session_id = s.id AND (b.status IN ('booked', 'attended', 'no_show') OR (b.status = 'held' AND b.hold_expires_at > now())))`

// spacesLeftExpr is never below zero (capacity can be lowered under existing
// bookings).
const spacesLeftExpr = "GREATEST(s.capacity - " + takenExpr + ", 0)"

// spacesText says how many places are left, in words.
func spacesText(left int) string {
	if left <= 0 {
		return "Full"
	}
	return strconv.Itoa(left) + " left"
}
