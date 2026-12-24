package main

import (
	"errors"
	"slices"
	"strconv"
	"strings"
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

// serveRefund answers POST /admin/orders/{id}/refund {"amount", "restock":[{"pos","qty"}],
// "cards":[id]} (minor units). The money goes to Stripe first, up to what
// Stripe still holds of the order, the rest back to the order's gift card;
// "cards" are sold gift cards to take back. Stripe is asked first, with an
// idempotency key made of the order token and what was refunded before; only
// when it answers does one statement record the money, the card part and the
// restocked units (settleSQL). A card-only refund makes no Stripe call.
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
		Cards   []int64       `json:"cards"`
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
	stripeRest := max(o.paidSoFar()-o.RefundedAmount, 0)
	rest := stripeRest + o.CardNet
	if body.Amount < 1 || body.Amount > rest {
		return failReply(400, "Refund between "+cartmath.Full(1, o.Currency)+" and "+cartmath.Full(rest, o.Currency)+".")
	}
	stripePart := min(body.Amount, stripeRest)
	cardPart := body.Amount - stripePart
	if stripePart > 0 && !idRe.MatchString(o.PaymentIntent) {
		return failReply(409, "Nothing was paid by card.")
	}
	if msg := o.checkCardsSold(body.Cards); msg != "" {
		return failReply(409, msg)
	}
	restock, msg := checkRestock(o, body.Restock)
	if msg != "" {
		return failReply(400, msg)
	}
	reID := ""
	if stripePart > 0 {
		f, err := readFlow()
		if err != nil {
			return unavailable()
		}
		if !f.ready() {
			return failReply(503, msgStripeNotReady)
		}
		reID, err = stripeRefund(f, o.PaymentIntent, stripePart, refundKey(o.Token, o.RefundedAmount), newDeadline(refundBudget))
		if err != nil {
			return stripeFailure(err)
		}
	}
	res, err := settle(o.ID, o.RefundedAmount, stripePart, restock, false, mailOrderRefunded, reID, r.User.ID, cardPart, o.CardReturned, body.Cards, false)
	if err != nil {
		logLine("cart refund: Stripe refunded, the order was not updated")
		return failReply(503, msgNotRecorded)
	}
	if !res.Done {
		return failReply(409, msgOrderChanged)
	}
	drainEvents(drainInline)
	return jsonReply(200, map[string]any{"ok": true, "status": res.Status, "refunded_amount": res.RefundedAmount, "restocked": res.Restocked})
}

// msgCardUsed refuses taking back a sold gift card that has been spent.
const msgCardUsed = "A gift card from this order has been used."

// checkCardsSold refuses (with a text) a request to take back cards that are
// not this order's or have been used; a card already taken back is skipped.
// With no ids it checks nothing.
func (o *adminOrder) checkCardsSold(ids []int64) string {
	for _, id := range ids {
		i := slices.IndexFunc(o.CardsSold, func(c adminSoldCard) bool { return c.ID == id })
		switch {
		case i < 0:
			return "That gift card is not from this order."
		case !o.CardsSold[i].Untouched && !o.CardsSold[i].Disabled:
			return msgCardUsed
		}
	}
	return ""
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

// serveCancel answers POST /admin/orders/{id}/cancel {"refund", "restock"}.
//
//   - A checkout that holds stock: its Stripe session is closed first (so the
//     buyer cannot pay a cancelled order), then the hold is released.
//   - A paid order: what is still unrefunded needs refund:true (Stripe first,
//     then one settle statement); with restock:true the units of a sold order
//     go back to stock.
//   - Anything else cannot be cancelled.
func serveCancel(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(404, "not found")
	}
	var body struct {
		Refund  bool `json:"refund"`
		Restock bool `json:"restock"`
	}
	if strings.TrimSpace(r.Body) != "" {
		if msg := decodeBody(r, &body); msg != "" {
			return failReply(400, msg)
		}
	}
	o, err := loadAdminOrder(id)
	if err != nil {
		return unavailable()
	}
	if o == nil {
		return failReply(404, "not found")
	}
	switch {
	case o.Status == "pending" && o.HoldState == "held":
		return cancelCheckout(o)
	case o.canCancel(true):
		return cancelPaid(o, body.Refund, body.Restock, r.User.ID)
	}
	return failReply(409, "This order can no longer be cancelled.")
}

// cancelCheckout cancels a checkout that holds stock.
func cancelCheckout(o *adminOrder) sdk.HTTPResponse {
	if o.SessionID != "" {
		f, err := readFlow()
		if err != nil {
			return unavailable()
		}
		if err := stripeExpireSessionBy(f, o.SessionID, newDeadline(refundBudget)); err != nil {
			if errors.Is(err, errProviderDown) || errors.Is(err, errNoTime) {
				return failReply(503, msgStripeDown)
			}
			return failReply(409, "The customer is paying right now; wait a minute and reload.")
		}
	}
	released, err := cancelHeld(o.ID, o.SessionID)
	if err != nil {
		return unavailable()
	}
	if !released {
		return failReply(409, msgOrderChanged)
	}
	return jsonReply(200, map[string]any{"ok": true, "status": "cancelled", "refunded_amount": o.RefundedAmount, "restocked": 0})
}

// cancelPaid cancels a paid order, refunding what is left when asked to.
func cancelPaid(o *adminOrder, refund, restock bool, actor string) sdk.HTTPResponse {
	rest := o.paidSoFar() - o.RefundedAmount
	if (rest > 0 || o.CardNet > 0) && !refund {
		return failReply(409, "Refund the rest first, or tick Refund.")
	}
	for _, c := range o.CardsSold {
		if !c.Untouched && !c.Disabled {
			return failReply(409, msgCardUsed)
		}
	}
	var lines []restockLine
	if restock && o.HoldState == "sold" {
		for _, l := range o.Lines {
			if l.Tracked && l.Qty > l.Restocked {
				lines = append(lines, restockLine{Pos: l.Pos, Qty: l.Qty - l.Restocked})
			}
		}
	}
	reID := ""
	if rest > 0 {
		if !idRe.MatchString(o.PaymentIntent) {
			return failReply(409, "Nothing was paid by card.")
		}
		f, err := readFlow()
		if err != nil {
			return unavailable()
		}
		if !f.ready() {
			return failReply(503, msgStripeNotReady)
		}
		reID, err = stripeRefund(f, o.PaymentIntent, rest, refundKey(o.Token, o.RefundedAmount), newDeadline(refundBudget))
		if err != nil {
			return stripeFailure(err)
		}
	}
	res, err := settle(o.ID, o.RefundedAmount, max(rest, 0), lines, true, mailOrderCancelled, reID, actor, o.CardNet, o.CardReturned, nil, true)
	if err != nil {
		logLine("cart cancel: Stripe refunded, the order was not updated")
		return failReply(503, msgNotRecorded)
	}
	if !res.Done {
		return failReply(409, msgOrderChanged)
	}
	drainEvents(drainInline)
	return jsonReply(200, map[string]any{"ok": true, "status": res.Status, "refunded_amount": res.RefundedAmount, "restocked": res.Restocked})
}
