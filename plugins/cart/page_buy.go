package main

import (
	"cmp"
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
	p, code, msg := takeMessageCode(p)
	content := buyContentFor(pr, stock, s, inCartQty(p.Cookies[cookieCart], pr.ID), msg, selectionFrom(p, code))
	p.Blocks = append(append([]sdk.Block(nil), p.Blocks...), sdk.Block{ID: buyBlockID, Type: secBuy, Content: content})
	return p
}

// pwywVariant is the variant whose bounds the name your price field shows: the
// base variant of a product without options, else the first pay what you want
// variant. The server checks the amount against the variant the buyer chose.
func pwywVariant(pr product) (variant, bool) {
	if len(pr.Variants) == 0 {
		return pr.Base, pr.Base.pwyw()
	}
	for _, v := range pr.Variants {
		if v.pwyw() {
			return v, true
		}
	}
	return variant{}, false
}

// giftCardProduct reports a product whose every variant sells a gift card.
func giftCardProduct(pr product) bool {
	if len(pr.Variants) == 0 {
		return pr.Base.giftCard()
	}
	for _, v := range pr.Variants {
		if !v.giftCard() {
			return false
		}
	}
	return true
}

// buyContent is the content of the cart_buy section.
func buyContent(pr product, stock map[string]int, s settings, inCart int, msg string) map[string]any {
	return buyContentFor(pr, stock, s, inCart, msg, 0)
}

// buyContentFor is buyContent with the selection number a refusal carried
// (0 for none): the options the buyer chose stay checked.
func buyContentFor(pr product, stock map[string]int, s settings, inCart int, msg string, sel int) map[string]any {
	step := pr.Rules.Step
	qtyMin := max(step, pr.Rules.Min)
	qtyMin = (qtyMin + step - 1) / step * step
	qtyMax := cartmath.LineCap(step)
	c := map[string]any{
		"product_id": pr.ID,
		"qty_min":    min(qtyMin, qtyMax),
		"qty_max":    qtyMax,
		"qty_step":   step,
		"qty_steps":  step > 1,
		"message":    msg,
	}

	price := pr.Price
	var low []string
	switch {
	case len(pr.Options) > 0 && len(pr.Variants) > 0:
		var text, soldOutMsg string
		price, text, soldOutMsg = optionContent(c, pr, stock, s, sel)
		if text != "" {
			low = append(low, text)
		}
		if soldOutMsg != "" && msg == messageFor("soldout", 0) {
			c["message"] = soldOutMsg
		}
	case len(pr.Variants) == 0:
		avail, tracked, back := availableFor(pr, stock, "", s.NewStock)
		c["sold_out"] = tracked && avail <= 0
		if tracked && avail <= 0 {
			low = append(low, "Sold out")
		} else if tracked && avail <= s.LowStock {
			low = append(low, "Only "+strconv.Itoa(avail)+" left")
		} else if back {
			low = append(low, backorderText(pr.Base))
		}
		if pr.Base.CompareAt > pr.Price {
			c["compare_text"] = cartmath.Short(pr.Base.CompareAt, s.Currency)
		}
	default:
		open := firstOpen(pr, stock, s)
		var rows []map[string]any
		for i, v := range pr.Variants {
			avail, tracked, _ := availableFor(pr, stock, v.Key, s.NewStock)
			out := tracked && avail <= 0
			label := v.Label + ", " + cartmath.Short(v.Price, s.Currency)
			if out {
				label = v.Label + ", sold out"
			} else if tracked && avail <= s.LowStock {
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
	if pv, ok := pwywVariant(pr); ok {
		lo := *pv.PWYWMin
		c["price_text"] = "From " + cartmath.Full(lo, s.Currency)
		c["pwyw"] = map[string]any{
			"label": "Name your price (minimum " + cartmath.Decimal(lo, s.Currency) + ")",
			"value": cartmath.Decimal(cmp.Or(pv.PWYWSuggested, lo), s.Currency),
			"name":  fieldPWYW,
		}
	}
	if giftCardProduct(pr) {
		today := now().UTC()
		c["gift"] = map[string]any{
			"to_label":  "Recipient email",
			"msg_label": "Message",
			"on_label":  "Send on",
			"min_date":  today.Format("2006-01-02"),
			"max_date":  today.AddDate(0, 0, giftMaxDays).Format("2006-01-02"),
		}
	}
	c["stock_text"] = strings.Join(low, "; ")
	if a := alertContent(pr, stock, s); a != nil {
		c["alert"] = a
	}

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
		if avail, tracked, _ := availableFor(pr, stock, v.Key, s.NewStock); !tracked || avail > 0 {
			return i
		}
	}
	return -1
}

// backorderText is what a continue variant at zero stock tells the buyer.
func backorderText(v variant) string {
	if v.OversellText != "" {
		return v.OversellText
	}
	return "Back-ordered"
}

// pairStock is the stock cell of a pairs table row: the count or the low-stock
// wording, the note of a back-ordered variant, nothing when stock is not counted.
func pairStock(pr product, stock map[string]int, s settings, v variant) string {
	avail, tracked, back := availableFor(pr, stock, v.Key, s.NewStock)
	_, counted := available(stock, v.Key, s.NewStock)
	switch {
	case back:
		return backorderText(v)
	case !tracked && !(counted && avail > 0):
		return ""
	case avail <= 0:
		return "Sold out"
	case tracked && avail <= s.LowStock:
		return "Only " + strconv.Itoa(avail) + " left"
	}
	return strconv.Itoa(avail) + " in stock"
}

// selectionFrom is the selection number a refusal of the last request carried,
// for the codes that keep the choice (soldout, unknown, option).
func selectionFrom(p sdk.PageContext, code string) int {
	switch code {
	case "soldout", "unknown", "option":
	default:
		return 0
	}
	_, n, _ := parseMsg(p.Cookies[cookieMsg])
	return n
}

// optionContent fills the option groups, the pairs table, the price and the
// stock line of a product with options, and returns the price shown, the stock
// line and the message for a refusal that named a sold out pair. The
// selected pair is the one a refusal named, else the first one that can be
// bought; a value is disabled when no pair that can be bought carries it.
func optionContent(c map[string]any, pr product, stock map[string]int, s settings, sel int) (price int64, stockText, soldOutMsg string) {
	open := func(v variant) bool {
		avail, tracked, _ := availableFor(pr, stock, v.Key, s.NewStock)
		return !tracked || avail > 0
	}
	var enabled [3]map[string]bool
	first := -1
	for i, v := range pr.Variants {
		if !open(v) {
			continue
		}
		if first < 0 {
			first = i
		}
		for k, val := range v.Opts {
			if enabled[k] == nil {
				enabled[k] = map[string]bool{}
			}
			enabled[k][val] = true
		}
	}
	var want [3]string
	picked, named := selectionOf(pr, sel)
	switch {
	case named:
		want = picked
	case first >= 0:
		want = pr.Variants[first].Opts
	}
	at := -1
	for i, v := range pr.Variants {
		if v.Opts == want {
			at = i
		}
	}
	groups := make([]map[string]any, 0, len(pr.Options))
	for k, o := range pr.Options {
		values := make([]map[string]any, 0, len(o.Values))
		for _, val := range o.Values {
			values = append(values, map[string]any{
				"value": val, "disabled": !enabled[k][val], "checked": val == want[k] && enabled[k][val],
			})
		}
		groups = append(groups, map[string]any{"name": o.Name, "field": "o" + strconv.Itoa(k+1), "values": values})
	}
	c["options"] = groups
	c["sold_out"] = first < 0

	if len(pr.Variants) <= 12 {
		pairs := make([]map[string]any, 0, len(pr.Variants))
		for _, v := range pr.Variants {
			label := v.Label
			if avail, tracked, _ := availableFor(pr, stock, v.Key, s.NewStock); tracked && avail <= 0 {
				label += ", sold out"
			}
			pairs = append(pairs, map[string]any{"label": label, "price_text": cartmath.Short(v.Price, s.Currency), "stock_text": pairStock(pr, stock, s, v)})
		}
		c["pairs"] = pairs
	}

	shown := first
	if at >= 0 {
		shown = at
	}
	if shown < 0 {
		shown = 0
	}
	v := pr.Variants[shown]
	avail, tracked, back := availableFor(pr, stock, v.Key, s.NewStock)
	_, counted := available(stock, v.Key, s.NewStock)
	switch {
	case first < 0:
		stockText = "Sold out"
	case at < 0:
	case tracked && avail <= 0:
		soldOutMsg = v.Label + " is sold out"
	case tracked && avail <= s.LowStock:
		stockText = "Only " + strconv.Itoa(avail) + " left in " + v.Label
	case back:
		stockText = backorderText(v)
	case counted && avail > 0:
		stockText = v.Label + ": " + strconv.Itoa(avail) + " in stock"
	}
	if v.CompareAt > v.Price {
		c["compare_text"] = cartmath.Short(v.CompareAt, s.Currency)
	}
	return v.Price, stockText, soldOutMsg
}
