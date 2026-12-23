package main

import (
	"net/url"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// manageMessages are the messages of the step a redirect to the manage page
// asks for. A step that is a failure is shown as an alert.
var manageMessages = map[string]struct {
	Text   string
	Failed bool
}{
	stepMoved:     {"Your booking has moved. A confirmation is on its way.", false},
	stepCancelled: {"Your booking is cancelled.", false},
	stepPast:      {"This visit has already started, so it can no longer be changed online. Please call us.", true},
	stepGone:      {"That change could not be made: this booking is no longer on.", true},
	stepTaken:     {"That time is no longer free. Please pick another.", true},
	stepFirst:     {"Follow-ups are for people who have had an assessment with us. That day is too long after yours; please pick an earlier one.", true},
	stepTest:      {"That time is too soon after your test visit. Please pick a later one.", true},
}

// noShowNotice is all the manage page says of a missed visit: the fee link, if
// there is one, is in the email it was sent in.
const noShowNotice = "This visit was missed. If we emailed you a payment link for the no-show fee, it is in that email."

// paidDeposit reports whether the booking holds a deposit the client has paid,
// by card or with a gift voucher.
func (b *flowBooking) paidDeposit() bool {
	return b.PaymentMode == "deposit" && b.DepositCents > 0 && (b.DepositState == "paid" || b.voucherPaid())
}

// voucherPaid is true when a gift voucher paid part of the deposit.
func (b *flowBooking) voucherPaid() bool {
	return b.VoucherCents > 0 && (b.VoucherState == "redeemed" || b.VoucherState == "credited")
}

// cardPart is what the card paid of the deposit: all of it, less the gift
// voucher part. It is 0 when there is no card row.
func (b *flowBooking) cardPart() int64 {
	if b.DepositState == "" {
		return 0
	}
	if b.voucherPaid() {
		return max(b.DepositCents-b.VoucherCents, 0)
	}
	return b.DepositCents
}

// depositAfterCancel says what became of the deposit of a cancelled booking:
// "" when it never had a paid one. A deposit paid partly with a gift voucher
// names the card part and the voucher part on their own.
func (b *flowBooking) depositAfterCancel() string {
	if b.PaymentMode != "deposit" || b.DepositCents <= 0 {
		return ""
	}
	var lines []string
	if card := b.cardPart(); card > 0 {
		switch amt := amountText(card, b.Currency); b.DepositState {
		case "refund_due", "refunded":
			lines = append(lines, "Your deposit of "+amt+" is refunded to your card.")
		case "paid":
			lines = append(lines, "As agreed, your deposit of "+amt+" is kept.")
		}
	}
	switch amt := amountText(b.VoucherCents, b.Currency); b.VoucherState {
	case "credited":
		lines = append(lines, amt+" is back on your gift voucher.")
	case "redeemed":
		lines = append(lines, "As agreed, the "+amt+" paid with your gift voucher is kept.")
	}
	return strings.Join(lines, " ")
}

// depositIfCancelled says what cancelling now would do to the deposit: window
// is true inside the cancellation window, where nothing goes back.
func (b *flowBooking) depositIfCancelled(window bool) string {
	var lines []string
	if card := b.cardPart(); card > 0 && b.DepositState == "paid" {
		amt := amountText(card, b.Currency)
		if window {
			lines = append(lines, "Your deposit of "+amt+" is kept.")
		} else {
			lines = append(lines, "Your deposit of "+amt+" will be refunded to your card.")
		}
	}
	if b.VoucherState == "redeemed" && b.VoucherCents > 0 {
		amt := amountText(b.VoucherCents, b.Currency)
		if window {
			lines = append(lines, "The "+amt+" paid with your gift voucher is kept.")
		} else {
			lines = append(lines, amt+" will go back on your gift voucher.")
		}
	}
	return strings.Join(lines, " ")
}

// manageHrefTo is a link to the manage page of the booking.
func manageHrefTo(tok, step, date string) string {
	q := url.Values{qToken: {tok}}
	if step != "" {
		q.Set(qStep, step)
	}
	if _, ok := parseDate(date); ok {
		q.Set(qDate, date)
	}
	return pathManage + "?" + q.Encode()
}

// pageManage is /my-appointment?t=<token>: the booking, and the links to move
// or cancel it. The default view offers a move only outside the cancellation
// window; a cancel is offered until the visit starts, and nothing after. Every fact comes from the booking row.
func pageManage(p sdk.PageContext, set settings) sdk.PageContext {
	tok := p.Query[qToken]
	if tok == "" {
		return notice(p, set, "use_link", "", "")
	}
	key, err := hmacSecret()
	if err != nil {
		return notice(p, set, "error", "", "")
	}
	b, ok, err := bookingByToken(key, kindBooking, tok)
	switch {
	case err != nil:
		return notice(p, set, "error", "", "")
	case !ok || (b.Status != "confirmed" && b.Status != "cancelled" && b.Status != "no_show"):
		return notice(p, set, "not_found", "", "")
	}
	step, date := p.Query[qStep], p.Query[qDate]
	start := b.start()
	c := map[string]any{"services": serviceLabel(set, b), "when": b.whenText(set.Loc), "token": tok}
	c["heading"] = "My booking"
	if name := firstName(b.ClientName); name != "" {
		c["heading"] = "My booking, " + name
	}
	if b.StaffName != "" {
		c["with"] = b.StaffName
	}
	if where := b.where(); where != "" {
		c["where"] = where
	}
	var tests []map[string]any
	for _, t := range b.Tests {
		tests = append(tests, map[string]any{"name": testLabel(set, b, t), "when": whenText(parseUTC(t.StartsAt), set.Loc)})
	}
	if len(tests) > 0 {
		c["tests"] = tests
	}
	if m, ok := manageMessages[step]; ok {
		c["message"], c["failed"] = m.Text, m.Failed
	}
	if b.Status == "no_show" {
		c["message"], c["failed"] = noShowNotice, false
		return placeBlock(p, "sbk_manage", c)
	}
	if b.Status == "cancelled" {
		c["cancelled"], c["book_href"] = true, pathSlots
		c["message"], c["failed"] = manageMessages[stepCancelled].Text, false
		if line := b.depositAfterCancel(); line != "" {
			c["deposit_note"] = line
		}
		return placeBlock(p, "sbk_manage", c)
	}
	if !start.After(now()) {
		c["message"], c["failed"] = manageMessages[stepPast].Text, true
		return placeBlock(p, "sbk_manage", c)
	}
	if link := videoLinkOf(b); link != "" {
		c["video_link"] = link
	}
	if link := pageFormLink(set, b); link != "" {
		c["form_link"], c["form_skip"] = link, true
	}
	window := inWindow(start, set)
	hours := strconv.FormatInt(set.CancelWindowHours, 10)
	switch {
	case step == stepCall:
		c["message"], c["failed"] = "It is less than "+hours+" hours to go, so this visit cannot be moved online. Please call us.", true
	case window:
		c["window_note"] = "It's less than " + hours + " hours to go, so our cancellation policy applies."
	default:
		c["free_until"] = "Free until " + whenText(freeUntil(b.policyStart(), set), set.Loc) + "."
		if b.paidDeposit() {
			c["free_until"] = "You can move or cancel free until " + whenText(freeUntil(b.policyStart(), set), set.Loc) + ". After that the deposit is kept."
		}
	}
	if !window {
		c["move_href"] = manageHrefTo(tok, stepMove, "")
	}
	c["cancel_href"] = manageHrefTo(tok, stepCancel, "")

	switch {
	case step == stepCancel:
		c["cancel"], c["action"] = true, routePrefix+routeCancel
		c["cancel_label"] = "Cancel booking"
		if window {
			c["cancel_label"] = "Cancel anyway"
			c["policy"] = c["window_note"]
		}
		if b.paidDeposit() {
			c["deposit_note"] = b.depositIfCancelled(window)
		}
		c["back_href"] = manageHrefTo(tok, "", "")
	case !window && (step == stepMove || step == stepTaken || step == stepTest || step == stepFirst):
		g, err := moveGrid(b, set, date, tok)
		if err != nil {
			return notice(p, set, "error", "", "")
		}
		c["move"], c["action"] = true, routePrefix+routeMove
		c["days"], c["date"] = g.Days, g.Date
		if b.atCustomer() {
			c["windows"] = g.Windows
		} else {
			c["times"] = g.Times
		}
		if g.Earlier != "" {
			c["earlier"] = g.Earlier
		}
		if g.Later != "" {
			c["later"] = g.Later
		}
		if len(g.Times) == 0 && len(g.Windows) == 0 {
			c["no_times"] = "No times this day. Pick another day."
		}
		c["back_href"] = manageHrefTo(tok, "", "")
	}
	return placeBlock(p, "sbk_manage", c)
}

// moveGrid is the days and times the booking can move to: the same person,
// with the booking's own cells counting as free and no time too soon after its
// test visit.
func moveGrid(b *flowBooking, set settings, date, tok string) (slotGrid, error) {
	start, today := gridStart(set, date)
	from := localMidnight(start, set.Loc)
	avail, err := readAvailability(b.serviceIDs(), b.StaffID, from, from.AddDate(0, 0, stripDays+windowExtra), b.ID)
	if err != nil {
		return slotGrid{}, err
	}
	if !avail.complete(len(b.Items)) {
		return slotGrid{Date: start.Format(dateLayout)}, nil
	}
	in := avail.input(set, b.StaffID, bookingMode(b.Mode))
	g := buildGrid(in, set, start, today, date, b.testFloor(avail.Services, set), func(day string) string {
		return manageHrefTo(tok, stepMove, day)
	})
	if b.atCustomer() && len(g.Times) > 0 { // windows, never start times
		d, _ := parseDate(g.Date)
		g.Windows = windowRows(in, d, engineWindows(windowsOrDefault(avail.Services[0].Windows)))
		g.Times = nil
	}
	return g, nil
}
