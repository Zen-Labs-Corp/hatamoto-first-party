package main

import (
	"net/url"
	"regexp"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// The gift card pages. Every handler fails open: a host error shows a notice
// and never fails the render. The query is never echoed.

// giftStepText is the fixed text of each step code of the buy page.
var giftStepText = map[string]string{
	"unavailable": "Gift cards cannot be bought online right now. Please contact us.",
	"busy":        "We are receiving many gift card orders right now. Please try again later.",
	"date":        "Please choose a send date from today on, within the validity of the card.",
	"amount":      "Please choose one of the amounts, or an amount in the range shown.",
	"exp":         "That experience cannot be bought as a gift card right now.",
	"party":       "Please give a number of guests the experience allows.",
	"message":     "Please check the message.",
}

// giftStep is the message of a step code, "" for any other value.
func giftStep(code string) string {
	if m, ok := giftStepText[code]; ok {
		return m
	}
	switch code {
	case "name", "email":
		return fieldText[code]
	}
	return ""
}

// giftTokenRe is the shape of a card page token.
var giftTokenRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// giftViewSQL ($1 token hash) is the card behind a page token; JSON null when
// there is none. It holds what the card page shows, never the buyer.
const giftViewSQL = `SELECT COALESCE((SELECT jsonb_build_object('id', id, 'kind', kind, 'state', state, 'amount', amount_cents, 'currency', currency,
  'experience', experience_name, 'experience_code', experience_code, 'party', party, 'prefix', prefix, 'recipient', recipient_name,
  'message', message, 'secret_sealed', secret_sealed, 'send_at', send_at, 'sent_at', sent_at, 'valid_until', valid_until,
  'checkout_url', checkout_url) FROM tb_gift_cards WHERE token_hash = $1), 'null'::jsonb)`

// giftView is a card as its page token shows it.
type giftView struct {
	ID          int64      `json:"id"`
	Kind        string     `json:"kind"`
	State       string     `json:"state"`
	Amount      int64      `json:"amount"`
	Currency    string     `json:"currency"`
	Experience  string     `json:"experience"`
	ExpCode     *string    `json:"experience_code"`
	Party       int        `json:"party"`
	Prefix      string     `json:"prefix"`
	Recipient   string     `json:"recipient"`
	Message     *string    `json:"message"`
	Sealed      *string    `json:"secret_sealed"`
	SendAt      time.Time  `json:"send_at"`
	SentAt      *time.Time `json:"sent_at"`
	ValidUntil  *time.Time `json:"valid_until"`
	CheckoutURL *string    `json:"checkout_url"`
}

// giftByToken finds the card of a page token; nil for a bad token, no card or
// a host error.
func giftByToken(tok string) *giftView {
	if !giftTokenRe.MatchString(tok) {
		return nil
	}
	key, err := hmacKey()
	if err != nil {
		return nil
	}
	var g *giftView
	if err := dbJSON(giftViewSQL, &g, giftTokenHash(key, tok)); err != nil {
		logStep("gift page", err)
		return nil
	}
	return g
}

// value is what the card is worth, as a guest reads it.
func (g giftView) value() string {
	if g.Kind == "experience" {
		return g.Experience + " for " + strconv.Itoa(g.Party)
	}
	return amountText(g.Amount, g.Currency)
}

func init() {
	noticeText["gift_invalid"] = [2]string{"This gift card link is not valid", "Please use the link in your gift card email."}
}

func giftValidityText(months int) string {
	switch {
	case months%12 == 0 && months == 12:
		return "Valid for 1 year from the day it is paid."
	case months%12 == 0:
		return "Valid for " + strconv.Itoa(months/12) + " years from the day it is paid."
	case months == 1:
		return "Valid for 1 month from the day it is paid."
	}
	return "Valid for " + strconv.Itoa(months) + " months from the day it is paid."
}

// giftExperiences lists the experiences that can be given: online, with a
// published entry and a price.
func giftExperiences(s giftSettings) []map[string]any {
	var codes []string
	if err := dbJSON(`SELECT COALESCE(jsonb_agg(code ORDER BY name), '[]'::jsonb) FROM tb_experiences WHERE online`, &codes); err != nil {
		logStep("gift experiences", err)
		return nil
	}
	var out []map[string]any
	for _, code := range codes {
		x, ok := loadExperience(code, s.engineSettings)
		if !ok || len(out) >= 12 {
			continue
		}
		guests := strconv.Itoa(x.GuestsMin) + " to " + strconv.Itoa(x.GuestsMax) + " guests"
		if x.GuestsMin == x.GuestsMax {
			guests = strconv.Itoa(x.GuestsMin) + " guests"
		}
		out = append(out, map[string]any{"code": x.Code, "name": x.Name, "price_text": amountText(x.PerPerson, s.Currency) + " per guest", "guests_text": guests})
	}
	return out
}

// pageGiftBuy is /gift-cards: the buy form, or with step=pay and the card
// token the summary and the link to Stripe.
func pageGiftBuy(p sdk.PageContext, es engineSettings) sdk.PageContext {
	s, err := readGiftSettings()
	if err != nil {
		return notice(p, es, "error", "", "")
	}
	c := map[string]any{"venue": venueName(es), "contact": contactLine(es)}
	if p.Query["step"] == "pay" {
		g := giftByToken(p.Query["t"])
		switch {
		case g == nil || g.State == "void":
			return notice(p, es, "gift_invalid", pathGiftCards, "Buy a gift card")
		case g.State == "active":
			return pageGiftThanksOf(p, s, g)
		}
		pay := map[string]any{"amount_text": amountText(g.Amount, g.Currency),
			"summary": "A " + g.value() + " gift card for " + firstName(g.Recipient) + "."}
		if g.CheckoutURL != nil && checkoutURLOK(*g.CheckoutURL) {
			pay["open_url"] = *g.CheckoutURL
		}
		c["pay"] = pay
		return placeBlock(p, "tb_gift_buy", c)
	}
	key, err := hmacKey()
	if err != nil {
		return notice(p, es, "error", "", "")
	}
	presets := make([]map[string]any, 0, len(s.Presets))
	for _, cents := range s.Presets {
		presets = append(presets, map[string]any{"value": strconv.FormatInt(cents, 10), "label": amountText(cents, s.Currency)})
	}
	today := today(s.Loc)
	c["ft"] = formToken(key)
	c["message"] = giftStep(p.Query["step"])
	c["currency"] = s.Currency
	c["presets"] = presets
	c["custom_min"] = giftMinUnits
	c["custom_max"] = giftMaxUnits
	c["experiences"] = giftExperiences(s)
	c["validity_text"] = giftValidityText(s.ValidityMonths)
	c["terms"] = s.Terms
	c["min_date"] = today.String()
	c["max_date"] = dateOf(now().In(s.Loc).AddDate(0, s.ValidityMonths, 0)).String()
	return placeBlock(p, "tb_gift_buy", c)
}

// pageGiftThanks is /gift-cards/thanks: what happens to a paid card.
func pageGiftThanks(p sdk.PageContext, es engineSettings) sdk.PageContext {
	s, err := readGiftSettings()
	if err != nil {
		return notice(p, es, "error", "", "")
	}
	g := giftByToken(p.Query["t"])
	if g == nil || g.State == "void" {
		return notice(p, es, "gift_invalid", pathGiftCards, "Buy a gift card")
	}
	return pageGiftThanksOf(p, s, g)
}

// pageGiftThanksOf is the thanks page of a card that is not void.
func pageGiftThanksOf(p sdk.PageContext, s giftSettings, g *giftView) sdk.PageContext {
	tok := p.Query["t"]
	c := map[string]any{"venue": venueName(s.engineSettings), "contact": contactLine(s.engineSettings)}
	if g.State == "pending" {
		c["heading"] = "Payment received"
		c["text"] = "Your gift card appears in a minute. Refresh this page to see it."
		c["reload_href"] = pathGiftThanks + "?" + url.Values{"t": {tok}}.Encode()
		return placeBlock(p, "tb_gift_thanks", c)
	}
	who := firstName(g.Recipient)
	c["heading"] = "Thank you"
	if g.SentAt != nil {
		c["text"] = "Paid. The gift card was sent to " + who + "."
	} else if !g.SendAt.After(now()) {
		c["text"] = "Paid. The gift card is sent to " + who + " within a few minutes."
	} else {
		c["text"] = "Paid. Sends to " + who + " on " + g.SendAt.In(s.Loc).Format("Mon 2 Jan") + " at " + g.SendAt.In(s.Loc).Format("15:04") + "."
	}
	c["card_href"] = pathGiftCard + "?" + url.Values{"t": {tok}}.Encode()
	return placeBlock(p, "tb_gift_thanks", c)
}

// viewCardSQL ($1 view key) is what the balance page shows of the card behind
// a view token: value and validity only, no buyer, recipient or message. JSON
// null for an unknown or expired token.
const viewCardSQL = `SELECT COALESCE((SELECT jsonb_build_object('kind', c.kind, 'balance', c.balance_cents, 'amount', c.amount_cents, 'uses_left', c.uses_left,
  'valid_until', c.valid_until, 'experience', c.experience_name, 'party', c.party, 'currency', c.currency)
  FROM tb_gift_cards c WHERE c.state = 'active' AND c.id = (SELECT (value)::bigint FROM tb_meta WHERE key = $1 AND expires_at > now())), 'null'::jsonb)`

// viewKey is the tb_meta key of a balance view token.
func viewKey(key []byte, tok string) string { return "gv:" + mac(key, "giftview", tok) }

// balanceView is what a balance check shows.
type balanceView struct {
	Kind       string     `json:"kind"`
	Balance    int64      `json:"balance"`
	Amount     int64      `json:"amount"`
	UsesLeft   int        `json:"uses_left"`
	ValidUntil *time.Time `json:"valid_until"`
	Experience string     `json:"experience"`
	Party      int        `json:"party"`
	Currency   string     `json:"currency"`
}

// giftBalanceText is the fixed text of each step code of the balance page.
var giftBalanceText = map[string]string{
	"notfound": "We could not find a gift card with that code. Please check it and try again.",
	"limit":    "Too many checks right now. Please try again in a few minutes.",
	"gone":     "That result is no longer available. Please enter the code again.",
	"error":    "Something went wrong. Please try again.",
}

// pageGiftCard is /gift-card: the printable card with its code and a QR of the
// code. Only an active card shows; any other token gets the same notice.
func pageGiftCard(p sdk.PageContext, es engineSettings) sdk.PageContext {
	g := giftByToken(p.Query["t"])
	if g == nil || g.State != "active" {
		return notice(p, es, "gift_invalid", pathGiftCards, "Buy a gift card")
	}
	c := map[string]any{"venue": venueName(es), "to": g.Recipient, "value": g.value(), "contact": contactLine(es)}
	if g.Message != nil {
		c["note"] = *g.Message
	}
	if _, code, ok := openGiftPair(g.ID, deref(g.Sealed)); ok {
		c["code"] = formatCode(g.Prefix, code)
		c["qr"] = qrGrid(code)
	} else {
		c["code_missing"] = "The code could not be shown here. Please ask the venue."
	}
	if g.ValidUntil != nil {
		day := g.ValidUntil.In(es.Loc).Format("Mon 2 Jan 2006")
		if g.ValidUntil.After(now()) {
			c["valid_text"] = "Valid until " + day + "."
		} else {
			c["valid_text"] = "Expired on " + day + "."
		}
	}
	book := pathReserve
	if g.ExpCode != nil {
		book += "?" + url.Values{"exp": {*g.ExpCode}}.Encode()
	}
	c["book_href"] = book
	return placeBlock(p, "tb_gift_card", c)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// pageGiftBalance is /gift-cards/balance: the code form, or with a view token
// the value and validity of the card, and nothing else.
func pageGiftBalance(p sdk.PageContext, es engineSettings) sdk.PageContext {
	c := map[string]any{"venue": venueName(es), "contact": contactLine(es), "message": giftBalanceText[p.Query["step"]]}
	key, err := hmacKey()
	if err != nil {
		return notice(p, es, "error", "", "")
	}
	if tok := p.Query["t"]; tok != "" {
		var v *balanceView
		if giftTokenRe.MatchString(tok) {
			if err := dbJSON(viewCardSQL, &v, viewKey(key, tok)); err != nil {
				logStep("gift balance", err)
				return notice(p, es, "error", "", "")
			}
		}
		if v == nil {
			c["message"] = giftBalanceText["gone"]
		} else {
			c["result"] = v.result(es.Loc)
			return placeBlock(p, "tb_gift_balance", c)
		}
	}
	c["ft"] = formToken(key)
	return placeBlock(p, "tb_gift_balance", c)
}

// result is the lines of a balance check.
func (v balanceView) result(loc *time.Location) map[string]any {
	r := map[string]any{}
	switch {
	case v.Kind == "experience" && v.UsesLeft > 0:
		r["value"] = "1 use: " + v.Experience + " for " + strconv.Itoa(v.Party)
	case v.Kind == "experience":
		r["value"] = "Used"
	default:
		r["value"] = "Balance " + amountText(v.Balance, v.Currency)
	}
	if v.ValidUntil != nil {
		day := v.ValidUntil.In(loc).Format("Mon 2 Jan 2006")
		if v.ValidUntil.After(now()) {
			r["valid"] = "Valid until " + day
		} else {
			r["valid"] = "Expired on " + day
		}
	}
	return r
}
