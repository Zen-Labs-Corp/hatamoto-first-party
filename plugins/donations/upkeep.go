package main

import (
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	upkeepBudget    = 8 * time.Second // the cron call may run 10 s
	receiptBatch    = 20
	receiptMaxTry   = 5
	digestTTLSecs   = 259200 // 3 days
	digestKeyPrefix = "digest:"
)

func init() {
	guest.OnCron("upkeep", func(sdk.CronEvent) error {
		upkeep(upkeepBudget)
		return nil
	})
}

// logStep writes one warn line for a failed step: the step name and the host
// error code only, never the message text.
func logStep(step string, err error) {
	logWarn("upkeep " + step + " failed: " + hostCode(err))
}

// upkeep is the six-hourly run. Each step swallows its own error, so a failing
// step never stops the later ones and the cron never fails. Receipts and the
// digest stop when the budget is used; the next run carries on.
func upkeep(budget time.Duration) {
	deadline := now().Add(budget)
	over := func() bool { return !now().Before(deadline) }
	s, ok := loadSettings()
	if !ok {
		logStep("settings", errNoRows)
	}
	if ok {
		if err := receiptsStep(s, over); err != nil {
			logStep("receipts", err)
		}
	}
	if err := dbExec(expireSQL); err != nil {
		logStep("expire", err)
	}
	if ok && !over() {
		if err := digestStep(s); err != nil {
			logStep("digest", err)
		}
	}
	if ok {
		if err := anonymiseStep(s); err != nil {
			logStep("anonymise", err)
		}
	}
	if ok && !over() {
		if err := giftAidStep(s, over); err != nil {
			logStep("giftaid", err)
		}
	}
	if err := purgeUnpaid(); err != nil {
		logStep("unpaid", err)
	}
	if err := dbExec(purgeEventsSQL); err != nil {
		logStep("events", err)
	}
}

const (
	expireSQL = `UPDATE gifts SET status = 'expired', checkout_url = '' WHERE status = 'pending' AND created_at < now() - interval '24 hours'`
	// A gift that was never paid keeps its name and address for 30 days, then goes
	// with its declaration, and so does a donor left with no gift and no paid date.
	dropUnpaidDeclsSQL = `DELETE FROM giftaid_declarations WHERE gift_id IN (SELECT id FROM gifts
 WHERE status IN ('pending', 'expired', 'failed') AND paid_at IS NULL AND created_at < now() - interval '30 days'
 AND NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.gift_id = gifts.id) ORDER BY id LIMIT 1000)`
	dropUnpaidGiftsSQL = `DELETE FROM gifts WHERE id IN (SELECT id FROM gifts
 WHERE status IN ('pending', 'expired', 'failed') AND paid_at IS NULL AND created_at < now() - interval '30 days'
 AND NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.gift_id = gifts.id) ORDER BY id LIMIT 1000)`
	dropUnpaidDonorsSQL = `DELETE FROM donors WHERE last_gift_at IS NULL AND created_at < now() - interval '30 days'
 AND NOT EXISTS (SELECT 1 FROM gifts g WHERE g.donor_id = donors.id)
 AND NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.donor_id = donors.id)
 AND NOT EXISTS (SELECT 1 FROM giftaid_declarations x WHERE x.donor_id = donors.id)`
	purgeEventsSQL = `DELETE FROM stripe_events WHERE received_at < now() - interval '90 days'`

	// dueReceiptsSQL returns up to $2 paid gifts with an id above $1 whose
	// receipt is not sent, was tried fewer than 5 times and was paid within 3 days.
	dueReceiptsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'first_name', x.first_name,
  'last_name', x.last_name, 'email', x.email, 'tribute', x.tribute_name, 'label', x.designation_label,
  'currency', x.currency, 'amount_minor', x.amount_minor, 'paid_at', x.paid_at, 'frequency', x.frequency) ORDER BY x.id), '[]'::jsonb)
FROM (SELECT g.*, COALESCE((SELECT email FROM donors WHERE donors.id = g.donor_id), '') AS email FROM gifts g
  WHERE g.status = 'paid' AND g.receipt_sent_at IS NULL AND g.receipt_tries < 5
    AND g.paid_at > now() - interval '3 days' AND g.id > $1::bigint ORDER BY g.id LIMIT $2::int) x`

	// dayGiftsSQL returns the paid gifts with paid_at in [$1, $2), oldest first.
	dayGiftsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'first_name', x.first_name,
  'last_name', x.last_name, 'tribute', x.tribute_name, 'label', x.designation_label,
  'currency', x.currency, 'amount_minor', x.amount_minor, 'paid_at', x.paid_at) ORDER BY x.paid_at, x.id), '[]'::jsonb)
FROM gifts x WHERE x.status = 'paid' AND x.paid_at >= $1::timestamptz AND x.paid_at < $2::timestamptz`

	// The origin gift of a live subscription keeps its donor: every later instalment is copied from it.
	anonymiseGiftsSQL = `UPDATE gifts SET first_name = '', last_name = '', tribute_name = '', donor_id = NULL, anonymised = true
WHERE NOT anonymised AND created_at < $1::timestamptz
 AND NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.gift_id = gifts.id AND s.status <> 'cancelled')`
	// A donor with a live subscription keeps the address: the manage page needs it.
	anonymiseDonorsSQL = `UPDATE donors SET email = NULL, email_lc = NULL, stripe_customer_id = NULL, marketing_consent = false, consent_at = NULL
WHERE email IS NOT NULL AND last_gift_at < $1::timestamptz
 AND NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.donor_id = donors.id AND s.status <> 'cancelled')`
	anonymiseSubsSQL = `UPDATE subscriptions SET donor_id = NULL, stripe_customer_id = NULL WHERE donor_id IS NOT NULL AND status = 'cancelled' AND cancelled_at < $1::timestamptz`
)

type giftJSON struct {
	ID          int64     `json:"id"`
	FirstName   string    `json:"first_name"`
	LastName    string    `json:"last_name"`
	Email       string    `json:"email"`
	Tribute     string    `json:"tribute"`
	Label       string    `json:"label"`
	Currency    string    `json:"currency"`
	AmountMinor int64     `json:"amount_minor"`
	PaidAt      time.Time `json:"paid_at"`
	Frequency   string    `json:"frequency"`
}

func (g giftJSON) view() giftView {
	return giftView{ID: g.ID, FirstName: g.FirstName, LastName: g.LastName, Email: g.Email, Tribute: g.Tribute,
		Label: g.Label, Currency: g.Currency, AmountMinor: g.AmountMinor, PaidAt: g.PaidAt, Frequency: g.Frequency}
}

// receiptsStep sends the receipts that failed at payment time, 20 at a time.
// A host error from the database ends the step; a mail failure only counts a try.
func receiptsStep(s settings, over func() bool) error {
	var after int64
	for !over() {
		var batch []giftJSON
		if err := dbJSON(dueReceiptsSQL, &batch, after, receiptBatch); err != nil {
			return err
		}
		for _, g := range batch {
			after = g.ID
			if err := sendReceipt(s, g.view()); err != nil {
				logMailStep("receipt", err)
				if err := dbExec(receiptFailedSQL, g.ID); err != nil {
					return err
				}
				continue
			}
			if err := dbExec(receiptSentSQL, g.ID); err != nil {
				return err
			}
		}
		if len(batch) < receiptBatch {
			return nil
		}
	}
	return nil
}

// digestStep sends the owner one mail for the previous UTC day, once. The kv
// key marks the day as done, also when there were no gifts.
func digestStep(s settings) error {
	if s.NotifyMode != "daily" || s.NotifyEmail == "" {
		return nil
	}
	today := now().UTC().Truncate(24 * time.Hour)
	day := today.Add(-24 * time.Hour)
	key := digestKeyPrefix + day.Format(dateInput)
	var got struct {
		Found bool `json:"found"`
	}
	if err := callHost(sdk.FnKVGet, map[string]any{"key": key}, &got); err != nil {
		return err
	}
	if got.Found {
		return nil
	}
	var rows []giftJSON
	if err := dbJSON(dayGiftsSQL, &rows, day.Format(time.RFC3339), today.Format(time.RFC3339)); err != nil {
		return err
	}
	if len(rows) > 0 {
		gifts := make([]giftView, 0, len(rows))
		var total int64
		for _, r := range rows {
			gifts = append(gifts, r.view())
			total += r.AmountMinor
		}
		if err := sendMail(digestMail(s, day, gifts, total)); err != nil {
			logMailStep("digest", err)
			return nil
		}
	}
	return callHost(sdk.FnKVSet, map[string]any{"key": key, "value": "sent", "ttl_seconds": digestTTLSecs}, nil)
}

// anonymiseStep clears the names and addresses of gifts, cancelled
// subscriptions and donors older than the retention. Amounts, currency,
// designation, status and the Stripe subscription id stay.
func anonymiseStep(s settings) error {
	cutoff := now().UTC().AddDate(-s.RetentionYears, 0, 0).Format(time.RFC3339)
	if err := dbExec(anonymiseGiftsSQL, cutoff); err != nil {
		return err
	}
	if err := dbExec(anonymiseSubsSQL, cutoff); err != nil {
		return err
	}
	return dbExec(anonymiseDonorsSQL, cutoff)
}

// purgeUnpaid deletes gifts that never got paid, and donors who never gave, after 30 days.
func purgeUnpaid() error {
	for _, q := range []string{dropUnpaidDeclsSQL, dropUnpaidGiftsSQL, dropUnpaidDonorsSQL} {
		if err := dbExec(q); err != nil {
			return err
		}
	}
	return nil
}
