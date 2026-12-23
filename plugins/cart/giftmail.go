package main

import (
	"strconv"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

// sqlMintCard sets a fresh code on a card that is active, not disabled and not
// sent yet, and that has someone to go to (its recipient or the buyer of its
// order). The card is unchanged otherwise, so a card that was disabled or sent
// meanwhile gets no code. $1 card id, $2 code hash, $3 last four symbols.
const sqlMintCard = `UPDATE gift_cards g SET code_hash = $2, last4 = $3
WHERE g.id = $1 AND g.sent_at IS NULL AND g.disabled_at IS NULL AND g.balance > 0 AND (g.recipient_email <> '' OR g.order_id IS NOT NULL)
RETURNING jsonb_build_object('id', g.id, 'initial', g.initial, 'currency', g.currency, 'to', g.recipient_email, 'message', g.message, 'expires_at', g.expires_at, 'order_id', g.order_id)`

// sqlGiftSentDone takes a sent gift card mail off the queue and marks the card
// sent in one statement. $1 queue id, $2 now, $3 card id.
const sqlGiftSentDone = `WITH d AS (DELETE FROM mail_queue WHERE id = $1 RETURNING 1)
UPDATE gift_cards SET sent_at = $2::timestamptz WHERE id = $3 AND sent_at IS NULL`

// mintedCard is what sqlMintCard returns.
type mintedCard struct {
	ID        int64      `json:"id"`
	Initial   int64      `json:"initial"`
	Currency  string     `json:"currency"`
	To        string     `json:"to"`
	Message   string     `json:"message"`
	ExpiresAt *time.Time `json:"expires_at"`
	OrderID   *int64     `json:"order_id"`
}

// giftSentMail mints a new code for the card named by detail and composes the
// mail that carries it. The code lives only in the returned message: a send
// that fails leaves a card without a sent mark, and the retry mints another
// code, so the first one never works. ok is false (the entry is dropped) when
// the card is gone, disabled, already sent, or has nobody to go to.
func giftSentMail(orderID int64, detail string) (outMail, bool, error) {
	cardID, err := strconv.ParseInt(detail, 10, 64)
	if err != nil || cardID <= 0 {
		return outMail{}, false, nil
	}
	f, err := readFlow()
	if err != nil {
		return outMail{}, false, err
	}
	var o *orderView
	if orderID > 0 {
		if o, err = loadOrder(orderID); err != nil {
			return outMail{}, false, err
		}
	}
	code, err := newGiftCode()
	if err != nil {
		return outMail{}, false, err
	}
	var c *mintedCard
	if err := dbJSON(sqlMintCard, &c, cardID, giftHash(code), giftLast4(code)); err != nil || c == nil {
		return outMail{}, false, err
	}
	to, buyer := c.To, ""
	if o != nil {
		buyer = plainText(o.Name, false)
		if to == "" && o.AnonymisedAt == nil {
			to = o.Email
		}
	}
	if !validEmail(to) {
		return outMail{}, false, nil
	}
	d := giftSentDoc(f, *c, giftGroups(code), buyer)
	d.To = to
	t, err := loadMailText(mailGiftCardSent)
	if err != nil {
		return outMail{}, false, err
	}
	d = t.apply(d, mailVars{Name: buyer, Shop: shopLabel(f)})
	return d.out()
}

// giftSentDoc is the mail of a gift card: who it is from, the amount, the code
// as shown to the recipient, the message and the validity. buyer is the
// sender's name, "" for the shop. It makes no host call.
func giftSentDoc(f flow, c mintedCard, shown, buyer string) mailDoc {
	from := buyer
	if from == "" {
		from = shopLabel(f)
	}
	d := mailDoc{Subject: "A gift card from " + from}
	d.Lead = []string{"You have a gift card from " + from + "."}
	if msg := plainText(c.Message, true); msg != "" {
		d.Lead = append(d.Lead, msg)
	}
	d.Rows = [][2]string{{"Amount", cartmath.Full(c.Initial, c.Currency)}, {"Code", shown}}
	valid := "No expiry."
	if c.ExpiresAt != nil {
		valid = "Valid until " + c.ExpiresAt.UTC().Format("2 January 2006") + "."
	}
	d.After = []string{valid, "Check the balance at " + pathGiftCard + "."}
	return d
}
