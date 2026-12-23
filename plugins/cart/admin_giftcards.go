package main

import (
	"strconv"
	"strings"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

const (
	maxGiftCardNote  = 500 // characters of a message
	msgGiftCardGone  = "That gift card does not exist."
	msgGiftCardAmt   = "Enter an amount between 0.01 and 1,000,000.00."
	msgGiftCardEmail = "Enter a valid email address, or leave it empty."
)

// sqlGiftCardList is one page of the cards that exist as money (they have a
// sale or an issue move), newest first, without any code. $1 the id to go
// before (0 for the first page), $2 now. The status is disabled, expired,
// sent, issued (its code was shown to the staff user who made it) or
// scheduled (bought or issued with a recipient, its code made when the mail
// goes). One more card than a page tells there is a next page.
const sqlGiftCardList = `WITH c AS (
  SELECT g.id, g.last4, g.initial, g.balance, g.currency, g.send_at, g.sent_at, g.expires_at, o.number AS order_number,
    CASE WHEN g.disabled_at IS NOT NULL THEN 'disabled'
      WHEN g.expires_at IS NOT NULL AND g.expires_at <= $2::timestamptz THEN 'expired'
      WHEN g.sent_at IS NOT NULL THEN 'sent'
      WHEN g.code_hash IS NOT NULL THEN 'issued'
      ELSE 'scheduled' END AS status
  FROM gift_cards g LEFT JOIN orders o ON o.id = g.order_id
  WHERE ($1::bigint = 0 OR g.id < $1::bigint)
    AND EXISTS (SELECT 1 FROM gift_card_moves x WHERE x.card_id = g.id AND x.reason IN ('sale', 'issue'))
  ORDER BY g.id DESC LIMIT 51
)
SELECT jsonb_build_object('cards', COALESCE((SELECT jsonb_agg(to_jsonb(p) ORDER BY p.id DESC) FROM (SELECT * FROM c ORDER BY id DESC LIMIT 50) p), '[]'::jsonb),
  'more', (SELECT count(*) FROM c) > 50)`

// sqlGiftCardLedger is the moves of card $1, oldest first, with the number of
// the order each belongs to.
const sqlGiftCardLedger = `SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM gift_cards WHERE id = $1::bigint),
  'moves', COALESCE((SELECT jsonb_agg(jsonb_build_object('at', m.at, 'delta', m.delta, 'reason', m.reason, 'order_number', o.number) ORDER BY m.id)
    FROM gift_card_moves m LEFT JOIN orders o ON o.id = m.order_id WHERE m.card_id = $1::bigint), '[]'::jsonb))`

// sqlGiftCardIssue makes one staff card with its issue move and, when it has a
// recipient, the queue row of its mail, in one statement. $1 amount, $2
// currency, $3 recipient (” for none), $4 message, $5 actor, $6 now, $7
// validity in months (0 for none), $8 code hash (” when the code is made at
// send time), $9 last four symbols. The queue row is due now; the mail cron
// makes the code.
const sqlGiftCardIssue = `WITH c AS (
  INSERT INTO gift_cards (code_hash, last4, initial, balance, currency, actor, recipient_email, message, send_at, created_at, expires_at)
  VALUES (NULLIF($8::text, ''), $9::text, $1::bigint, $1::bigint, $2::text, $5::text, $3::text, $4::text, $6::timestamptz, $6::timestamptz,
    CASE WHEN $7::int > 0 THEN $6::timestamptz + make_interval(months => $7::int) END)
  RETURNING id
), mv AS (
  INSERT INTO gift_card_moves (card_id, delta, reason, at) SELECT id, $1::bigint, 'issue', $6::timestamptz FROM c RETURNING 1
), q AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT 'gift_card_sent', 0, 'gift_card_sent:0:' || c.id, $6::timestamptz, $6::timestamptz FROM c WHERE $3::text <> ''
  RETURNING 1
)
SELECT jsonb_build_object('id', (SELECT id FROM c))`

// sqlGiftCardDisable disables card $1 at $2 unless it is already. found tells
// the card exists, so a second call is not an error.
const sqlGiftCardDisable = `WITH d AS (
  UPDATE gift_cards SET disabled_at = $2::timestamptz WHERE id = $1::bigint AND disabled_at IS NULL RETURNING 1
)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM gift_cards WHERE id = $1::bigint), 'done', EXISTS (SELECT 1 FROM d))`

// serveGiftCards answers GET /admin/gift-cards: a page of cards, or with
// ?id= the ledger of one. No answer carries a code. Owner only.
func serveGiftCards(r sdk.HTTPRequest) sdk.HTTPResponse {
	if id := firstQuery(r, "id"); id != "" {
		return giftCardLedger(id)
	}
	before := int64(0)
	if v := firstQuery(r, "before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 || n > maxPathID {
			return failReply(400, "bad request")
		}
		before = n
	}
	f, err := readFlow()
	if err != nil {
		logStep("gift cards settings", err)
		return unavailable()
	}
	var page struct {
		Cards []map[string]any `json:"cards"`
		More  bool             `json:"more"`
	}
	if err := dbJSON(sqlGiftCardList, &page, before, stamp(now())); err != nil {
		logStep("gift cards list", err)
		return unavailable()
	}
	for _, c := range page.Cards {
		source := "issued"
		if n, ok := c["order_number"].(float64); ok {
			source = "order " + orderRef(f.OrderPrefix, int64(n))
		}
		c["source"] = source
		delete(c, "order_number")
	}
	return jsonReply(200, map[string]any{"ok": true, "cards": page.Cards, "more": page.More})
}

func giftCardLedger(raw string) sdk.HTTPResponse {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 1 || id > maxPathID {
		return failReply(400, "bad request")
	}
	f, err := readFlow()
	if err != nil {
		logStep("gift cards settings", err)
		return unavailable()
	}
	var res struct {
		Found bool             `json:"found"`
		Moves []map[string]any `json:"moves"`
	}
	if err := dbJSON(sqlGiftCardLedger, &res, id); err != nil {
		logStep("gift card ledger", err)
		return unavailable()
	}
	if !res.Found {
		return failReply(404, msgGiftCardGone)
	}
	for _, m := range res.Moves {
		if n, ok := m["order_number"].(float64); ok {
			m["order"] = orderRef(f.OrderPrefix, int64(n))
		}
		delete(m, "order_number")
	}
	return jsonReply(200, map[string]any{"ok": true, "id": id, "moves": res.Moves})
}

// giftCardPost is the body of POST /admin/gift-cards.
type giftCardPost struct {
	Do        string `json:"do"`
	ID        int64  `json:"id"`
	Amount    int64  `json:"amount"`
	Recipient string `json:"recipient"`
	Message   string `json:"message"`
}

// serveGiftCardsPost answers POST /admin/gift-cards: issue a card or disable
// one. Owner only.
func serveGiftCardsPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in giftCardPost
	if decodeBody(r, &in) != "" {
		return failReply(400, "bad request")
	}
	switch in.Do {
	case "issue":
		return issueGiftCard(in, r.User.ID)
	case "disable":
		return disableGiftCard(in.ID)
	}
	return failReply(400, "bad request")
}

// issueGiftCard makes a staff card. Without a recipient the code is made now
// and shown in the answer, once: only its hash is kept. With one, the code is
// made when the mail goes, so the answer carries none.
func issueGiftCard(in giftCardPost, actor string) sdk.HTTPResponse {
	if in.Amount < 1 || in.Amount > maxMoney {
		return failReply(400, msgGiftCardAmt)
	}
	to := strings.TrimSpace(in.Recipient)
	if to != "" && !validEmail(to) {
		return failReply(400, msgGiftCardEmail)
	}
	msg := plainText(in.Message, true)
	if len([]rune(msg)) > maxGiftCardNote {
		return failReply(400, "The message can be up to "+strconv.Itoa(maxGiftCardNote)+" characters.")
	}
	f, err := readFlow()
	if err != nil {
		logStep("gift card issue settings", err)
		return unavailable()
	}
	code, hash, last4 := "", "", ""
	if to == "" {
		if code, err = newGiftCode(); err != nil {
			return unavailable()
		}
		hash, last4 = giftHash(code), giftLast4(code)
	}
	var res struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(sqlGiftCardIssue, &res, in.Amount, f.Currency, to, msg, actor, stamp(now()), f.GiftExpiryMonths, hash, last4); err != nil {
		logStep("gift card issue", err)
		return unavailable()
	}
	out := map[string]any{"ok": true, "id": res.ID, "amount": cartmath.Full(in.Amount, f.Currency)}
	if code != "" {
		out["code"] = giftGroups(code)
	}
	return jsonReply(200, out)
}

func disableGiftCard(id int64) sdk.HTTPResponse {
	if id < 1 || id > maxPathID {
		return failReply(400, "bad request")
	}
	var res struct {
		Found bool `json:"found"`
		Done  bool `json:"done"`
	}
	if err := dbJSON(sqlGiftCardDisable, &res, id, stamp(now())); err != nil {
		logStep("gift card disable", err)
		return unavailable()
	}
	if !res.Found {
		return failReply(404, msgGiftCardGone)
	}
	return jsonReply(200, map[string]any{"ok": true})
}
