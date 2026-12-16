package main

import (
	"errors"
	"html"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// Gift card mail rides its own claim columns on the card, not the booking
// mail queue: sent_at claims the delivery to the recipient and
// receipt_sent_at the receipt to the buyer. A claim is taken before the send,
// so a second run or a crash never sends twice; a failed send gives the claim
// back for a later run.

const (
	giftMailPerRun  = 20
	giftMailMargin  = 5 * time.Second
	giftMailTries   = 5
	giftReceiptDays = 2 // a receipt that cannot be sent is dropped after this
)

// claimGiftSendSQL ($1 how many, $2 attempts allowed) claims the active cards
// whose send time has come, oldest first, and answers them.
const claimGiftSendSQL = `WITH c AS (SELECT id FROM tb_gift_cards WHERE state = 'active' AND sent_at IS NULL AND send_at <= now() AND mail_attempts < $2::int
   AND (recipient_email IS NOT NULL OR buyer_email IS NOT NULL)
   ORDER BY send_at, id LIMIT $1::int FOR UPDATE SKIP LOCKED),
 u AS (UPDATE tb_gift_cards g SET sent_at = now() FROM c WHERE g.id = c.id RETURNING g.id, g.kind, g.amount_cents, g.currency, g.experience_name, g.party, g.prefix,
   g.buyer_name, g.buyer_email, g.recipient_name, g.recipient_email, g.message, g.valid_until, g.send_at, g.secret_sealed)
SELECT COALESCE(jsonb_agg(to_jsonb(u)), '[]'::jsonb) FROM u`

// unclaimGiftSendSQL ($1 card, $2 attempts to count: 0 or 1) gives the
// delivery claim back.
const unclaimGiftSendSQL = `UPDATE tb_gift_cards SET sent_at = NULL, mail_attempts = mail_attempts + $2::int WHERE id = $1::bigint AND sent_at IS NOT NULL RETURNING to_jsonb(id)`

// claimGiftReceiptSQL ($1 how many, $2 days to try) claims the receipts of
// paid cards that were not sent one yet.
const claimGiftReceiptSQL = `WITH c AS (SELECT id FROM tb_gift_cards WHERE state = 'active' AND receipt_sent_at IS NULL AND paid_at IS NOT NULL
   AND paid_at > now() - make_interval(days => $2::int) AND buyer_email IS NOT NULL ORDER BY paid_at, id LIMIT $1::int FOR UPDATE SKIP LOCKED),
 u AS (UPDATE tb_gift_cards g SET receipt_sent_at = now() FROM c WHERE g.id = c.id RETURNING g.id, g.kind, g.amount_cents, g.currency, g.experience_name, g.party, g.prefix,
   g.buyer_name, g.buyer_email, g.recipient_name, g.recipient_email, g.message, g.valid_until, g.send_at, g.secret_sealed)
SELECT COALESCE(jsonb_agg(to_jsonb(u)), '[]'::jsonb) FROM u`

// unclaimGiftReceiptSQL ($1 card) gives the receipt claim back.
const unclaimGiftReceiptSQL = `UPDATE tb_gift_cards SET receipt_sent_at = NULL WHERE id = $1::bigint AND receipt_sent_at IS NOT NULL RETURNING to_jsonb(id)`

// giftMailCard is a card as the mail needs it. Link and Code are filled from
// the sealed pair, never stored.
type giftMailCard struct {
	ID             int64      `json:"id"`
	Kind           string     `json:"kind"`
	Amount         int64      `json:"amount_cents"`
	Currency       string     `json:"currency"`
	Experience     string     `json:"experience_name"`
	Party          int        `json:"party"`
	Prefix         string     `json:"prefix"`
	BuyerName      string     `json:"buyer_name"`
	BuyerEmail     string     `json:"buyer_email"`
	RecipientName  string     `json:"recipient_name"`
	RecipientEmail string     `json:"recipient_email"`
	Message        string     `json:"message"`
	ValidUntil     *time.Time `json:"valid_until"`
	SendAt         time.Time  `json:"send_at"`
	Sealed         string     `json:"secret_sealed"`
	Link, Code     string     `json:"-"`
}

func (c giftMailCard) value() string {
	if c.Kind == "experience" {
		return plainText(c.Experience, false) + " for " + strconv.Itoa(c.Party)
	}
	return amountText(c.Amount, c.Currency)
}

// composeGift builds the card mail to the recipient ("card"; to the buyer when
// there is no recipient address) or the buyer's receipt ("receipt").
func composeGift(kind string, c giftMailCard, s giftSettings, origin string) (subject, text, htmlBody string) {
	venue := plainText(s.Venue, false)
	at := ""
	if venue != "" {
		at = " at " + venue
	}
	buyer, to := firstName(c.BuyerName), firstName(c.RecipientName)
	var lines []string
	msgFrom, msgTo := 0, 0 // the buyer's message lines: lines[msgFrom:msgTo]
	hello := func(name string) string {
		if name == "" {
			return "Hi,"
		}
		return "Hi " + name + ","
	}
	switch {
	case kind == "receipt":
		subject = "Your gift card order" + at
		lines = append(lines, hello(buyer), "", "Thank you. We received your payment of "+amountText(c.Amount, c.Currency)+" for a gift card"+at+".", "")
		switch {
		case c.RecipientEmail == "":
			lines = append(lines, "We will email the gift card to you on "+sendText(c.SendAt, s)+".")
		case c.SendAt.After(now()):
			lines = append(lines, "It will be emailed to "+plainText(c.RecipientName, false)+" on "+sendText(c.SendAt, s)+".")
		default:
			lines = append(lines, "It is being emailed to "+plainText(c.RecipientName, false)+".")
		}
	case c.RecipientEmail == "":
		subject = "Your gift card" + at
		lines = append(lines, hello(buyer), "", "Here is the gift card you bought for "+plainText(c.RecipientName, false)+".")
	default:
		subject = "A gift card" + at
		from := plainText(c.BuyerName, false)
		if from != "" {
			subject = from + " sent you a gift card" + at
		}
		lines = append(lines, hello(to), "")
		if from != "" {
			lines = append(lines, from+" sent you a gift card"+at+".")
		} else {
			lines = append(lines, "You have received a gift card"+at+".")
		}
	}
	if kind != "receipt" {
		lines = append(lines, "", "Gift: "+c.value())
		if m := plainText(c.Message, true); m != "" {
			lines = append(lines, "")
			msgFrom = len(lines)
			lines = append(lines, strings.Split(m, "\n")...)
			msgTo = len(lines)
		}
		if c.Code != "" {
			lines = append(lines, "", "Gift card code: "+formatCode(c.Prefix, c.Code))
		}
		if c.ValidUntil != nil {
			lines = append(lines, "Valid until "+c.ValidUntil.In(s.Loc).Format("Monday 2 January 2006")+".")
		}
	}
	if c.Link != "" {
		lines = append(lines, "", "See your gift card: "+c.Link)
	}
	if contact := contactLine(s.engineSettings); contact != "" {
		lines = append(lines, "", contact)
	}
	// The buyer's message is guest text: plain escaped paragraphs, never a link.
	htmlBody = htmlOf(lines[:msgFrom])
	for _, ln := range lines[msgFrom:msgTo] {
		if ln != "" {
			htmlBody += "<p>" + html.EscapeString(ln) + "</p>\n"
		}
	}
	htmlBody += htmlOf(lines[msgTo:])
	return subject, strings.Join(lines, "\n"), htmlBody
}

// sendText is the day and hour a card is sent, in the venue's time zone.
func sendText(at time.Time, s giftSettings) string {
	t := at.In(s.Loc)
	return t.Format("Monday 2 January") + " at " + t.Format("15:04")
}

// giftMailStop reports an answer after which the run should stop: the host
// is limiting or not available.
func giftMailStop(err error) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && (he.Code == sdk.ErrRateLimited || he.Code == sdk.ErrUnavailable)
}

// drainGiftMail sends the due card mails and the receipts, at most max of
// each and not past the deadline. It stops at the first rate-limit or
// unavailable answer.
func drainGiftMail(deadline time.Time, max int) error {
	s, err := readGiftSettings()
	if err != nil {
		return err
	}
	origin := siteOrigin()
	if origin == "" {
		return nil // no link can be built; the cards wait
	}
	for _, kind := range []string{"receipt", "card"} {
		for range max {
			if !now().Add(giftMailMargin).Before(deadline) {
				return nil
			}
			c, err := claimGiftMail(kind)
			if err != nil || c == nil {
				if err != nil {
					return err
				}
				break
			}
			stop, err := sendGiftMail(kind, *c, s, origin)
			if stop {
				return nil
			}
			if err != nil {
				logStep("giftmail send", err) // the card is free again; a later run retries it
				break
			}
		}
	}
	return nil
}

// claimGiftMail claims one card for the kind of mail, nil when none is due.
func claimGiftMail(kind string) (*giftMailCard, error) {
	var cards []giftMailCard
	var err error
	if kind == "receipt" {
		err = dbJSON(claimGiftReceiptSQL, &cards, 1, giftReceiptDays)
	} else {
		err = dbJSON(claimGiftSendSQL, &cards, 1, giftMailTries)
	}
	if err != nil || len(cards) == 0 {
		return nil, err
	}
	return &cards[0], nil
}

// unclaimGiftMail gives a claim back; count says whether it was an attempt
// that failed on this card (not on the host).
func unclaimGiftMail(kind string, id int64, count bool) {
	var err error
	var out any
	if kind == "receipt" {
		err = dbJSON(unclaimGiftReceiptSQL, &out, id)
	} else {
		n := 0
		if count {
			n = 1
		}
		err = dbJSON(unclaimGiftSendSQL, &out, id, n)
	}
	if err != nil {
		logStep("giftmail unclaim", err)
	}
}

// sendGiftMail sends the claimed mail and gives the claim back when it fails.
// stop is true when the host answered rate-limited or unavailable.
func sendGiftMail(kind string, c giftMailCard, s giftSettings, origin string) (stop bool, err error) {
	tok, code, ok := openGiftPair(c.ID, c.Sealed)
	if !ok {
		unclaimGiftMail(kind, c.ID, true)
		return false, errors.New("gift pair not readable")
	}
	c.Link, c.Code = origin+pathGiftCard+"?"+url.Values{"t": {tok}}.Encode(), code
	to := c.RecipientEmail
	if kind == "receipt" || to == "" {
		to = c.BuyerEmail
	}
	subject, text, htmlBody := composeGift(kind, c, s, origin)
	if err := sendMail(to, subject, text, htmlBody); err != nil {
		stop = giftMailStop(err)
		unclaimGiftMail(kind, c.ID, !stop)
		return stop, err
	}
	return false, nil
}
