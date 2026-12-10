package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("POST /admin/sessions/{id}/walkin", serveWalkin) }

// serveWalkin is POST /admin/sessions/{id}/walkin {customer_id, add_anyway}:
// staff put a customer on a class at the door. It is the online booking
// statement (bookSeat) in desk mode, so a walk-in and an online booking race
// for the last place safely. No terms are asked and a class that has started
// can still be joined until it ends. A full class answers 409 with full: true;
// only the owner may add anyway, over the capacity.
func serveWalkin(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var body struct {
		CustomerID int64 `json:"customer_id"`
		AddAnyway  bool  `json:"add_anyway"`
	}
	if !ok || !decodeBody(r, &body) || body.CustomerID < 1 || body.CustomerID > maxID {
		return badRequest()
	}
	if body.AddAnyway && !owner(r) {
		return failReply(http.StatusForbidden, "Only the owner can add over capacity.")
	}
	st, err := loadSettings()
	if err != nil {
		logStep("walkin settings", err)
		return unavailable()
	}
	var classID *string
	if err := dbJSON(sessionClassSQL, &classID, id); err != nil {
		logStep("walkin class", err)
		return unavailable()
	}
	if classID == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	role, user := actor(r)
	res, err := bookSeat(bookArgs{
		Session: id, Customer: body.CustomerID, Category: classCategory(*classID), AllowDesk: true,
		TermsVersion: st.TermsVersion, OpensBefore: opensBefore(st, now()), TZ: st.Loc.String(),
		Desk: true, AddAnyway: body.AddAnyway, ActorRole: role, ActorID: user,
	})
	if err != nil {
		logStep("walkin", err)
		return unavailable()
	}
	switch res.Reason {
	case "booked":
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "booking_id": res.BookingID, "source": res.Source, "first_class": res.FirstClass})
	case "already":
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "already": true})
	case "full":
		return jsonReply(http.StatusConflict, map[string]any{"ok": false, "error": "This class is full.", "full": true})
	case "closed":
		return failReply(http.StatusConflict, "This class has ended or is cancelled, or the customer is unknown.")
	case "busy":
		return unavailable()
	}
	return failReply(http.StatusConflict, "This customer cannot be added.")
}
