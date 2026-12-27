package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// offeredTiers is what a visitor can buy now, in sort order. Archived tiers,
// tiers without a price and founding tiers at their cap are left out. It is
// shared by the pricing section and the access gate.
func offeredTiers() ([]tier, error) {
	tiers, err := listTiers(false)
	if err != nil {
		return nil, err
	}
	var out []tier
	for _, t := range tiers {
		if t.Monthly == nil && t.Quarterly == nil && t.Annual == nil {
			continue
		}
		if t.Founding && t.FoundingCap != nil {
			taken, err := foundingTaken(t.Slug)
			if err != nil {
				return nil, err
			}
			if taken >= *t.FoundingCap {
				continue
			}
		}
		out = append(out, t)
	}
	return out, nil
}

// pricingContent is the members_pricing section: the offered tiers. It is nil
// when the tiers cannot be read, so the page stays as it was.
func pricingContent(sess *session, from string, s settings) map[string]any {
	tiers, err := offeredTiers()
	if err != nil {
		logWarn("pricing: tiers " + hostCode(err))
		return nil
	}
	out := []map[string]any{}
	var first *tier
	firstPay := ""
	annualOnly, invoiceAny, quarterAny, monthAny, yearAny := len(tiers) > 0, false, false, false, false
	for _, t := range tiers {
		if first == nil {
			f := t
			first = &f
		}
		quarterAny = quarterAny || t.Quarterly != nil
		monthAny = monthAny || t.Monthly != nil
		yearAny = yearAny || t.Annual != nil
		card := tierCard(t)
		if t.household() {
			// A household tier is joined from the account page, where the people are added.
			href := pathAccount + "?join=" + t.Slug
			if sess == nil {
				href = "/signin?join=1&from=" + url.QueryEscape(href)
			}
			card["household_href"] = href
		} else {
			if firstPay == "" {
				firstPay = t.Slug
			}
		}
		if card["invoice"] == true {
			invoiceAny = true
		}
		annualOnly = annualOnly && t.Monthly == nil && t.Quarterly == nil
		out = append(out, card)
	}
	c := map[string]any{"first_pay": firstPay, "all_household": len(tiers) > 0 && firstPay == "", "payments_ready": s.stripeReady(), "email_needed": sess == nil, "tiers": out, "show_free": s.freeSignup(), "annual_only": annualOnly}
	for _, card := range out {
		if card["delivery"] != nil || card["pickup"] != nil || card["confirm"] != nil {
			c["fulfil"] = true
		}
	}
	if quarterAny {
		// The periods some tier sells; a tier without the chosen one shows
		// (and is charged at) its own period.
		c["quarter"] = map[string]any{"month": monthAny, "year": yearAny, "single": !monthAny && !yearAny}
		for i, t := range tiers {
			card := out[i]
			own := card["monthly"]
			switch {
			case t.Quarterly != nil:
				own = shortAmount(*t.Quarterly, t.Currency) + " every 3 months"
				card["quarterly"] = own
			case t.Monthly != nil:
				card["quarterly"] = card["monthly"]
			default:
				own, card["quarterly"] = card["annual"], card["annual"]
			}
			if t.Monthly == nil {
				card["monthly"] = own
			}
			if t.Annual == nil {
				card["annual"] = own
			}
		}
	}
	if invoiceAny && s.stripeReady() {
		list := make([]map[string]any, 0, len(countries))
		for _, k := range countries {
			list = append(list, map[string]any{"code": k.Code, "name": k.Name})
		}
		c["invoice_form"] = map[string]any{"countries": list, "days": s.invoiceDays()}
	}
	// The first listed tier is the pre-selected one: its after-trial price is the footnote.
	if first != nil && first.TrialDays > 0 && first.Annual != nil {
		c["then"] = "Then " + shortAmount(*first.Annual, first.Currency) + " a year."
	}
	if p := pathOrEmpty(from); p != "" {
		c["from"] = p
	} else {
		c["from"] = "/"
	}
	return c
}

// tierCard is one tier as the pricing section prints it.
func tierCard(t tier) map[string]any {
	monthly, annual := "Annual only", "Monthly only"
	if t.Monthly != nil {
		monthly = shortAmount(*t.Monthly, t.Currency) + " a month"
	}
	if t.Annual != nil {
		annual = shortAmount(*t.Annual, t.Currency) + " a year (" + shortAmount(*t.Annual/12, t.Currency) + " a month)"
	}
	c := map[string]any{"slug": t.Slug, "name": t.Name, "monthly": monthly, "annual": annual}
	if t.Annual != nil {
		c["per_year"] = shortAmount(*t.Annual, t.Currency) + " per year"
	}
	if t.ConfirmText != "" {
		c["confirm"] = t.ConfirmText
	}
	if t.IncludesDelivery {
		c["delivery"] = true
		var where []string
		for _, code := range t.DeliveryCountries {
			if name, ok := countryName(code); ok {
				where = append(where, name)
			}
		}
		c["delivery_where"] = strings.Join(where, ", ")
	}
	if t.PickupAllowed {
		c["pickup"] = true
		c["pickup_text"] = t.PickupText
	}
	if t.household() {
		c["household"] = true
		if t.Pricing == pricingFamily && t.MaxAdults != nil {
			c["adults"] = "Up to " + strconv.Itoa(*t.MaxAdults) + " adults"
		}
	}
	if _, ok := t.priceFor("year"); ok && t.InvoiceAllowed && !t.household() {
		c["invoice"] = true
	}
	if t.TrialDays > 0 {
		c["trial"] = strconv.Itoa(t.TrialDays) + " days free"
		if t.TrialDays == 1 {
			c["trial"] = "1 day free"
		}
	}
	if month, day, ok := t.renewal(); ok {
		at := now()
		fp := renewalAt(month, day, at)
		end := fp.End.Format("2 January 2006")
		if t.Annual != nil {
			// The date the member is charged: the anchor, which in the
			// free window comes before End.
			charged := fp.Anchor
			if charged.IsZero() {
				charged = fp.End
			}
			c["renews"] = "Next renewal: " + charged.Format("2 January 2006")
		}
		if t.InstalmentsEndAtRenewal && t.Monthly != nil {
			c["instalments"] = fmt.Sprintf("Or pay monthly: %d payments, the last before %s", instalmentCount(day, at, fp.End), end)
		}
	}
	var benefits []string
	for _, line := range strings.Split(t.Benefits, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			benefits = append(benefits, line)
		}
	}
	if len(benefits) > 0 {
		c["benefits"] = benefits
	}
	return c
}

// invoiceNotices are the lines under the invoice form for the e query value.
var invoiceNotices = map[string]string{
	"vat":            "Check the VAT number and try again.",
	"invoice":        "The invoice could not be sent. Please try again in a moment.",
	"fields":         "Fill in the invoice details and tick the box to agree.",
	"invoice_tier":   "That plan cannot be paid by invoice. Choose another plan or pay by card.",
	"invoice_people": "Add the people on this membership on your account page first.",
}

// invoiceNotice adds the outcome of an invoice request to the invoice form of
// the pricing content: an error line for e, or the sent state for
// sent=invoice with the address the link went to, read back through the nonce
// cookie. Nothing happens when the page has no invoice form.
func invoiceNotice(c map[string]any, q map[string]string, sentNonce string) {
	f, ok := c["invoice_form"].(map[string]any)
	if !ok {
		return
	}
	if line := invoiceNotices[q["e"]]; line != "" {
		f["error"] = line
	}
	if q["sent"] == "invoice" {
		f["sent"] = true
		if a := sentTo(sentNonce); a != "" {
			f["sent_to"] = a
		}
	}
}
