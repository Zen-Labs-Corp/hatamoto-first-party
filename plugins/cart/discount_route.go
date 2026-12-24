package main

import (
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	sqlSetCartCode = `UPDATE carts SET discount_code = $2, updated_at = $3::timestamptz WHERE id = $1`
	sqlCartCode    = `SELECT to_jsonb(COALESCE((SELECT discount_code FROM carts WHERE id = $1 AND updated_at > $2::timestamptz), ''))`
)

// Answers of POST /discount, the value of ?code= (CONTRACT.md § 26). The code
// itself never goes into the address, and every refusal is the same answer.
const (
	codeApplied = "applied"
	codeRemoved = "removed"
	codeRefused = "refused"
)

// loadCartCode reads the discount code stored on a live cart.
func loadCartCode(id string) (string, error) {
	var code string
	err := dbJSON(sqlCartCode, &code, id, cutoff())
	return code, err
}

// applyDiscount stores the code on the cart when it is valid for the basket,
// or clears it. An unknown, expired, used-up or ineligible code gets one
// answer, so the route tells nothing about which codes exist.
func applyDiscount(form url.Values, cookie string) sdk.HTTPResponse {
	refused := see303(pathCart + "?" + qCode + "=" + codeRefused)
	id, live, err := liveCart(cookie)
	if err != nil || !live {
		return refused
	}
	if form.Get(fieldRemove) == "1" {
		if err := dbExec(sqlSetCartCode, id, "", stamp(now())); err != nil {
			return refused
		}
		return see303(pathCart + "?" + qCode + "=" + codeRemoved)
	}
	code := capRunes(strings.TrimSpace(form.Get(fieldCode)), maxCodeInput)
	if code == "" {
		return refused
	}
	f, err := readFlow()
	if err != nil {
		return refused
	}
	lines, err := loadLines(id)
	if err != nil {
		return refused
	}
	b, rf := loadBasket(lines, f.Currency)
	if rf.Code != "" {
		return refused
	}
	_, ok, err := discountFor(f, b, code, now(), lazyVisitor())
	if err != nil || !ok {
		return refused
	}
	if err := dbExec(sqlSetCartCode, id, code, stamp(now())); err != nil {
		return refused
	}
	return see303(pathCart + "?" + qCode + "=" + codeApplied)
}
