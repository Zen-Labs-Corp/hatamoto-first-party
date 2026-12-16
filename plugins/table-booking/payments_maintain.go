package main

// orphanBatch is how many paid rows of expired bookings one run gives back.
const orphanBatch = 50

// eventsKeep is how long handled Stripe event ids are kept: Stripe retries an
// event for three days at most. eventsBatch is how many one run deletes.
const (
	eventsKeep  = "30 days"
	eventsBatch = 500
)

// orphanPaidSQL turns a paid deposit or prepaid row of an expired booking (the
// guest paid and the table was gone) into money to give back and queues the
// guest's `lost` mail once per booking, in one statement. Only rows moved now
// queue a mail, so a rerun changes nothing. $1 the batch size.
const orphanPaidSQL = `WITH r AS (UPDATE tb_payments SET status = 'refund_due', refund_attempts = 0, refund_next_at = NULL, updated_at = now()
   WHERE id IN (SELECT p.id FROM tb_payments p JOIN tb_bookings b ON b.id = p.booking_id
     WHERE p.kind IN ('deposit', 'prepaid') AND p.status = 'paid' AND b.status = 'expired' ORDER BY p.id LIMIT $1::int FOR UPDATE OF p SKIP LOCKED)
   RETURNING id, booking_id),
 m AS (INSERT INTO tb_mail_queue (kind, booking_id) SELECT '` + mailLost + `', booking_id FROM (SELECT DISTINCT booking_id FROM r) d RETURNING 1)
SELECT jsonb_build_object('n', (SELECT count(*) FROM r), 'mail', (SELECT count(*) FROM m))`

// pruneStripeEventsSQL deletes one batch of old handled event ids. $1 the batch size.
const pruneStripeEventsSQL = `DELETE FROM tb_stripe_events WHERE event_id IN (
 SELECT event_id FROM tb_stripe_events WHERE received_at < now() - interval '` + eventsKeep + `' ORDER BY received_at LIMIT $1::int)`

// paymentsUpkeep is the payment part of the hourly cron. Each step swallows its
// error and logs its code, so the next one still runs. With no row to give
// back nothing is sent to Stripe: an install without rules makes no fetch call.
func paymentsUpkeep(dl deadline) {
	var out struct {
		N int `json:"n"`
	}
	if err := dbJSON(orphanPaidSQL, &out, orphanBatch); err != nil {
		logStep("orphan_paid", err)
	}
	if err := runRefunds(dl, 0); err != nil {
		logRefund(err)
	}
	if err := dbExec(expireStaleFeesSQL, 0); err != nil {
		logStep("fee_links", err)
	}
	if err := dbExec(pruneStripeEventsSQL, eventsBatch); err != nil {
		logStep("events", err)
	}
}
