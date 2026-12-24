package main

import (
	"strconv"
	"strings"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// priceBudget is how long the cart page reads product entries; the hook may
// run 2 s. A line whose entry was not read in time shows no price.
const priceBudget = 1500 * time.Millisecond

// cartPage fills the cart page: the lines priced from their entries, the
// subtotal and the note. A visitor without a cart sees the empty notice. It
// reads and never writes; a host error leaves the page as it was.
func cartPage(p sdk.PageContext) sdk.PageContext {
	s, err := readSettings()
	if err != nil {
		return p
	}
	p, msg := takeMessage(restoreCart(p))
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
	var b basket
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
		if code == "" {
			v, _ := resolveVariant(products[l.ProductID], l.VariantKey)
			v.Price = line.Unit
			b.Lines = append(b.Lines, basketLine{l, products[l.ProductID], v})
			b.Items += line.Unit * int64(line.Qty)
		}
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
	cart, off := discountView(id, b, s.Currency)
	for k, v := range cart {
		c[k] = v
	}
	for k, v := range giftCardView(id, subtotal-off, s.Currency) {
		c[k] = v
	}
	if threshold, zone, ok := homeZoneFreeOver(); ok {
		if gap, open := cartmath.Gap(subtotal-off, threshold, true); open {
			c["gap_text"] = gapText(gap, zone, s.Currency)
		}
	}
	if p.Query[qCode] != "" {
		c["code_message"] = codeMessage(p.Query[qCode])
	}
	return placeBlock(p, secLines, c)
}

// codeMessage is the fixed text of the ?code= answer of POST /discount; one
// text for every refusal.
func codeMessage(answer string) string {
	switch answer {
	case codeRemoved:
		return "Code removed."
	case codeRefused:
		return "That code is not valid for this cart."
	}
	return ""
}

// discountView prices the cart's stored code and the automatic offers for the
// page: the template keys and the items discount. The page fails open: a read
// error shows no discount (plan D16).
func discountView(id string, b basket, cur string) (map[string]any, int64) {
	out := map[string]any{}
	f, err := readFlow()
	if err != nil || !f.DiscountCodes {
		return out, 0
	}
	out["code_box"] = true
	code, err := loadCartCode(id)
	if err != nil {
		return out, 0
	}
	ap, codeOK, err := discountFor(f, b, code, now(), lazyVisitor())
	if err != nil {
		return out, 0
	}
	if code != "" {
		out["code"] = code
		switch {
		case !codeOK:
			out["code_text"] = code + " does not apply to this cart"
		case strings.EqualFold(ap.Discount.Code, code):
			out["code_text"] = code + " applied"
			if ap.Discount.Title != "" {
				out["code_text"] = code + " applied: " + ap.Discount.Title
			}
		default:
			out["code_text"] = code + " saved: a better offer applies"
		}
	}
	if ap.Off > 0 {
		out["discount_label"] = discountName(ap.Discount)
		out["discount_text"] = "-" + cartmath.Full(ap.Off, cur)
		out["total_text"] = cartmath.Full(b.Items-ap.Off, cur)
	}
	return out, ap.Off
}

// giftCardView prices the card applied to the cart on the total the page shows:
// the card row, what is left to pay and the balance after the order. A card
// that stopped being live, or one that pays nothing on this total, shows no
// row and the page offers the form again. The page only reads, and fails open.
func giftCardView(id string, total int64, cur string) map[string]any {
	out := map[string]any{}
	f, err := readFlow()
	if err != nil {
		return out
	}
	card, _, err := loadCartCard(id, cur)
	if err != nil || card == nil {
		return out
	}
	part, _ := cartmath.GiftPart(total, card.Balance, stripeMinCharge, f.taxMode() == taxStripe)
	if part <= 0 {
		return out
	}
	out["gc_label"] = "Gift card \u2022\u2022\u2022\u2022" + card.Last4
	out["gc_text"] = "-" + cartmath.Full(part, cur)
	out["gc_topay"] = cartmath.Full(total-part, cur)
	out["gc_after"] = "Card balance after this order: " + cartmath.Full(card.Balance-part, cur)
	return out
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
		row["name"], row["label"], row["price_text"] = "This item", "This item", "No longer available"
		return row, cartmath.Line{}, code
	default:
		row["name"], row["label"], row["price_text"] = "This item", "This item", "Price not available right now"
		return row, cartmath.Line{}, "error"
	}
	price, ok := linePrice(v, l)
	if !ok {
		row["name"], row["label"], row["price_text"] = "This item", "This item", messageFor("pwyw", 0)
		return row, cartmath.Line{}, "pwyw"
	}
	v.Price = price
	step := pr.Rules.Step
	row["ok"] = true
	row["name"] = pr.Name
	row["variant_label"] = v.Label
	// label names the line for the buttons that act on it.
	row["label"] = pr.Name
	if v.Label != "" {
		row["label"] = pr.Name + ", " + v.Label
	}
	row["price_text"] = cartmath.Full(v.Price, cur)
	row["price_updated"] = l.PriceSeen != v.Price
	row["minus_qty"], row["plus_qty"] = l.Qty-step, l.Qty+step
	row["minus_disabled"] = l.Qty-step < max(step, 1)
	row["plus_disabled"] = l.Qty+step > cartmath.LineCap(step)
	return row, cartmath.Line{Unit: v.Price, Qty: l.Qty, OK: true}, ""
}
