package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

const testModeText = "Test mode: no real payments."

// backToCart is the notice a checkout page shows when there is nothing to pay
// for: the text and a link to the cart.
func backToCart(p sdk.PageContext, text string) sdk.PageContext {
	return placeBlock(p, secNotice, map[string]any{"text": text, "link": pathCart, "link_text": "Back to your cart."})
}

// checkoutPage fills step 1 of 2 of /checkout: country, the ways to receive
// the order, the region, the ticks and the totals. It reads and never writes,
// never calls Stripe, and a host error leaves the page as it was.
func checkoutPage(p sdk.PageContext) sdk.PageContext {
	f, err := readFlow()
	if err != nil {
		return p
	}
	p, code, msg := takeMessageCode(p)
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
	b, rf := loadBasket(lines, f.Currency)
	if rf.Code != "" {
		text := messageFor(rf.Code, rf.N)
		if msg != "" {
			text = msg + " " + text
		}
		return backToCart(p, text)
	}
	// The page fails open: a discount read error shows the prices without it.
	who := lazyVisitor()
	_ = cartDiscount(f, &b, id, who)
	zs, err := loadZones()
	if err != nil {
		return p
	}
	pickups, err := loadPickups()
	if err != nil {
		return p
	}
	stored, err := cartCountry(id)
	if err != nil {
		return p
	}
	country := chooseCountry(f, zs, stored)
	cur := f.Currency

	c := map[string]any{
		"message":       msg,
		"ticks_invalid": code == "ticks",
		"test_mode":     f.testMode(),
		"terms_path":    f.TermsPath,
	}
	if v := who(); v.identified() && v.Email != "" {
		c["account_email"] = v.Email
	}
	digital := b.digitalOnly()
	if !digital {
		c["countries"] = countryOptions(zs, country)
	}
	if b.hasDigital() && f.withdrawalOn() {
		c["consent_digital"] = map[string]any{
			"name":    fieldConsentDigital,
			"text":    fmt.Sprintf("Start my download now. I understand I lose my %d-day right to withdraw once the download starts.", f.WithdrawalDays),
			"invalid": code == "consent",
		}
	}
	var methods []map[string]any
	var first *choice
	if digital {
		c["digital_only"] = "Nothing to deliver: download after payment."
		first = &choice{Method: methodDigital}
	} else if z, ok := zoneFor(zs, country); ok && !b.PickupOnly {
		var hidden int64
		lastLocal := -1
		for _, r := range z.Rates {
			if !cartmath.Offered(r, basketBasis(b), "", false) {
				if len(r.Postcodes) > 0 && (hidden == 0 || r.MinOrder < hidden) {
					hidden = r.MinOrder
				}
				continue
			}
			amount := cartmath.RateAmount(r, basketBasis(b))
			if b.Applied.FreeShipping {
				amount = 0
			}
			value := "rate:" + strconv.FormatInt(z.ID, 10) + ":" + r.Key
			m := map[string]any{"value": value, "name": r.Name, "price_text": priceText(amount, cur),
				"detail": strings.Join(nonEmpty(daysText(r), postcodesText(r)), ", ")}
			methods = append(methods, m)
			if len(r.Postcodes) > 0 {
				lastLocal = len(methods) - 1
			}
			if first == nil {
				first = &choice{Method: methodDelivery, Zone: &z, Rate: r}
			}
		}
		if hidden > 0 {
			c["delivery_hint"] = "Local delivery from " + cartmath.Full(hidden, cur)
		}
		if lastLocal >= 0 {
			methods[lastLocal]["postcode_after"] = true
		}
		if opts := regionOptions(choice{Zone: &z}, country); len(opts) > 0 && len(methods) > 0 {
			rows := make([]map[string]any, len(opts))
			for i, o := range opts {
				rows[i] = map[string]any{"value": o.Value, "label": o.Label}
			}
			c["regions"] = rows
			methods[len(methods)-1]["region_after"] = true
		}
	} else if b.PickupOnly {
		c["delivery_note"] = "Something in your cart can only be collected, so delivery is not offered."
	} else {
		c["delivery_note"] = "We do not deliver to this country yet."
	}
	for _, pk := range pickups {
		if digital {
			break
		}
		detail := strings.Join(nonEmpty(pk.Address, pk.ReadyText), ", ")
		methods = append(methods, map[string]any{"value": "pickup:" + strconv.FormatInt(pk.ID, 10), "name": "Collect from " + pk.Name, "price_text": "free", "detail": detail})
		if first == nil {
			first = &choice{Method: methodCollection, Pickup: &pk}
		}
	}
	if len(methods) > 0 {
		methods[0]["checked"] = true
	}
	c["methods"] = methods
	var ticks []map[string]any
	for i, text := range b.Confirms {
		ticks = append(ticks, map[string]any{"name": fieldConfirm + strconv.Itoa(i), "text": text})
	}
	c["ticks"] = ticks
	c["review_tick"] = f.ReviewRequests == "opt_in"
	c["news_tick"] = f.NewsletterTick
	if first != nil {
		var table cartmath.TaxTable
		if f.taxMode() == taxTable {
			table, _, _ = loadTaxTable(f) // a read error leaves the tax out of the line
		}
		region, regionOpen := pageRegion(first, table, country)
		c["total_text"] = totalText(b, first, f, table, country, region, regionOpen, cur)
	}
	return placeBlock(p, secCheckout, c)
}

// pageRegion is the region the checkout page can price with: the only option
// of the zone's region select. open is true when the buyer still has to pick
// a region and the tax table has region rates for the country, so the page
// cannot know the tax.
func pageRegion(c *choice, table cartmath.TaxTable, country string) (region string, open bool) {
	if c.Method != methodDelivery {
		return "", false
	}
	opts := regionOptions(*c, country)
	switch {
	case len(opts) == 1:
		return opts[0].Value, false
	case len(opts) > 1:
		return "", table.HasRegionRow(country)
	}
	return "", false
}

// totalText is the totals line for the method shown selected: items,
// delivery, tax when it is added on top, total, and the tax part of the total
// or a note that Stripe works it out.
func totalText(b basket, c *choice, f flow, table cartmath.TaxTable, country, region string, regionOpen bool, cur string) string {
	if c.Method != methodDelivery {
		country = f.Country
	}
	pr := priceOrder(f, b, *c, table, country, region)
	text := "Items " + cartmath.Full(b.Items, cur)
	if b.Discount > 0 {
		text += " · " + discountName(b.Applied.Discount) + " -" + cartmath.Full(b.Discount, cur)
	}
	if c.Method == methodDelivery {
		if b.Applied.FreeShipping {
			text += " · Free delivery (" + discountName(b.Applied.Discount) + ")"
		} else {
			text += " · Delivery " + cartmath.Full(pr.Shipping, cur)
		}
	}
	if regionOpen && f.taxMode() == taxTable {
		// the rate depends on the region the buyer picks next
		if f.InclTax {
			return text + " · Total " + cartmath.Full(pr.Total, cur) + " · Tax depends on the region"
		}
		return text + " · Tax and total calculated once you choose a region"
	}
	exclusive := f.taxMode() == taxTable && !f.InclTax && pr.Tax > 0
	if exclusive {
		text += " · Tax " + cartmath.Full(pr.Tax, cur)
	}
	text += " · Total " + cartmath.Full(pr.Total, cur)
	switch {
	case f.taxMode() == taxStripe:
		text += " · Tax calculated at payment"
	case !exclusive && pr.Tax > 0:
		text += " (incl. VAT " + cartmath.Full(pr.Tax, cur) + ")"
	}
	return text
}

// discountName is how the buyer sees a discount: its code, else its title.
func discountName(d cartmath.Discount) string {
	switch {
	case d.Code != "":
		return d.Code
	case d.Title != "":
		return d.Title
	}
	return "Discount"
}

func priceText(amount int64, cur string) string {
	if amount == 0 {
		return "free"
	}
	return cartmath.Full(amount, cur)
}

// daysText is the delivery estimate of a rate: "2-3 working days".
func daysText(r cartmath.Rate) string {
	switch {
	case r.DaysMin < 1 || r.DaysMax < r.DaysMin:
		return ""
	case r.DaysMax == 1:
		return "next working day"
	case r.DaysMin == r.DaysMax:
		return strconv.Itoa(r.DaysMax) + " working days"
	}
	return strconv.Itoa(r.DaysMin) + "-" + strconv.Itoa(r.DaysMax) + " working days"
}

func nonEmpty(list ...string) []string {
	var out []string
	for _, s := range list {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

// countryOptions lists the countries the active zones serve, once each, with
// the chosen one marked.
func countryOptions(zs []zone, chosen string) []map[string]any {
	var out []map[string]any
	seen := map[string]bool{}
	for _, z := range zs {
		for _, cc := range z.Countries {
			if !seen[cc] {
				seen[cc] = true
				out = append(out, map[string]any{"value": cc, "label": cc, "selected": cc == chosen})
			}
		}
	}
	return out
}

// payPage fills step 2 of 2 of /checkout (?step=pay&t=): the stored order, the
// time left on the hold and the link to Stripe's page. It never calls Stripe:
// the link is the session URL stored with the order.
func payPage(p sdk.PageContext) sdk.PageContext {
	f, err := readFlow()
	if err != nil {
		return p
	}
	p, msg := takeMessage(p)
	o, err := loadOrderByToken(p.Query[qT])
	if err != nil {
		return p
	}
	if o == nil {
		return backToCart(p, "We could not find this payment.")
	}
	cur := o.Currency
	c := map[string]any{"message": msg, "test_mode": f.testMode(), "token": o.Token}
	switch o.Status {
	case "pending", "expired":
	case "cancelled", "refunded":
		return backToCart(p, "This order is no longer open.")
	default:
		c["paid_link"] = orderPath(o.Token)
		return placeBlock(p, secPay, c)
	}
	var rows []map[string]any
	for _, l := range o.Lines {
		name := l.Name
		if l.VariantLabel != "" {
			name += ", " + l.VariantLabel
		}
		rows = append(rows, map[string]any{"name": name + " × " + strconv.Itoa(l.Qty), "amount_text": cartmath.Full(l.Unit*int64(l.Qty), cur)})
	}
	if name, amount, ok := o.discountRow(); ok {
		rows = append(rows, map[string]any{"name": name, "amount_text": amount})
	}
	label := o.RateName
	if o.Method == methodCollection {
		label = "Collect from " + o.Pickup.Name
	}
	rows = append(rows, map[string]any{"name": label, "amount_text": priceText(o.ShippingTotal, cur)})
	c["total_text"] = cartmath.Full(o.Total, cur)
	pay := o.Total
	if o.GiftcardTotal > 0 {
		rows = append(rows, map[string]any{"name": "Gift card", "amount_text": "-" + cartmath.Full(o.GiftcardTotal, cur)})
		c["total_label"], c["total_text"], pay = "To pay", cartmath.Full(o.toPay(), cur), o.toPay()
	}
	c["rows"] = rows
	if o.HoldState == "held" && o.Status == "pending" && o.HoldUntil.After(now()) && checkoutURLOK(o.SessionURL) {
		c["pay_url"] = o.SessionURL
		c["pay_text"] = "Pay " + cartmath.Full(pay, cur) + " with Stripe"
		c["hold_text"] = holdText(o.HoldUntil.Sub(now()))
	} else if o.HoldState == "held" && o.Status == "pending" && o.HoldUntil.After(now()) && o.SessionURL == "" {
		// A submit that ran at the same time is still opening the session.
		c["preparing"] = true
		c["hold_text"] = "Preparing payment, refresh in a moment."
	} else {
		c["restart"] = true
		c["hold_text"] = "Your hold on these items has ended. Start the payment again to hold them once more."
	}
	return placeBlock(p, secPay, c)
}

// holdText is the minutes left on a hold (D11: no clock time).
func holdText(left time.Duration) string {
	m := int((left + time.Minute - 1) / time.Minute)
	if m <= 1 {
		return "Your items are held for you for another minute."
	}
	return "Your items are held for you for another " + strconv.Itoa(m) + " minutes."
}
