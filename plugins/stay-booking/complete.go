package main

import (
	"errors"
	"strings"
	"time"
)

// Outcomes of completeStripe beyond confirmBooking's four. They are stored in
// stay_webhook_events.outcome (40 characters at most).
const (
	outConfirmedLate = "confirmed_late" // the hold had run out; a unit was held again
	outRefunded      = "refunded"       // no unit was free; the payment was paid back
)

const problemLatePayment = "late_payment"

// refundBudget is the time the late refund may spend on Stripe.
const refundBudget = 6 * time.Second

// completeStripe records a paid Checkout session on its booking, once. amount
// and cur are what Stripe took (cur in Stripe's lower case): the guarded
// confirmation compares them with the stored pay-now amount and currency. Only
// the call that flipped the booking queues the mails. An amount or currency
// that differs puts the booking in attention for the owner, without a guest
// mail and without a refund. A hold that ran out first is taken again
// (lateAfterExpiry).
func completeStripe(b *bookingView, sessionID, paymentIntent string, amount int64, cur string) (string, error) {
	cur = strings.ToUpper(cur)
	out, err := confirmBooking(b.ID, amount, cur)
	if err != nil {
		return "", err
	}
	switch out {
	case outConfirmed:
		return out, finishConfirmed(b, sessionID, paymentIntent)
	case outDuplicate:
		return settleDuplicate(b, sessionID, paymentIntent, amount)
	case outMismatch:
		_ = enqueueMail(mailOwnerAlert, b.ID, "")
		return out, nil
	case outLapsed:
		return lateAfterExpiry(b, sessionID, paymentIntent, amount, cur)
	}
	return out, nil
}

// finishConfirmed is what follows the call that confirmed: the session is paid
// in the books and the guest and the owner are told, once.
func finishConfirmed(b *bookingView, sessionID, paymentIntent string) error {
	if err := markPaymentPaid(b.ID, sessionID, paymentIntent); err != nil {
		return err
	}
	if err := enqueueMail(mailConfirm, b.ID, ""); err != nil {
		return err
	}
	_ = enqueueMail(mailOwnerNew, b.ID, "")
	return nil
}

// settleDuplicate handles a paid session on a booking that is already
// confirmed. When it is the session that confirmed the booking (a repeated
// delivery), nothing changes. Any other paid session is money the booking has
// no use for (pay at hotel chosen after a card session was opened, an old
// restart session): it is recorded, the owner is told and it is paid back in
// full under a key of its own session.
func settleDuplicate(b *bookingView, sessionID, paymentIntent string, amount int64) (string, error) {
	who, err := payingSession(b.ID, sessionID)
	if err != nil {
		return "", err
	}
	if who == payRefunded {
		return outRefunded, nil
	}
	if who == payOwn {
		if err := markPaymentPaid(b.ID, sessionID, paymentIntent); err != nil {
			return "", err
		}
		return outDuplicate, ensureConfirmMail(b.ID)
	}
	// A surplus session is never marked paid: a cancel must not pick it as the
	// booking's paying payment while its refund is still to be made. It is
	// closed, and the refund (retried on the next delivery) records its intent.
	if err := markSessionExpired(b.ID, sessionID); err != nil {
		return "", err
	}
	_ = enqueueMail(mailOwnerAlert, b.ID, "")
	return refundLate(b, sessionID, paymentIntent, amount, false)
}

// ensureConfirmMail repairs a crash between the confirmation and the queuing of
// its mail: a repeated delivery finds the booking confirmed (duplicate) with no
// confirmation sent and none queued, and queues it. A mail that is queued or
// already sent (mailed_at) is not queued again.
func ensureConfirmMail(id int64) error {
	b, err := bookingByID(id)
	if err != nil {
		return err
	}
	if b == nil || !isConfirmed(b.Status) || b.MailedAt != "" || b.GuestEmail == "" {
		return nil
	}
	return enqueueMail(mailConfirm, id, "")
}

// lateAfterExpiry handles a payment for a booking that is not confirmed and
// has no live hold: the hold ran out, the expiry job ended the booking, or the
// scaffold's cleanup deleted the hold row. The room type is held again, any
// free unit, with the inventory's own hold; the booking is then confirmed. With
// no unit free the booking goes to attention and the payment is refunded in
// full. A booking in any other status (cancelled, failed) is refunded without
// a change of status; one already in attention for a late payment gets its
// refund tried again. Nothing here can book a room twice: the new hold is the
// inventory's, and the booking leaves held/expired through one guarded update.
func lateAfterExpiry(b *bookingView, sessionID, paymentIntent string, amount int64, cur string) (string, error) {
	switch {
	case b.Status == "held" || b.Status == "expired":
		h, err := holdRoom(stayQuery{CheckIn: b.CheckIn, CheckOut: b.CheckOut, Adults: b.Adults, Children: b.Children},
			b.RoomTypeID, b.RatePlanID)
		if err != nil {
			return "", err
		}
		if h.Status == "held" {
			return retakeAndConfirm(b, h, sessionID, paymentIntent, amount, cur)
		}
		flagged, err := flagAttention(b.ID, problemLatePayment)
		if err != nil {
			return "", err
		}
		if !flagged { // it changed under us: the next delivery looks again
			return outLapsed, nil
		}
		_ = enqueueMail(mailOwnerAlert, b.ID, "")
	case b.Status == "attention" && b.Problem == problemLatePayment:
	case b.Status == "cancelled" || b.Status == "failed":
		_ = enqueueMail(mailOwnerAlert, b.ID, "")
	default:
		return outLapsed, nil // confirmed, in attention for another reason, arrived: not ours to refund
	}
	return refundLate(b, sessionID, paymentIntent, amount, true)
}

// retakeAndConfirm confirms a booking on a hold taken after the payment. A
// hold that cannot be used is released again.
func retakeAndConfirm(b *bookingView, h holdOut, sessionID, paymentIntent string, amount int64, cur string) (string, error) {
	revived, err := reviveBooking(b.ID, h.HoldID, h.UnitID)
	if err != nil || !revived {
		_ = releaseRoomHold(h.HoldID)
		if err != nil {
			return "", err
		}
		return outLapsed, nil
	}
	// While the booking was expired its extras were not counted: another guest
	// may have taken the last one. Money for extras that are gone is paid back
	// in full, as for a room that is gone, rather than confirming silently.
	if over, err := extrasOverCap(b.ID); err != nil {
		_ = releaseRoomHold(h.HoldID)
		return "", err
	} else if over {
		_ = releaseRoomHold(h.HoldID)
		flagged, err := flagAttention(b.ID, problemLatePayment)
		if err != nil {
			return "", err
		}
		if !flagged {
			return outLapsed, nil
		}
		_ = enqueueMail(mailOwnerAlert, b.ID, "")
		return refundLateMail(b, sessionID, paymentIntent, amount, true, mailExtrasRefund, "")
	}
	out, err := confirmBooking(b.ID, amount, cur)
	if err != nil {
		return "", err // held again with a live hold: the next delivery confirms it
	}
	switch out {
	case outConfirmed:
		if b.HoldID != 0 && b.HoldID != h.HoldID {
			_ = releaseRoomHold(b.HoldID) // the lapsed row, if the cleanup has not deleted it yet
		}
		return outConfirmedLate, finishConfirmed(b, sessionID, paymentIntent)
	case outDuplicate:
		_ = releaseRoomHold(h.HoldID)
		return settleDuplicate(b, sessionID, paymentIntent, amount)
	case outMismatch:
		_ = enqueueMail(mailOwnerAlert, b.ID, "")
	}
	return out, nil
}

// refundLate pays a payment back in full. The idempotency key is the same on
// every try of one session, so a retry reuses the refund, and differs between
// sessions, so a second payment of a booking is refunded too. tell mails the
// guest that the payment arrived after the room was released. A refund that did not go through is
// an error: the webhook answers 503 and Stripe sends the event again. The
// owner was told before the refund was tried.
func refundLate(b *bookingView, sessionID, paymentIntent string, amount int64, tell bool) (string, error) {
	return refundLateMail(b, sessionID, paymentIntent, amount, tell, mailLateRefund, "")
}

// refundLateMail is refundLate with the kind and payload of the guest mail to queue.
func refundLateMail(b *bookingView, sessionID, paymentIntent string, amount int64, tell bool, kind, payload string) (string, error) {
	s, ok := readFlowSettings()
	if !ok {
		return "", errors.New("settings unavailable")
	}
	refundID, err := stripeRefund(s, paymentIntent, amount, idemKey(b.PayCode, "refund-late-"+sessionID), newDeadline(refundBudget))
	if err != nil {
		return "", err
	}
	if err := markPaymentRefunded(b.ID, sessionID, paymentIntent, refundID, amount); err != nil {
		return "", err
	}
	if tell && b.GuestEmail != "" {
		_ = enqueueMail(kind, b.ID, payload)
	}
	return outRefunded, nil
}
