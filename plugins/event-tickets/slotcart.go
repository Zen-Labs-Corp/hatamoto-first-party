package main

import (
	"net/http"
	"slices"

	"hatamoto.dev/sdk"
)

// The cart side of booking a time: the same quote, checkout and RSVP routes as
// a plain event, with the places counted on the slots row instead of the
// ticket types. Nothing here trusts a count or a price from the buyer.

// slotSale is one time as a cart needs it (open rule inputs, places, party limits).
type slotSale struct {
	Open     bool    `json:"open"` // status open, before the notice cutoff, inside the window
	Left     int     `json:"left"` // capacity - taken
	Capacity int     `json:"capacity"`
	Taken    int     `json:"taken"`
	Held     int     `json:"held"` // places in unpaid holds that have not lapsed
	MinParty int     `json:"min_party"`
	MaxParty int     `json:"max_party"` // coalesce(max_party, 10)
	Types    []int64 `json:"types"`     // slot_types ids, empty = all
}

// readSlotSale reads slot slotID of the entry; nil when it is not the entry's.
func readSlotSale(entryID string, slotID int64, windowDays int) (*slotSale, error) {
	var out *slotSale
	err := dbJSON(`SELECT coalesce((SELECT jsonb_build_object(
    'open', s.status = 'open' AND s.starts_at - make_interval(hours => coalesce(sc.notice_hours, 0)) > now()
        AND s.starts_at <= now() + make_interval(days => $3::int),
    'left', greatest(s.capacity - s.taken, 0), 'capacity', s.capacity, 'taken', s.taken,
    'held', (SELECT coalesce(sum(a.places), 0)::int FROM attendees a JOIN orders o ON o.id = a.order_id
        WHERE a.slot_id = s.id AND a.status = 'pending' AND o.status = 'pending' AND o.expires_at > now()),
    'min_party', coalesce(sc.min_party, 1), 'max_party', coalesce(sc.max_party, 10),
    'types', (SELECT coalesce(jsonb_agg(st.type_id ORDER BY st.type_id), '[]'::jsonb) FROM slot_types st WHERE st.slot_id = s.id))
    FROM slots s LEFT JOIN schedules sc ON sc.id = coalesce(s.schedule_id, (SELECT min(x.id) FROM schedules x WHERE x.entity_id = s.entity_id))
    WHERE s.id = $2 AND s.entity_id = $1), 'null'::jsonb)`, &out, entryID, slotID, windowDays)
	return out, err
}

// slotCart is cartEnv for a time.
type slotCart struct {
	S      settings
	E      slotEntry
	Sale   slotSale
	Types  []ticketType
	Counts eventCounts
}

// loadSlotCart reads the entry, the time and the ticket types that time sells,
// and (for an address) the spam counts. A non-nil answer is the reply to send.
func loadSlotCart(entryID string, slotID int64, email string) (slotCart, *sdk.HTTPResponse) {
	var c slotCart
	c.S = loadSettings()
	e, found, err := readSlotEntry(entryID)
	if err != nil {
		return c, replyPtr(failReply(http.StatusServiceUnavailable, laterError))
	}
	if !found {
		return c, replyPtr(jsonReply(http.StatusNotFound, map[string]any{"ok": false, "closed": true, "error": "closed"}))
	}
	c.E = e
	sale, err := readSlotSale(entryID, slotID, c.S.slotWindow())
	if err != nil {
		return c, replyPtr(failReply(http.StatusServiceUnavailable, laterError))
	}
	if sale == nil || !sale.Open {
		return c, replyPtr(slotRefusal("slot_closed"))
	}
	c.Sale = *sale
	all, err := listTypes(entryID)
	if err != nil {
		return c, replyPtr(failReply(http.StatusServiceUnavailable, laterError))
	}
	for _, t := range all {
		if t.sellable(now()) && !t.Seated && (len(sale.Types) == 0 || slices.Contains(sale.Types, t.ID)) {
			c.Types = append(c.Types, t)
		}
	}
	if email == "" {
		return c, nil
	}
	if c.Counts, err = countEvent(entryID, email); err != nil {
		return c, replyPtr(failReply(http.StatusServiceUnavailable, laterError))
	}
	if c.Counts.Hour >= maxOrdersPerHour {
		return c, replyPtr(tooBusy())
	}
	return c, nil
}

// slotPlaces counts the places of a cart: quantity times seats_each of every
// line. A whole_slot line must be the only one, with quantity 1, and takes the
// whole capacity. ok is false for a line of an unknown type or a bad whole_slot cart.
func slotPlaces(types []ticketType, items []rsvpItem, capacity int) (places, tickets int, ok bool) {
	for _, it := range items {
		i := slices.IndexFunc(types, func(t ticketType) bool { return t.ID == it.Type })
		if i < 0 {
			return 0, 0, false
		}
		if types[i].WholeSlot {
			if len(items) != 1 || it.Qty != 1 {
				return 0, 0, false
			}
			return capacity, 1, true
		}
		places += it.Qty * max(types[i].SeatsEach, 1)
		tickets += it.Qty
	}
	return places, tickets, places > 0
}

// slotCheck answers the refusals that come before a hold: a party outside the
// time's limits, or more places than are left. A whole-time booking (one
// ticket taking all the capacity) is judged by places alone, as holdSlot does.
func slotCheck(sale slotSale, places, tickets int) *sdk.HTTPResponse {
	whole := tickets == 1 && places == sale.Capacity
	if !whole && (tickets < sale.MinParty || tickets > sale.MaxParty) {
		return replyPtr(slotRefusal("party"))
	}
	if places > sale.Left || (!whole && sale.Held >= holdShare(sale.Capacity)) { // as holdSlot: others' holds reached the share
		return replyPtr(slotRefusal("slot_full"))
	}
	return nil
}

// holdShare is the most places (or seats of a type) other people's unpaid holds
// may take before a new hold is refused: half the capacity, at least 1. The SQL
// in holdCart and holdSlot says the same with greatest(1, capacity / 2).
func holdShare(capacity int) int { return max(1, capacity/2) }

// scheduledEntry reports whether the entry has times to book (a schedule or a slot).
func scheduledEntry(id string) (bool, error) {
	var scheduled bool
	err := dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM schedules WHERE entity_id = $1) OR EXISTS (SELECT 1 FROM slots WHERE entity_id = $1))`, &scheduled, id)
	return scheduled, err
}

func slotRequired() sdk.HTTPResponse {
	return jsonReply(http.StatusConflict, map[string]any{"ok": false, "error": "slot_required"})
}

// slotRefusal is the 409 for slot_full, slot_closed and party.
func slotRefusal(code string) sdk.HTTPResponse {
	return jsonReply(http.StatusConflict, map[string]any{"ok": false, "error": code})
}

// serveSlotQuote answers what a cart for one time costs, with the places it
// takes and the places left. Prices come from the ticket types only.
func serveSlotQuote(b quoteBody) sdk.HTTPResponse {
	items, ok := cleanItemsMax(b.Items, maxSlotTickets)
	if !idOK(b.Event) || !ok {
		return failReply(http.StatusUnprocessableEntity, fieldsError)
	}
	c, bad := loadSlotCart(b.Event, b.Slot, "")
	if bad != nil {
		return *bad
	}
	lines, ok := cartLines(c.Types, items)
	if !ok {
		return failReply(http.StatusUnprocessableEntity, fieldsError)
	}
	places, tickets, ok := slotPlaces(c.Types, items, c.Sale.Capacity)
	if !ok {
		return failReply(http.StatusUnprocessableEntity, fieldsError)
	}
	if bad := slotCheck(c.Sale, places, tickets); bad != nil {
		return *bad
	}
	cp, err := lookupCoupon(b.Coupon, b.Event)
	if err != nil {
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	rules, err := listBundles(b.Event)
	if err != nil {
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	q, err := priceCart(lines, cp, rules, c.S.feeRule(), c.S.Currency)
	if err != nil {
		return failReply(http.StatusUnprocessableEntity, fieldsError)
	}
	display := map[string]string{
		"subtotal": formatMoney(q.Subtotal, q.Currency), "discount": formatMoney(q.Discount, q.Currency),
		"fee": formatMoney(q.Fee, q.Currency), "total": formatMoney(q.Total, q.Currency),
	}
	return rsvpOK(map[string]any{"quote": q, "coupon_ok": cp != nil, "display": display,
		"places": places, "places_left": c.Sale.Left})
}

// releaseLapsedHolds gives back the places of lapsed holds of the entry, so
// the cart that needs them is judged after they are free.
func releaseLapsedHolds(entryID string) {
	if sessions, err := expireHolds(entryID, holdSweepBatch); err == nil && len(sessions) > 0 {
		onHoldsExpired(sessions)
	}
}

// serveSlotCheckout holds the places of a paid cart for one time and sends the
// buyer to the payment provider: serveCheckout without seats. When anything
// after the hold fails, the hold is released again.
func serveSlotCheckout(b checkoutBody, g guardedPost) sdk.HTTPResponse {
	items, ok := cleanItemsMax(b.Items, maxSlotTickets)
	if !idOK(b.Event) || !ok || (b.Provider != "stripe" && b.Provider != "paypal") || b.Hold != "" {
		return failReply(http.StatusUnprocessableEntity, fieldsError)
	}
	releaseLapsedHolds(b.Event)
	c, bad := loadSlotCart(b.Event, b.Slot, g.Email)
	if bad != nil {
		return *bad
	}
	s := c.S
	origin := originOf(c.E.URL, s.SiteURL)
	ready := (b.Provider == "stripe" && s.stripeReady()) || (b.Provider == "paypal" && s.paypalReady())
	if !ready || origin == "" || !paymentsCurrencyOK(s.Currency) {
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	lines, ok := cartLines(c.Types, items)
	if !ok || !hasPriced(lines) { // an all-free cart is an RSVP
		return failReply(http.StatusUnprocessableEntity, fieldsError)
	}
	places, tickets, ok := slotPlaces(c.Types, items, c.Sale.Capacity)
	if !ok {
		return failReply(http.StatusUnprocessableEntity, fieldsError)
	}
	if bad := slotCheck(c.Sale, places, tickets); bad != nil {
		return *bad
	}
	if c.Counts.PendingByEmail >= maxPendingHolds {
		return tooManyHolds()
	}
	answers, bad := buyerAnswers(b.Event, b.Answers)
	if bad != nil {
		return *bad
	}

	var cp *coupon
	if b.Coupon != "" {
		var err error
		if cp, err = lookupCoupon(b.Coupon, b.Event); err != nil {
			return failReply(http.StatusServiceUnavailable, laterError)
		}
		if cp == nil {
			return jsonReply(http.StatusConflict, map[string]any{"ok": false, "error": "coupon"})
		}
	}
	rules, err := listBundles(b.Event)
	if err != nil {
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	q, err := priceCart(lines, cp, rules, s.feeRule(), s.Currency)
	if err != nil {
		return failReply(http.StatusUnprocessableEntity, fieldsError)
	}

	var codes []holdCode
	var paths []string
	for _, l := range q.Lines {
		for range l.Qty {
			code, err := newCode()
			if err != nil {
				return failReply(http.StatusServiceUnavailable, laterError)
			}
			codes = append(codes, holdCode{Type: l.Type, Code: code})
			paths = append(paths, ticketPath(signCode(g.Key, kindTicket, code)))
		}
	}
	payCode, err := newCode()
	if err != nil {
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	provider := b.Provider
	if q.Total == 0 {
		provider = "none"
	}
	limits, coarse := holdLimits(g, s, b.Slot)
	res, capped, err := holdSlotForClient(limits, holdIn{
		EventID: b.Event, Buyer: orderIn{Name: g.Name, Email: g.Email, Answers: answers},
		Q: q, Codes: codes, Provider: provider, PayCode: payCode, SlotID: b.Slot, WindowDays: s.slotWindow(), HoldMinutes: s.holdMinutes(),
	}, places)
	if err != nil {
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	if capped {
		if coarse {
			return tooBusy()
		}
		return tooManyClientHolds()
	}
	if res.OrderID == nil {
		return heldNothing(res)
	}
	orderID := *res.OrderID

	if q.Total == 0 { // a coupon covered everything: no payment to wait for
		done, err := completeFree(orderID)
		if err != nil {
			_, _ = releaseHold(orderID, "cancelled")
			return failReply(http.StatusServiceUnavailable, laterError)
		}
		if done {
			sendNow(kindConfirm, orderID)
		}
		return rsvpOK(map[string]any{"tickets": paths})
	}

	redirect, err := openPayment(s, g.Key, b.Provider, orderID, payCode, origin, event{ID: c.E.ID, Name: c.E.Name, URL: c.E.URL}, orderIn{Name: g.Name, Email: g.Email}, q)
	if err != nil {
		_, _ = releaseHold(orderID, "cancelled")
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	return rsvpOK(map[string]any{"redirect": redirect})
}

// countSlotBookings counts the orders of an address on one time that still hold places.
func countSlotBookings(slotID int64, email string) (int, error) {
	var n int
	err := dbJSON(`SELECT to_jsonb(count(*)) FROM orders o WHERE o.slot_id = $1 AND lower(o.email) = lower($2)
    AND EXISTS (SELECT 1 FROM attendees a WHERE a.order_id = o.id AND a.status = 'active')`, &n, slotID, email)
	return n, err
}

// serveSlotRSVP books free tickets for one time: the places are held on the
// slot with provider "none" and completed at once. Priced lines go through
// /checkout, and there is no waitlist for a time.
func serveSlotRSVP(b rsvpBody, g guardedPost) sdk.HTTPResponse {
	items, ok := cleanItemsMax(b.Items, maxSlotTickets)
	if !idOK(b.Event) || !ok {
		return failReply(http.StatusUnprocessableEntity, fieldsError)
	}
	releaseLapsedHolds(b.Event)
	c, bad := loadSlotCart(b.Event, b.Slot, g.Email)
	if bad != nil {
		return *bad
	}
	// The cap is per time: a guest may come back to a recurring entry.
	booked, err := countSlotBookings(b.Slot, g.Email)
	if err != nil {
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	if booked >= maxOrdersPerEmail {
		return failReply(http.StatusTooManyRequests, tooManyError)
	}
	lines, ok := cartLines(c.Types, items)
	if !ok || hasPriced(lines) { // a priced ticket is only sold through /checkout
		return failReply(http.StatusUnprocessableEntity, fieldsError)
	}
	places, tickets, ok := slotPlaces(c.Types, items, c.Sale.Capacity)
	if !ok {
		return failReply(http.StatusUnprocessableEntity, fieldsError)
	}
	if bad := slotCheck(c.Sale, places, tickets); bad != nil {
		return *bad
	}
	answers, bad := buyerAnswers(b.Event, b.Answers)
	if bad != nil {
		return *bad
	}
	var codes []holdCode
	var paths []string
	for _, l := range lines {
		for range l.Qty {
			code, err := newCode()
			if err != nil {
				return failReply(http.StatusServiceUnavailable, laterError)
			}
			codes = append(codes, holdCode{Type: l.Type, Code: code})
			paths = append(paths, ticketPath(signCode(g.Key, kindTicket, code)))
		}
	}
	q, err := priceCart(lines, nil, nil, c.S.feeRule(), c.S.Currency)
	if err != nil {
		return failReply(http.StatusUnprocessableEntity, fieldsError)
	}
	res, err := holdSlot(holdIn{
		EventID: b.Event, Buyer: orderIn{Name: g.Name, Email: g.Email, Answers: answers},
		Q: q, Codes: codes, Provider: "none", SlotID: b.Slot, WindowDays: c.S.slotWindow(), HoldMinutes: c.S.holdMinutes(),
	})
	if err != nil {
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	if res.OrderID == nil {
		return heldNothing(res)
	}
	done, err := completeFree(*res.OrderID)
	if err != nil {
		_, _ = releaseHold(*res.OrderID, "cancelled")
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	if done {
		sendNow(kindConfirm, *res.OrderID)
	}
	return rsvpOK(map[string]any{"tickets": paths})
}
