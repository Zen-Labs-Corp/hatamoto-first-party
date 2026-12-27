package main

import (
	"net/http"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/class-booking/slots"
	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("POST /admin/rooms/{id}/book", serveRoomPhoneBook)
	adminRoute("POST /admin/room-bookings/{id}/move", serveRoomBookingMove)
	adminRoute("POST /admin/room-bookings/{id}/cancel", serveRoomBookingCancel)
	adminRoute("POST /admin/room-bookings/{id}/paid", serveRoomBookingPaid)
}

const (
	msgRoomTaken  = "A booking is in that time."
	msgRoomClosed = "The room is not open then, or the length does not fit."
)

// roomSlotIn is the slot of a staff request: Day is YYYY-MM-DD and Time HH:MM
// in the site's time zone.
type roomSlotIn struct {
	Day    string `json:"day"`
	Time   string `json:"time"`
	Length int    `json:"length"`
}

// start is the instant of the slot; ok is false for a bad date or time, or a
// wall time that does not exist.
func (in roomSlotIn) start(loc *time.Location) (time.Time, bool) {
	if !dateRe.MatchString(in.Day) {
		return time.Time{}, false
	}
	if _, err := time.Parse(dayLayout, in.Day); err != nil {
		return time.Time{}, false
	}
	if _, _, ok := slots.ParseHM(in.Time); !ok {
		return time.Time{}, false
	}
	return roomRequest{Day: in.Day, Time: in.Time}.start(loc)
}

// serveRoomPhoneBook is POST /admin/rooms/{id}/book {customer_id, day, time,
// length, pay}: staff book a room for a customer. The customer exists (a
// walk-in is created first with POST /admin/customers). Staff may book inside
// the lead time, not in the past or outside the open hours. pay=desk books at
// once, to be paid at the desk (source desk); pay=link holds the slot and
// answers a Stripe Checkout link for the staff to send (checkout_url).
func serveRoomPhoneBook(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var in struct {
		roomSlotIn
		CustomerID int64  `json:"customer_id"`
		Pay        string `json:"pay"`
	}
	if !ok || !decodeBody(r, &in) || in.CustomerID < 1 || in.CustomerID > maxID || in.Length < 1 || in.Length > 1440 || (in.Pay != "desk" && in.Pay != "link") {
		return badRequest()
	}
	s, err := loadSettings()
	if err != nil {
		logStep("room book settings", err)
		return unavailable()
	}
	start, ok := in.start(s.Loc)
	if !ok {
		return badRequest()
	}
	mode := holdDesk
	if in.Pay == "link" {
		mode = holdLink
	}
	var cfg stripeConfig
	if mode == holdLink {
		if cfg, err = loadStripeConfig(); err != nil {
			logStep("room book stripe", err)
			return unavailable()
		}
		if !cfg.ready() || siteOrigin() == "" {
			return failReply(http.StatusConflict, "Payment by link needs Stripe to be set up.")
		}
	}
	hold, err := holdRoom(in.CustomerID, id, start, time.Duration(in.Length)*time.Minute, mode, s)
	if err != nil {
		logStep("room book", err)
		return unavailable()
	}
	switch hold.Reason {
	case "ok":
	case "taken":
		return failReply(http.StatusConflict, msgRoomTaken)
	case "closed":
		return failReply(http.StatusConflict, msgRoomClosed)
	default:
		return unavailable()
	}
	if mode == holdDesk {
		if err := dbExec(`INSERT INTO cb_mail_queue (kind, ref_id) VALUES ('booked', $1::bigint) ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING`, hold.BookingID); err != nil {
			logStep("room book mail", err)
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "booking_id": hold.BookingID})
	}
	return roomPayLink(cfg, hold, s)
}

// roomPayLink opens the Checkout of a link hold and answers its URL. A failure
// releases the hold at once.
func roomPayLink(cfg stripeConfig, hold roomHold, s settings) sdk.HTTPResponse {
	release := func() sdk.HTTPResponse {
		if err := releasePurchase(hold.PurchaseID); err != nil {
			logStep("room link release", err)
		}
		return unavailable()
	}
	var held *roomHeld
	if err := dbJSON(roomHoldLoadSQL, &held, hold.PurchaseID, s.TermsVersion); err != nil || held == nil {
		logStep("room link load", err)
		return release()
	}
	key, err := signingKey()
	if err != nil {
		logStep("room link key", err)
		return release()
	}
	ensureStripeMode(cfg)
	tok := signID(key, "rhold", hold.PurchaseID)
	link, err := roomStripeSession(cfg, hold.PurchaseID, held, tok, siteOrigin(), s, newDeadline(checkoutBudget))
	if err != nil {
		logStep("room link stripe", err)
		return release()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "booking_id": hold.BookingID, "checkout_url": link})
}

// roomBookingLoadSQL reads one live room booking $1 for a move.
const roomBookingLoadSQL = `SELECT (SELECT jsonb_build_object('room_id', b.room_id, 'starts_at', b.starts_at, 'ends_at', b.ends_at,
    'card', b.source = 'card', 'purchase', b.purchase_id IS NOT NULL)
  FROM cb_bookings b WHERE b.id = $1::bigint AND b.room_id IS NOT NULL AND b.status = 'booked' AND b.ends_at > now())`

// roomMoveSQL moves a booked room booking in ONE statement. $1 booking, $2
// target room, $3 and $4 the new span, $5 the new price (null keeps it), $6
// the target room's hold_seq as Go read it, $7 actor role, $8 actor id. The
// overlap check leaves the booking itself out and counts the room buffer; the
// hold_seq guard works as in hourlyHoldSQL ("retry" on a lost race).
const roomMoveSQL = `WITH h AS (SELECT h.* FROM cb_room_hours h JOIN cb_rooms r ON r.id = h.room_id WHERE h.room_id = $2::bigint AND h.enabled AND r.active),
 bk AS (SELECT id FROM cb_bookings WHERE id = $1::bigint AND room_id IS NOT NULL AND status = 'booked' AND ends_at > now() FOR UPDATE),
 why AS (SELECT CASE
    WHEN NOT EXISTS (SELECT 1 FROM bk) THEN 'gone'
    WHEN NOT EXISTS (SELECT 1 FROM h) THEN 'closed'
    WHEN EXISTS (SELECT 1 FROM cb_bookings b, h WHERE b.room_id = $2::bigint AND b.id <> $1::bigint
          AND (b.status IN ('booked', 'attended', 'no_show') OR (b.status = 'held' AND b.hold_expires_at > now()))
          AND $3::timestamptz < b.ends_at + make_interval(mins => h.buffer_minutes)
          AND $4::timestamptz + make_interval(mins => h.buffer_minutes) > b.starts_at)
      OR EXISTS (SELECT 1 FROM cb_room_blocks k WHERE k.room_id = $2::bigint AND $3::timestamptz < k.ends_at AND $4::timestamptz > k.starts_at)
      OR EXISTS (SELECT 1 FROM cb_sessions se WHERE se.room_id = $2::bigint AND se.status = 'scheduled' AND $3::timestamptz < se.ends_at AND $4::timestamptz > se.starts_at)
      THEN 'taken'
    ELSE 'ok' END AS reason),
 lk AS (UPDATE cb_room_hours SET hold_seq = hold_seq + 1 WHERE room_id = $2::bigint AND hold_seq = $6::bigint AND (SELECT reason FROM why) = 'ok' RETURNING room_id),
 u AS (UPDATE cb_bookings SET room_id = $2::bigint, starts_at = $3::timestamptz, ends_at = $4::timestamptz,
         price_cents = COALESCE($5::integer, price_cents), updated_at = now()
       WHERE id = $1::bigint AND status = 'booked' AND EXISTS (SELECT 1 FROM lk) AND EXISTS (SELECT 1 FROM bk) RETURNING id),
 au AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id, detail)
   SELECT $7::text, $8::text, 'room_move', 'booking', u.id, 'room ' || $2::text FROM u RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM u) THEN 'ok' WHEN (SELECT reason FROM why) = 'ok' THEN 'retry' ELSE (SELECT reason FROM why) END)`

// serveRoomBookingMove is POST /admin/room-bookings/{id}/move {room_id, day,
// time, length, reprice}: a booked room booking goes to another time or room.
// room_id and length left out (0) keep the current ones. The price stays
// unless the owner sends reprice (the price of the new slot from the room's
// rules); a paid booking keeps its price and its length.
func serveRoomBookingMove(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var in struct {
		roomSlotIn
		RoomID  int64 `json:"room_id"`
		Reprice bool  `json:"reprice"`
	}
	if !ok || !decodeBody(r, &in) || in.RoomID < 0 || in.RoomID > maxID || in.Length < 0 || in.Length > 1440 {
		return badRequest()
	}
	if in.Reprice && !owner(r) {
		return failReply(http.StatusForbidden, "Only the owner can change prices.")
	}
	s, err := loadSettings()
	if err != nil {
		logStep("room move settings", err)
		return unavailable()
	}
	start, ok := in.start(s.Loc)
	if !ok {
		return badRequest()
	}
	var cur *struct {
		RoomID   int64     `json:"room_id"`
		StartsAt time.Time `json:"starts_at"`
		EndsAt   time.Time `json:"ends_at"`
		Card     bool      `json:"card"`
		Purchase bool      `json:"purchase"`
	}
	if err := dbJSON(roomBookingLoadSQL, &cur, id); err != nil {
		logStep("room move load", err)
		return unavailable()
	}
	if cur == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	length := cur.EndsAt.Sub(cur.StartsAt)
	if in.Length > 0 {
		length = time.Duration(in.Length) * time.Minute
	}
	if cur.Card && length != cur.EndsAt.Sub(cur.StartsAt) {
		return failReply(http.StatusConflict, "Cancel and book again to change a paid length.")
	}
	if in.Reprice && cur.Purchase {
		return failReply(http.StatusConflict, "Cancel and book again to change a paid price.")
	}
	room := cur.RoomID
	if in.RoomID > 0 {
		room = in.RoomID
	}
	for range bookTries {
		h, err := loadRoomHours(room)
		if err != nil {
			logStep("room move hours", err)
			return unavailable()
		}
		if h == nil {
			return failReply(http.StatusConflict, msgRoomClosed)
		}
		rules := h.rules(s)
		rules.Lead = 0
		if err := slots.Check(start, s.Loc, rules, nil, length, now()); err != nil {
			return failReply(http.StatusConflict, msgRoomClosed)
		}
		var price *int64
		if in.Reprice {
			p := slots.Price(length, h.HourPrice, h.HalfDayPrice, h.DayPrice)
			price = &p
		}
		role, user := actor(r)
		var res struct {
			Reason string `json:"reason"`
		}
		if err := dbJSON(roomMoveSQL, &res, id, room, instant(start), instant(start.Add(length)), price, h.HoldSeq, role, user); err != nil {
			return writeError(err)
		}
		switch res.Reason {
		case "ok":
			return jsonReply(http.StatusOK, map[string]any{"ok": true})
		case "taken":
			return failReply(http.StatusConflict, msgRoomTaken)
		case "gone":
			return failReply(http.StatusNotFound, "not found")
		case "closed":
			return failReply(http.StatusConflict, msgRoomClosed)
		}
	}
	return unavailable()
}

// roomStaffCancelSQL cancels a booked room booking for staff in ONE statement.
// $1 booking, $2 the setting's cancel window in hours, $3 refund asked, $4 the
// caller is the owner, $5 actor role, $6 actor id. In time, a card payment is
// due back in full; late, nothing is refunded unless the owner asks for it
// (refund), and a late cancel without a refund is a late cancel. A late refund
// asked by an editor changes nothing ("forbidden"). cancelled lists the booking
// when it was cancelled in time (its plan units go back).
const roomStaffCancelSQL = `WITH b AS (SELECT bk.id, (bk.starts_at - make_interval(hours => COALESCE(h.cancel_window_hours, $2::int)) <= now()) AS late,
     (pu.method = 'stripe' AND pu.status = 'paid' AND COALESCE(pu.charged_cents, pu.amount_cents) > 0) AS card, COALESCE(pu.charged_cents, pu.amount_cents) AS amount_cents
   FROM cb_bookings bk LEFT JOIN cb_room_hours h ON h.room_id = bk.room_id LEFT JOIN cb_purchases pu ON pu.id = bk.purchase_id
   WHERE bk.id = $1::bigint AND bk.room_id IS NOT NULL AND bk.status = 'booked' AND bk.ends_at > now() FOR UPDATE OF bk),
 ok AS (SELECT b.*, (NOT b.late OR $3::boolean) AS refunds FROM b WHERE NOT (b.late AND $3::boolean AND NOT $4::boolean)),
 u AS (UPDATE cb_bookings x SET status = CASE WHEN ok.late AND NOT $3::boolean THEN 'late_cancelled' ELSE 'cancelled' END, cancelled_at = now(), updated_at = now(),
     refund_state = CASE WHEN ok.refunds AND ok.card THEN 'due' END, refund_cents = CASE WHEN ok.refunds AND ok.card THEN ok.amount_cents END
   FROM ok WHERE x.id = ok.id AND x.status = 'booked' RETURNING x.id, x.status, x.refund_state),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT CASE WHEN u.status = 'late_cancelled' THEN 'late_cancel' ELSE 'cancelled' END, u.id FROM u
   ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id),
 au AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id, detail)
   SELECT $5::text, $6::text, 'room_cancel', 'booking', u.id, u.status FROM u RETURNING id)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM cb_bookings WHERE id = $1::bigint AND room_id IS NOT NULL), 'forbidden', EXISTS (SELECT 1 FROM b) AND NOT EXISTS (SELECT 1 FROM ok),
  'done', EXISTS (SELECT 1 FROM u), 'refund_booking', (SELECT id FROM u WHERE refund_state = 'due'),
  'cancelled', COALESCE((SELECT jsonb_agg(id) FROM u WHERE status = 'cancelled'), '[]'::jsonb))`

// serveRoomBookingCancel is POST /admin/room-bookings/{id}/cancel {refund}: the
// booking is cancelled by the room's cancel policy; a card payment cancelled in
// time is refunded. Only the owner may refund a late cancel.
func serveRoomBookingCancel(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var in struct {
		Refund bool `json:"refund"`
	}
	if !ok || !decodeBody(r, &in) {
		return badRequest()
	}
	s, err := loadSettings()
	if err != nil {
		logStep("room cancel settings", err)
		return unavailable()
	}
	role, user := actor(r)
	var out struct {
		Found         bool    `json:"found"`
		Forbidden     bool    `json:"forbidden"`
		Done          bool    `json:"done"`
		RefundBooking *int64  `json:"refund_booking"`
		Cancelled     []int64 `json:"cancelled"`
	}
	if err := dbJSON(roomStaffCancelSQL, &out, id, s.RoomCancelWindowHours, in.Refund, owner(r), role, user); err != nil {
		logStep("room staff cancel", err)
		return unavailable()
	}
	switch {
	case out.Forbidden:
		return failReply(http.StatusForbidden, "Only the owner can refund a late cancel.")
	case !out.Found:
		return failReply(http.StatusNotFound, "not found")
	case !out.Done:
		return failReply(http.StatusConflict, "This booking is already cancelled.")
	}
	returnAllowances(out.Cancelled)
	if out.RefundBooking != nil {
		refundAfterCancel(*out.RefundBooking)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "refund": out.RefundBooking != nil})
}

// roomPaidSQL records that a desk room booking was paid at the desk: a paid,
// product-less purchase of the booking's own price (never from the request)
// and the booking's purchase_id, with an audit row, in one statement. The
// booking row is locked first, so two clicks make one purchase. $1 booking, $2
// method (cash or card), $3 currency, $4 actor role, $5 actor id.
const roomPaidSQL = `WITH bk AS (SELECT b.id, b.customer_id, COALESCE(b.price_cents, 0) AS price FROM cb_bookings b JOIN cb_customers c ON c.id = b.customer_id AND c.anonymised_at IS NULL
   WHERE b.id = $1::bigint AND b.room_id IS NOT NULL AND b.source = 'desk' AND b.purchase_id IS NULL AND b.status IN ('booked', 'attended') FOR UPDATE OF b),
 p AS (INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, paid_at)
   SELECT bk.customer_id, NULL, bk.price, $3::text, $2::text, 'paid', now() FROM bk RETURNING id, amount_cents),
 u AS (UPDATE cb_bookings SET purchase_id = (SELECT id FROM p), updated_at = now() WHERE id = $1::bigint AND EXISTS (SELECT 1 FROM p) RETURNING id),
 au AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id, detail)
   SELECT $4::text, $5::text, 'room_paid', 'booking', $1::bigint, $2::text || ' ' || p.amount_cents || ' ' || $3::text FROM p RETURNING id)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM u),
  'found', EXISTS (SELECT 1 FROM cb_bookings b WHERE b.id = $1::bigint AND b.room_id IS NOT NULL),
  'status', COALESCE((SELECT status FROM cb_bookings WHERE id = $1::bigint), ''),
  'source', COALESCE((SELECT source FROM cb_bookings WHERE id = $1::bigint), ''),
  'paid', COALESCE((SELECT purchase_id IS NOT NULL FROM cb_bookings WHERE id = $1::bigint), false))`

// serveRoomBookingPaid is POST /admin/room-bookings/{id}/paid {method: cash|card}.
func serveRoomBookingPaid(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var in struct {
		Method string `json:"method"`
	}
	if !ok || !decodeBody(r, &in) || (in.Method != "cash" && in.Method != "card") {
		return badRequest()
	}
	s, err := loadSettings()
	if err != nil {
		logStep("room paid settings", err)
		return unavailable()
	}
	role, user := actor(r)
	// A click that waited for another one reads its answer from before that
	// click: one more try sees the booking as it is now.
	for range 2 {
		var res struct {
			Done   bool   `json:"done"`
			Found  bool   `json:"found"`
			Status string `json:"status"`
			Source string `json:"source"`
			Paid   bool   `json:"paid"`
		}
		if err := dbJSON(roomPaidSQL, &res, id, in.Method, s.Currency, role, user); err != nil {
			logStep("room paid", err)
			return unavailable()
		}
		switch {
		case res.Done:
			return jsonReply(http.StatusOK, map[string]any{"ok": true, "paid": true})
		case !res.Found:
			return failReply(http.StatusNotFound, "not found")
		case res.Source != "desk":
			return failReply(http.StatusConflict, "This booking is not paid at the desk.")
		case res.Status != "booked" && res.Status != "attended":
			return failReply(http.StatusConflict, "This booking is cancelled.")
		case res.Paid:
			return jsonReply(http.StatusOK, map[string]any{"ok": true, "paid": true, "already": true})
		}
	}
	return unavailable()
}
