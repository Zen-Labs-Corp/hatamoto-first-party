package main

import (
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func init() { publicRoute("POST /gift-cards/buy", serveGiftBuy) }

const (
	giftPendingCap   = 50 // pending cards created in the last hour, site-wide
	giftMessageRunes = 300
	giftSendHour     = 8 // delivery time on the chosen date, venue time zone
	giftCodeTries    = 3
)

// pendingCapSQL tells whether too many unpaid cards were started in the last
// hour.
const pendingCapSQL = `SELECT to_jsonb(count(*) >= $1::int) FROM tb_gift_cards WHERE state = 'pending' AND created_at > now() - interval '1 hour'`

// insertPendingGiftSQL stores an unpaid card: $1 kind, $2 currency, $3 amount,
// $4 experience code (NULL for money), $5 experience name, $6 party, $7
// prefix, $8 code tail, $9 code hash, $10 token hash, $11 buyer name, $12
// buyer email, $13 recipient name, $14 recipient email, $15 message, $16
// send time. It answers the new id.
const insertPendingGiftSQL = `INSERT INTO tb_gift_cards (kind, currency, amount_cents, experience_code, experience_name, party, prefix, code_tail,
  code_hash, token_hash, buyer_name, buyer_email, recipient_name, recipient_email, message, send_at)
 VALUES ($1::text, $2::text, $3::bigint, $4::text, $5::text, $6::int, $7::text, $8::text, $9::text, $10::text, $11::text, $12::text,
  $13::text, NULLIF($14::text, ''), NULLIF($15::text, ''), $16::timestamptz)
 RETURNING to_jsonb(id)`

// attachSealedSQL keeps the sealed token and code pair of the pending card $1.
const attachSealedSQL = `UPDATE tb_gift_cards SET secret_sealed = $2::text WHERE id = $1::bigint AND state = 'pending'`

// attachGiftSessionSQL records the Checkout session $2 and its page $3 on the
// pending card $1.
const attachGiftSessionSQL = `UPDATE tb_gift_cards SET stripe_session_id = $2::text, checkout_url = $3::text, updated_at = now() WHERE id = $1::bigint AND state = 'pending'`

// giftOffer is what a guest buys, worked out on the server.
type giftOffer struct {
	Kind       string // money | experience
	Amount     int64  // minor units
	Experience string // code, experience cards only
	ExpName    string
	Party      int
}

// giftBack sends the guest back to the buy page with a step message.
func giftBack(step string) sdk.HTTPResponse {
	return see303(pathGiftCards, url.Values{"step": {step}})
}

// offerFrom reads what is bought from the form. The amount is a preset the
// owner published, a custom amount in range, or the price of an experience
// entry times the party; a posted amount or price is never read. The code is
// the step to go back to, "" when the offer is good.
func offerFrom(v url.Values, s giftSettings) (giftOffer, string) {
	switch v.Get("kind") {
	case "amount":
		if v.Get("preset") == "other" {
			cents, ok := customAmount(v.Get("other"), s.Currency)
			if !ok {
				return giftOffer{}, "amount"
			}
			return giftOffer{Kind: "money", Amount: cents}, ""
		}
		cents, err := strconv.ParseInt(v.Get("preset"), 10, 64)
		if err == nil {
			for _, p := range s.Presets {
				if p == cents {
					return giftOffer{Kind: "money", Amount: cents}, ""
				}
			}
		}
		return giftOffer{}, "amount"
	case "experience":
		x, ok := loadExperience(v.Get("exp"), s.engineSettings)
		if !ok {
			return giftOffer{}, "exp"
		}
		party, err := strconv.Atoi(v.Get("party"))
		if err != nil || party < x.GuestsMin || party > x.GuestsMax {
			return giftOffer{}, "party"
		}
		total := x.PerPerson * int64(party)
		if total < 1 || total > maxTotalCents {
			return giftOffer{}, "exp"
		}
		return giftOffer{Kind: "experience", Amount: total, Experience: x.Code, ExpName: capRunes(x.Name, 60), Party: party}, ""
	}
	return giftOffer{}, "amount"
}

// giftEmail checks an address the way the booking form does and lower-cases it.
func giftEmail(raw string) (string, bool) {
	addr, err := mail.ParseAddress(raw)
	if err != nil || addr.Address != raw || len(raw) > 254 || !strings.Contains(raw[strings.LastIndex(raw, "@"):], ".") {
		return "", false
	}
	return strings.ToLower(raw), true
}

// giftSendAt is the delivery time: now for an empty or past date, else 08:00
// on that local date. The code is "date" for a bad date or one beyond the
// validity of a card.
func giftSendAt(day string, s giftSettings) (time.Time, string) {
	t := now()
	if day == "" {
		return t, ""
	}
	d, ok := parseDate(day)
	if !ok {
		return time.Time{}, "date"
	}
	at := time.Date(d.Y, d.M, d.D, giftSendHour, 0, 0, 0, s.Loc)
	if !at.After(t) {
		return t, ""
	}
	if at.After(t.AddDate(0, s.ValidityMonths, 0)) {
		return time.Time{}, "date"
	}
	return at, ""
}

// giftFields are the people and the text of a purchase.
type giftFields struct {
	BuyerName, BuyerEmail, RecipientName, RecipientEmail, Message string
	SendAt                                                        time.Time
}

// fieldsFrom reads and checks the people, the message and the send date.
func fieldsFrom(v url.Values, s giftSettings) (giftFields, string) {
	f := giftFields{
		BuyerName:     formValue(v, "buyer_name"),
		RecipientName: formValue(v, "recipient_name"),
		Message:       capRunes(strings.TrimSpace(v.Get("message")), giftMessageRunes),
	}
	if !validText(f.BuyerName, 100) || !validText(f.RecipientName, 100) {
		return giftFields{}, "name"
	}
	var ok bool
	if f.BuyerEmail, ok = giftEmail(formValue(v, "buyer_email")); !ok {
		return giftFields{}, "email"
	}
	if raw := formValue(v, "recipient_email"); raw != "" {
		if f.RecipientEmail, ok = giftEmail(raw); !ok {
			return giftFields{}, "email"
		}
	}
	if !utf8.ValidString(f.Message) {
		return giftFields{}, "message"
	}
	var code string
	if f.SendAt, code = giftSendAt(formValue(v, "send_on"), s); code != "" {
		return giftFields{}, code
	}
	return f, ""
}

// serveGiftBuy is POST /gift-cards/buy: it stores an unpaid card, opens a
// Checkout session for its server-side amount and sends the guest to the page
// that links to it. The card turns active when the payment event arrives.
func serveGiftBuy(r sdk.HTTPRequest) sdk.HTTPResponse {
	origin := siteOrigin()
	if origin == "" {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	v, status := parseForm(r, origin)
	if status != 0 {
		return formError(status)
	}
	if v.Get("website") != "" {
		return giftBack("")
	}
	key, err := hmacKey()
	if err != nil {
		return giftBack("unavailable")
	}
	if !tokenFresh(key, v.Get("ft")) {
		return giftBack("")
	}
	if first, err := consumeFormToken(v.Get("ft")); err != nil {
		return giftBack("unavailable")
	} else if !first {
		return giftBack("")
	}
	s, err := readGiftSettings()
	if err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	keys := loadStripeKeys()
	if !keys.ready() {
		return giftBack("unavailable")
	}
	offer, code := offerFrom(v, s)
	if code != "" {
		return giftBack(code)
	}
	f, code := fieldsFrom(v, s)
	if code != "" {
		return giftBack(code)
	}
	var capped bool
	if err := dbJSON(pendingCapSQL, &capped, giftPendingCap); err != nil {
		logStep("gift cap", err)
		return giftBack("unavailable")
	}
	if capped {
		return giftBack("busy")
	}
	id, tok, body, err := insertPendingGift(key, s, offer, f)
	if err != nil {
		logStep("gift insert", err)
		return giftBack("unavailable")
	}
	sealed, err := sealGiftPair(id, tok, body)
	if err == nil {
		err = dbExec(attachSealedSQL, id, sealed)
	}
	if err != nil {
		logStep("gift seal", err)
		return giftBack("unavailable") // the row stays pending and is swept later
	}
	idem, err := idemKey("gift", id, 0)
	if err != nil {
		logStep("gift install", err)
		return giftBack("unavailable")
	}
	label := "Gift card"
	if s.Venue != "" {
		label += " " + s.Venue
	}
	if offer.Kind == "experience" {
		label = offer.ExpName + " for " + strconv.Itoa(offer.Party)
	}
	dl := newDeadline(8 * time.Second)
	sid, pageURL, err := stripeCreateSession(keys, sessionIn{
		Mode: "payment", Kind: "gift", Gift: id, Amount: offer.Amount, Currency: s.Currency, Label: label,
		Success:   origin + pathGiftThanks + "?" + url.Values{"t": {tok}}.Encode(),
		Cancel:    origin + pathGiftCards,
		ExpiresAt: now().Add(stripeMinLife + time.Minute), Idem: idem,
	}, dl)
	if err != nil || !checkoutURLOK(pageURL) {
		logStep("gift session", err)
		return giftBack("unavailable")
	}
	if err := dbExec(attachGiftSessionSQL, id, sid, pageURL); err != nil {
		logStep("gift attach", err)
		_ = stripeExpireSession(keys, sid, dl)
		return giftBack("unavailable")
	}
	return see303(pathGiftCards, url.Values{"step": {"pay"}, "t": {tok}})
}

// insertPendingGift stores the card with a fresh code and page token and
// returns its id, the token and the code body. A clash on the code (40 bits,
// so very rare) draws a new one.
func insertPendingGift(key []byte, s giftSettings, o giftOffer, f giftFields) (id int64, tok, body string, err error) {
	if tok, err = newSecret(); err != nil {
		return 0, "", "", err
	}
	for range giftCodeTries {
		if body, err = newGiftCode(); err != nil {
			return 0, "", "", err
		}
		var exp any
		if o.Experience != "" {
			exp = o.Experience
		}
		err = dbJSON(insertPendingGiftSQL, &id, o.Kind, s.Currency, o.Amount, exp, o.ExpName, o.Party, s.Prefix, body[len(body)-4:],
			codeHash(key, body), giftTokenHash(key, tok), f.BuyerName, f.BuyerEmail, f.RecipientName, f.RecipientEmail, f.Message, f.SendAt)
		if err == nil || !strings.Contains(err.Error(), "tb_gift_cards_code_key") {
			break
		}
	}
	return id, tok, body, err
}
