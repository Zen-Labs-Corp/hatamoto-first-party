package main

import (
	"strconv"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// giftCardPage is the balance check page (CONTRACT.md section 26). The balance
// comes only from the one-shot message cookie the route set; the typed code is
// never rendered. The shop's validity rule is printed from the setting.
func giftCardPage(p sdk.PageContext) sdk.PageContext {
	f, err := readFlow()
	if err != nil {
		return p
	}
	p, code, msg := takeMessageCode(p)
	c := map[string]any{}
	switch code {
	case "gcbal":
		// The cookie number was formatted without a currency; format it with the shop's.
		_, n, _ := parseMsg(p.Cookies[cookieMsg])
		c["balance"] = "Balance " + cartmath.Full(int64(n), f.Currency)
	case "gcnone":
		c["notice"] = msg
	}
	if f.GiftExpiryMonths > 0 {
		c["rule"] = "Gift cards are valid for " + strconv.Itoa(f.GiftExpiryMonths) + " months from purchase."
	}
	return placeBlock(p, secGiftCard, c)
}
