package main

import (
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// payViewSQL reads what the pay step shows of a held booking ($1 the id): the
// stored deposit and fee, the currency, and the link of the newest pending
// session that is still open.
const payViewSQL = `SELECT jsonb_build_object('deposit', b.deposit_cents, 'fee', b.noshow_fee_cents, 'currency', b.currency,
   'url', (SELECT y.checkout_url FROM sbk_payments y WHERE y.booking_id = b.id AND y.kind = b.payment_mode AND y.status = 'pending'
     AND y.session_expires_at > now() ORDER BY y.id DESC LIMIT 1))
 FROM sbk_bookings b WHERE b.id = $1::bigint`

type payView struct {
	Deposit  int64   `json:"deposit"`
	Fee      int64   `json:"fee"`
	Currency string  `json:"currency"`
	URL      *string `json:"url"`
}

// amountText is "30 EUR": the amount and its currency code.
func amountText(cents int64, cur string) string {
	return plainAmount(cents, cur) + " " + strings.ToUpper(cur)
}

// pagePay is the pay step: /appointments/details?t=<hold token> for a held
// booking that has a deposit or a card to take. Amounts come from the stored
// booking, never from the query. The page never calls Stripe: it shows the
// stored Checkout link, or the form that makes one.
func pagePay(p sdk.PageContext, set settings, key []byte, secret string, h *heldVisit, b *bookingRef) sdk.PageContext {
	var v *payView
	if err := dbJSON(payViewSQL, &v, b.ID); err != nil || v == nil {
		return notice(p, set, "error", "", "")
	}
	rules, err := loadPayRules(lineServiceIDs(h.Items))
	if err != nil {
		return notice(p, set, "error", "", "")
	}
	lines := serviceLines(h.Items)
	if len(lines) == 0 {
		return notice(p, set, "gone", "", "Choose a time again")
	}
	c := map[string]any{
		"steps": flowSteps(3, true), "title": "Secure your booking", "token": p.Query[qToken],
		"summary":     summaryText(lines, h.StaffName, set.Loc, v.Currency),
		"action":      routePrefix + routePay,
		"agree_label": "I agree to the cancellation policy",
	}
	if until := parseUTC(h.ExpiresAt); !until.IsZero() {
		c["held_until"] = "We hold this time until " + until.In(set.Loc).Format("15:04 MST") + "."
	}
	freeBy := freeUntil(parseUTC(lines[0].StartsAt), set)
	switch b.PaymentMode {
	case "deposit":
		label := "Deposit"
		if plan := planPayment(h.Items, rules, set.DepositPercentDefault); plan.DepositCents == v.Deposit && plan.Percent > 0 {
			label += " (" + strconv.FormatInt(plan.Percent, 10) + "%)"
		}
		c["deposit_label"], c["to_pay"], c["to_pay_now"] = label, amountText(v.Deposit, v.Currency), amountText(v.Deposit, v.Currency)
		c["policy"] = depositPolicy(freeBy, catalogNow(), set.Loc)
		c["button"], c["button_hint"] = "Pay deposit", "You enter your card on Stripe's page."
	default:
		c["card_text"] = "We save your card with Stripe. Nothing is charged now."
		c["fee_text"] = "If you miss the visit without cancelling, a " + amountText(v.Fee, v.Currency) + " no-show fee is charged."
		c["agree_label"] = "I agree"
		c["button"] = "Save card and book"
	}
	if v.URL != nil && checkoutURLOK(*v.URL) {
		c["pay_href"], c["pay_label"] = *v.URL, "Continue to Stripe's secure page"
	}
	if p.Query[qStep] == "agree" {
		c["problem"] = "Please tick the box to agree."
	}
	return placeBlock(p, "sbk_pay", c)
}

// depositPolicy is the pay step's policy line. Once the free-cancel cutoff has
// passed it says so instead of naming a date in the past.
func depositPolicy(freeBy, now time.Time, loc *time.Location) string {
	if !freeBy.After(now) {
		return "Free cancellation has passed. The deposit is kept if you cancel this visit."
	}
	return "You can move or cancel free until " + whenText(freeBy, loc) + ". After that the deposit is kept."
}
