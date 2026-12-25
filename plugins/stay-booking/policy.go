package main

import "time"

// payPlan splits what a booking costs into what is charged now and what is
// left to pay at the hotel.
type payPlan struct {
	Mode            string
	PayNow, Balance int64
}

// planPayment splits q.Total (the quote with the extras merged in; it holds
// the city tax collected online and never the city tax due at the hotel).
// full charges all of it. deposit charges the half-up percent of the total
// without the online city tax, plus that tax. pay_at_hotel, or payAtHotel set
// by a guest who chose it, charges nothing now.
func planPayment(q quoteResult, p ratePlan, payAtHotel bool) payPlan {
	switch {
	case payAtHotel || p.PayMode == "pay_at_hotel":
		return payPlan{Mode: "pay_at_hotel", Balance: q.Total}
	case p.PayMode == "deposit":
		now := ((q.Total-q.CityTaxOnline)*int64(p.DepositPct)+50)/100 + q.CityTaxOnline
		now = min(now, q.Total)
		return payPlan{Mode: "deposit", PayNow: now, Balance: q.Total - now}
	}
	return payPlan{Mode: "full", PayNow: q.Total}
}

// planPaymentFor is planPayment for a stay of a room kind on the hotel-local
// date today: a whole-home deposit plan whose balance date (check-in minus
// balance_days_before) is today or earlier is paid in full now (inWindow).
func planPaymentFor(q quoteResult, p ratePlan, kind, checkIn, today string) (pay payPlan, inWindow bool) {
	pay = planPayment(q, p, false)
	if pay.Mode != "deposit" || kind != kindHome {
		return pay, false
	}
	if balanceDueDate(checkIn, p) <= today {
		return payPlan{Mode: "full", PayNow: q.Total}, true
	}
	return pay, false
}

// balanceDueDate is check-in minus the plan's balance days, YYYY-MM-DD.
func balanceDueDate(checkIn string, p ratePlan) string {
	return addDays(checkIn, -p.BalanceDaysBefore)
}

// cancelDeadline is the last local day a cancellation is refunded: check-in
// minus the plan's days. ok is false for a non-refundable plan.
func cancelDeadline(checkIn string, p ratePlan) (date string, ok bool) {
	if p.CancelDaysBefore == nil {
		return "", false
	}
	in, err := time.Parse(dateLayout, checkIn)
	if err != nil {
		return "", false
	}
	return in.AddDate(0, 0, -*p.CancelDaysBefore).Format(dateLayout), true
}

// refundInput is what the cancellation rule reads of a booking. CancelDeadline
// is the stored deadline date, empty for a non-refundable plan.
type refundInput struct {
	PaidCents, RefundedCents int64
	CheckIn, CancelDeadline  string
}

// refundFor applies the cancellation rule on the hotel-local date today.
// Up to and including the deadline the guest cancels and gets back what was
// paid and not yet refunded (an online city tax included, one paid at the
// hotel never was). After it, a refundable booking can only ask the hotel.
// A non-refundable booking cancels until the check-in day and gets nothing.
func refundFor(b refundInput, today string) (amount int64, canCancel, askUs bool) {
	if b.CancelDeadline == "" {
		return 0, today <= b.CheckIn, false
	}
	if today <= b.CancelDeadline {
		return max(b.PaidCents-b.RefundedCents, 0), true, false
	}
	return 0, false, true
}

// hotelToday is today's date in the hotel's time zone.
func hotelToday(loc *time.Location) string {
	return now().In(loc).Format(dateLayout)
}
