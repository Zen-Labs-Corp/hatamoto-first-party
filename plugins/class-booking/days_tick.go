package main

// The desk-day part of the one-minute tick (tick.go): end the Checkout of a
// hold that lapsed, and retry refunds that are due. Both are bounded per run
// (20 sessions, 10 refunds, and the tick's deadline) and safe to repeat.

// lapsedDayCheckoutsSQL lists the open Checkout sessions of holds that ran out:
// pending purchases whose every booking is a day or a room booking cancelled by
// the tick (its hold time is past), with a stored session that has not expired. The session is
// ended in Stripe, and its checkout.session.expired event then runs the normal
// release. Class holds are never listed.
const lapsedDayCheckoutsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'checkout', x.stripe_checkout_id) ORDER BY x.id), '[]'::jsonb) FROM (
 SELECT pu.id, pu.stripe_checkout_id FROM cb_purchases pu
  WHERE pu.status = 'pending' AND pu.stripe_checkout_id IS NOT NULL AND pu.checkout_expires_at > now()
    AND EXISTS (SELECT 1 FROM cb_bookings b WHERE b.purchase_id = pu.id)
    AND NOT EXISTS (SELECT 1 FROM cb_bookings b LEFT JOIN cb_sessions s ON s.id = b.session_id
                     WHERE b.purchase_id = pu.id AND NOT ((s.kind = 'day' OR b.room_id IS NOT NULL) AND b.status = 'cancelled' AND b.hold_expires_at <= now()))
  ORDER BY pu.id LIMIT 20) x`

// checkoutEndedSQL notes that the session of purchase $1 was ended, so the
// next tick does not ask again.
const checkoutEndedSQL = `UPDATE cb_purchases SET checkout_expires_at = now() WHERE id = $1::bigint AND status = 'pending'`

// dueRefundsSQL lists the bookings with a refund still due, oldest first.
const dueRefundsSQL = `SELECT COALESCE(jsonb_agg(x.id ORDER BY x.id), '[]'::jsonb) FROM (
 SELECT id FROM cb_bookings WHERE refund_state = 'due' ORDER BY id LIMIT 10) x`

// dayTick does the desk-day work of one tick. Without a ready Stripe setup there
// is nothing to call. Errors are logged by step name only.
func dayTick(over func() bool, dl deadline) {
	cfg, err := loadStripeConfig()
	if err != nil || !cfg.ready() {
		return // the settings read failing is logged by the steps that need it
	}
	var lapsed []struct {
		ID       int64  `json:"id"`
		Checkout string `json:"checkout"`
	}
	if err := dbJSON(lapsedDayCheckoutsSQL, &lapsed); err != nil {
		logStep("tick days lapsed", err)
	}
	for _, l := range lapsed {
		if over() {
			return
		}
		if err := stripeExpireSession(cfg, l.Checkout, dl); err != nil {
			logStep("tick days expire", err)
			continue
		}
		if err := dbExec(checkoutEndedSQL, l.ID); err != nil {
			logStep("tick days ended", err)
		}
	}
	var due []int64
	if err := dbJSON(dueRefundsSQL, &due); err != nil {
		logStep("tick days due", err)
	}
	for _, id := range due {
		if over() {
			return
		}
		if err := refundBooking(cfg, id, dl); err != nil {
			logStep("tick days refund", err)
		}
	}
}
