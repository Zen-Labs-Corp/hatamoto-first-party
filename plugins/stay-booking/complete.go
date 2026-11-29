package main

import "strings"

// completeStripe records a paid Checkout session on its booking, once. amount
// and cur are what Stripe took (cur in Stripe's lower case): the guarded
// confirmation compares them with the stored pay-now amount and currency. The
// outcome is confirmBooking's. Only the call that flipped the booking queues
// the mails.
func completeStripe(b *bookingView, sessionID, paymentIntent string, amount int64, cur string) (string, error) {
	out, err := confirmBooking(b.ID, amount, strings.ToUpper(cur))
	if err != nil {
		return "", err
	}
	switch out {
	case outConfirmed, outDuplicate:
		if err := markPaymentPaid(b.ID, sessionID, paymentIntent); err != nil {
			return "", err
		}
	}
	if out == outConfirmed {
		if err := enqueueMail(mailConfirm, b.ID, ""); err != nil {
			return "", err
		}
		_ = enqueueMail(mailOwnerNew, b.ID, "")
	}
	return out, nil
}
