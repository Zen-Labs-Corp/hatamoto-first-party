package main

import (
	"net/url"
	"strconv"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// sqlOwnsOrder is the ownership test of the account list (sqlAccountOrders):
// a paid, kept order of the subject or of the verified address.
const sqlOwnsOrder = `SELECT to_jsonb(EXISTS (SELECT 1 FROM orders WHERE id = $1 AND number IS NOT NULL AND anonymised_at IS NULL
  AND ((subject <> '' AND subject = $2) OR ($3 <> '' AND (lower(checkout_email) = lower($3) OR lower(email) = lower($3))))))`

// reorder answers POST /reorder: the lines of an order the signed-in member
// owns go into the cart at today's prices. A line that cannot be added (gift
// card, pay what you want, gone, sold out, over a rule) is counted, never a
// reason to stop. An anonymous visitor, an unknown, malformed or unpaid token
// and an order of someone else all get the same plain 303 to /cart: the route
// tells nothing about which orders exist.
func reorder(form url.Values, cookie string) sdk.HTTPResponse {
	v := readVisitor()
	if !v.identified() {
		return see303(pathCart)
	}
	o, err := loadOrderByToken(form.Get(fieldToken))
	if err != nil {
		return refuse(pathCart, "error", 0)
	}
	if o == nil {
		return see303(pathCart)
	}
	var owns bool
	if dbJSON(sqlOwnsOrder, &owns, o.ID, v.Subject, v.Email) != nil {
		return refuse(pathCart, "error", 0)
	}
	if !owns {
		return see303(pathCart)
	}
	skipped, cartID, added := 0, cookie, false
	for _, l := range o.Lines {
		if o.giftLine(l.Pos) {
			skipped++
			continue
		}
		fv := url.Values{fieldEntry: {l.ProductID}, fieldVariant: {l.VariantKey}, fieldQty: {strconv.Itoa(l.Qty)}}
		rq, res := prepare(fv, cartID, true)
		if res != nil || rq.v.pwyw() || rq.v.giftCard() {
			skipped++
			continue
		}
		q := rq.qty
		if rq.line != nil {
			q += rq.line.Qty
		}
		if rf := rq.store(q); rf.Code != "" {
			skipped++
			continue
		}
		cartID, added = rq.cartID, true
	}
	var cookies []sdk.SetCookie
	if added {
		cookies = append(cookies, cartCookie(cartID))
	}
	if skipped > 0 {
		cookies = append(cookies, msgCookie(cartmath.Refusal{Code: "reorder", N: min(skipped, 9999)}))
	}
	return see303(pathCart, cookies...)
}
