package main

import (
	"net/http"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
	"hatamoto.dev/sdk"
)

type deskMoveIn struct {
	Date  string `json:"date"`  // YYYY-MM-DD, site-local
	Start string `json:"start"` // HH:MM, site-local, a multiple of 5 minutes
}

// deskBooking reads the treatment a desk route works on: nil with a status of
// 404 when there is none. The client id is read apart, because the booking
// view the public pages share carries none.
func deskBooking(id int64) (*flowBooking, *int64, *sdk.HTTPResponse) {
	var b *flowBooking
	if err := dbJSON(bookingByIDSQL, &b, id); err != nil {
		r := unavailable()
		return nil, nil, &r
	}
	if b == nil {
		r := failReply(http.StatusNotFound, "not found")
		return nil, nil, &r
	}
	var c struct {
		ClientID *int64 `json:"client_id"`
	}
	if err := dbJSON(`SELECT jsonb_build_object('client_id', client_id) FROM sbk_bookings WHERE id = $1::bigint`, &c, id); err != nil {
		r := unavailable()
		return nil, nil, &r
	}
	return b, c.ClientID, nil
}

// serveDeskMove is POST /admin/bookings/{id}/move: the same person at another
// time. It is serveMove without the client's rules (the cancel window and the
// move count): the desk may move a visit that a client could not. The new time
// is the engine's own slot, so a taken time or an hour off the person's
// schedule is refused. book's moveBooking does the move and queues the
// client's mail; the audit row is written after it.
func serveDeskMove(r sdk.HTTPRequest) sdk.HTTPResponse {
	u := deskUser(r.User)
	if u == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var in deskMoveIn
	if msg := decodeBody(r, &in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	day, okDay := parseDate(in.Date)
	min, okClock := parseClock(in.Start)
	if !okDay || !okClock || min >= 1440 {
		return failReply(http.StatusBadRequest, "date is YYYY-MM-DD and start is HH:MM in steps of 5 minutes")
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return *bad
	}
	b, clientID, res := deskBooking(id)
	if res != nil {
		return *res
	}
	switch {
	case b.Status != "confirmed" || len(b.Items) == 0:
		return failReply(http.StatusConflict, "only a booked visit can move")
	case !b.start().After(now()):
		return failReply(http.StatusConflict, "the visit has already started")
	}
	start := localInstant(day, min, set.Loc).UTC()
	from := localMidnight(start.In(set.Loc), set.Loc)
	avail, err := readAvailability(b.serviceIDs(), b.StaffID, from, from.AddDate(0, 0, 2), b.ID)
	if err != nil {
		return unavailable()
	}
	if !avail.complete(len(b.Items)) {
		return failReply(http.StatusConflict, "a service or person of this visit is no longer bookable")
	}
	candidates := slots.At(avail.input(set, b.StaffID, bookingMode(b.Mode)), start)
	if len(candidates) == 0 {
		return failReply(http.StatusConflict, "that time is taken")
	}
	slot := candidates[0]
	if start.Before(b.testFloor(avail.Services, set)) {
		return failReply(http.StatusConflict, "too close to the test visit")
	}
	if lapsed, err := recordLapsed(b.ID, avail.Services, set, slot.Start); err != nil {
		return unavailable()
	} else if lapsed {
		return failReply(http.StatusConflict, "the client has no valid record of the first appointment on that day")
	}
	if slot.Start.Equal(b.start()) {
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "moved": false})
	}
	var win *[2]time.Time // the window holding the new start; none when the owner picks a time outside every one
	if b.atCustomer() {
		win = windowAt(avail.Services[0].Windows, slot.Start, set.Loc)
	}
	moved, err := moveBooking(b.ID, slot, b.Moves, set.ContactEmail, win)
	switch {
	case isLostRace(err):
		return failReply(http.StatusConflict, "that time is taken")
	case err != nil:
		return unavailable()
	case !moved:
		return failReply(http.StatusConflict, "the booking changed, reload the desk")
	}
	if err := deskAudit(u.Role, actMove, &b.ID, clientID); err != nil {
		deskLog("move audit", err)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "moved": true, "starts_at": slot.Start.UTC().Format(time.RFC3339)})
}

// serveDeskCancel is POST /admin/bookings/{id}/cancel. It calls book's
// cancelBooking, so what a cancel does to a paid deposit is pay's, with the
// client's own policy: the deposit is given back outside the cancel window and
// kept inside it. The owner's refund route handles the exceptions.
func serveDeskCancel(r sdk.HTTPRequest) sdk.HTTPResponse {
	u := deskUser(r.User)
	if u == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return *bad
	}
	b, clientID, res := deskBooking(id)
	if res != nil {
		return *res
	}
	switch b.Status {
	case "cancelled":
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "cancelled": true})
	case "confirmed":
	default:
		return failReply(http.StatusConflict, "only a booked visit can be cancelled")
	}
	if !b.start().After(now()) {
		return failReply(http.StatusConflict, "the visit has already started")
	}
	cancelled, err := cancelBooking(b.ID, set.ContactEmail, !inWindow(b.start(), set))
	if err != nil {
		return unavailable()
	}
	if !cancelled {
		return failReply(http.StatusConflict, "the booking changed, reload the desk")
	}
	// The cancel is committed: Stripe is asked after, and never decides the answer.
	logRefund(runRefunds(newDeadline(6*time.Second), b.ID))
	if err := deskAudit(u.Role, actCancel, &b.ID, clientID); err != nil {
		deskLog("cancel audit", err)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "cancelled": true})
}
