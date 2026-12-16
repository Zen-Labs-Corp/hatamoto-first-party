package main

// Gift card upkeep, run by the hourly maintain cron. Each statement answers
// how many rows it removed, in the shape batches expects.

// dropPendingGiftsSQL ($1 batch) deletes the cards whose payment never came:
// pending for more than four days, which outlasts the three days Stripe
// retries a webhook that failed, so a payment still on its way finds its card.
// A card flagged by an amount mismatch (closed_at set, see flagGiftMismatch)
// is never removed: the owner looks at it. The state is checked again on the
// outer DELETE, so a card that was paid after the subselect is never removed.
const dropPendingGiftsSQL = `WITH d AS (DELETE FROM tb_gift_cards WHERE state = 'pending' AND id IN (SELECT id FROM tb_gift_cards WHERE state = 'pending' AND closed_at IS NULL AND created_at < now() - interval '4 days' LIMIT $1::int) RETURNING 1)
SELECT jsonb_build_object('n', (SELECT count(*) FROM d))`

// purgeGiftsSQL ($1 years, $2 batch) deletes the cards that ended more than
// $1 years ago: expired, or closed (spent or void). The end is the later of
// the expiry and the closing. An active card that has not expired stays, with
// whatever it holds. The ledger lines go with the card (ON DELETE CASCADE).
const purgeGiftsSQL = `WITH d AS (DELETE FROM tb_gift_cards WHERE state <> 'pending' AND id IN (SELECT id FROM tb_gift_cards WHERE state <> 'pending'
  AND GREATEST(COALESCE(valid_until, created_at), COALESCE(closed_at, '-infinity')) < now() - make_interval(years => $1::int)
  AND (valid_until < now() OR closed_at IS NOT NULL) LIMIT $2::int) RETURNING 1)
SELECT jsonb_build_object('n', (SELECT count(*) FROM d))`

// dropGiftMetaSQL ($1 batch) deletes the expired balance-lookup counters
// (gl:) and result links (gv:).
const dropGiftMetaSQL = `WITH d AS (DELETE FROM tb_meta WHERE key IN (SELECT key FROM tb_meta WHERE (key LIKE 'gl:%' OR key LIKE 'gv:%') AND expires_at < now() LIMIT $1::int) RETURNING 1)
SELECT jsonb_build_object('n', (SELECT count(*) FROM d))`

// giftUpkeep removes what is past its keeping time. A settings error skips
// the retention step only.
func giftUpkeep() {
	batches("giftpending", dropPendingGiftsSQL, batchSize)
	if s, err := readGiftSettings(); err != nil {
		logStep("giftsettings", err)
	} else {
		batches("giftretention", purgeGiftsSQL, s.RetentionYears, batchSize)
	}
	batches("giftmeta", dropGiftMetaSQL, batchSize)
}
