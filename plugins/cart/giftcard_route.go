package main

import (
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
