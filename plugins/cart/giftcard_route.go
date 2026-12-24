package main

import (
	"errors"
	"net/url"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// maxGiftBalanceMsg is the largest balance a message cookie carries: 9 digits.
const maxGiftBalanceMsg = 999999999

// balanceCheck answers POST /gift-card (CONTRACT.md section 25): the balance of
// a live card, or one "not found" answer for an unknown, expired, disabled,
// blocked or malformed code. A visitor without a cart cookie gets one, so the
// guard has a scope to count against. The code is never echoed.
func balanceCheck(form url.Values, cookie string) sdk.HTTPResponse {
	var cookies []sdk.SetCookie
	if !validCartID(cookie) {
		if id, err := newCartID(); err == nil {
			cookies = append(cookies, cartCookie(id))
		}
	}
	none := see303(pathGiftCard, append(cookies, msgCookie(cartmath.Refusal{Code: "gcnone"}))...)
	f, err := readFlow()
	if err != nil {
		return none
	}
	c, err := checkCard(form.Get(fieldCode), cookie, f.Currency)
	if err != nil || c == nil {
		return none
	}
	n := min(c.Balance, maxGiftBalanceMsg)
	return see303(pathGiftCard, append(cookies, msgCookie(cartmath.Refusal{Code: "gcbal", N: int(n)}))...)
}

// sqlSetCartCard names the card a cart uses; NULL clears it. $1 cart id,
// $2 card id or NULL, $3 now.
const sqlSetCartCard = `UPDATE carts SET giftcard_id = $2::bigint, updated_at = $3::timestamptz WHERE id = $1`

// sqlCartCard reads the card a live cart names: whether it names one, and the
// card when that is still live. null for no live cart. $1 cart id, $2 cart
// cut-off, $3 now, $4 currency.
const sqlCartCard = `SELECT (SELECT jsonb_build_object('applied', c.giftcard_id IS NOT NULL, 'card',
  (SELECT to_jsonb(g) FROM (SELECT id, balance, last4, expires_at FROM gift_cards
    WHERE id = c.giftcard_id AND balance > 0 AND disabled_at IS NULL
      AND (expires_at IS NULL OR expires_at > $3::timestamptz) AND currency = $4::text) g))
  FROM carts c WHERE c.id = $1 AND c.updated_at > $2::timestamptz)`

// loadCartCard reads the card applied to a cart. applied tells that the cart
// names a card; card is nil unless that card is still live. It only reads, so a
// card that stopped being live is just not used.
func loadCartCard(cartID, cur string) (card *liveCard, applied bool, err error) {
	var out *struct {
		Applied bool      `json:"applied"`
		Card    *liveCard `json:"card"`
	}
	if err := dbJSON(sqlCartCard, &out, cartID, cutoff(), stamp(now()), cur); err != nil || out == nil {
		return nil, false, err
	}
	return out.Card, out.Applied, nil
}

// clearCartCard removes the card from a cart.
func clearCartCard(cartID string) error {
	return dbExec(sqlSetCartCard, cartID, nil, stamp(now()))
}

// applyGiftCard answers POST /gift-card/apply: remove=1 clears the card; else
// the lookup guard, then the card is stored on the live cart. A refused code
// gets the one gcnone answer. Nothing is taken from the card here.
func applyGiftCard(form url.Values, cookie string) sdk.HTTPResponse {
	back := func(code string) sdk.HTTPResponse {
		if code == "" {
			return see303(pathCart)
		}
		return see303(pathCart, msgCookie(cartmath.Refusal{Code: code}))
	}
	id, live, err := liveCart(cookie)
	if err != nil {
		return back("error")
	}
	if form.Get(fieldRemove) == "1" {
		if live {
			if err := clearCartCard(id); err != nil {
				return back("error")
			}
		}
		return back("")
	}
	f, err := readFlow()
	if err != nil {
		return back("gcnone")
	}
	c, err := checkCard(form.Get(fieldCode), cookie, f.Currency)
	if err != nil || c == nil {
		return back("gcnone")
	}
	if !live {
		return back("")
	}
	if f.taxMode() == taxStripe {
		if short, err := cardShort(f, id, c.Balance); err != nil || short {
			if err != nil {
				return back("error")
			}
			return back("gctax")
		}
	}
	if err := dbExec(sqlSetCartCard, id, c.ID, stamp(now())); err != nil {
		return back("error")
	}
	return back("")
}

// cardShort reports that balance is below the items of the cart after its
// discount: with automatic tax such a card could never cover the order (D11).
func cardShort(f flow, cartID string, balance int64) (bool, error) {
	lines, err := loadLines(cartID)
	if err != nil {
		return false, err
	}
	b, rf := loadBasket(lines, f.Currency)
	if rf.Code != "" {
		return false, errors.New("cart cannot be priced")
	}
	if err := cartDiscount(f, &b, cartID, lazyVisitor()); err != nil {
		return false, err
	}
	return balance < b.Items-b.Discount, nil
}
