package main

import (
	"fmt"
	"html"
	"net/url"
	"strings"
)

const (
	mailConfirm  = "confirm"
	mailChange   = "change"
	mailCancel   = "cancel"
	mailReminder = "reminder"
	mailOwner    = "owner"
	// Payment mail: the link to pay a no-show fee that needs the guest, a
	// refund the owner made, and a payment taken for a table that was lost.
	mailPayLink = "pay_link"
	mailRefund  = "refund"
	mailLost    = "lost"
)

// feeLinkMailSQL ($1 booking) is the open Checkout link of a no-show fee that
// needs the guest, or null.
const feeLinkMailSQL = `SELECT COALESCE((SELECT jsonb_build_object('url', checkout_url, 'cents', amount_cents, 'currency', currency)
  FROM tb_payments WHERE booking_id = $1::bigint AND kind = 'fee' AND status = 'requires_action' ORDER BY id DESC LIMIT 1), 'null'::jsonb)`

// cancelPayMailSQL ($1 booking) says what became of the payment of a cancelled
// booking: refund (a deposit or prepaid payment is being or was refunded), kept
// (it stays paid) and late (the cancellation came after the free window).
const cancelPayMailSQL = `SELECT jsonb_build_object(
  'refund', EXISTS (SELECT 1 FROM tb_payments WHERE booking_id = $1::bigint AND kind IN ('deposit', 'prepaid') AND status IN ('refund_due', 'refunded', 'refund_failed')),
  'kept', EXISTS (SELECT 1 FROM tb_payments WHERE booking_id = $1::bigint AND kind IN ('deposit', 'prepaid') AND status = 'paid'),
  'late', COALESCE((SELECT cancelled_at > cancel_by FROM tb_bookings WHERE id = $1::bigint), false))`

// refundedMailSQL ($1 booking) is the amount refunded on the booking so far.
const refundedMailSQL = `SELECT to_jsonb(COALESCE(sum(refunded_cents), 0)::bigint) FROM tb_payments WHERE booking_id = $1::bigint`

// mailLinks are the absolute links of a guest mail. They are empty when the
// sealed manage secret cannot be opened or the site origin is unknown; the
// text then sends the guest to the link in their confirmation email.
type mailLinks struct{ Manage, Calendar string }

// linksFor opens the sealed secret of the booking and builds the links.
func linksFor(b *bookingView, origin string) mailLinks {
	if origin == "" {
		return mailLinks{}
	}
	tok, ok := open(b.TokenSealed, fmt.Sprintf("tok:%d", b.ID))
	if !ok || !tokenRe.MatchString(tok) {
		return mailLinks{}
	}
	key, err := hmacKey()
	if err != nil {
		return mailLinks{}
	}
	return mailLinks{
		Manage:   origin + pathManage + "?" + url.Values{"t": {tok}}.Encode(),
		Calendar: origin + "/p/table-booking/ics/" + icsToken(key, tok),
	}
}

const noLinkText = "Please use the link in your confirmation email to change or cancel."

// when is "Friday 15 January 2027 at 20:15" in the venue's time zone.
func whenText(b *bookingView, s engineSettings) string {
	return b.Starts().In(s.Loc).Format("Monday 2 January 2006 [at] 15:04")
}

// firstName is the first word of a name, "" for none.
func firstName(name string) string {
	first, _, _ := strings.Cut(plainText(name, false), " ")
	return first
}

// compose builds one mail: the subject, the text and the html. Every value
// that came from a guest goes through plainText; the html is escaped. The
// owner mail carries no dietary note, and no mail carries one.
func compose(kind string, b *bookingView, s engineSettings, origin string) (subject, text, htmlBody string) {
	venue := plainText(s.Venue, false)
	at := ""
	if venue != "" {
		at = " at " + venue
	}
	when := strings.Replace(whenText(b, s), "[at]", "at", 1)
	facts := []string{when, fmt.Sprintf("%d guests", b.Party)}
	if b.Ref != "" {
		facts = append([]string{"Booking " + b.Ref}, facts...)
	}
	cur := b.Currency
	if cur == "" {
		cur = s.Currency
	}
	if b.AreaName != "" {
		facts = append(facts, plainText(b.AreaName, false))
	}
	hello := "Hi"
	if f := firstName(b.Name); f != "" {
		hello += " " + f
	}
	l := linksFor(b, origin)
	var lines []string
	switch kind {
	case mailConfirm:
		subject = "Your table" + at + " is booked"
		lines = append(lines, hello+",", "", "Your table is booked.", "")
	case mailChange:
		subject = "Your booking" + at + " was changed"
		lines = append(lines, hello+",", "", "Your booking was changed. These are the new details.", "")
	case mailReminder:
		subject = "Are you still coming" + at + "?"
		lines = append(lines, hello+",", "", "A reminder of your booking. If your plans changed, please let us know so we can offer the table to someone else.", "")
	case mailCancel:
		subject = "Your booking" + at + " was cancelled"
		lines = append(lines, hello+",", "", "Your booking was cancelled.")
		lines = append(lines, cancelPayLines(b, cur, s)...)
		lines = append(lines, "")
	case mailPayLink:
		var fee struct {
			URL      string `json:"url"`
			Cents    int64  `json:"cents"`
			Currency string `json:"currency"`
		}
		if err := dbJSON(feeLinkMailSQL, &fee, b.ID); err != nil || fee.URL == "" || !checkoutURLOK(fee.URL) {
			return "", "", ""
		}
		subject = "Payment needed for your booking " + b.Ref
		lines = append(lines, hello+",", "", "We could not take the no-show fee of "+amountText(fee.Cents, fee.Currency)+" from your saved card. Please pay it within 23 hours:", "",
			"Pay now: "+fee.URL, "")
	case mailRefund:
		var refunded int64
		if err := dbJSON(refundedMailSQL, &refunded, b.ID); err != nil || refunded <= 0 {
			return "", "", ""
		}
		subject = "Your refund for booking " + b.Ref
		lines = append(lines, hello+",", "", "We have refunded "+amountText(refunded, cur)+" to your card for booking "+b.Ref+".", "")
	case mailLost:
		subject = "We could not keep your table" + at
		lines = append(lines, hello+",", "", "We could not keep your table for "+when+".")
		if b.PayKind == "guarantee" {
			lines = append(lines, "Your card was saved but not charged.")
		} else {
			lines = append(lines, "Your payment of "+amountText(b.PayCents, cur)+" is being refunded.")
		}
		lines = append(lines, "", "We are sorry. You are welcome to book again.", "")
	case mailOwner:
		state := "New or changed booking"
		if b.Status == "cancelled" {
			state = "Cancelled booking"
		}
		subject = state + " " + b.Ref
		lines = append(lines, state+".", "")
		facts = append(facts, "Guest: "+plainText(b.Name, false))
		if p := plainText(b.Phone, false); p != "" {
			facts = append(facts, "Phone: "+p)
		}
		if e := plainText(b.Email, false); e != "" {
			facts = append(facts, "Email: "+e)
		}
		if o := plainText(b.Occasion, false); o != "" {
			facts = append(facts, "Occasion: "+o)
		}
		if b.Pays() {
			facts = append(facts, "Payment: "+ownerPayText(b, cur))
		}
	}
	if kind != mailLost {
		lines = append(lines, facts...)
	}
	if kind == mailConfirm || kind == mailChange {
		for _, l := range payLines(b, s) {
			lines = append(lines, "", l)
		}
	}
	if kind == mailConfirm || kind == mailChange || kind == mailReminder {
		lines = append(lines, "")
		if l.Manage != "" {
			lines = append(lines, "Change or cancel: "+l.Manage)
			if kind != mailReminder {
				lines = append(lines, "Add to calendar: "+l.Calendar)
			}
		} else {
			lines = append(lines, noLinkText)
		}
		if s.Address != "" {
			lines = append(lines, "", "Getting here: "+plainText(s.Address, false))
		}
	}
	if kind != mailOwner {
		if contact := contactLine(s); contact != "" {
			lines = append(lines, "", contact)
		}
	}
	text = strings.Join(lines, "\n")
	return subject, text, htmlOf(lines)
}

// cancelPayLines say what happens to the money of a cancelled booking.
func cancelPayLines(b *bookingView, cur string, s engineSettings) []string {
	if !b.Pays() {
		return nil
	}
	var st struct {
		Refund bool `json:"refund"`
		Kept   bool `json:"kept"`
		Late   bool `json:"late"`
	}
	if err := dbJSON(cancelPayMailSQL, &st, b.ID); err != nil {
		return nil
	}
	by := cancelByText(b, s.Loc)
	switch {
	case st.Refund && b.PayKind == "prepaid":
		return []string{"", "Your payment of " + amountText(b.PayCents, cur) + " will be refunded to your card."}
	case st.Refund:
		return []string{"", "Your deposit of " + amountText(b.PayCents, cur) + " will be refunded to your card."}
	case st.Kept && b.PayKind != "guarantee" && by != "":
		return []string{"", "Your deposit is kept, as the cancellation was after " + by + "."}
	case b.PayKind == "guarantee" && st.Late && by != "":
		return []string{"", "The no-show fee may still be charged, as the cancellation was after " + by + "."}
	}
	return nil
}

// ownerPayText is the payment of a booking for the owner mail.
func ownerPayText(b *bookingView, cur string) string {
	switch b.PayKind {
	case "guarantee":
		return "card saved, no-show fee " + amountText(b.NoShowFee, cur)
	case "deposit":
		return "deposit " + amountText(b.PayCents, cur) + " paid"
	}
	return "paid in full " + amountText(b.PayCents, cur)
}

// contactLine is "Questions? Call 555 0100 or write to a@b.c".
func contactLine(s engineSettings) string {
	var parts []string
	if p := plainText(s.Phone, false); p != "" {
		parts = append(parts, "call "+p)
	}
	if e := plainText(s.Contact, false); e != "" {
		parts = append(parts, "write to "+e)
	}
	if len(parts) == 0 {
		return ""
	}
	return "Questions? Please " + strings.Join(parts, " or ") + "."
}

// linkLabels are the lines the plugin builds itself that carry a link. Only
// these become anchors: any other line may hold guest text, which is never
// linked.
var linkLabels = map[string]bool{"Change or cancel": true, "Add to calendar": true, "Pay now": true, "See your gift card": true, "Pay securely here": true}

// htmlOf is the text as escaped paragraphs; a line of linkLabels with a link
// becomes an anchor.
func htmlOf(lines []string) string {
	var b strings.Builder
	for _, ln := range lines {
		if ln == "" {
			continue
		}
		label, link, ok := strings.Cut(ln, ": ")
		if ok && linkLabels[label] && strings.HasPrefix(link, "https://") && !strings.ContainsAny(link, " \"<>") {
			b.WriteString("<p>" + html.EscapeString(label) + `: <a href="` + html.EscapeString(link) + `">` + html.EscapeString(link) + "</a></p>\n")
			continue
		}
		b.WriteString("<p>" + html.EscapeString(ln) + "</p>\n")
	}
	return b.String()
}

// wanted reports whether a mail of the kind still makes sense for the
// booking's status.
func wanted(kind string, b *bookingView) bool {
	switch kind {
	case mailCancel:
		return b.Status == "cancelled"
	case mailOwner:
		return b.Status == "confirmed" || b.Status == "cancelled"
	case mailPayLink:
		return b.Status == "no_show" || b.Status == "cancelled"
	case mailRefund:
		return b.Status == "confirmed" || b.Status == "cancelled" || b.Status == "no_show" ||
			b.Status == "seated" || b.Status == "left"
	case mailLost:
		return b.Status == "expired" || b.Status == "held" || b.Status == "cancelled"
	}
	return b.Status == "confirmed"
}
