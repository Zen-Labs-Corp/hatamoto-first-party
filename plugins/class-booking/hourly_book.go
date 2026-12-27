package main

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/class-booking/slots"
)

// The /book screens of an hourly room, reached with step=room (the summary of
// a picked start, a Hold form) and with hold=<token> (step=details: terms and
// payment of a hold; step=booked: the booking). The token is signed (signID
// "rhold", distinct from the desk-day "hold") and names the pending purchase.
// Content keys of class_book:
//
// screen "room": room, date, hours, facts, length_line, price_line, total_label,
//   total, hold_line, cancel_line, back_href, room_id, day, time, length, ft,
//   csrf or guest (email and honeypot), notice.
// screen "room_details": room, date, hours, total, cancel_line, held_line, hold,
//   ft, csrf, terms {label, path}, open_url, pay_label, desk, notice.
// screen "room_booked": room, date, hours, ics_url, cancel_line, desk_note,
//   arrival (the verified owner only, a list of lines), arrival_note, waiting.
// A start that cannot be held any more is screen "closed".
//
// Arrival text is read only for a verified session that owns the purchase; it
// is never put into content for anyone else, and never on the public summary.

// roomNotices are the lines a step sent back with (the e query key).
var roomNotices = map[string]string{
	"taken":  "That time is no longer free. Pick another.",
	"closed": "That time is not open for booking. Pick another.",
	"busy":   "Too many people are booking right now. Please try again in a moment.",
	"again":  "Please try again.",
	"email":  "Please check your email address.",
	"terms":  "Please accept the house rules to continue.",
	"limit":  "You already have several room bookings to pay at the desk. Please pay online or contact us.",
	"pay":    "Payment is not available right now. Please try again.",
}

// roomHoldToken reports whether tok is a signed room hold token.
func roomHoldToken(tok string, key []byte) bool {
	_, ok := verifyID(key, "rhold", tok)
	return tok != "" && ok
}

// roomHoldViewSQL reads a room hold and its booking, whatever state they are
// in. $1 purchase, $2 terms version. Null when the purchase is not a room hold.
const roomHoldViewSQL = `WITH p AS (SELECT pu.* FROM cb_purchases pu WHERE pu.id = $1::bigint AND pu.product_id IS NULL),
 bk AS (SELECT b.* FROM cb_bookings b WHERE b.hold_id = $1::bigint AND b.room_id IS NOT NULL ORDER BY b.id LIMIT 1)
SELECT (SELECT jsonb_build_object('customer_id', c.id, 'signed_in', c.signed_in_at IS NOT NULL, 'purchase_status', p.status,
    'amount_cents', p.amount_cents, 'currency', p.currency,
    'checkout_url', CASE WHEN p.checkout_expires_at > now() THEN p.checkout_url END,
    'terms_ok', EXISTS (SELECT 1 FROM cb_terms_acceptances t WHERE t.customer_id = c.id AND t.version = $2::int),
    'booking_id', bk.id, 'booking_status', bk.status, 'source', bk.source, 'starts_at', bk.starts_at, 'ends_at', bk.ends_at,
    'hold_expires_at', bk.hold_expires_at, 'room_id', rm.id, 'room', rm.name, 'arrival', COALESCE(rm.arrival_text, ''),
    'entry_id', h.entry_id, 'cancel_hours', h.cancel_window_hours,
    'allowance_used', bk.allowance_used, 'card_amount', bk.card_amount)
  FROM p JOIN bk ON true JOIN cb_customers c ON c.id = p.customer_id AND c.anonymised_at IS NULL
  JOIN cb_rooms rm ON rm.id = bk.room_id LEFT JOIN cb_room_hours h ON h.room_id = rm.id)`

// roomHoldView is what roomHoldViewSQL answers.
type roomHoldView struct {
	CustomerID     int64      `json:"customer_id"`
	SignedIn       bool       `json:"signed_in"`
	PurchaseStatus string     `json:"purchase_status"`
	AmountCents    int        `json:"amount_cents"`
	Currency       string     `json:"currency"`
	CheckoutURL    string     `json:"checkout_url"`
	TermsOK        bool       `json:"terms_ok"`
	BookingID      int64      `json:"booking_id"`
	BookingStatus  string     `json:"booking_status"`
	Source         string     `json:"source"`
	StartsAt       time.Time  `json:"starts_at"`
	EndsAt         time.Time  `json:"ends_at"`
	HoldExpires    *time.Time `json:"hold_expires_at"`
	RoomID         int64      `json:"room_id"`
	Room           string     `json:"room"`
	Arrival        string     `json:"arrival"`
	EntryID        *string    `json:"entry_id"`
	CancelHours    *int       `json:"cancel_hours"`
	AllowanceUsed  int        `json:"allowance_used"`
	CardAmount     *int       `json:"card_amount"`
}

// alive is whether the hold can still be paid: pending, the booking held and
// its hold not lapsed.
func (v *roomHoldView) alive(at time.Time) bool {
	return v.PurchaseStatus == "pending" && v.BookingStatus == "held" && v.HoldExpires != nil && v.HoldExpires.After(at)
}

func (v *roomHoldView) cancelWindow(s settings) time.Duration {
	if v.CancelHours != nil {
		return time.Duration(*v.CancelHours) * time.Hour
	}
	return time.Duration(s.RoomCancelWindowHours) * time.Hour
}

// roomLines are the date and the hours of a booking in the studio zone.
func roomLines(start, end time.Time, loc *time.Location) (date, hours string) {
	return start.In(loc).Format("Mon 2 Jan"), start.In(loc).Format("15:04") + " to " + end.In(loc).Format("15:04")
}

// roomBackHref is the page of rooms for the day and length of a request.
func roomBackHref(day string, length int) string {
	v := url.Values{"length": {strconv.Itoa(length)}}
	if dateRe.MatchString(day) {
		v.Set("day", day)
	}
	return pathRooms + "?" + v.Encode()
}

// roomBookContent builds /book for step=room or a room hold. It never fails a
// render on bad input: an unknown token is "This hold has ended."
func roomBookContent(q map[string]string, sess *customerSession, s settings, key []byte) (map[string]any, error) {
	if q["hold"] == "" {
		return roomSummaryContent(q, sess, s, key)
	}
	ended := func(href string) map[string]any {
		return map[string]any{"screen": "closed", "class": "Room booking", "when": "", "text": "This hold has ended.", "href": href, "link": "Pick a time again"}
	}
	pid, ok := verifyID(key, "rhold", q["hold"])
	if !ok {
		return ended(pathRooms), nil
	}
	var v *roomHoldView
	if err := dbJSON(roomHoldViewSQL, &v, pid, s.TermsVersion); err != nil {
		return nil, err
	}
	if v == nil {
		return ended(pathRooms), nil
	}
	// Only the owner sees a hold: the signed-in customer it belongs to.
	owner := sess != nil && sess.CustomerID == v.CustomerID
	switch {
	case sess != nil && !owner:
		return ended(pathRooms), nil
	case sess == nil && v.SignedIn:
		href := "/signin"
		if s.siteSignin() {
			href = siteSigninHref("/account")
		}
		return map[string]any{"screen": "closed", "class": "Room booking", "when": "", "text": "Sign in to see this booking.", "href": href, "link": "Sign in"}, nil
	}
	at := now()
	if q["step"] == "booked" {
		return roomBookedContent(v, sess, owner, s, key), nil
	}
	if !v.alive(at) {
		day := v.StartsAt.In(s.Loc).Format(dayLayout)
		return ended(roomBackHref(day, int(v.EndsAt.Sub(v.StartsAt)/time.Minute))), nil
	}
	return roomDetailsContent(q, v, sess, s, key), nil
}

// roomFacts is "6 people · screen, whiteboard" from the linked space entry,
// else the room's capacity; "" when there is nothing to say. A host error
// leaves out the entry's part only.
func roomFacts(h roomHours) string {
	capacity := h.Capacity
	var equipment []string
	if h.EntryID != nil {
		if sp, err := getSpace(*h.EntryID); err != nil {
			logStep("room space", err)
		} else if sp != nil {
			if sp.Attributes.Capacity > 0 {
				capacity = sp.Attributes.Capacity
			}
			for _, e := range sp.Attributes.Equipment {
				if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
					equipment = append(equipment, e)
				}
			}
		}
	}
	var parts []string
	if capacity == 1 {
		parts = append(parts, "1 person")
	} else if capacity > 1 {
		parts = append(parts, strconv.Itoa(capacity)+" people")
	}
	if len(equipment) > 0 {
		parts = append(parts, strings.Join(equipment, ", "))
	}
	return strings.Join(parts, " · ")
}

// roomSummaryContent is step=room: the summary of one start with the price the
// server works out, and the form that holds it. A start that is not free any
// more is a closed screen that links back to the day.
func roomSummaryContent(q map[string]string, sess *customerSession, s settings, key []byte) (map[string]any, error) {
	none := func(text, href, link string) map[string]any {
		return map[string]any{"screen": "closed", "class": "Room booking", "when": "", "text": text, "href": href, "link": link}
	}
	if q["room"] == "" || q["day"] == "" || q["time"] == "" {
		return none("Pick a room and a time first.", pathRooms, "See the rooms"), nil
	}
	id, found, err := roomByKey(q["room"])
	if err != nil {
		return nil, err
	}
	if !found {
		return none("That room cannot be booked by the hour.", pathRooms, "See the rooms"), nil
	}
	req, ok := parseRoomRequest(url.Values{"room_id": {strconv.FormatInt(id, 10)}, "day": {q["day"]}, "time": {q["time"]}, "length": {q["length"]}})
	back := roomBackHref(q["day"], roomsLength(q))
	start, startOK := req.start(s.Loc)
	if !ok || !startOK {
		return none(roomNotices["closed"], back, "Pick another time"), nil
	}
	dayFrom := dayStart(start, s.Loc)
	rooms, err := loadRoomDay(dayFrom, time.Date(dayFrom.Year(), dayFrom.Month(), dayFrom.Day()+1, 0, 0, 0, 0, s.Loc), id)
	if err != nil {
		return nil, err
	}
	if len(rooms) == 0 {
		return none("That room cannot be booked by the hour.", pathRooms, "See the rooms"), nil
	}
	h := rooms[0]
	length := time.Duration(req.Length) * time.Minute
	if err := slots.Check(start, s.Loc, h.rules(s), h.busy(), length, now()); err != nil {
		return none(roomNotices[roomHoldReason(err)], back, "Pick another time"), nil
	}
	price := slots.Price(length, h.HourPrice, h.HalfDayPrice, h.DayPrice)
	date, hours := roomLines(start, start.Add(length), s.Loc)
	c := map[string]any{
		"screen": "room", "room": h.Name, "date": date, "hours": hours, "facts": roomFacts(h),
		"length_line": lengthLabel(req.Length), "total_label": "To pay incl. VAT", "total": money(int(price), s.Currency),
		"hold_line":   "The room is held for you for " + strconv.Itoa(s.HoldMinutes) + " minutes while you pay.",
		"cancel_line": roomCancelLine(h.cancelWindow(s)), "back_href": back,
		"room_id": strconv.FormatInt(id, 10), "day": req.Day, "time": req.Time, "length": strconv.Itoa(req.Length), "ft": formToken(key),
	}
	if price == h.HourPrice*int64(req.Length)/60 && h.HourPrice*int64(req.Length)%60 == 0 {
		c["price_line"] = lengthLabel(req.Length) + " at " + money(int(h.HourPrice), s.Currency) + " an hour"
	}
	if sess != nil {
		c["csrf"] = sess.CSRF
	} else if !s.siteSignin() {
		c["guest"] = true
	}
	if aq := quoteFor("hour", sess, req.Length, int(price), s); aq.applies(int(price)) {
		withAllowance(c, quoteLines(aq, "hour", req.Length, s))
		if aq.Card == 0 {
			c["continue_label"] = "Book room"
		}
	}
	if m := roomNotices[q["e"]]; m != "" {
		c["notice"] = m
	}
	return c, nil
}

// roomDetailsContent is step=details of a live room hold.
func roomDetailsContent(q map[string]string, v *roomHoldView, sess *customerSession, s settings, key []byte) map[string]any {
	date, hours := roomLines(v.StartsAt, v.EndsAt, s.Loc)
	total := money(v.AmountCents, v.Currency)
	held := v.HoldExpires.Add(-5 * time.Minute) // the last five minutes are for a payment on its way
	c := map[string]any{
		"screen": "room_details", "room": v.Room, "date": date, "hours": hours, "total": total,
		"cancel_line": roomCancelLine(v.cancelWindow(s)),
		"held_line":   "Held until " + held.In(s.Loc).Format("15:04") + ".",
		"hold":        q["hold"], "ft": formToken(key), "pay_label": "Pay " + total,
	}
	if v.AllowanceUsed > 0 && v.CardAmount != nil {
		withAllowance(c, storedLines("hour", v.AllowanceUsed, *v.CardAmount, s))
		if *v.CardAmount == 0 {
			c["pay_label"] = "Book room"
		}
	}
	if sess != nil {
		c["csrf"] = sess.CSRF
		if s.PayAtDesk {
			c["desk"] = "Pay at the desk"
		}
	}
	if !v.TermsOK {
		c["terms"] = map[string]any{"label": "I accept the house rules (version " + strconv.Itoa(s.TermsVersion) + ")", "path": s.TermsPath}
	}
	if v.CheckoutURL != "" {
		c["open_url"] = v.CheckoutURL
	}
	if m := roomNotices[q["e"]]; m != "" {
		c["notice"] = m
	}
	return c
}

// roomBookedContent is step=booked. A paid hold says "You're booked" with its
// time and a calendar link; arrival text only for the verified owner. A hold
// not yet paid says so (the payment can be seconds behind the return).
func roomBookedContent(v *roomHoldView, sess *customerSession, owner bool, s settings, key []byte) map[string]any {
	if v.BookingStatus != "booked" && v.BookingStatus != "attended" {
		if v.PurchaseStatus == "pending" && v.BookingStatus == "held" {
			return map[string]any{"screen": "room_booked", "waiting": "We are waiting for the payment."}
		}
		return map[string]any{"screen": "closed", "class": "Room booking", "when": "", "text": "This hold has ended.", "href": pathRooms, "link": "Pick a time again"}
	}
	date, hours := roomLines(v.StartsAt, v.EndsAt, s.Loc)
	c := map[string]any{
		"screen": "room_booked", "room": v.Room, "date": date, "hours": hours,
		"ics_url": "/p/class-booking/ics/" + signID(key, "ics", v.BookingID), "cancel_line": roomCancelLine(v.cancelWindow(s)),
	}
	if v.Source == "desk" {
		c["desk_note"] = "You pay at the desk."
	}
	if owner && sess != nil {
		if lines := arrivalLines(arrivalText(v.Arrival, s)); len(lines) > 0 {
			c["arrival"] = lines
		}
	} else {
		c["arrival_note"] = "Your booking details are in your email."
	}
	return c
}
