package main

import (
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// Gift card purchases ride the payments webhook: the session names a card
// (client_reference_id "gift-<id>", metadata tb_gift) and is trusted only
// through our own tb_gift_cards row, found by session id and card id.

// giftSessionEvent reports a session event of a gift card purchase.
func giftSessionEvent(ev stripeEvent) bool {
	return ev.Data.Object.Metadata.Kind == "gift" && (ev.Type == "checkout.session.completed" || ev.Type == "checkout.session.expired")
}

// sessionGift is the card a session names: the client reference and the
// metadata must agree. 0 when they do not.
func sessionGift(ev stripeEvent) int64 {
	obj := ev.Data.Object
	id, err := strconv.ParseInt(obj.Metadata.Gift, 10, 64)
	if err != nil || id < 1 || strconv.FormatInt(id, 10) != obj.Metadata.Gift || obj.ClientReference != "gift-"+obj.Metadata.Gift {
		return 0
	}
	return id
}

// markGiftPaidSQL ($1 session, $2 card, $3 amount taken, $4 validity in
// months, $5 intent, $6 currency) activates the pending card whose row agrees
// with what Stripe took and writes its issue line, in one statement. A replay
// or a mismatch changes nothing.
const markGiftPaidSQL = `WITH u AS (UPDATE tb_gift_cards SET state = 'active', paid_at = now(), updated_at = now(),
   balance_cents = CASE WHEN kind = 'money' THEN amount_cents ELSE 0 END,
   uses_left = CASE WHEN kind = 'experience' THEN 1 ELSE 0 END,
   valid_until = now() + make_interval(months => $4::int), stripe_intent_id = NULLIF($5::text, '')
  WHERE stripe_session_id = $1::text AND id = $2::bigint AND state = 'pending' AND amount_cents = $3::bigint AND currency = upper($6::text)
  RETURNING id, balance_cents, uses_left),
 l AS (INSERT INTO tb_gift_ledger (card_id, kind, amount_cents, uses_delta, balance_after, by_role)
  SELECT id, 'issue', balance_cents, uses_left, balance_cents, 'system' FROM u RETURNING 1)
SELECT jsonb_build_object('ok', EXISTS (SELECT 1 FROM l))`

// giftStateSQL ($1 session, $2 card) is the state of our row for the session;
// JSON null when there is none.
const giftStateSQL = `SELECT (SELECT to_jsonb(state) FROM tb_gift_cards WHERE stripe_session_id = $1::text AND id = $2::bigint)`

// flagGiftMismatchSQL ($1 session, $2 card) marks a pending card whose payment
// disagreed with its row, by setting closed_at, which a pending card has no
// other use for; the unpaid sweep keeps it.
const flagGiftMismatchSQL = `UPDATE tb_gift_cards SET closed_at = COALESCE(closed_at, now()), updated_at = now()
 WHERE stripe_session_id = $1::text AND id = $2::bigint AND state = 'pending'`

// logGiftError writes one error line for a paid purchase the owner must look at.
func logGiftError(what string, giftID int64) {
	_ = callHost(sdk.FnLog, map[string]any{"level": "error", "message": "table-booking " + what + " for gift card " + strconv.FormatInt(giftID, 10)}, nil)
}

// giftPaid settles a paid purchase and returns the outcome: gift_paid, gift_repeat
// (the card is already past pending) or gift_mismatch (amount or currency
// differ from the row: the card stays pending for the owner to look at, and
// the money is returned in the Stripe dashboard).
func giftPaid(months int, sessionID string, giftID, amountTotal int64, currency, intentID string) (string, error) {
	var res struct {
		OK bool `json:"ok"`
	}
	if err := dbJSON(markGiftPaidSQL, &res, sessionID, giftID, amountTotal, months, intentID, currency); err != nil {
		return "", err
	}
	if res.OK {
		return "gift_paid", nil
	}
	var state *string
	if err := dbJSON(giftStateSQL, &state, sessionID, giftID); err != nil {
		return "", err
	}
	switch {
	case state == nil:
		// Paid, but our row is gone (or is another one's): the money is taken.
		logGiftError("gift_paid_unknown: a paid purchase has no card", giftID)
		return "ignored", nil
	case *state == "pending":
		if err := dbExec(flagGiftMismatchSQL, sessionID, giftID); err != nil {
			return "", err
		}
		logGiftError("gift_mismatch: a paid purchase differs from its card", giftID)
		return "gift_mismatch", nil
	}
	return "gift_repeat", nil
}

// giftEvent handles a session event of a gift purchase and returns the
// outcome. No booking id is recorded with the event. An expired session is
// ignored: the pending sweep removes the unpaid card.
func giftEvent(ev stripeEvent) (string, error) {
	obj := ev.Data.Object
	id := sessionGift(ev)
	if id == 0 || ev.Type != "checkout.session.completed" || obj.Mode != "payment" || obj.PaymentStatus != "paid" {
		return "ignored", nil
	}
	intent := string(obj.PaymentIntent)
	if !stripeIntentRe.MatchString(intent) {
		intent = ""
	}
	s, err := readGiftSettings()
	if err != nil {
		return "", err
	}
	return giftPaid(s.ValidityMonths, obj.ID, id, obj.AmountTotal, strings.ToLower(obj.Currency), intent)
}
