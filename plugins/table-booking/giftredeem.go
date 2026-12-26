package main

import (
	"strconv"
	"time"
)

// giftHashOf is the code hash of what a guest typed; ok is false when it
// cannot be a code or the install key is unavailable.
func giftHashOf(typed string) (hash string, ok bool) {
	body := normaliseCode(typed)
	if body == "" {
		return "", false
	}
	key, err := hmacKey()
	if err != nil {
		return "", false
	}
	return codeHash(key, body), true
}

// payGiftTries is how many gift codes one booking may try on the pay step.
const payGiftTries = 5

// giftTryAllowed counts one code try, right or wrong, against the booking and
// the site-wide window of the balance page, before the code is looked at. It
// is false over either limit; an error means the caller must refuse too.
func giftTryAllowed(bookingID int64) (bool, error) {
	var n int
	if err := dbJSON(lookupCountSQL, &n, "gp:"+strconv.FormatInt(bookingID, 10), int((24 * time.Hour).Seconds())); err != nil {
		return false, err
	}
	w, err := countLookup()
	if err != nil {
		return false, err
	}
	return n <= payGiftTries && w <= balanceLimit, nil
}

// Online redemption of a gift card on the pay step. Like every balance change
// it is ONE statement that updates tb_gift_cards, inserts the tb_gift_ledger
// line and stamps the booking.

// applyGiftSQL puts the gift card with code hash $2 against the held booking
// $1, once. $3 is what the booking owes now (the deposit, or the prepaid total
// of the chosen price); $4, $5 and $6 are the prepaid plan (option label, per
// guest, total), stored with the gift so the price is fixed with it; they are
// ignored for a deposit. A money card pays LEAST(balance, $3); an experience
// card of the booking's own experience pays LEAST($3, the card's guests, dearest
// first, each at the lesser of their price and the price the card was sold at,
// so a dearer option is paid for by the guest; $7 is the guests' prices as a
// json array, null = $5 for each of them; $8, the counts the plan was priced from, must equal the booking's stored
// counts, or no card is taken; null = not priced from counts)
// and is used up. While a Checkout session of the booking is open no card is
// taken, or the guest would pay that session as well. The booking is locked first, so a second apply finds the
// card already set and does nothing; the old card row is locked next, so the
// line states what was really taken.
const applyGiftSQL = `WITH b AS (SELECT b.id, b.currency, x.code AS exp_code,
     CASE b.pay_kind WHEN 'prepaid' THEN $5::bigint ELSE b.per_guest_cents END AS per_guest
   FROM tb_bookings b JOIN tb_holds h ON h.id = b.hold_id AND h.expires_at > now() LEFT JOIN tb_experiences x ON x.id = b.experience_id
   WHERE b.id = $1::bigint AND b.status = 'held' AND b.details_saved_at IS NOT NULL AND b.pay_kind IN ('deposit', 'prepaid') AND b.gift_card_id IS NULL
     AND ($8::jsonb IS NULL OR b.party_options = $8::jsonb)
   FOR UPDATE OF b),
 o AS (SELECT c.id, c.kind, c.balance_cents,
     CASE WHEN c.kind = 'money' THEN LEAST(c.balance_cents, $3::bigint) ELSE LEAST($3::bigint, CASE WHEN $7::jsonb IS NULL THEN c.party * LEAST(b.per_guest, c.amount_cents / c.party)
       ELSE (SELECT COALESCE(sum(LEAST(u.v, c.amount_cents / c.party)), 0) FROM (SELECT g::bigint AS v FROM jsonb_array_elements_text($7::jsonb) g
         ORDER BY 1 DESC LIMIT c.party) u) END) END AS took
   FROM tb_gift_cards c, b
   WHERE NOT EXISTS (SELECT 1 FROM tb_payments p WHERE p.booking_id = b.id AND p.status = 'pending' AND p.session_expires_at > now())
     AND c.code_hash = $2::text AND c.state = 'active' AND c.valid_until > now() AND upper(c.currency) = upper(b.currency) AND $3::bigint > 0
     AND ((c.kind = 'money' AND c.balance_cents > 0) OR (c.kind = 'experience' AND c.uses_left = 1 AND c.experience_code = b.exp_code))
   FOR UPDATE OF c),
 u AS (UPDATE tb_gift_cards c SET
     balance_cents = CASE WHEN c.kind = 'money' THEN c.balance_cents - o.took ELSE c.balance_cents END,
     uses_left = CASE WHEN c.kind = 'experience' THEN 0 ELSE c.uses_left END,
     closed_at = CASE WHEN c.kind = 'experience' OR c.balance_cents - o.took = 0 THEN now() ELSE c.closed_at END, updated_at = now()
   FROM o WHERE c.id = o.id AND o.took > 0
   RETURNING c.id, c.kind, c.balance_cents, o.took),
 l AS (INSERT INTO tb_gift_ledger (card_id, kind, amount_cents, uses_delta, balance_after, booking_id, by_role)
   SELECT id, CASE WHEN kind = 'money' THEN 'redeem' ELSE 'use' END, CASE WHEN kind = 'money' THEN -took ELSE 0 END,
     CASE WHEN kind = 'experience' THEN -1 ELSE 0 END, balance_cents, $1::bigint, 'guest' FROM u RETURNING id),
 bk AS (UPDATE tb_bookings SET gift_card_id = u.id, gift_cents = u.took,
     price_option = CASE WHEN pay_kind = 'prepaid' THEN $4::text ELSE price_option END,
     per_guest_cents = CASE WHEN pay_kind = 'prepaid' THEN $5::bigint ELSE per_guest_cents END,
     pay_cents = CASE WHEN pay_kind = 'prepaid' THEN $6::bigint ELSE pay_cents END, updated_at = now()
   FROM u WHERE tb_bookings.id = $1::bigint RETURNING tb_bookings.gift_cents, tb_bookings.pay_cents)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM b),
  'open', EXISTS (SELECT 1 FROM tb_payments p, b WHERE p.booking_id = b.id AND p.status = 'pending' AND p.session_expires_at > now()), 'applied', EXISTS (SELECT 1 FROM l),
  'gift_cents', (SELECT gift_cents FROM bk), 'pay_cents', (SELECT pay_cents FROM bk))`

// giftApplied is what applyGift answers.
type giftApplied struct {
	Found     bool   `json:"found"`   // the booking is held, with details, a deposit or prepaid, and had no gift
	Open      bool   `json:"open"`    // a Checkout session is open, so no card is taken
	Applied   bool   `json:"applied"` // the card paid something
	GiftCents *int64 `json:"gift_cents"`
	PayCents  *int64 `json:"pay_cents"`
}

// applyGift runs applyGiftSQL. due is what the booking owes now; the plan is
// the prepaid one (zero for a deposit).
func applyGift(bookingID int64, codeHash string, due int64, plan payPlan) (giftApplied, error) {
	var out giftApplied
	err := dbJSON(applyGiftSQL, &out, bookingID, codeHash, due, plan.Option, plan.PerGuest, plan.PayCents, plan.unitsJSON(), plan.countsJSON())
	return out, err
}

// restoreExpiredGiftsSQL ($1 batch) gives back what a gift card paid towards a
// booking that expired (a lapsed hold, or a slot lost after payment): the
// money, or the card's one use, with a restore line, in ONE statement. A
// booking is picked only while its card is active and has no restore line for
// it yet; one booking per card per run, so a card hit by two expired bookings
// gets the second one on the next run. It answers how many it restored.
const restoreExpiredGiftsSQL = `WITH p AS (SELECT DISTINCT ON (gift_card_id) id FROM tb_bookings
    WHERE status = 'expired' AND gift_cents > 0 AND gift_card_id IS NOT NULL
      AND EXISTS (SELECT 1 FROM tb_gift_cards c WHERE c.id = tb_bookings.gift_card_id AND c.state = 'active')
      AND NOT EXISTS (SELECT 1 FROM tb_gift_ledger g WHERE g.booking_id = tb_bookings.id AND g.kind = 'restore')
    ORDER BY gift_card_id, id LIMIT $1::int),
s AS (SELECT id, gift_card_id, gift_cents FROM tb_bookings WHERE id IN (SELECT id FROM p) ORDER BY id FOR UPDATE SKIP LOCKED),
gu AS (UPDATE tb_gift_cards c SET balance_cents = c.balance_cents + CASE WHEN c.kind = 'money' THEN s.gift_cents ELSE 0 END,
    uses_left = CASE WHEN c.kind = 'experience' THEN 1 ELSE c.uses_left END, closed_at = NULL, updated_at = now()
  FROM s WHERE c.id = s.gift_card_id AND c.state = 'active'
    AND NOT EXISTS (SELECT 1 FROM tb_gift_ledger g WHERE g.booking_id = s.id AND g.kind = 'restore')
  RETURNING c.id, c.kind, c.balance_cents, s.id AS booking_id, s.gift_cents),
gl AS (INSERT INTO tb_gift_ledger (card_id, kind, amount_cents, uses_delta, balance_after, booking_id, by_role)
  SELECT id, 'restore', CASE WHEN kind = 'money' THEN gift_cents ELSE 0 END, CASE WHEN kind = 'experience' THEN 1 ELSE 0 END,
    balance_cents, booking_id, 'system' FROM gu RETURNING 1)
SELECT jsonb_build_object('n', (SELECT count(*) FROM gl))`
