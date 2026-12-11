package main

import (
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("POST /admin/sessions/{id}/walkin", serveWalkin) }

// serveWalkin is POST /admin/sessions/{id}/walkin {customer_id, add_anyway,
// product_id}: staff put a customer on a class at the door. product_id is the
// product the client pays at the desk with (see walkinProduct); left out, the
// server picks one. It is the online booking
// statement (bookSeat) in desk mode, so a walk-in and an online booking race
// for the last place safely. No terms are asked and a class that has started
// can still be joined until it ends. A full class answers 409 with full: true;
// only the owner may add anyway, over the capacity.
func serveWalkin(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var body struct {
		CustomerID int64 `json:"customer_id"`
		AddAnyway  bool  `json:"add_anyway"`
		ProductID  int64 `json:"product_id"`
	}
	if !ok || !decodeBody(r, &body) || body.CustomerID < 1 || body.CustomerID > maxID || body.ProductID < 0 || body.ProductID > maxID {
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
	category := classCategory(*classID)
	products, err := loadProducts()
	if err != nil {
		logStep("walkin products", err)
		return unavailable()
	}
	used, err := introBars(products, body.CustomerID, category)
	if err != nil {
		logStep("walkin intro", err)
		return unavailable()
	}
	owed, refusal := walkinProduct(products, body.ProductID, category, used)
	if refusal != "" {
		return failReply(http.StatusConflict, refusal)
	}
	var deskID int64
	if owed != nil {
		deskID = owed.ID
	}
	role, user := actor(r)
	res, err := bookSeat(bookArgs{
		Session: id, Customer: body.CustomerID, Category: category, DeskProduct: deskID, AllowDesk: true,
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

// walkinProduct is the product a walk-in owes at the desk: the named one when
// it is an active drop-in, pack or intro (not used yet) that applies to this
// class and is not for one room; a refusal otherwise. Nothing named, or a named
// intro the customer has used (the customer may be a member or hold credits, so
// the booking may never reach the desk): the pick of deskProduct, else the
// cheapest pack that fits, which may be nil when nothing fits.
func walkinProduct(ps []product, named int64, category string, introUsed bool) (*product, string) {
	for i, p := range ps {
		if named == 0 || p.ID != named || (p.Kind == "intro" && p.Active && introUsed) {
			continue
		}
		kind := p.Kind == "drop-in" || p.Kind == "pack" || p.Kind == "intro"
		if kind && p.Active && !strings.HasPrefix(p.AppliesTo, "room:") && appliesToClass(p, category) {
			return &ps[i], ""
		}
		return nil, "This product cannot be used for this class."
	}
	if named != 0 && !namesUsedIntro(ps, named, introUsed) {
		return nil, "This product cannot be used for this class."
	}
	if p := deskProduct(ps, 0, category, introUsed); p != nil {
		return p, ""
	}
	var low *product
	for i, p := range ps {
		if p.Kind == "pack" && p.Active && !strings.HasPrefix(p.AppliesTo, "room:") && appliesToClass(p, category) && (low == nil || p.PriceCents < low.PriceCents) {
			low = &ps[i]
		}
	}
	return low, ""
}

// namesUsedIntro reports whether named is an active intro the customer has used.
func namesUsedIntro(ps []product, named int64, introUsed bool) bool {
	for _, p := range ps {
		if p.ID == named {
			return p.Kind == "intro" && p.Active && introUsed
		}
	}
	return false
}
