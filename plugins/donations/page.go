package main

import (
	"net/url"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderPage, pageFilter) }

const (
	pathThanks     = "/donate/thanks"
	mainBlockID    = "donations-main"
	blockAnchor    = "donations"
	defaultHeading = "Make a gift"
	maxOtherAmount = 20

	msgForFallback = "This page cannot take gifts here, so your gift goes where most needed."
)

const giftBySessionSQL = `SELECT jsonb_build_object('status', status, 'checkout_url', checkout_url, 'amount_minor', amount_minor, 'currency', currency)
FROM gifts WHERE stripe_session_id = $1::text`

// pageFilter fills /donate, /donate/thanks and /donate/manage. Every other path returns at
// once, before any host call: the hook runs on every public page view. It never
// fails a render: a host error or a panic leaves the page as it was.
func pageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = p, nil
		}
	}()
	if p.Path != pathDonate && p.Path != pathThanks && p.Path != pathManage {
		return p, nil
	}
	s, ok := loadSettings()
	if !ok {
		return p, nil // fail open
	}
	switch p.Path {
	case pathThanks:
		return pageThanks(p, s), nil
	case pathManage:
		return pageManage(p, s), nil
	}
	return pageDonate(p, s), nil
}

// blockField reads a block's content key. The manifest asks for full blocks
// (render_page.full_blocks), which carry Content and no Fields, because the
// slim Fields never hold "heading". Fields is the fallback.
func blockField(b sdk.Block, key string) any {
	if v, ok := b.Content[key]; ok {
		return v
	}
	return b.Fields[key]
}

// placeBlock puts the donate_form section on the page: it replaces the block
// anchored "donations" and keeps its id and title, else it appends one block.
// The block's "heading" field, when set, is the section heading. p is not
// changed.
func placeBlock(p sdk.PageContext, content map[string]any) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	content["heading"] = defaultHeading
	content["h1"] = len(blocks) == 0 // the plugin owns the page heading when its block is the first section
	for i, b := range blocks {
		if blockField(b, "anchor") == blockAnchor {
			if h, ok := blockField(b, "heading").(string); ok && strings.TrimSpace(h) != "" {
				content["heading"] = h
			}
			content["h1"] = i == 0
			blocks[i] = sdk.Block{ID: b.ID, Type: "donate_form", Title: b.Title, Content: content}
			p.Blocks = blocks
			return p
		}
	}
	p.Blocks = append(blocks, sdk.Block{ID: mainBlockID, Type: "donate_form", Content: content})
	return p
}

// trustContent is what the trust line shows.
func trustContent(s settings) map[string]any {
	return map[string]any{"registered_number": s.RegisteredNumber, "nonprofit_status": s.NonprofitStatus}
}

// notice is a fixed message page with a link (the form page by default).
func notice(p sdk.PageContext, s settings, title, text, href, linkText string) sdk.PageContext {
	c := map[string]any{"view": "notice", "title": title, "text": text, "trust": trustContent(s)}
	if href != "" {
		c["href"], c["link_text"] = href, linkText
	}
	return placeBlock(p, c)
}

// pageDonate shows the gift form, or the way on to Stripe for a gift that is
// waiting for payment. It never calls Stripe.
func pageDonate(p sdk.PageContext, s settings) sdk.PageContext {
	if !s.stripeReady() {
		return placeBlock(p, map[string]any{"view": "closed", "trust": trustContent(s)})
	}
	if id := p.Query["session_id"]; id != "" {
		return pageResume(p, s, id)
	}
	return placeBlock(p, formContent(p, s))
}

// pageResume answers /donate?session_id=: continue to pay, done, or ended.
func pageResume(p sdk.PageContext, s settings, id string) sdk.PageContext {
	ended := func() sdk.PageContext {
		return notice(p, s, "This payment link has ended", "Please start again.", "", "")
	}
	if !idRe.MatchString(id) {
		return ended()
	}
	var g struct {
		Status      string `json:"status"`
		CheckoutURL string `json:"checkout_url"`
		AmountMinor int64  `json:"amount_minor"`
		Currency    string `json:"currency"`
	}
	if err := dbJSON(giftBySessionSQL, &g, id); err != nil {
		return ended()
	}
	switch {
	case g.Status == "pending" && checkoutURLOK(g.CheckoutURL):
		return placeBlock(p, map[string]any{"view": "continue", "pay_href": g.CheckoutURL,
			"amount_text": formatAmount(g.AmountMinor, g.Currency), "trust": trustContent(s)})
	case g.Status == "paid":
		return notice(p, s, "Your gift is complete", "Thank you for your gift.",
			pathThanks+"?"+url.Values{"session_id": {id}}.Encode(), "See your receipt details")
	}
	return ended()
}

var (
	freqLabel = map[string]string{"one_off": "One-off", "monthly": "Monthly", "yearly": "Yearly", "weekly": "Weekly"}
	freqPer   = map[string]string{"monthly": " a month", "yearly": " a year", "weekly": " a week"}
)

// formContent is the content of the form view. Query values are raw: the
// template escapes them.
func formContent(p sdk.PageContext, s settings) map[string]any {
	des := designation{"fund", fundDefault, fundDefaultLabel}
	ref := p.Query["for"]
	note := ""
	if d, ok := resolveDesignation(s, ref); ok {
		des = d
	} else {
		if ref != "" {
			note = msgForFallback
		}
		ref = ""
	}
	freq := p.Query["freq"]
	if !s.offers(freq) {
		freq = s.Frequencies[0]
	}
	presets := s.presetsFor(freq)
	var freqs []map[string]any
	for _, f := range s.Frequencies {
		q := url.Values{"freq": {f}}
		if ref != "" {
			q.Set("for", ref)
		}
		freqs = append(freqs, map[string]any{"value": f, "label": freqLabel[f],
			"href": pathDonate + "?" + q.Encode(), "current": f == freq})
	}
	want := p.Query["amount"]
	checked, other := len(presets)/2, ""
	if want != "" {
		checked = -1
		for i, pr := range presets {
			if strconv.FormatInt(pr.Amount, 10) == want {
				checked = i
			}
		}
		if checked < 0 {
			other = capRunes(want, maxOtherAmount)
		}
	}
	ga := s.giftAidOn()
	// A refused post sends the donor's other answers back in the query.
	fields := map[string]any{}
	for _, k := range backLinkFields {
		fields[k] = p.Query[k]
	}
	fields["news"] = p.Query["news"] == "on"
	fields["gift_aid"] = ga && p.Query["gift_aid"] == "on"
	list := []map[string]any{}
	for i, pr := range presets {
		units := strconv.FormatInt(pr.Amount, 10)
		minor, _ := toMinor(units, s.Currency)
		item := map[string]any{"value": units, "text": formatAmount(minor, s.Currency),
			"label": pr.Label, "checked": i == checked, "per": freqPer[freq]}
		if freq == "monthly" {
			sum := formatAmount(minor*12, s.Currency) + " a year"
			if ga {
				sum += ", plus " + formatAmount(minor*12/4, s.Currency) + " Gift Aid"
			}
			item["sum"] = sum
		}
		list = append(list, item)
	}
	sym := currencySymbol[s.Currency]
	if sym == "" {
		sym = s.Currency
	}
	content := map[string]any{
		"view":            "form",
		"action":          "/p/donations/checkout",
		"freqs":           freqs,
		"freq":            freq,
		"presets":         list,
		"other_amount":    other,
		"fields":          fields,
		"currency_symbol": sym,
		"min":             s.Min,
		"max":             s.Max,
		"designation":     map[string]any{"value": ref, "label": des.Label, "note": note},
		"change_href":     pathDonate,
		"trust":           trustContent(s),
	}
	if ga {
		content["gift_aid"] = map[string]any{"text": s.giftAidWording()}
	}
	return content
}
