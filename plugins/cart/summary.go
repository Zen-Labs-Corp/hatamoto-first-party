package main

import (
	"encoding/json"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// summaryLine is one line of GET /summary: text for a header cart widget, never
// an id or a price in minor units.
type summaryLine struct {
	Title        string `json:"title"`
	VariantLabel string `json:"variant_label"`
	Qty          int    `json:"qty"`
	PriceText    string `json:"price_text"`
}

// summaryRoute answers GET /summary (CONTRACT.md § 25): the visitor's cart as
// private JSON for theme scripts. It reads the cart cookie and sets none, never
// touches the cart, and a missing or unknown cart is an empty summary without a
// database call. Prices are read from the entries, as on the cart page.
func summaryRoute(r sdk.HTTPRequest) (resp sdk.HTTPResponse) {
	defer func() {
		if recover() != nil {
			resp = summaryReply(503, nil)
		}
	}()
	s, err := readSettings()
	if err != nil {
		return summaryReply(503, nil)
	}
	out := map[string]any{"count": 0, "lines": []summaryLine{}, "subtotal_text": "", "currency": s.Currency}
	id, live, err := liveCart(r.Cookies[cookieCart])
	if err != nil {
		return summaryReply(503, nil)
	}
	if !live {
		return summaryReply(200, out)
	}
	lines, err := loadLines(id)
	if err != nil {
		return summaryReply(503, nil)
	}
	if len(lines) == 0 {
		return summaryReply(200, out)
	}
	count := 0
	for _, l := range lines {
		count += l.Qty
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	deadline := now().Add(priceBudget)
	products := map[string]product{}
	codes := map[string]string{}
	rows := make([]summaryLine, 0, len(lines))
	priced := make([]cartmath.Line, 0, len(lines))
	for _, l := range lines {
		if _, seen := codes[l.ProductID]; !seen {
			if now().After(deadline) {
				codes[l.ProductID] = "error"
			} else {
				products[l.ProductID], codes[l.ProductID] = getProduct(l.ProductID, s.Currency)
			}
		}
		row, line, _ := lineView(l, products[l.ProductID], codes[l.ProductID], s.Currency)
		title, _ := row["name"].(string)
		label, _ := row["variant_label"].(string)
		price, _ := row["price_text"].(string)
		rows = append(rows, summaryLine{Title: title, VariantLabel: label, Qty: l.Qty, PriceText: price})
		priced = append(priced, line)
	}
	out["count"], out["lines"] = count, rows
	out["subtotal_text"] = cartmath.Full(cartmath.Subtotal(priced), s.Currency)
	return summaryReply(200, out)
}

// summaryReply sends the answer with the private, no-store header the contract
// asks for and no cookie. A nil v is the plain 503 text, never host text.
func summaryReply(code int, v any) sdk.HTTPResponse {
	body, ct := "try again later", "text/plain; charset=utf-8"
	if v != nil {
		b, _ := json.Marshal(v)
		body, ct = string(b), "application/json; charset=utf-8"
	}
	return sdk.HTTPResponse{Status: code, Body: body, Headers: map[string]string{
		"Content-Type": ct, "Cache-Control": "private, no-store", "Vary": "Cookie",
	}}
}
