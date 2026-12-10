package main

import (
	"strconv"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// priceBudget is how long the cart page reads product entries; the hook may
// run 2 s. A line whose entry was not read in time shows no price.
const priceBudget = 1500 * time.Millisecond

// homeZoneFreeOver is the free-delivery threshold of the shop's home zone and
// the zone's name. Zones arrive with the checkout part, which wires it; until
// then no gap line is shown.
func homeZoneFreeOver() (threshold int64, zoneName string, ok bool) { return 0, "", false }

// cartPage fills the cart page: the lines priced from their entries, the
// subtotal and the note. A visitor without a cart sees the empty notice. It
// reads and never writes; a host error leaves the page as it was.
func cartPage(p sdk.PageContext) sdk.PageContext {
	s, err := readSettings()
	if err != nil {
		return p
	}
	p, msg := takeMessage(p)
	id, live, err := liveCart(p.Cookies[cookieCart])
	if err != nil {
		return p
	}
	var lines []cartLine
	if live {
		if lines, err = loadLines(id); err != nil {
			return p
		}
	}
	if len(lines) == 0 {
		return emptyCart(p, msg)
	}
	// A failed note read must not hide the lines: the page shows no note.
	note, _ := loadNote(id)

	deadline := now().Add(priceBudget)
	products := map[string]product{}
	codes := map[string]string{}
	rows := make([]map[string]any, 0, len(lines))
	priced := make([]cartmath.Line, 0, len(lines))
	for _, l := range lines {
		if _, seen := codes[l.ProductID]; !seen {
			if now().After(deadline) {
				codes[l.ProductID] = "error"
			} else {
				products[l.ProductID], codes[l.ProductID] = getProduct(l.ProductID, s.Currency)
			}
		}
		row, line, code := lineView(l, products[l.ProductID], codes[l.ProductID], s.Currency)
		rows = append(rows, row)
		priced = append(priced, line)
		if code == "error" && msg == "" {
			msg = messageFor("error", 0)
		}
	}
	subtotal := cartmath.Subtotal(priced)
	c := map[string]any{
		"count_text":    countText(lines),
		"lines":         rows,
		"subtotal_text": cartmath.Full(subtotal, s.Currency),
		"note":          note,
		"message":       msg,
	}
	if threshold, zone, ok := homeZoneFreeOver(); ok {
		if gap, open := cartmath.Gap(subtotal, threshold, true); open {
			c["gap_text"] = gapText(gap, zone, s.Currency)
		}
	}
	return placeBlock(p, secLines, c)
}

func emptyCart(p sdk.PageContext, msg string) sdk.PageContext {
	text := "Your cart is empty."
	if msg != "" {
		text = msg + " " + text
	}
	return placeBlock(p, secNotice, map[string]any{"text": text, "link": pathShop, "link_text": "Browse the shop."})
}

func countText(lines []cartLine) string {
	n := 0
	for _, l := range lines {
		n += l.Qty
	}
	if n == 1 {
		return "Your cart · 1 item"
	}
	return "Your cart · " + strconv.Itoa(n) + " items"
}

func gapText(gap int64, zone, cur string) string {
	text := cartmath.Short(gap, cur) + " more for free "
	if zone != "" {
		text += zone + " "
	}
	return text + "delivery"
}

// lineView prices one stored line from its entry. code is "" for a line that
// can be sold, "gone" for a product or variant that no longer exists and
// "error" for an entry that could not be read; those two are left out of the
// total.
func lineView(l cartLine, pr product, code, cur string) (map[string]any, cartmath.Line, string) {
	row := map[string]any{"product_id": l.ProductID, "variant": l.VariantKey, "qty": l.Qty}
	var v variant
	if code == "" {
		v, code = resolveVariant(pr, l.VariantKey)
		if code != "" {
			code = "gone"
		}
	}
	switch code {
	case "":
	case "gone":
		row["name"], row["price_text"] = "This item", "No longer available"
		return row, cartmath.Line{}, code
	default:
		row["name"], row["price_text"] = "This item", "Price not available right now"
		return row, cartmath.Line{}, "error"
	}
	step := pr.Rules.Step
	row["ok"] = true
	row["name"] = pr.Name
	row["variant_label"] = v.Label
	row["price_text"] = cartmath.Full(v.Price*int64(l.Qty), cur)
	row["price_updated"] = l.PriceSeen != v.Price
	row["minus_qty"], row["plus_qty"] = l.Qty-step, l.Qty+step
	row["minus_disabled"] = l.Qty-step < max(step, 1)
	row["plus_disabled"] = l.Qty+step > cartmath.LineCap(step)
	return row, cartmath.Line{Unit: v.Price, Qty: l.Qty, OK: true}, ""
}
