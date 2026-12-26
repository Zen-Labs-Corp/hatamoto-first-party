package main

import (
	"fmt"
	"net/url"
	"time"

	"hatamoto.dev/sdk"
)

// openCheckoutSQL ($1 booking, $2 kind) is the Checkout link of the newest
// session that still has a minute to run, or "".
const openCheckoutSQL = `SELECT to_jsonb(COALESCE((SELECT checkout_url FROM tb_payments WHERE booking_id = $1::bigint AND kind = $2::text
  AND status = 'pending' AND session_expires_at > now() + interval '1 minute' ORDER BY id DESC LIMIT 1), ''))`

// paymentStartedSQL ($1 booking) tells whether a payment row exists that was
// opened or settled: the guest paid, or is paying, and the confirmation is
// still on its way.
const paymentStartedSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM tb_payments WHERE booking_id = $1::bigint AND status IN ('pending', 'paid', 'saved')))`

// payStepCodes are the step codes the pay step shows a message for. Any other
// code (a field problem of the details form) is shown with that form.
var payStepCodes = map[string]bool{"": true, "pay": true, "agree": true, "option": true, "call": true, "paycancelled": true, "nonote": true, "error": true}

// cancelByText is the last moment of free cancellation as "Thursday 14 Jan,
// 18:00" on the venue's clock, "" when the booking has none.
func cancelByText(b *bookingView, loc *time.Location) string {
	if b.CancelByUnix == 0 {
		return ""
	}
	return time.Unix(b.CancelByUnix, 0).In(loc).Format("Monday 2 Jan, 15:04")
}

// perGuest is the per guest amount of the booking's plan.
func perGuest(b *bookingView) int64 {
	if b.PerGuest > 0 || b.Party < 1 {
		return b.PerGuest
	}
	return b.NoShowFee / int64(b.Party)
}

// payLines are the payment lines of a confirmed booking, for its page and its
// mail: what was paid or saved and until when cancelling is free. A booking
// without a payment has none.
func payLines(b *bookingView, s engineSettings) []string {
	if !b.Pays() {
		return nil
	}
	cur := b.Currency
	if cur == "" {
		cur = s.Currency
	}
	by := cancelByText(b, s.Loc)
	switch b.PayKind {
	case "guarantee":
		l := "Your card is saved, not charged."
		if by != "" {
			l += " If plans change, cancel before " + by + " and nothing is taken."
		}
		return []string{l + " A no-show is charged " + amountText(perGuest(b), cur) + " per guest."}
	case "deposit":
		l := "Deposit " + amountText(b.PayCents, cur) + " paid, taken off your bill."
		if by != "" {
			l += " Free to cancel until " + by + "."
		}
		return withGift([]string{l}, b, cur)
	case "prepaid":
		l := "Paid in full " + amountText(b.PayCents, cur) + "."
		if by != "" {
			l += " Free to cancel until " + by + " for a full refund."
		}
		return withGift([]string{l}, b, cur)
	}
	return nil
}

// withGift adds the line of a gift card that paid part of the booking.
func withGift(lines []string, b *bookingView, cur string) []string {
	if b.GiftCents > 0 {
		lines = append(lines, "Gift card: "+amountText(b.GiftCents, cur)+".")
	}
	return lines
}

// payNote is the line of the details form that says what comes next.
func payNote(b *bookingView, s engineSettings) string {
	cur := b.Currency
	if cur == "" {
		cur = s.Currency
	}
	switch b.PayKind {
	case "guarantee":
		return "On the next step you save a card. Nothing is charged unless you do not show up."
	case "deposit":
		return "On the next step you pay a deposit of " + amountText(b.PayCents, cur) + "."
	case "prepaid":
		return "On the next step you pay for this experience."
	}
	return ""
}

// pagePay is the pay step of a held booking whose details are saved: what is
// asked, the choice of price for an experience, the agreement for a guarantee,
// and the link to the open Stripe page.
func pagePay(p sdk.PageContext, s engineSettings, b *bookingView, t string) sdk.PageContext {
	cur := b.Currency
	if cur == "" {
		cur = s.Currency
	}
	by := cancelByText(b, s.Loc)
	pay := map[string]any{"kind": b.PayKind, "note": "Your card is entered on Stripe's page, not on this site.", "title": "Secure your table"}
	if b.PayKind == "prepaid" {
		pay["title"] = "Secure your booking"
	}
	if by != "" {
		pay["cancel_by_text"] = "Free to cancel until " + by + "."
	}
	switch b.PayKind {
	case "guarantee":
		pay["amount_text"] = "Card guarantee, nothing charged now"
		pay["per_guest_text"] = "A no-show is charged " + amountText(perGuest(b), cur) + " per guest, " + amountText(b.NoShowFee, cur) + " in all."
		pay["agree_needed"] = true
		pay["agree_label"] = "I agree that the no-show fee above is charged to my card if I do not show up."
		pay["button_text"] = "Save card and book"
	case "deposit":
		pay["amount_text"] = "Deposit " + amountText(b.PayCents, cur)
		pay["per_guest_text"] = amountText(perGuest(b), cur) + " per guest, taken off your bill."
		pay["button_text"] = "Pay deposit"
		giftPay(pay, b, cur, b.PayCents)
	case "prepaid":
		pay["amount_text"] = b.ExperienceName + ", " + amountText(b.PayCents, cur)
		pay["button_text"] = "Pay " + amountText(b.PayCents, cur)
		x, ok := loadExperience(b.ExperienceCode, s)
		if !ok {
			return notice(p, s, "error", "", "")
		}
		switch {
		case len(b.PartyOptions) > 0 && b.GiftCents == 0:
			plan, _, ok := expPlanQty(x, b.PartyOptions, b.Starts(), b.Party, s)
			if !ok {
				return notice(p, s, "error", pathDetails+"?"+url.Values{"t": {t}, "step": {"qty"}}.Encode(), "Choose the guests again")
			}
			unit := map[string]int64{}
			for _, r := range qtyRows(x) {
				unit[r.Label] = r.Cents
			}
			lines := make([]string, 0, len(b.PartyOptions))
			for _, c := range b.PartyOptions {
				label := c.Label
				if label == "" {
					label = "Standard"
				}
				lines = append(lines, fmt.Sprintf("%d x %s, %s each", c.Qty, label, amountText(unit[c.Label], cur)))
			}
			pay["lines"] = lines
			pay["amount_text"] = b.ExperienceName + ", " + amountText(plan.PayCents, cur)
			pay["button_text"] = "Pay " + amountText(plan.PayCents, cur)
			giftPay(pay, b, cur, plan.PayCents)
		case len(x.Options) > 0:
			var opts []map[string]any
			if x.HasBase {
				opts = append(opts, map[string]any{"value": "", "label": "Standard", "price_text": amountText(x.PerPerson, cur) + " per guest", "checked": b.PriceOption == ""})
			}
			for _, o := range x.Options {
				opts = append(opts, map[string]any{"value": o.Label, "label": o.Label, "price_text": amountText(o.Cents, cur) + " per guest", "checked": b.PriceOption == o.Label})
			}
			pay["options"] = opts
			pay["button_text"] = "Continue to payment"
			giftPay(pay, b, cur, b.PayCents)
		default:
			giftPay(pay, b, cur, b.PayCents)
		}
	default:
		return notice(p, s, "error", "", "")
	}
	var open string
	if err := dbJSON(openCheckoutSQL, &open, b.ID, b.PayKind); err == nil && checkoutURLOK(open) {
		pay["open_url"] = open
		delete(pay, "gift_field")
	}
	pay["message"] = stepText(p.Query["step"])
	c := map[string]any{
		"venue": flowName(s, b.ExperienceCode != ""), "t": t, "when_label": whenLabel(b.Starts(), s.Loc),
		"party_label": partyLabel(b),
		"until_label": "until " + b.Ends().In(s.Loc).Format("15:04"),
		"pay":         pay,
	}
	return placeBlock(p, "tb_details", c)
}

// giftPay shows a gift card on the pay step: the amount left to pay when one
// was applied (no price choice any more), else the field for its code.
func giftPay(pay map[string]any, b *bookingView, cur string, total int64) {
	if b.GiftCents == 0 {
		pay["gift_field"] = true
		return
	}
	left := total - b.GiftCents
	pay["amount_text"] = fmt.Sprint(pay["amount_text"]) + ", gift card " + amountText(b.GiftCents, cur) + " applied, " + amountText(left, cur) + " to pay"
	delete(pay, "options")
	pay["button_text"] = "Pay " + amountText(left, cur)
	if left <= 0 {
		pay["button_text"] = "Confirm booking"
	}
}
