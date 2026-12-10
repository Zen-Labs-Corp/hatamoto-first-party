package main

import (
	"errors"
	"strconv"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// refundBudget is how long one refund or cancel may spend on Stripe.
const refundBudget = 10 * time.Second

// Fixed texts of a refund that did not go through. Stripe is always asked
// before the database is touched, so each of these leaves the order as it was.
const (
	msgStripeDown     = "Stripe did not answer; nothing changed. Try again."
	msgStripeRefused  = "Stripe refused the refund; nothing changed. If you just tried another amount, repeat the earlier refund."
	msgStripeNotReady = "Stripe is not set up."
	msgNotRecorded    = "Stripe refunded; repeat the same refund to record it."
	msgOrderChanged   = "The order changed; reload it. If Stripe shows a refund that is not here, repeat the same refund."
)

// stripeFailure is the answer of a refund Stripe did not make.
func stripeFailure(err error) sdk.HTTPResponse {
	if errors.Is(err, errProviderDown) || errors.Is(err, errNoTime) {
		return failReply(503, msgStripeDown)
	}
	return failReply(409, msgStripeRefused)
}

// serveRefund answers POST /admin/orders/{id}/refund {"amount", "restock":[{"pos","qty"}]}
// (minor units). Stripe is asked first, with an idempotency key made of the
// order token and what was refunded before; only when it answers does one
// statement record the money and put the restocked units back (settleSQL).
func serveRefund(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(404, "not found")
	}
	var body struct {
		Amount  int64         `json:"amount"`
		Restock []restockLine `json:"restock"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(400, msg)
	}
	o, err := loadAdminOrder(id)
	if err != nil {
		return unavailable()
	}
	if o == nil {
		return failReply(404, "not found")
	}
	if !o.canRefund(true) {
		return failReply(409, "Nothing can be refunded on this order.")
	}
	rest := o.paidSoFar() - o.RefundedAmount
	if body.Amount < 1 || body.Amount > rest {
		return failReply(400, "Refund between "+cartmath.Full(1, o.Currency)+" and "+cartmath.Full(rest, o.Currency)+".")
	}
	if !idRe.MatchString(o.PaymentIntent) {
		return failReply(409, "Nothing was paid by card.")
	}
	restock, msg := checkRestock(o, body.Restock)
	if msg != "" {
		return failReply(400, msg)
	}
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	if !f.ready() {
		return failReply(503, msgStripeNotReady)
	}
	if _, err := stripeRefund(f, o.PaymentIntent, body.Amount, refundKey(o.Token, o.RefundedAmount), newDeadline(refundBudget)); err != nil {
		return stripeFailure(err)
	}
	res, err := settle(o.ID, o.RefundedAmount, body.Amount, restock, false, mailOrderRefunded)
	if err != nil {
		logLine("cart refund: Stripe refunded, the order was not updated")
		return failReply(503, msgNotRecorded)
	}
	if !res.Done {
		return failReply(409, msgOrderChanged)
	}
	return jsonReply(200, map[string]any{"ok": true, "status": res.Status, "refunded_amount": res.RefundedAmount, "restocked": res.Restocked})
}

// checkRestock validates the units to put back and returns them. Units go
// back only for an order that took stock, for lines that are counted in
// stock, once per line and never more than the line sold and has not given
// back yet. The second result is a refusal text.
func checkRestock(o *adminOrder, want []restockLine) ([]restockLine, string) {
	if len(want) == 0 {
		return nil, ""
	}
	if o.HoldState != "sold" {
		return nil, "These items never left stock."
	}
	byPos := map[int]adminLine{}
	for _, l := range o.Lines {
		byPos[l.Pos] = l
	}
	seen := map[int]bool{}
	var out []restockLine
	for _, w := range want {
		l, found := byPos[w.Pos]
		switch {
		case !found || seen[w.Pos]:
			return nil, "Those lines are not on this order."
		case !l.Tracked:
			return nil, l.Name + " is not counted in stock."
		case w.Qty < 0 || w.Qty > l.Qty-l.Restocked:
			return nil, "Put back at most " + strconv.Itoa(l.Qty-l.Restocked) + " of " + l.Name + "."
		}
		seen[w.Pos] = true
		if w.Qty > 0 {
			out = append(out, w)
		}
	}
	return out, ""
}
