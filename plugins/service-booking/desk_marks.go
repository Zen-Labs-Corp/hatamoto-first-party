package main

import (
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// markSQL changes the status of one booking and writes its audit row in ONE
// statement: $1 the id, $2 the actor's role, $3 the new status (also the audit
// word), $4 the latest start the mark allows, $5 the statuses it may come from
// (an array literal). A client's visit and no-show counters move in the same
// statement. The answer's status is the one the booking had before: with
// changed 0 it tells a missing booking (null), a repeat (it is already $3)
// and a mark that does not apply (anything else).
const markSQL = `WITH u AS (UPDATE sbk_bookings SET status = $3::text, updated_at = now()
   WHERE id = $1::bigint AND status = ANY($5::text[]) AND starts_at <= $4::timestamptz RETURNING id, client_id, starts_at),
 c AS (UPDATE sbk_clients SET
     last_visit_at = CASE WHEN $3::text = 'done' THEN GREATEST(COALESCE(sbk_clients.last_visit_at, u.starts_at), u.starts_at) ELSE sbk_clients.last_visit_at END,
     no_show_count = sbk_clients.no_show_count + CASE WHEN $3::text = 'no_show' THEN 1 ELSE 0 END, updated_at = now()
   FROM u WHERE sbk_clients.id = u.client_id RETURNING 1),
 a AS (INSERT INTO sbk_audit (actor_role, action, booking_id, client_id) SELECT $2::text, $3::text, u.id, u.client_id FROM u RETURNING 1)
SELECT jsonb_build_object('changed', (SELECT count(*) FROM u), 'status', (SELECT status FROM sbk_bookings WHERE id = $1::bigint))`

// markRule is what one mark needs: the statuses it comes from and, for
// arrived, that the start is still today.
type markRule struct {
	to   string
	from string // array literal
}

var (
	markArrived = markRule{actArrived, "{confirmed}"}
	markDone    = markRule{actDone, "{confirmed,arrived}"}
	markNoShow  = markRule{actNoShow, "{confirmed,arrived}"}
)

// markReply is markSQL's answer.
type markReply struct {
	Changed int     `json:"changed"`
	Status  *string `json:"status"`
}

// applyMark runs markSQL. Arrived may be set for a visit that starts before
// the end of the site-local day; done and no-show only for one that has
// started. A mark is never undone by a route.
func applyMark(id int64, role string, rule markRule, set settings) (markReply, error) {
	bound := now()
	if rule.to == actArrived {
		bound = siteDayEnd(bound, set.Loc).Add(-time.Second)
	}
	var out markReply
	err := dbJSON(markSQL, &out, id, role, rule.to, bound.UTC().Format(instantLayout), rule.from)
	return out, err
}

// markReplyFor turns a markSQL answer into the HTTP answer: 200 when it
// changed the booking or the booking already had the status, 404, or 409.
func markReplyFor(m markReply, to string) (sdk.HTTPResponse, bool) {
	switch {
	case m.Changed > 0 || (m.Status != nil && *m.Status == to):
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": to}), true
	case m.Status == nil:
		return failReply(http.StatusNotFound, "not found"), false
	}
	return failReply(http.StatusConflict, "this visit cannot be marked "+strings.ReplaceAll(to, "_", "-")+" now"), false
}

// serveMark is POST /admin/bookings/{id}/arrived and /done.
func serveMark(r sdk.HTTPRequest, rule markRule) sdk.HTTPResponse {
	u := deskUser(r.User)
	if u == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	m, err := applyMark(id, u.Role, rule, loadSettings())
	if err != nil {
		return unavailable()
	}
	res, _ := markReplyFor(m, rule.to)
	return res
}

func serveArrived(r sdk.HTTPRequest) sdk.HTTPResponse { return serveMark(r, markArrived) }
func serveDone(r sdk.HTTPRequest) sdk.HTTPResponse    { return serveMark(r, markDone) }

// maxDeskPayment is the largest amount one desk payment records, in minor
// units of the booking's currency.
const maxDeskPayment = 100000000

// deskPaidSQL records a payment taken at the desk: nothing moves money, it
// notes it. One statement: the booking must be confirmed, arrived or done and
// still hold the paid_cents the caller saw ($4), so a double click or a second
// desk records once. $1 the id, $2 the role, $3 the amount, $4 the paid_cents
// seen, $5 the method.
const deskPaidSQL = `WITH b AS (SELECT id, client_id, currency FROM sbk_bookings
   WHERE id = $1::bigint AND status IN ('confirmed', 'arrived', 'done') AND paid_cents = $4::bigint FOR UPDATE),
 u AS (UPDATE sbk_bookings SET paid_cents = sbk_bookings.paid_cents + $3::bigint, updated_at = now()
   FROM b WHERE sbk_bookings.id = b.id RETURNING sbk_bookings.id, sbk_bookings.paid_cents),
 p AS (INSERT INTO sbk_payments (booking_id, kind, method, amount_cents, currency, status)
   SELECT b.id, 'desk', $5::text, $3::bigint, b.currency, 'paid' FROM b RETURNING 1),
 a AS (INSERT INTO sbk_audit (actor_role, action, booking_id, client_id) SELECT $2::text, '` + actPaidDesk + `', b.id, b.client_id FROM b RETURNING 1)
SELECT jsonb_build_object('changed', (SELECT count(*) FROM u), 'status', (SELECT status FROM sbk_bookings WHERE id = $1::bigint),
  'paid_cents', (SELECT paid_cents FROM u))`

// deskVoucherPaidSQL is deskPaidSQL for a payment made with a voucher, still
// ONE statement: the booking row is locked (status, the paid_cents the caller
// saw, and the amount within what the visit still owes), the voucher is spent
// by a conditional UPDATE (active, not expired, balance enough, the booking's
// currency), and only if that returned a row do the ledger row, the audit rows,
// the booking's paid_cents and the payment record follow. Either all of it
// happens or none. $1 the id, $2 the role, $3 the amount, $4 the paid_cents
// seen, $5 the voucher id (0 = none found), $6 the site-local day. The answer
// carries what the refusals need, read from the statement's snapshot.
const deskVoucherPaidSQL = `WITH b AS (SELECT id, client_id, currency FROM sbk_bookings
   WHERE id = $1::bigint AND status IN ('confirmed', 'arrived', 'done') AND paid_cents = $4::bigint
     AND $3::bigint <= total_cents - paid_cents FOR UPDATE),
 vu AS (UPDATE sbk_vouchers SET balance_cents = sbk_vouchers.balance_cents - $3::bigint, updated_at = now()
   FROM b WHERE sbk_vouchers.id = $5::bigint AND $3::bigint > 0 AND sbk_vouchers.status = 'active'
     AND sbk_vouchers.balance_cents >= $3::bigint AND sbk_vouchers.expires_on >= $6::date AND sbk_vouchers.currency = b.currency
   RETURNING sbk_vouchers.id),
 l AS (INSERT INTO sbk_voucher_ledger (voucher_id, booking_id, delta_cents, reason, by_role)
   SELECT vu.id, $1::bigint, -$3::bigint, 'redeem', $2::text FROM vu RETURNING 1),
 va AS (INSERT INTO sbk_audit (actor_role, action, booking_id, voucher_id)
   SELECT $2::text, 'voucher_redeem', $1::bigint, vu.id FROM vu WHERE $2::text <> 'client' RETURNING 1),
 u AS (UPDATE sbk_bookings SET paid_cents = sbk_bookings.paid_cents + $3::bigint, updated_at = now()
   FROM b, vu WHERE sbk_bookings.id = b.id RETURNING sbk_bookings.id, sbk_bookings.paid_cents),
 p AS (INSERT INTO sbk_payments (booking_id, kind, method, amount_cents, currency, status, voucher_id)
   SELECT b.id, 'desk', 'voucher', $3::bigint, b.currency, 'paid', vu.id FROM b, vu RETURNING 1),
 a AS (INSERT INTO sbk_audit (actor_role, action, booking_id, client_id) SELECT $2::text, '` + actPaidDesk + `', b.id, b.client_id FROM b, vu RETURNING 1)
SELECT jsonb_build_object('changed', (SELECT count(*) FROM u), 'paid_cents', (SELECT paid_cents FROM u),
  'booking', (SELECT jsonb_build_object('status', status, 'paid_cents', paid_cents, 'total_cents', total_cents, 'currency', currency)
    FROM sbk_bookings WHERE id = $1::bigint),
  'voucher', (SELECT jsonb_build_object('status', status, 'balance', balance_cents, 'expires_on', expires_on, 'currency', currency)
    FROM sbk_vouchers WHERE id = $5::bigint))`

type paidIn struct {
	Method        string `json:"method"`
	AmountCents   int64  `json:"amount_cents"`
	SeenPaidCents int64  `json:"seen_paid_cents"`
	VoucherCode   string `json:"voucher_code"` // method voucher: the code as typed
	VoucherID     int64  `json:"voucher_id"`   // or the voucher's id
}

// voucherRefusals are the words of a refused desk spend.
var voucherRefusals = map[string]string{
	"unknown":  "voucher not found",
	"void":     "voucher is not active",
	"expired":  "voucher has expired",
	"currency": "voucher is in another currency",
	"short":    "voucher balance is too low",
}

// payDeskWithVoucher records a desk payment made with a voucher through
// deskVoucherPaidSQL and answers the HTTP reply.
func payDeskWithVoucher(id int64, role string, in paidIn) (sdk.HTTPResponse, error) {
	set, err := loadSettingsStrict()
	if err != nil {
		return sdk.HTTPResponse{}, err
	}
	vid := in.VoucherID
	if vid == 0 {
		if vid, err = voucherIDByCode(in.VoucherCode, set.VoucherPrefix); err != nil {
			return sdk.HTTPResponse{}, err
		}
	}
	today := now().In(set.Loc).Format(dateLayout)
	var out struct {
		Changed   int    `json:"changed"`
		PaidCents *int64 `json:"paid_cents"`
		Booking   *struct {
			Status     string `json:"status"`
			PaidCents  int64  `json:"paid_cents"`
			TotalCents int64  `json:"total_cents"`
			Currency   string `json:"currency"`
		} `json:"booking"`
		Voucher *struct {
			Status    string `json:"status"`
			Balance   int64  `json:"balance"`
			ExpiresOn string `json:"expires_on"`
			Currency  string `json:"currency"`
		} `json:"voucher"`
	}
	if err := dbJSON(deskVoucherPaidSQL, &out, id, role, in.AmountCents, in.SeenPaidCents, vid, today); err != nil {
		return sdk.HTTPResponse{}, err
	}
	b, v := out.Booking, out.Voucher
	switch {
	case out.Changed > 0:
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": b.Status, "paid_cents": *out.PaidCents}), nil
	case b == nil:
		return failReply(http.StatusNotFound, "not found"), nil
	case b.Status != "confirmed" && b.Status != "arrived" && b.Status != "done":
		return failReply(http.StatusConflict, "a payment cannot be recorded for this visit"), nil
	case b.PaidCents != in.SeenPaidCents:
		return failReply(http.StatusConflict, "already recorded"), nil
	case in.AmountCents > b.TotalCents-b.PaidCents:
		return failReply(http.StatusConflict, "the amount is more than the visit still owes"), nil
	case v == nil:
		return failReply(http.StatusNotFound, voucherRefusals["unknown"]), nil
	case v.Status != "active":
		return failReply(http.StatusConflict, voucherRefusals["void"]), nil
	case v.ExpiresOn < today:
		return failReply(http.StatusConflict, voucherRefusals["expired"]), nil
	case v.Currency != b.Currency:
		return failReply(http.StatusConflict, voucherRefusals["currency"]), nil
	case v.Balance < in.AmountCents:
		return failReply(http.StatusConflict, voucherRefusals["short"]), nil
	}
	// Nothing in the snapshot explains it: a request that ran at the same time won.
	return failReply(http.StatusConflict, "already recorded"), nil
}

// servePaid is POST /admin/bookings/{id}/paid.
func servePaid(r sdk.HTTPRequest) sdk.HTTPResponse {
	u := deskUser(r.User)
	if u == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var in paidIn
	if msg := decodeBody(r, &in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	switch in.Method {
	case "cash", "card", "voucher":
	default:
		return failReply(http.StatusBadRequest, "method is cash, card or voucher")
	}
	if in.AmountCents < 1 || in.AmountCents > maxDeskPayment || in.SeenPaidCents < 0 {
		return failReply(http.StatusBadRequest, "amount_cents is a positive whole number of minor units")
	}
	if in.Method == "voucher" {
		if in.VoucherID <= 0 && strings.TrimSpace(in.VoucherCode) == "" {
			return failReply(http.StatusBadRequest, "voucher_code is needed to pay with a voucher")
		}
		reply, err := payDeskWithVoucher(id, u.Role, in)
		if err != nil {
			deskLog("voucher payment", err)
			return unavailable()
		}
		return reply
	}
	var out struct {
		Changed   int     `json:"changed"`
		Status    *string `json:"status"`
		PaidCents *int64  `json:"paid_cents"`
	}
	if err := dbJSON(deskPaidSQL, &out, id, u.Role, in.AmountCents, in.SeenPaidCents, in.Method); err != nil {
		return unavailable()
	}
	switch {
	case out.Changed > 0:
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": *out.Status, "paid_cents": *out.PaidCents})
	case out.Status == nil:
		return failReply(http.StatusNotFound, "not found")
	case *out.Status != "confirmed" && *out.Status != "arrived" && *out.Status != "done":
		return failReply(http.StatusConflict, "a payment cannot be recorded for this visit")
	}
	return failReply(http.StatusConflict, "already recorded")
}

// chargeNoShowFn is pay's charge; a variable only so a test can watch it.
var chargeNoShowFn = chargeNoShow

type noShowIn struct {
	Charge bool `json:"charge"`
}

// serveNoShow is POST /admin/bookings/{id}/no-show with {"charge": bool}; an
// empty body means no charge. The mark is stored first, in its own statement.
// Only an explicit charge:true then asks pay to charge the agreed fee, which
// checks the card, the agreement, the role and the one-live-fee rule itself.
// A failed charge never undoes the mark: the answer carries its outcome.
func serveNoShow(r sdk.HTTPRequest) sdk.HTTPResponse {
	u := deskUser(r.User)
	if u == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var in noShowIn
	if strings.TrimSpace(r.Body) != "" {
		if msg := decodeBody(r, &in); msg != "" {
			return failReply(http.StatusBadRequest, msg)
		}
	}
	m, err := applyMark(id, u.Role, markNoShow, loadSettings())
	if err != nil {
		return unavailable()
	}
	res, marked := markReplyFor(m, actNoShow)
	if !marked || !in.Charge {
		if marked {
			return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": actNoShow, "fee": nil})
		}
		return res
	}
	fee, err := chargeNoShowFn(id, u.Role)
	if err != nil {
		deskLog("no-show charge", err)
		if fee.Outcome == "" {
			fee = noShowResult{Outcome: feeUnavailable}
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": actNoShow, "fee": fee})
}
