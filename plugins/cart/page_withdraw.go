package main

import (
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// withdrawStep adds the right of withdrawal to a paid, not anonymised order
// page c. Without w it is the order block plus an offer (or the received line);
// w=confirm|pick|error shows the line choice, w=done the receipt read from the
// stored row. It only reads, and any host error leaves the order page as it
// was.
func withdrawStep(p sdk.PageContext, o *orderView, f flow, c map[string]any) sdk.PageContext {
	plainPage := func() sdk.PageContext { return placeBlock(p, secOrder, c) }
	if !f.withdrawalOn() || !withdrawStatuses[o.Status] {
		return plainPage()
	}
	wd, err := loadWithdrawal(o.ID)
	if err != nil {
		return plainPage()
	}
	offered, until := withdrawWindow(o, f, now())
	link := func(step string) string { return pathOrder + "?" + qT + "=" + o.Token + "&" + qW + "=" + step }

	switch step := p.Query[qW]; step {
	case wConfirm, wPick, wError, wDone:
		switch {
		case wd != nil:
			return placeBlock(p, secWithdraw, receiptContent(o, f, wd))
		case !offered:
			return placeBlock(p, secWithdraw, map[string]any{"heading": "Withdrawal", "text": "The withdrawal period for this order has ended."})
		}
		return placeBlock(p, secWithdraw, confirmContent(o, step))
	}

	p = plainPage()
	switch {
	case wd != nil:
		return appendBlock(p, secWithdraw, withdrawBlockID, map[string]any{
			"heading": "Withdrawal received", "text": "We received your withdrawal on " + receiptTime(wd.RequestedAt) + ".",
			"link": link(wDone), "link_text": "See your receipt"})
	case offered:
		text := "You can withdraw without giving a reason."
		if until != nil {
			text = "You can withdraw until " + until.UTC().Format("2 Jan 2006") + " without giving a reason."
		}
		return appendBlock(p, secWithdraw, withdrawBlockID, map[string]any{
			"heading": "Withdraw from this purchase", "text": text, "link": link(wConfirm), "link_text": "Withdraw from contract"})
	}
	return p
}

// confirmContent is the line choice: every line with the right is ticked, the
// others are shown disabled.
func confirmContent(o *orderView, step string) map[string]any {
	var lines []map[string]any
	for _, l := range o.Lines {
		label := l.Name
		if l.VariantLabel != "" {
			label += ", " + l.VariantLabel
		}
		if l.Qty > 1 {
			label += " × " + strconv.Itoa(l.Qty)
		}
		ok := lineWithdrawable(o, l)
		lines = append(lines, map[string]any{"pos": l.Pos, "label": label, "checked": ok, "disabled": !ok})
	}
	c := map[string]any{
		"heading": "Confirm withdrawal", "form": true, "lines": lines, "token": o.Token,
		"who": strings.Join(nonEmpty(o.Name, o.Email), " · "),
	}
	switch step {
	case wPick:
		c["notice"] = "Choose at least one item you can withdraw."
	case wError:
		c["notice"] = "Something went wrong. Please try again."
	}
	return c
}

// receiptContent is the receipt: the stored request time, then what happens next.
func receiptContent(o *orderView, f flow, w *withdrawal) map[string]any {
	return map[string]any{
		"heading":    "Withdrawal received",
		"text":       "We received your withdrawal on " + receiptTime(w.RequestedAt) + ".",
		"paragraphs": append([]string{"The same receipt is in your email."}, returnText(f, o)...),
	}
}

// returnText says how the items come back and when the refund follows; the
// page receipt and the email print the same words.
func returnText(f flow, o *orderView) []string {
	if o.Method == methodDigital {
		return []string{"We refund within 14 days, to your card."}
	}
	back := "Please send the items back within 14 days. We will email you the return address."
	if f.ReturnAddress != "" {
		back = "Please send the items back within 14 days to " + f.ReturnAddress + "."
	}
	refund := "We refund within 14 days of receiving them, to your card."
	if o.Method == methodCollection {
		refund = "We refund within 14 days of receiving them back."
	}
	return []string{back, refund}
}

// appendBlock adds a block after the existing ones unless one with the id is there.
func appendBlock(p sdk.PageContext, typ, id string, content map[string]any) sdk.PageContext {
	for _, b := range p.Blocks {
		if b.ID == id {
			return p
		}
	}
	p.Blocks = append(append([]sdk.Block(nil), p.Blocks...), sdk.Block{ID: id, Type: typ, Content: content})
	return p
}
