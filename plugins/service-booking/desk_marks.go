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

// deskPaidSeenSQL reads what deskPaidSQL checks, before a voucher is spent for
// the payment: $1 the booking id.
const deskPaidSeenSQL = `SELECT jsonb_build_object('status', (SELECT status FROM sbk_bookings WHERE id = $1::bigint),
  'paid_cents', (SELECT paid_cents FROM sbk_bookings WHERE id = $1::bigint))`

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

// spendDeskVoucher takes the payment off the voucher before it is recorded. A
// refusal answers in the reply and nothing was spent. The booking is read
// first, so a visit that cannot take the payment spends nothing.
func spendDeskVoucher(id int64, role string, in paidIn) (reply sdk.HTTPResponse, refused bool, err error) {
	var seen struct {
		Status    *string `json:"status"`
		PaidCents int64   `json:"paid_cents"`
	}
	if err := dbJSON(deskPaidSeenSQL, &seen, id); err != nil {
		return sdk.HTTPResponse{}, false, err
	}
	switch {
	case seen.Status == nil:
		return failReply(http.StatusNotFound, "not found"), true, nil
	case *seen.Status != "confirmed" && *seen.Status != "arrived" && *seen.Status != "done":
		return failReply(http.StatusConflict, "a payment cannot be recorded for this visit"), true, nil
	case seen.PaidCents != in.SeenPaidCents:
		return failReply(http.StatusConflict, "already recorded"), true, nil
	}
	out, err := redeemVoucher(redeemIn{VoucherID: in.VoucherID, Code: in.VoucherCode, Cents: in.AmountCents, BookingID: id, Role: role})
	switch {
	case err != nil:
		return sdk.HTTPResponse{}, false, err
	case out.Spent:
		return sdk.HTTPResponse{}, false, nil
	case out.Why == "unknown":
		return failReply(http.StatusNotFound, voucherRefusals["unknown"]), true, nil
	}
	return failReply(http.StatusConflict, voucherRefusals[out.Why]), true, nil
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
		reply, refused, err := spendDeskVoucher(id, u.Role, in)
		if err != nil {
			deskLog("voucher spend", err)
			return unavailable()
		}
		if refused {
			return reply
		}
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
