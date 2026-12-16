package main

import "time"

// Gift card balance changes. Every one is ONE statement that updates
// tb_gift_cards and inserts the tb_gift_ledger line in the same breath, and
// the UPDATE's WHERE decides: under READ COMMITTED a parallel statement
// re-checks it after the row lock, so a card never goes below zero and a
// refused change writes neither. Callers never read, then write.

// redeemSQL takes $2 cents off the money card with code hash $1. $3 is the
// booking (NULL at the desk), $4 the role (guest, owner, editor, system) and
// $5 the staff user.
const redeemSQL = `WITH u AS (UPDATE tb_gift_cards SET balance_cents = balance_cents - $2::bigint, updated_at = now(),
    closed_at = CASE WHEN balance_cents - $2::bigint = 0 THEN now() ELSE closed_at END
  WHERE code_hash = $1 AND kind = 'money' AND state = 'active' AND valid_until > now() AND $2::bigint > 0 AND balance_cents >= $2::bigint
  RETURNING id, balance_cents, valid_until),
l AS (INSERT INTO tb_gift_ledger (card_id, kind, amount_cents, balance_after, booking_id, by_role, by_user)
  SELECT id, 'redeem', -$2::bigint, balance_cents, $3::bigint, $4::text, $5::text FROM u RETURNING id)
SELECT jsonb_build_object('ok', EXISTS (SELECT 1 FROM l), 'left', (SELECT balance_cents FROM u), 'until', (SELECT valid_until FROM u))`

// useSQL spends the one use of the experience card with code hash $1. $2 is
// the booking (NULL at the desk), $3 the role and $4 the staff user.
const useSQL = `WITH u AS (UPDATE tb_gift_cards SET uses_left = 0, closed_at = now(), updated_at = now()
  WHERE code_hash = $1 AND kind = 'experience' AND state = 'active' AND valid_until > now() AND uses_left = 1
  RETURNING id, party, experience_code, valid_until),
l AS (INSERT INTO tb_gift_ledger (card_id, kind, amount_cents, uses_delta, balance_after, booking_id, by_role, by_user)
  SELECT id, 'use', 0, -1, 0, $2::bigint, $3::text, $4::text FROM u RETURNING id)
SELECT jsonb_build_object('ok', EXISTS (SELECT 1 FROM l), 'party', (SELECT party FROM u), 'experience', (SELECT experience_code FROM u), 'until', (SELECT valid_until FROM u))`

// adjustSQL adds the signed, non-zero $2 cents to the active, unexpired money
// card $1 with the reason $3 (1..200 characters); the balance stays >= 0. $4
// is the role and $5 the staff user.
const adjustSQL = `WITH u AS (UPDATE tb_gift_cards SET balance_cents = balance_cents + $2::bigint, updated_at = now(),
    closed_at = CASE WHEN balance_cents + $2::bigint = 0 THEN now() ELSE NULL END
  WHERE id = $1 AND kind = 'money' AND state = 'active' AND valid_until > now() AND $2::bigint <> 0 AND balance_cents + $2::bigint >= 0
    AND length($3::text) BETWEEN 1 AND 200
  RETURNING id, balance_cents, valid_until),
l AS (INSERT INTO tb_gift_ledger (card_id, kind, amount_cents, balance_after, by_role, by_user, reason)
  SELECT id, 'adjust', $2::bigint, balance_cents, $4::text, $5::text, $3::text FROM u RETURNING id)
SELECT jsonb_build_object('ok', EXISTS (SELECT 1 FROM l), 'left', (SELECT balance_cents FROM u), 'until', (SELECT valid_until FROM u))`

// voidSQL ends the active card $1 without moving money: value and uses drop
// to zero and the ledger line records what was lost. $2 is the reason (1..200
// characters), $3 the role and $4 the staff user. The old row is locked first
// so the line states the value the void really took.
const voidSQL = `WITH o AS (SELECT id, balance_cents, uses_left FROM tb_gift_cards WHERE id = $1 AND state = 'active' AND length($2::text) BETWEEN 1 AND 200 FOR UPDATE),
u AS (UPDATE tb_gift_cards c SET state = 'void', balance_cents = 0, uses_left = 0, closed_at = now(), updated_at = now()
  FROM o WHERE c.id = o.id RETURNING c.id, o.balance_cents AS old_balance, o.uses_left AS old_uses),
l AS (INSERT INTO tb_gift_ledger (card_id, kind, amount_cents, uses_delta, balance_after, by_role, by_user, reason)
  SELECT id, 'void', -old_balance, -old_uses, 0, $3::text, $4::text, $2::text FROM u RETURNING id)
SELECT jsonb_build_object('ok', EXISTS (SELECT 1 FROM l))`

// cardByCodeSQL looks a card up by code hash $1 for the balance check and the
// desk check: value and validity only, no buyer or recipient data. It answers
// JSON null for an unknown code.
const cardByCodeSQL = `SELECT COALESCE((SELECT jsonb_build_object('id', id, 'kind', kind, 'state', state, 'balance', balance_cents,
  'amount', amount_cents, 'uses_left', uses_left, 'valid_until', valid_until, 'experience', experience_name, 'party', party,
  'currency', currency, 'tail', code_tail) FROM tb_gift_cards WHERE code_hash = $1), 'null'::jsonb)`

// giftChange is what a changing statement answers.
type giftChange struct {
	OK         bool       `json:"ok"`
	Left       *int64     `json:"left"`
	Party      *int       `json:"party"`
	Experience *string    `json:"experience"`
	Until      *time.Time `json:"until"`
}

// giftCard is what cardByCode shows of a card.
type giftCard struct {
	ID         int64      `json:"id"`
	Kind       string     `json:"kind"`
	State      string     `json:"state"`
	Balance    int64      `json:"balance"`
	Amount     int64      `json:"amount"`
	UsesLeft   int        `json:"uses_left"`
	ValidUntil *time.Time `json:"valid_until"`
	Experience string     `json:"experience"`
	Party      int        `json:"party"`
	Currency   string     `json:"currency"`
	Tail       string     `json:"tail"`
}

// Expired tells whether the card can no longer be used at t.
func (c giftCard) Expired(t time.Time) bool {
	return c.ValidUntil == nil || !c.ValidUntil.After(t)
}

// nullID is the SQL argument for an optional booking id.
func nullID(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

// redeem takes cents off a money card at the desk (bookingID 0) or against a
// booking. ok is false when the statement refused: unknown, void, expired or
// too little left; callers read the card again to say which.
func redeem(codeHash string, cents, bookingID int64, role, user string) (left int64, ok bool, err error) {
	var r giftChange
	if err := dbJSON(redeemSQL, &r, codeHash, cents, nullID(bookingID), role, user); err != nil {
		return 0, false, err
	}
	if r.Left != nil {
		left = *r.Left
	}
	return left, r.OK, nil
}

// useCard spends the one use of an experience card and tells which
// experience and how many guests it covers.
func useCard(codeHash string, bookingID int64, role, user string) (party int, experience string, ok bool, err error) {
	var r giftChange
	if err := dbJSON(useSQL, &r, codeHash, nullID(bookingID), role, user); err != nil {
		return 0, "", false, err
	}
	if r.Party != nil {
		party = *r.Party
	}
	if r.Experience != nil {
		experience = *r.Experience
	}
	return party, experience, r.OK, nil
}

// adjust changes the value of a money card by a signed amount.
func adjust(id, cents int64, reason, role, user string) (left int64, ok bool, err error) {
	var r giftChange
	if err := dbJSON(adjustSQL, &r, id, cents, reason, role, user); err != nil {
		return 0, false, err
	}
	if r.Left != nil {
		left = *r.Left
	}
	return left, r.OK, nil
}

// void ends an active card.
func void(id int64, reason, role, user string) (ok bool, err error) {
	var r giftChange
	if err := dbJSON(voidSQL, &r, id, reason, role, user); err != nil {
		return false, err
	}
	return r.OK, nil
}

// cardByCode finds a card by its code hash; nil when there is none.
func cardByCode(codeHash string) (*giftCard, error) {
	var c *giftCard
	if err := dbJSON(cardByCodeSQL, &c, codeHash); err != nil {
		return nil, err
	}
	return c, nil
}
