package main

import (
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnCron("maintain", func(sdk.CronEvent) error { return maintain() })
	guest.OnCron("mail", func(sdk.CronEvent) error { return runMail() })
}

const (
	mailBudget = 8 * time.Second // of the 10 s cron limit
	// maintainBudget is the time the payment upkeep (Stripe refunds) may use.
	maintainBudget = 8 * time.Second
	mailPerRun     = 20
	batchSize      = 500
	maxBatches     = 5
	lapsedBatch    = 100
)

// dietRetentionSQL ($1 days, $2 batch) deletes the dietary note of bookings
// whose visit was more than $1 days ago.
const dietRetentionSQL = `WITH u AS (UPDATE tb_bookings SET diet_sealed = NULL
  WHERE id IN (SELECT id FROM tb_bookings WHERE diet_sealed IS NOT NULL AND starts_at < now() - make_interval(days => $1::int) LIMIT $2::int)
  RETURNING 1) SELECT jsonb_build_object('n', (SELECT count(*) FROM u))`

// anonymiseEnquiriesSQL ($1 months, $2 batch) blanks the personal and free-text
// fields of enquiries older than $1 months whose date has passed. Date, party,
// space, status and money stay.
const anonymiseEnquiriesSQL = `WITH u AS (UPDATE tb_enquiries SET name = '', email = '', phone = '', notes = '', occasion = '', budget = '', replies = '[]'::jsonb,
    anonymised_at = now(), updated_at = now()
  WHERE id IN (SELECT id FROM tb_enquiries WHERE anonymised_at IS NULL AND created_at < now() - make_interval(months => $1::int) AND day < current_date LIMIT $2::int)
  RETURNING 1) SELECT jsonb_build_object('n', (SELECT count(*) FROM u))`

// dropPastHoldsSQL ($1 batch) deletes area holds whose date is more than a day past.
const dropPastHoldsSQL = `WITH d AS (DELETE FROM tb_area_holds WHERE id IN (SELECT id FROM tb_area_holds WHERE day < current_date - 1 LIMIT $1::int) RETURNING 1)
  SELECT jsonb_build_object('n', (SELECT count(*) FROM d))`

// dropExpiredSQL ($1 batch) deletes the bookings of holds that lapsed more
// than a day ago. A booking with a payment row stays: the row has no cascade
// and money rows outlive the booking retention. So does one whose gift card
// debit was not given back yet, unless that card is no longer active.
const dropExpiredSQL = `WITH d AS (DELETE FROM tb_bookings WHERE id IN (SELECT id FROM tb_bookings WHERE status = 'expired'
  AND updated_at < now() - interval '1 day'
  AND NOT EXISTS (SELECT 1 FROM tb_payments p WHERE p.booking_id = tb_bookings.id)
  AND (tb_bookings.gift_cents = 0 OR EXISTS (SELECT 1 FROM tb_gift_ledger g WHERE g.booking_id = tb_bookings.id AND g.kind = 'restore')
    OR NOT EXISTS (SELECT 1 FROM tb_gift_cards c WHERE c.id = tb_bookings.gift_card_id AND c.state = 'active')) LIMIT $1::int) RETURNING 1) SELECT jsonb_build_object('n', (SELECT count(*) FROM d))`

// dropTokensSQL ($1 batch) deletes the used form tokens past their expiry and
// the unsent at-most-once mail whose send began a day ago.
const dropTokensSQL = `WITH t AS (DELETE FROM tb_meta WHERE key IN (SELECT key FROM tb_meta WHERE key LIKE 'ft:%' AND expires_at < now() LIMIT $1::int) RETURNING 1),
m AS (DELETE FROM tb_mail_queue WHERE id IN (SELECT id FROM tb_mail_queue WHERE at_most_once AND sending_at < now() - interval '1 day' LIMIT $1::int) RETURNING 1)
SELECT jsonb_build_object('n', (SELECT count(*) FROM t) + (SELECT count(*) FROM m))`

// batches runs a statement that answers how many rows it changed until a run
// changes fewer than the batch or maxBatches ran.
func batches(step, sql string, args ...any) {
	for range maxBatches {
		var out struct {
			N int `json:"n"`
		}
		if err := dbJSON(sql, &out, args...); err != nil {
			logStep(step, err)
			return
		}
		if out.N < batchSize {
			return
		}
	}
}

// runMail is the mail cron: release lapsed holds, queue the due reminders and
// send what is due, within the budget. A step that fails is logged and the
// next one still runs.
func runMail() error {
	deadline := now().Add(mailBudget)
	if _, err := releaseLapsed(lapsedBatch); err != nil {
		logStep("release", err)
	}
	batches("giftrestore", restoreExpiredGiftsSQL, batchSize)
	if s, err := readEngineSettings(); err != nil {
		logStep("settings", err)
	} else if _, err := queueReminders(s); err != nil {
		logStep("reminders", err)
	}
	if err := drainMail(deadline, mailPerRun); err != nil {
		logStep("mail", err)
	}
	if err := drainGiftMail(deadline, giftMailPerRun); err != nil {
		logStep("giftmail", err)
	}
	return nil
}

// maintain is the hourly cron: release lapsed holds and clear what is past
// its keeping time.
func maintain() error {
	dl := newDeadline(maintainBudget)
	if _, err := releaseLapsed(lapsedBatch); err != nil {
		logStep("release", err)
	}
	batches("giftrestore", restoreExpiredGiftsSQL, batchSize)
	if s, err := readEngineSettings(); err != nil {
		logStep("settings", err)
	} else {
		batches("diet", dietRetentionSQL, s.DietDays, batchSize)
		batches("enquiries", anonymiseEnquiriesSQL, s.EnquiryMonths, batchSize)
	}
	batches("expired", dropExpiredSQL, batchSize)
	batches("area_holds", dropPastHoldsSQL, batchSize)
	batches("tokens", dropTokensSQL, batchSize)
	giftUpkeep()
	paymentsUpkeep(dl)
	return nil
}
