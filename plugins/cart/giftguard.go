package main

import (
	"strconv"
	"time"
)

// liveCard is a gift card that can be looked up, applied and spent (live, as
// defined in CONTRACT.md section 24): its code is minted, it has a balance, it
// is not disabled or expired, and it is in the shop currency.
type liveCard struct {
	ID        int64      `json:"id"`
	Balance   int64      `json:"balance"`
	Last4     string     `json:"last4"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// sqlLiveCard reads the live card of a code hash, or null. $1 code hash,
// $2 now, $3 currency.
const sqlLiveCard = `SELECT (SELECT to_jsonb(c) FROM (SELECT id, balance, last4, expires_at FROM gift_cards
  WHERE code_hash = $1::text AND balance > 0 AND disabled_at IS NULL
    AND (expires_at IS NULL OR expires_at > $2::timestamptz) AND currency = $3::text) c)`

// sqlCardByID reads a gift card of an order by id when it can still be spent:
// not disabled, not expired, in the order currency, or null. The balance is
// not read: the CHECK of the table refuses a part the balance no longer covers.
// $1 card id, $2 now, $3 currency.
const sqlCardByID = `SELECT (SELECT to_jsonb(c) FROM (SELECT id, balance, last4, expires_at FROM gift_cards
  WHERE id = $1::bigint AND disabled_at IS NULL AND (expires_at IS NULL OR expires_at > $2::timestamptz) AND currency = $3::text) c)`

// sqlGiftFails reads the failures of one scope in one hour. $1 scope, $2 hour.
const sqlGiftFails = `SELECT to_jsonb(COALESCE((SELECT n FROM gift_card_fails WHERE scope = $1::text AND hour = $2::timestamptz), 0))`

// sqlGiftFail counts one failure for the scope (unless it is empty) and for
// the site in one statement, queues the owner alarm at the failure that
// passes the site threshold (once per hour: the dedupe key carries the hour)
// and returns the site count. $1 scope or ” for none, $2 hour, $3 now,
// $4 threshold, $5 hour as unix seconds.
const sqlGiftFail = `WITH c AS (
  INSERT INTO gift_card_fails (scope, hour, n)
  SELECT s, $2::timestamptz, 1 FROM unnest(CASE WHEN $1::text = '' THEN ARRAY['all'] ELSE ARRAY[$1::text, 'all'] END) s
  ON CONFLICT (scope, hour) DO UPDATE SET n = gift_card_fails.n + 1 RETURNING scope, n
), a AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT 'owner_gift_card_alarm', 0, 'owner_gift_card_alarm:0:' || $5::text, $3::timestamptz, $3::timestamptz
  FROM c WHERE scope = 'all' AND n = $4::int + 1
  ON CONFLICT (dedupe) DO NOTHING RETURNING 1
) SELECT to_jsonb(n) FROM c WHERE scope = 'all'`

// sqlPruneGiftFails deletes the counters of hours that are over. $1 cut-off.
const sqlPruneGiftFails = `DELETE FROM gift_card_fails WHERE hour < $1::timestamptz`

// pruneGiftFails deletes the gift card counters of hours that are over.
func pruneGiftFails() error {
	return dbExec(sqlPruneGiftFails, stamp(now().Add(-2*time.Hour)))
}

// findLiveCard returns the live card of a code hash in the currency cur, nil
// when there is none.
func findLiveCard(hash, cur string) (*liveCard, error) {
	var c *liveCard
	err := dbJSON(sqlLiveCard, &c, hash, stamp(now()), cur)
	return c, err
}

// findCardByID returns the card of an order when it can still be spent, nil
// when it is disabled, expired or in another currency.
func findCardByID(id int64, cur string) (*liveCard, error) {
	var c *liveCard
	err := dbJSON(sqlCardByID, &c, id, stamp(now()), cur)
	return c, err
}

// giftScope is the counter scope of a request: its cart, "" without a valid
// cart cookie. The plugin gets no client address, so nothing else identifies a
// visitor (CONTRACT.md section 25).
func giftScope(cookie string) string {
	if !validCartID(cookie) {
		return ""
	}
	return "cart:" + cookie
}

func giftHour() time.Time { return now().UTC().Truncate(time.Hour) }

// giftBlocked reports that the scope used up its failures in this UTC hour.
// It only reads.
func giftBlocked(scope string) (bool, error) {
	if scope == "" {
		return false, nil
	}
	var n int
	if err := dbJSON(sqlGiftFails, &n, scope, stamp(giftHour())); err != nil {
		return false, err
	}
	return n >= maxGiftFailsCart, nil
}

// giftFail counts one failed code for scope (when it is not empty) and for the
// whole site. The site count never blocks a lookup; the failure that passes the
// threshold writes one log line and queues the owner alarm. Neither carries the
// code.
func giftFail(scope string) error {
	h := giftHour()
	var all int
	if err := dbJSON(sqlGiftFail, &all, scope, stamp(h), stamp(now()), maxGiftFailsAll, strconv.FormatInt(h.Unix(), 10)); err != nil {
		return err
	}
	if all == maxGiftFailsAll+1 {
		logLine("cart gift card lookups failing: over " + strconv.Itoa(maxGiftFailsAll) + " this hour")
	}
	return nil
}

// checkCard runs the guard on a typed code: a blocked scope gets no lookup, a
// code of a wrong shape or without a live card counts as a failure, anything
// else returns the card. A refusal is (nil, nil), so every caller answers the
// same way.
func checkCard(raw, cookie, cur string) (*liveCard, error) {
	scope := giftScope(cookie)
	blocked, err := giftBlocked(scope)
	if err != nil || blocked {
		return nil, err
	}
	var c *liveCard
	if code, ok := normaliseGiftCode(raw); ok {
		if c, err = findLiveCard(giftHash(code), cur); err != nil {
			return nil, err
		}
	}
	if c == nil {
		return nil, giftFail(scope)
	}
	return c, nil
}
