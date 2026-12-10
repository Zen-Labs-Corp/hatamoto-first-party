package main

import (
	"strconv"
	"strings"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// buyPage appends the buy box to a product page. It reads and never writes:
// no cart or cookie is created on a page view. Any failure leaves the page
// unchanged.
func buyPage(p sdk.PageContext) sdk.PageContext {
	s, err := readSettings()
	if err != nil {
		return p
	}
	pr, code := getProduct(p.Entity.ID, s.Currency)
	if code != "" {
		return p
	}
	stock, err := readStock(pr.ID)
	if err != nil {
		return p
	}
	var msg string
	if raw, has := p.Cookies[cookieMsg]; has {
		if c, n, ok := parseMsg(raw); ok {
			msg = messageFor(c, n)
		}
		p.SetCookies = append(append([]sdk.SetCookie(nil), p.SetCookies...), clearMsg())
	}
	content := buyContent(pr, stock, s, inCartQty(p.Cookies[cookieCart], pr.ID), msg)
	p.Blocks = append(append([]sdk.Block(nil), p.Blocks...), sdk.Block{ID: buyBlockID, Type: secBuy, Content: content})
	return p
}

// buyContent is the content of the cart_buy section.
func buyContent(pr product, stock map[string]int, s settings, inCart int, msg string) map[string]any {
	step := pr.Rules.Step
	qtyMin := max(step, pr.Rules.Min)
	qtyMin = (qtyMin + step - 1) / step * step
	qtyMax := cartmath.LineCap(step)
	c := map[string]any{
		"product_id": pr.ID,
		"qty_min":    min(qtyMin, qtyMax),
		"qty_max":    qtyMax,
		"qty_step":   step,
		"message":    msg,
	}

	price := pr.Price
	var low []string
	if len(pr.Variants) == 0 {
		avail, tracked := available(stock, "", s.NewStock)
		c["sold_out"] = tracked && avail <= 0
		if tracked && avail <= 0 {
			low = append(low, "Sold out")
		} else if tracked && avail <= lowStockShown {
			low = append(low, "Only "+strconv.Itoa(avail)+" left")
		}
	} else {
		open := firstOpen(pr, stock, s)
		var rows []map[string]any
		for i, v := range pr.Variants {
			avail, tracked := available(stock, v.Key, s.NewStock)
			out := tracked && avail <= 0
			label := v.Label + ", " + cartmath.Short(v.Price, s.Currency)
			if out {
				label = v.Label + ", sold out"
			} else if tracked && avail <= lowStockShown {
				low = append(low, "Only "+strconv.Itoa(avail)+" left in "+v.Label)
			}
			rows = append(rows, map[string]any{"key": v.Key, "label": label, "disabled": out, "checked": i == open})
		}
		if open >= 0 {
			price = pr.Variants[open].Price
		} else {
			price = pr.Variants[0].Price
			low = []string{"Sold out"}
		}
		c["sold_out"] = open < 0
		if len(rows) > 1 {
			c["variants"] = rows
			c["option_label"] = pr.OptionLabel
		} else {
			c["single_variant"] = pr.Variants[0].Key
		}
	}
	c["price_text"] = cartmath.Short(price, s.Currency)
	c["stock_text"] = strings.Join(low, "; ")

	var rules []string
	if pr.PickupOnly {
		rules = append(rules, "Collection only: this product cannot be posted.")
	}
	rules = append(rules, cartmath.RuleLines(pr.Rules)...)
	if pr.Confirm != "" {
		rules = append(rules, "Before you buy you will be asked to confirm: \""+pr.Confirm+"\"")
	}
	c["rules"] = rules

	specs := make([]map[string]any, 0, len(pr.Specs))
	for _, sp := range pr.Specs {
		specs = append(specs, map[string]any{"label": sp.Label, "value": sp.Value})
	}
	c["specs"] = specs

	switch {
	case inCart == 1:
		c["in_cart_text"] = "1 item in your cart"
	case inCart > 1:
		c["in_cart_text"] = strconv.Itoa(inCart) + " items in your cart"
	}
	return c
}

// firstOpen is the index of the first variant that can be bought, -1 for none.
func firstOpen(pr product, stock map[string]int, s settings) int {
	for i, v := range pr.Variants {
		if avail, tracked := available(stock, v.Key, s.NewStock); !tracked || avail > 0 {
			return i
		}
	}
	return -1
}
