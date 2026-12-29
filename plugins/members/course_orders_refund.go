package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// Refunds of course orders: a full refund (from the owner, from Stripe's
// dashboard, or a buyer's withdrawal) ends the order and revokes the
// enrolments it granted, and only those. A partial refund keeps access.

const lookupCourseWait = 4 * time.Second

// errNotRefundable means the order is not paid or held any more.
var errNotRefundable = errors.New("order not refundable")

// chargeObject is the part of a Stripe charge the refund branch reads.
type chargeObject struct {
	PaymentIntent  string `json:"payment_intent"`
	Amount         int64  `json:"amount"`
	AmountRefunded int64  `json:"amount_refunded"`
	Refunded       bool   `json:"refunded"`
}

func (c chargeObject) full() bool {
	return c.Refunded || (c.Amount > 0 && c.AmountRefunded >= c.Amount)
}

const (
	sqlOrderIDByIntent = `SELECT coalesce((SELECT jsonb_build_object('id', id) FROM course_orders WHERE payment_intent_id = $1::text), 'null'::jsonb)`
	sqlAnyOpenOrder    = `SELECT to_jsonb(EXISTS (SELECT 1 FROM course_orders WHERE status = 'open'))`

	// sqlEndOrder ends a paid, held or open order as refunded or withdrawn
	// ($2) and revokes the enrolments that order granted, in one statement. A
	// certificate of a course whose order enrolment this revokes is marked
	// revoked, so the check page stops vouching for it. A member has one
	// enrolment per course, so a comp or a later order is never revoked here.
	sqlEndOrder = `WITH o AS (UPDATE course_orders SET status = $2::text, refunded_amount = $3::bigint, refunded_at = $4::timestamptz, ` +
		`withdrawn_at = CASE WHEN $2::text = 'withdrawn' THEN $4::timestamptz END ` +
		`WHERE id = $1::bigint AND status IN ('open','held','paid') RETURNING id, member_id), ` +
		`r AS (UPDATE course_enrolments SET revoked_at = $4::timestamptz WHERE order_id IN (SELECT id FROM o) AND source = 'order' AND revoked_at IS NULL RETURNING member_id, course_id), ` +
		`k AS (UPDATE course_certificates c SET revoked_at = $4::timestamptz WHERE c.revoked_at IS NULL AND (c.member_id, c.course_id) IN (SELECT member_id, course_id FROM r) RETURNING 1) ` +
		`SELECT jsonb_build_object('ended', (SELECT count(*) FROM o), 'member_id', (SELECT member_id FROM o))`

	sqlPartialRefund = `UPDATE course_orders SET refunded_amount = greatest(refunded_amount, $2::bigint) WHERE id = $1::bigint`

	sqlAdminOrders = `SELECT coalesce(jsonb_agg(x.j ORDER BY x.id DESC), '[]'::jsonb) FROM (SELECT o.id, jsonb_build_object('id', o.id, 'created_at', o.created_at, ` +
		`'email', o.email, 'title', f.title, 'amount', o.amount, 'currency', o.currency, 'tax', o.tax, 'amount_total', o.amount_total, ` +
		`'status', o.status, 'waiver', o.waiver_at IS NOT NULL, 'refunded_amount', o.refunded_amount) AS j ` +
		`FROM course_orders o JOIN course_offers f ON f.id = o.offer_id WHERE ($1::text = '' OR o.status = $1::text) ORDER BY o.id DESC LIMIT 100) x`
)

// endOrder ends an order as "refunded" or "withdrawn". It answers whether
// this call ended it, and the member it belonged to.
func endOrder(orderID int64, status string, refunded int64, at time.Time) (ended bool, memberID int64, err error) {
	var res struct {
		Ended    int    `json:"ended"`
		MemberID *int64 `json:"member_id"`
	}
	if err = dbJSON(sqlEndOrder, &res, orderID, status, refunded, timeArg(at)); err != nil {
		return false, 0, err
	}
	if res.MemberID != nil {
		memberID = *res.MemberID
	}
	return res.Ended == 1, memberID, nil
}

// orderPaidTotal is what the buyer paid for an order.
func orderPaidTotal(o *orderView) int64 {
	if o.AmountTotal != nil {
		return *o.AmountTotal
	}
	return o.Amount
}

// refundOrder refunds a paid or held order in full at Stripe, then ends it.
// kind is "refund" (the owner) or "withdraw" (the buyer); both use the same
// Stripe request and key, so Stripe refunds once. An order with no payment
// intent (a free checkout) needs no Stripe call.
func refundOrder(cfg settings, orderID int64, kind string) error {
	o, err := orderByID(orderID)
	if err != nil {
		return err
	}
	if o == nil || (o.Status != "paid" && o.Status != "held") {
		return errNotRefundable
	}
	id := strconv.FormatInt(orderID, 10)
	if o.PaymentIntentID != "" {
		f := url.Values{"payment_intent": {o.PaymentIntentID}, "metadata[hm_course_order]": {id}}
		if err := stripeCall(cfg, "POST", "/v1/refunds", f, courseIdem("refund", id), newDeadline(adminStripeWait), nil); err != nil {
			return err
		}
	}
	status := "refunded"
	if kind == "withdraw" {
		status = "withdrawn"
	}
	total := orderPaidTotal(o)
	ended, memberID, err := endOrder(orderID, status, total, now())
	if err != nil {
		return err
	}
	if !ended {
		return nil
	}
	if memberID > 0 {
		logEvent(memberID, kind, "order:"+id)
	}
	if o.Email == "" {
		return nil
	}
	if kind == "withdraw" {
		_ = sendCourseMail(o.Email, withdrawalAckMail(o.Title, total, o.Currency), cfg)
	} else {
		_ = sendCourseMail(o.Email, refundMail(o.Title, total, o.Currency, true), cfg)
	}
	return nil
}

// courseChargeRefunded takes a charge.refunded event. A charge that is not a
// course order's is ignored and not recorded.
func courseChargeRefunded(ev stripeEvent) sdk.HTTPResponse {
	var ch chargeObject
	if json.Unmarshal(ev.Data.Object, &ch) != nil || ch.PaymentIntent == "" {
		return webhookReply(http.StatusOK, "ignored")
	}
	retry := func(step string, err error) sdk.HTTPResponse {
		logWarn("webhook: course " + step + " " + hostCode(err))
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	seen, err := stripeEventSeen(ev.ID)
	if err != nil {
		return retry("seen", err)
	}
	if seen {
		return webhookReply(http.StatusOK, "duplicate")
	}
	orderID, err := orderOfCharge(ch.PaymentIntent)
	if err != nil {
		return retry("refund lookup", err)
	}
	if orderID == 0 {
		return webhookReply(http.StatusOK, "ignored")
	}
	o, err := orderByID(orderID)
	if err != nil {
		return retry("refund order", err)
	}
	if o == nil {
		return webhookReply(http.StatusOK, "ignored")
	}
	if ch.full() {
		refunded := ch.AmountRefunded
		if refunded == 0 {
			refunded = ch.Amount
		}
		ended, memberID, err := endOrder(orderID, "refunded", refunded, now())
		if err != nil {
			return retry("refund", err)
		}
		if ended {
			if memberID > 0 {
				logEvent(memberID, "refund", "order:"+strconv.FormatInt(orderID, 10))
			}
			cfg, err := loadSettings()
			if err != nil {
				logWarn("webhook: course refund settings " + hostCode(err))
			} else if o.Email != "" {
				_ = sendCourseMail(o.Email, refundMail(o.Title, refunded, o.Currency, true), cfg)
			}
		}
	} else if err := dbExec(sqlPartialRefund, orderID, ch.AmountRefunded); err != nil {
		return retry("partial refund", err)
	}
	if err := recordStripeEvent(ev.ID, ev.Type); err != nil {
		return retry("record", err)
	}
	return webhookReply(http.StatusOK, "ok")
}

// orderOfCharge finds the course order a payment intent paid for: by the
// stored intent, else (a refund before the order was completed) through the
// Checkout session of that intent. 0 means it is not a course order.
func orderOfCharge(intent string) (int64, error) {
	var found *struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(sqlOrderIDByIntent, &found, intent); err != nil {
		return 0, err
	}
	if found != nil {
		return found.ID, nil
	}
	var open bool
	if err := dbJSON(sqlAnyOpenOrder, &open); err != nil || !open {
		return 0, err
	}
	cfg, err := loadSettings()
	if err != nil {
		return 0, err
	}
	var list struct {
		Data []struct {
			ID       string `json:"id"`
			Metadata struct {
				Order string `json:"hm_course_order"`
				Offer string `json:"hm_course_offer"`
			} `json:"metadata"`
		} `json:"data"`
	}
	path := "/v1/checkout/sessions?payment_intent=" + url.QueryEscape(intent) + "&limit=1"
	if err := stripeCall(cfg, "GET", path, nil, "", newDeadline(lookupCourseWait), &list); err != nil {
		return 0, err
	}
	if len(list.Data) == 0 {
		return 0, nil
	}
	cs := list.Data[0]
	id, err := strconv.ParseInt(cs.Metadata.Order, 10, 64)
	if err != nil || id <= 0 {
		return 0, nil
	}
	// The Stripe account may serve other sites: metadata is trusted only for
	// an open order that this very session started (or, before the session id
	// was stored, one for the same offer).
	o, err := orderByID(id)
	if err != nil || o == nil || o.Status != "open" {
		return 0, err
	}
	if o.SessionID != "" {
		if o.SessionID != cs.ID {
			return 0, nil
		}
	} else if strconv.FormatInt(o.OfferID, 10) != cs.Metadata.Offer {
		return 0, nil
	}
	return id, nil
}

// orderRow is one line of the owner's orders list.
type orderRow struct {
	ID            int64     `json:"id"`
	CreatedAt     time.Time `json:"created_at"`
	Email         string    `json:"email"`
	Title         string    `json:"title"`
	Amount        int64     `json:"amount"`
	Currency      string    `json:"currency"`
	Tax           *int64    `json:"tax"`
	AmountTotal   *int64    `json:"amount_total"`
	Status        string    `json:"status"`
	Waiver        bool      `json:"waiver"`
	RefundedTotal int64     `json:"refunded_amount"`
}

var orderStatuses = map[string]bool{"open": true, "held": true, "paid": true, "expired": true, "refunded": true, "withdrawn": true}

func serveAdminOrders(r sdk.HTTPRequest) sdk.HTTPResponse {
	return ownerRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		if _, bad := coursesGuard(); bad != nil {
			return *bad
		}
		status := first(r.Query["status"])
		if status != "" && !orderStatuses[status] {
			return badRequest("bad status")
		}
		var rows []orderRow
		if err := dbJSON(sqlAdminOrders, &rows, status); err != nil {
			logWarn("admin: orders " + hostCode(err))
			return unavailable()
		}
		out := make([]map[string]any, 0, len(rows))
		for _, o := range rows {
			tax, total := "", ""
			if o.Tax != nil {
				tax = decimalAmount(*o.Tax, o.Currency)
			}
			if o.AmountTotal != nil {
				total = decimalAmount(*o.AmountTotal, o.Currency)
			}
			out = append(out, map[string]any{
				"id": o.ID, "created_at": o.CreatedAt, "email": o.Email, "title": o.Title,
				"amount": decimalAmount(o.Amount, o.Currency), "currency": o.Currency, "tax": tax, "amount_total": total,
				"status": o.Status, "waiver": o.Waiver, "refunded_amount": decimalAmount(o.RefundedTotal, o.Currency),
				"can_refund": o.Status == "paid" || o.Status == "held",
			})
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "orders": out})
	})
}

func serveAdminRefund(r sdk.HTTPRequest) sdk.HTTPResponse {
	return ownerRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		cfg, bad := coursesGuard()
		if bad != nil {
			return *bad
		}
		id, ok := memberID(r)
		if !ok {
			return badRequest("bad id")
		}
		var in struct{}
		if bad := adminBody(r, &in); bad != nil {
			return *bad
		}
		err := refundOrder(cfg, id, "refund")
		switch {
		case errors.Is(err, errNotRefundable):
			return failReply(http.StatusConflict, "This order cannot be refunded.")
		case errors.Is(err, errProviderRefused), errors.Is(err, errProviderDown):
			logWarn("admin: refund " + syncReason(err))
			return jsonReply(http.StatusOK, map[string]any{"ok": false, "reason": syncReason(err)})
		case err != nil:
			logWarn("admin: refund " + hostCode(err))
			return unavailable()
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	})
}
