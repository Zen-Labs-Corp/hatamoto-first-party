package main

import (
	"strings"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

const (
	// fieldPostcode is the postcode a buyer types for a local delivery rate.
	fieldPostcode = "postcode"
	// maxPostcodeInput caps the postcode a form sends, in runes.
	maxPostcodeInput = 20
)

// itemsBasis is the value shipping rates and free_over are priced on: the
// items after the discount (plan D14).
func itemsBasis(b basket) int64 { return b.Items - b.Discount }

// basketBasis is what a rate is priced on for a live basket: the items value
// and the weight of every line (a missing weight counts 0). A gift card line
// counts for neither.
func basketBasis(b basket) cartmath.Basis {
	var w int64
	for _, l := range b.Lines {
		if l.V.giftCard() {
			continue
		}
		_, g := l.P.lineFacts(l.Line.VariantKey)
		w += int64(g) * int64(l.Line.Qty)
	}
	return cartmath.Basis{Items: itemsBasis(b) - b.giftValue(), WeightG: w}
}

// orderBasis is the same for a stored order, from its stored lines.
func orderBasis(o *orderView) cartmath.Basis {
	b := cartmath.Basis{Items: o.ItemsTotal - o.DiscountTotal}
	for _, l := range o.Lines {
		if o.giftLine(l.Pos) {
			continue
		}
		b.WeightG += int64(l.WeightG) * int64(l.Qty)
	}
	return b
}

// postcodeRefused reports that a delivery choice failed only for its postcode:
// the minimum order is reached, the postcode is missing or does not match.
func postcodeRefused(c choice, b basket, postcode string) bool {
	if c.Method != methodDelivery {
		return false
	}
	basis := basketBasis(b)
	return cartmath.Offered(c.Rate, basis, postcode, false) && !cartmath.Offered(c.Rate, basis, postcode, true)
}

// priced is what an order costs: the delivery, the tax the order stores and
// the total to pay.
type priced struct{ Shipping, Tax, Total int64 }

// priceOrder prices a basket for a choice, after the discount in b.Applied
// (free shipping zeroes the delivery rate, table tax is taken on the net lines; a gift card line carries no tax). Tax by mode: flat is the one rate
// of 0.1; table looks every line up (the class of its variant) at the place
// and adds the tax to the total only when prices exclude tax; stripe is 0,
// Stripe computes it. country and region are the place of delivery (the shop
// country for a collection). A place missing from the table has no tax.
func priceOrder(f flow, b basket, c choice, t cartmath.TaxTable, country, region string) priced {
	var ship int64
	if c.Method == methodDelivery && !b.Applied.FreeShipping {
		ship = cartmath.RateAmount(c.Rate, basketBasis(b))
	}
	items := itemsBasis(b)
	p := priced{Shipping: ship, Total: items + ship}
	switch f.taxMode() {
	case taxFlat:
		p.Tax = taxIncluded(f, p.Total-b.giftValue())
	case taxTable:
		lines := make([]cartmath.TaxLine, 0, len(b.Lines)+1)
		for i, l := range b.Lines {
			var bp int64
			if !l.V.giftCard() {
				bp, _ = t.Lookup(country, region, l.P.taxClass(l.Line.VariantKey))
			}
			amount := l.V.Price * int64(l.Line.Qty)
			if len(b.Applied.Alloc) == len(b.Lines) {
				amount -= b.Applied.Alloc[i]
			}
			lines = append(lines, cartmath.TaxLine{Amount: amount, BP: bp})
		}
		lines = append(lines, cartmath.TaxLine{Amount: ship, BP: t.ShippingBP(country, region)})
		p.Tax = cartmath.SumTax(cartmath.LineTaxes(lines, f.InclTax))
		if !f.InclTax {
			p.Total += p.Tax
		}
	}
	return p
}

// postcodesText names the postcodes of a local rate: "Postcodes LS1, LS2 only",
// the first five and "..." when there are more.
func postcodesText(r cartmath.Rate) string {
	if len(r.Postcodes) == 0 {
		return ""
	}
	list := strings.Join(r.Postcodes[:min(5, len(r.Postcodes))], ", ")
	if len(r.Postcodes) > 5 {
		list += "..."
	}
	return "Postcodes " + list + " only"
}
