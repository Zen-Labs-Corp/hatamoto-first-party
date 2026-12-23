package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// orderSteps are the stages an order shows by method; the status says which
// one is current.
var orderSteps = map[string][]string{
	methodDelivery:   {"Paid", "Packing", "Shipped"},
	methodCollection: {"Paid", "Ready", "Collected"},
}

// stepIndex is the current stage of an order status, -1 for a status that
// shows no stages.
func stepIndex(method, status string) int {
	switch status {
	case "paid", "paid_short":
		return 0
	case "partly_shipped":
		if method == methodDelivery {
			return 1
		}
	case "shipped":
		if method == methodDelivery {
			return 2
		}
	case "ready":
		if method == methodCollection {
			return 1
		}
	case "collected":
		if method == methodCollection {
			return 2
		}
	}
	return -1
}

// statusWord is the status as the buyer reads it.
func statusWord(status string) string {
	switch status {
	case "paid", "paid_short":
		return "paid"
	case "partly_shipped":
		return "partly shipped"
	case "shipped":
		return "shipped"
	case "ready":
		return "ready to collect"
	case "collected":
		return "collected"
	case "refunded":
		return "refunded"
	case "cancelled":
		return "cancelled"
	}
	return ""
}

// sqlBackorderTexts reads the back-order text of the variants in $1, a JSON
// list of {p, k} pairs, as an object keyed "product/variant".
const sqlBackorderTexts = `SELECT COALESCE(jsonb_object_agg(product_id || '/' || key, oversell_text), '{}'::jsonb) FROM variants
  WHERE (product_id, key) IN (SELECT x.p, x.k FROM jsonb_to_recordset($1::jsonb) AS x(p text, k text))`

// backorderWord is what a back-ordered line says when its variant has no text
// of its own, or the text cannot be read.
const backorderWord = "Back-ordered"

// backorderTexts returns the back-order word of each given line key
// ("product/variant"): the variant's own text, else the plain word. It reads
// the table once, and not at all when no line is back-ordered. A read error
// gives the plain word: these pages only read, so they fail open.
func backorderTexts(keys [][2]string) map[string]string {
	out := map[string]string{}
	if len(keys) == 0 {
		return out
	}
	list := make([]map[string]string, len(keys))
	for i, k := range keys {
		list[i] = map[string]string{"p": k[0], "k": k[1]}
	}
	b, err := json.Marshal(list)
	if err != nil {
		return out
	}
	var texts map[string]string
	if err := dbJSON(sqlBackorderTexts, &texts, string(b)); err != nil {
		return out
	}
	for k, v := range texts {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

// backorderLabel is the text of one back-ordered line from backorderTexts.
func backorderLabel(texts map[string]string, productID, key string) string {
	if t := texts[productID+"/"+key]; t != "" {
		return t
	}
	return backorderWord
}

// orderPage fills /order?t=: the stored order, its stages and where it goes.
// It reads and never writes and never calls Stripe. An unknown or garbled
// token is a plain "not found". A host error leaves the page as it was.
func orderPage(p sdk.PageContext) sdk.PageContext {
	f, err := readFlow()
	if err != nil {
		return p
	}
	o, err := loadOrderByToken(p.Query[qT])
	if err != nil {
		return p
	}
	if o == nil {
		return placeBlock(p, secNotice, map[string]any{"text": "Order not found.", "link": "/", "link_text": "Back to the home page."})
	}
	p, msg := takeMessage(p)
	cur := o.Currency
	anonymised := o.AnonymisedAt != nil
	c := map[string]any{"test_mode": f.testMode(), "message": msg}

	var back [][2]string
	for _, l := range o.Lines {
		if l.Backordered {
			back = append(back, [2]string{l.ProductID, l.VariantKey})
		}
	}
	texts := backorderTexts(back)
	var rows []map[string]any
	for _, l := range o.Lines {
		name := l.Name
		if l.VariantLabel != "" {
			name += ", " + l.VariantLabel
		}
		if l.Qty > 1 {
			name += " × " + strconv.Itoa(l.Qty)
		}
		if l.Backordered {
			name += " (" + backorderLabel(texts, l.ProductID, l.VariantKey) + ")"
		}
		if card, ok := o.soldCardAt(l.Pos); ok {
			name = giftLineText(card, l.Qty)
		}
		rows = append(rows, map[string]any{"name": name, "amount_text": cartmath.Full(l.Unit*int64(l.Qty), cur)})
	}
	if name, amount, ok := o.discountRow(); ok {
		rows = append(rows, map[string]any{"name": name, "amount_text": amount})
	}
	if o.Method != methodDigital {
		label := o.RateName
		if o.Method == methodCollection {
			label = "Collect from " + o.Pickup.Name
		}
		rows = append(rows, map[string]any{"name": label, "amount_text": priceText(o.ShippingTotal, cur)})
	}
	if t := o.exclusiveTax(); t > 0 {
		rows = append(rows, map[string]any{"name": "Tax", "amount_text": cartmath.Full(t, cur)})
	}
	paidRows := o.GiftcardTotal > 0 && (o.Status != "pending" && o.Status != "expired")
	if paidRows {
		rows = append(rows, map[string]any{"name": "Paid by gift card", "amount_text": cartmath.Full(o.GiftcardTotal, cur)})
		if o.PaidAmount != nil && *o.PaidAmount > 0 {
			rows = append(rows, map[string]any{"name": "Paid by card (Stripe)", "amount_text": cartmath.Full(*o.PaidAmount, cur)})
		}
	}
	c["rows"] = rows

	word := statusWord(o.Status)
	heading := "Your order"
	if o.Number > 0 {
		heading = "Order " + f.OrderPrefix + strconv.FormatInt(o.Number, 10)
	}
	if word != "" {
		heading += " · " + word
	}
	c["heading"] = heading

	switch o.Status {
	case "pending":
		c["pending_text"] = "We are confirming your payment. Refresh this page in a moment."
		c["total_text"] = "Total " + cartmath.Full(o.Total, cur)
		return placeBlock(p, secOrder, c)
	case "expired":
		c["pending_text"] = "This order is not confirmed yet. If you completed payment it will show here once the payment arrives; if it does not, please contact the shop."
		c["total_text"] = "Total " + cartmath.Full(o.Total, cur)
		return placeBlock(p, secOrder, c)
	}
	paid := o.Total
	if o.PaidAmount != nil {
		paid = *o.PaidAmount
	}
	c["total_text"] = "Paid " + cartmath.Full(paid, cur)
	if paidRows {
		c["total_text"] = "Total " + cartmath.Full(o.Total, cur)
	}
	if idx := stepIndex(o.Method, o.Status); idx >= 0 {
		var steps []map[string]any
		for i, name := range orderSteps[o.Method] {
			steps = append(steps, map[string]any{"name": name, "done": i < idx, "current": i == idx})
		}
		c["steps"] = steps
	}
	c["flag"] = o.AddressCheck
	if anonymised {
		return placeBlock(p, secOrder, c)
	}
	digitalPaid := o.Method == methodDigital && (o.Status == "paid" || o.Status == "paid_short")
	if p.Query[qNew] == "1" && (stepIndex(o.Method, o.Status) >= 0 || digitalPaid) {
		c["thanks"] = thanksText(o.Name)
	}
	if o.Status != "refunded" && o.Status != "cancelled" {
		downloadsBlock(o, c)
	}
	if o.Method == methodCollection {
		c["pickup"] = nonEmpty(o.Pickup.Name, o.Pickup.Address, o.Pickup.Hours, o.Pickup.Instructions, o.Pickup.ReadyText)
	} else if where := strings.Join(nonEmpty(o.ShipLine1, o.ShipCity), ", "); where != "" && o.Method != methodDigital {
		text := "Going to " + where + "."
		if o.Status == "shipped" || o.Status == "partly_shipped" {
			if o.TrackingURL != "" && validTrackingURL(o.TrackingURL) {
				c["tracking_url"] = o.TrackingURL
			}
		} else {
			text += " We'll email the tracking link when it leaves the shop."
		}
		c["address_text"] = text
	}
	if o.Status == "paid" || o.Status == "paid_short" {
		c["keep_text"] = "Keep the email we sent: its link brings you back here."
	}
	return withdrawStep(p, o, f, c)
}

// soldCardAt is the first gift card sold by the line at pos; the units of a
// line share their recipient and send date.
func (o *orderView) soldCardAt(pos int) (soldCard, bool) {
	for _, c := range o.SoldCards {
		if c.Pos == pos {
			return c, true
		}
	}
	return soldCard{}, false
}

// giftLineText is how the order page names a gift card line: who gets it and
// when. It never shows the code or any part of it.
func giftLineText(c soldCard, qty int) string {
	to := "you"
	if c.RecipientEmail != "" {
		to = c.RecipientEmail
	}
	text := "Gift card for " + to + ", sends " + c.SendAt.UTC().Format("2 Jan 2006")
	if c.SentAt != nil {
		text = "Gift card for " + to + ", sent " + c.SentAt.UTC().Format("2 Jan 2006")
	}
	if qty > 1 {
		text += " × " + strconv.Itoa(qty)
	}
	return text
}

// thanksText is the line after payment, with the buyer's first name when
// Stripe gave one.
func thanksText(name string) string {
	if first, _, _ := strings.Cut(strings.TrimSpace(name), " "); first != "" {
		return "Thank you, " + first + ". Your order is in."
	}
	return "Thank you. Your order is in."
}

// downloadsBlock lists the files of a paid digital order with their links. A
// link is derived from the order token the page was opened with; a spent or
// expired file shows no link.
func downloadsBlock(o *orderView, c map[string]any) {
	if len(o.Downloads) == 0 {
		return
	}
	files := map[int]int{}
	for _, d := range o.Downloads {
		files[d.Pos]++
	}
	seen := map[int]int{}
	var rows []map[string]any
	for _, d := range o.Downloads {
		name := "Download"
		for _, l := range o.Lines {
			if l.Pos == d.Pos {
				name = l.Name
				if l.VariantLabel != "" {
					name += ", " + l.VariantLabel
				}
			}
		}
		seen[d.Pos]++
		if files[d.Pos] > 1 {
			name += fmt.Sprintf(" (file %d of %d)", seen[d.Pos], files[d.Pos])
		}
		left := d.MaxUses - d.Used
		row := map[string]any{"name": name, "left_text": fmt.Sprintf("%d of %d downloads left, until %s", left, d.MaxUses, dayText(d.Until))}
		if left > 0 && d.Until.After(now()) {
			row["href"] = actionPrefix + dlPathPrefix + dlToken(o.Token, d.Pos, d.MediaID)
		} else {
			row["left_text"] = "Used up or expired"
		}
		rows = append(rows, row)
	}
	c["downloads"] = rows
	c["downloads_note"] = "Each click makes a fresh 10-minute link."
	if o.DigitalConsentAt != nil {
		c["consent_text"] = consentText(*o.DigitalConsentAt)
	}
}
