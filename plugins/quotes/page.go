package main

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	quotePath     = "/quote"
	quoteBlockID  = "quotes-main"
	quoteAnchor   = "quotes"
	quoteSection  = "quotes_quote"
	payLinkMargin = reuseSessionLeft
)

// pageFilter fills the quote page, the coverage page and the date sections. Every other page
// returns at once, before any host call. It never fails a render: a host error or a panic leaves the
// page as it was.
func pageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = p, nil
		}
	}()
	switch p.Path {
	case quotePath:
		return quotePage(p), nil
	case coveragePath:
		return coveragePage(p), nil
	}
	return datesFilter(p), nil
}

// placeBlock puts the section in the block whose anchor is "quotes", or at the
// end of the page when the page has none.
func placeBlock(p sdk.PageContext, typ string, content map[string]any) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		if b.Fields["anchor"] == quoteAnchor {
			blocks[i] = sdk.Block{ID: b.ID, Type: typ, Title: b.Title, Content: content}
			p.Blocks = blocks
			return p
		}
	}
	p.Blocks = append(blocks, sdk.Block{ID: quoteBlockID, Type: typ, Content: content})
	return p
}

// quotePage reads the quote the token names and shows it. A host failure
// returns the page unchanged.
func quotePage(p sdk.PageContext) sdk.PageContext {
	token := p.Query["t"]
	if !validTokenShape(token) {
		return placeBlock(p, quoteSection, badLinkContent())
	}
	cq, err := loadClient(token)
	if err != nil {
		return p
	}
	if cq == nil {
		return placeBlock(p, quoteSection, badLinkContent())
	}
	s, err := loadSettings()
	if err != nil {
		return p
	}
	if err := attachHold(cq, s); err != nil {
		return p
	}
	view := cq.Latest
	if v, err := strconv.Atoi(p.Query["v"]); err == nil && v > 0 && v != cq.Latest.Version {
		old, err := loadSentVersion(cq.ID, v)
		if err != nil {
			return p
		}
		if old != nil {
			view = old
		}
	}
	state := p.Query["s"]
	if !pageStates[state] {
		state = ""
	}
	return placeBlock(p, quoteSection, quoteContent(cq, s, token, state, view, now(), siteZone()))
}

// badLinkContent is shown for a link that names no quote.
func badLinkContent() map[string]any {
	return map[string]any{"state": "bad_link", "banner_title": "This link does not work",
		"banner_text": "The link is incomplete or no longer valid. Please use the link in the email we sent you, or contact us."}
}

var banners = map[string][2]string{
	"quote":     {"", "Tick any extras you want, then accept the quote."},
	"accept":    {"Accept this quote", "Check the details below and type your name to accept."},
	"ask":       {"Ask for a change", "Tell us what you would like changed and we will get back to you."},
	"decline":   {"Decline this quote", "Sorry it was not right this time. Tell us why if you like."},
	"asked":     {"Thank you, we have your question", "We will get back to you about the quote."},
	"declined":  {"You declined this quote", "Thank you for letting us know."},
	"expired":   {"This quote has expired", "The quote ran out."},
	"closed":    {"This quote is closed", "It can no longer be accepted."},
	"accepted":  {"Quote accepted", "You're booked in."},
	"paid_wait": {"Thank you, we are confirming your payment", "This can take a moment. Reload this page shortly."},
	"pay":       {"One step left: pay the deposit", "Your quote is accepted once the deposit is paid."},
	"nopay":     {"We could not start the payment", "Please try again. Your acceptance is saved."},
	"superseded_view": {"There is a newer version of this quote",
		"This version can no longer be accepted. Open the current quote to continue."},
}

// quoteContent builds the Content map of the quote section from the quote, the
// settings and the page state. view is the version shown; when it is not the
// latest one the page only shows it and offers the current one. Every amount
// comes from the frozen version and the stored ticks, never from the request.
func quoteContent(cq *clientQuote, s settings, token, pageState string, view *quoteVersion, at time.Time, zone string) map[string]any {
	latest, acc := cq.Latest, cq.Acceptance
	superseded := view.Version != latest.Version
	ticks := effectiveTicks(view, acc)
	if superseded {
		ticks = effectiveTicks(view, nil)
	}
	t, err := clientTotals(view, ticks)
	if err != nil {
		return badLinkContent()
	}

	pay := payLink(cq, at)
	state := ""
	switch {
	case superseded:
		state = "superseded_view"
	case quoteAccepted(cq):
		state = "accepted"
	case cq.RequestStatus == "lost":
		switch {
		case cq.LostReason == "expired":
			state = "expired"
		case strings.HasPrefix(cq.LostReason, "Declined"):
			state = "declined"
		default:
			state = "closed"
		}
	case acc != nil && acc.State == "pending":
		switch {
		case pageState == "paid":
			state = "paid_wait"
		case pay != "":
			state = "pay"
		case pastValidUntil(latest.ValidUntil, at, zone):
			state = "expired"
		default:
			state = "nopay"
		}
	case pastValidUntil(latest.ValidUntil, at, zone):
		state = "expired"
	case pageState == "accept" || pageState == "ask" || pageState == "decline" || pageState == "asked":
		state = pageState
	default:
		state = "quote"
	}

	cur := view.Currency
	lines := make([]map[string]any, 0, len(view.Lines))
	hasOptional := false
	for _, l := range view.Lines {
		amount, _ := lineTotal(moneyLine{QtyH: l.QtyH, UnitPriceMinor: l.UnitPriceMinor})
		shown := clientMoney(amount, cur)
		if l.Optional {
			shown = "+" + shown
		}
		hasOptional = hasOptional || l.Optional
		qtyText := ""
		if l.QtyH > 0 && l.QtyH != 100 {
			qtyText = formatQty(l.QtyH) + " x " + clientMoney(l.UnitPriceMinor, cur)
		}
		lines = append(lines, map[string]any{"position": l.Position, "description": l.Description,
			"qty_text": qtyText, "amount": shown, "optional": l.Optional, "ticked": l.Optional && slices.Contains(ticks, l.Position)})
	}
	reasons := make([]map[string]any, len(declineReasons))
	for i, r := range declineReasons {
		reasons[i] = map[string]any{"value": r.Value, "label": r.Label}
	}

	hasDeposit := t.DepositMinor > 0
	c := map[string]any{
		"state": state, "ref": cq.Ref, "version": view.Version, "version_note": "version " + strconv.Itoa(view.Version),
		"valid_until": longDate(view.ValidUntil), "valid_short": shortDate(view.ValidUntil, "2 Jan"), "customer": cq.CustomerName, "postcode": cq.Postcode, "service": cq.Service,
		"lines": lines, "has_optional": hasOptional,
		"show_tax": view.TaxRateBP > 0, "subtotal": clientMoney(t.SubtotalMinor, cur), "tax": clientMoney(t.TaxMinor, cur),
		"tax_label": taxName + " " + formatBP(view.TaxRateBP), "total": clientMoney(t.TotalMinor, cur),
		"has_deposit": hasDeposit, "deposit_paid": acc != nil && acc.State == "accepted" && acc.PaidAt != "", "deposit": clientMoney(t.DepositMinor, cur), "balance": clientMoney(t.TotalMinor-t.DepositMinor, cur),
		"token": token, "form_version": strconv.Itoa(view.Version),
		"show_quote_form": state == "quote", "show_accept": state == "accept",
		"accept_label": "Accept quote", "notice": view.Notice, "terms": view.Terms, "early_start_text": "",
		"decline_reasons": reasons, "pay_amount": clientMoney(t.DepositMinor, cur), "retry": state == "nopay",
		"href_accept": quoteHref(token, "accept", 0), "href_ask": quoteHref(token, "ask", 0),
		"href_decline": quoteHref(token, "decline", 0), "href_current": quoteHref(token, "", 0),
		"typed_name": "", "accepted_at": "", "email": cq.CustomerEmail,
		"href_print": printHref(token), "old_version_note": "", "contact": "",
		"show_quote": state != "declined" && state != "expired" && state != "closed",
	}
	if view.PricesIncludeTax {
		c["tax_label"] = "Includes " + taxName + " " + formatBP(view.TaxRateBP)
	}
	if hasDeposit {
		c["accept_label"] = "Accept and pay " + clientMoney(t.DepositMinor, cur) + " deposit"
		text := "Deposit to book: "
		if view.DepositRule == "percent" && view.DepositPercent != nil {
			text += strconv.Itoa(*view.DepositPercent) + "%, "
		}
		text += clientMoney(t.DepositMinor, cur) + "."
		if view.ValidUntil != "" {
			text += " Price held until " + shortDate(view.ValidUntil, "2 January") + "."
		}
		c["deposit_text"] = text
	}
	if s.EarlyStartRequest {
		c["early_start_text"] = s.EarlyStartText
	}
	if state == "pay" {
		c["pay_href"] = pay
	}
	if state == "accepted" && acc != nil {
		c["typed_name"], c["accepted_at"] = acc.TypedName, acceptedAtText(acc.AcceptedAt, zone)
	}
	if superseded {
		c["old_version_note"] = "This is version " + strconv.Itoa(view.Version) + " of the quote."
	}
	if !c["show_quote"].(bool) {
		c["contact"] = "Questions? Reply to the email we sent you, or contact us."
	}
	title, text := banners[state][0], banners[state][1]
	if names := strings.Fields(cq.CustomerName); state == "accepted" && len(names) > 0 {
		text = "You're booked in, " + names[0] + "."
	}
	if state == "pay" && pageState == "cancel" {
		title, text = "Payment was not completed", "Your quote is accepted once the deposit is paid. You can pay again below."
	}
	if pageState == "holdshort" && (state == "pay" || state == "nopay") {
		title, text = "Your date hold is about to end", "Ask us to extend your hold before paying."
	}
	if pageState == "datetaken" && (state == "pay" || state == "nopay") {
		title, text = "This date is no longer free", "This date is no longer free; contact us."
	}
	c["banner_title"], c["banner_text"] = title, text
	if c["show_quote"] == true {
		c["heading"] = quoteHeading(cq)
	}
	c["review_label"] = "Accept this quote"
	holdContent(c, cq.Hold, at, zone)
	if cq.Hold != nil && cq.Hold.State == "held" && c["hold_text"] != nil {
		c["review_label"] = "Accept and secure the date"
	}
	return c
}

// quoteHeading names the event of a quote, "Saturday 12 June 2027, Space",
// or the quote itself when it has no date. The date of the hold stands in
// while the quote carries none.
func quoteHeading(cq *clientQuote) string {
	date, space := cq.EventDate, cq.EventSpace
	if date == "" && cq.Hold != nil {
		date, space = cq.Hold.Date, cq.Hold.ResourceName
	}
	if len(date) > 10 {
		date = date[:10]
	}
	day, err := time.Parse(dateLayout, date)
	if err != nil {
		return "Quote " + cq.Ref
	}
	h := day.Format("Monday 2 January 2006")
	if space != "" {
		h += ", " + space
	}
	return h
}

// payLink is the stored Checkout address of a pending session that has more
// than a few minutes left, "" when there is none to offer.
func payLink(cq *clientQuote, at time.Time) string {
	p := cq.Payment
	if p == nil || p.Status != "pending" || !checkoutURLOK(p.CheckoutURL) {
		return ""
	}
	exp, err := time.Parse(time.RFC3339Nano, p.ExpiresAt)
	if err != nil || !exp.After(at.Add(payLinkMargin)) {
		return ""
	}
	return p.CheckoutURL
}

// acceptedAtText writes a timestamp in the site time zone, as it came when it
// cannot be read.
func acceptedAtText(raw, zone string) string {
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return raw
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	return at.In(loc).Format("2 Jan, 15:04")
}
