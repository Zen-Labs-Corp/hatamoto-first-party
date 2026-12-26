package main

import (
	"cmp"
	"html/template"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// A mail is built from one small document: paragraphs, label and value rows,
// links and the hotel's contact. The same document gives the text and the HTML
// part, so the two never differ.
type mailDoc struct {
	Subject string
	To      string
	Lead    []string
	Rows    [][2]string
	After   []string
	Links   [][2]string // label, URL
	Foot    []string
}

var mailTmpl = template.Must(template.New("mail").Parse(`{{range .Lead}}<p>{{.}}</p>
{{end}}{{if .Rows}}<table>{{range .Rows}}<tr><td>{{index . 0}}</td><td>{{index . 1}}</td></tr>
{{end}}</table>
{{end}}{{range .After}}<p>{{.}}</p>
{{end}}{{range .Links}}<p>{{index . 0}}: <a href="{{index . 1}}">{{index . 1}}</a></p>
{{end}}{{if .Foot}}<hr>
{{range .Foot}}<p>{{.}}</p>
{{end}}{{end}}`))

func (d mailDoc) text() string {
	var b strings.Builder
	for _, l := range d.Lead {
		b.WriteString(l + "\n\n")
	}
	for _, r := range d.Rows {
		b.WriteString(r[0] + ": " + r[1] + "\n")
	}
	if len(d.Rows) > 0 {
		b.WriteString("\n")
	}
	for _, l := range d.After {
		b.WriteString(l + "\n\n")
	}
	for _, l := range d.Links {
		b.WriteString(l[0] + ": " + l[1] + "\n")
	}
	if len(d.Links) > 0 {
		b.WriteString("\n")
	}
	for _, l := range d.Foot {
		b.WriteString(l + "\n")
	}
	return b.String()
}

func (d mailDoc) out() (outMail, bool, error) {
	var h strings.Builder
	if err := mailTmpl.Execute(&h, d); err != nil {
		return outMail{}, false, err
	}
	return outMail{To: d.To, Subject: d.Subject, Text: d.text(), HTML: h.String()}, true, nil
}

// attentionText is what the owner reads for a booking in attention.
var attentionText = map[string]string{
	problemLatePayment: "A payment arrived after the room was released and no room was free. It is being refunded in full.",
	"amount_mismatch":  "The amount Stripe took is not the amount the booking asks for. Nothing was refunded; please check the payment in Stripe.",
}

// compose builds the message of a queue entry. ok is false when there is
// nothing to send: the booking is unknown, not in the state the mail needs, or
// there is no recipient (an owner mail without a contact email is logged and
// skipped). The feed mails of the owner have a feed id as ref (composeFeedMail)
// and the clash mail an event id (composeClashMail).
func compose(kind string, ref int64, payload string) (outMail, bool, error) {
	if kind == mailOwnerFeedBroken || kind == mailOwnerFeedRecovered {
		return composeFeedMail(kind, ref)
	}
	if kind == mailOwnerChannelClash {
		return composeClashMail(ref)
	}
	b, err := bookingByID(ref)
	if err != nil || b == nil {
		return outMail{}, false, err
	}
	s := loadFlowSettings()
	doc, ok := composeDoc(kind, b, s, payload)
	if !ok {
		return outMail{}, false, nil
	}
	if strings.HasPrefix(kind, "owner") || kind == mailAsk {
		if s.ContactEmail == "" {
			logLine("stay-booking mail " + kind + " skipped: no contact email")
			return outMail{}, false, nil
		}
		doc.To = s.ContactEmail
	} else {
		if !validEmail(b.GuestEmail) {
			return outMail{}, false, nil
		}
		doc.To = b.GuestEmail
	}
	return doc.out()
}

func isConfirmed(status string) bool {
	return status == "confirmed" || status == "arrived" || status == "departed" || status == "no_show"
}

// composeDoc is the content of each kind. Nothing is sent for a confirmation
// before the booking is confirmed, nor for one already mailed.
func composeDoc(kind string, b *bookingView, s flowSettings, payload string) (mailDoc, bool) {
	code := b.Code
	fact := lazyFact(b.RoomTypeID)
	switch kind {
	case mailConfirm:
		if !isConfirmed(b.Status) || b.MailedAt != "" {
			return mailDoc{}, false
		}
		return withEmailText(kind, confirmDoc(b, s, fact()), b, "", fact), true
	case mailGuideReady:
		doc, ok := guideReadyDoc(b, s, fact())
		if !ok {
			return mailDoc{}, false
		}
		return withEmailText(kind, doc, b, "", fact), true
	case mailCheckinInvite:
		doc, ok := checkinInviteDoc(b, s, fact())
		if !ok {
			return mailDoc{}, false
		}
		return withEmailText(kind, doc, b, "", fact), true
	case mailCancel:
		if b.Status != "cancelled" {
			return mailDoc{}, false
		}
		refund := "No refund is due."
		if b.RefundedCents > 0 {
			refund = formatMoney(b.RefundedCents, b.Currency) + " is refunded to the card you paid with."
		}
		doc := mailDoc{Subject: "Booking cancelled " + code,
			Lead:  []string{greeting(b), "Your booking " + code + " is cancelled. " + refund},
			Rows:  stayRows(b),
			After: []string{"We hope to welcome you another time."},
			Foot:  hotelFoot(s)}
		return withEmailText(kind, doc, b, refund, fact), true
	case mailLateRefund:
		if b.GuestEmail == "" {
			return mailDoc{}, false
		}
		if cents, ok := strings.CutPrefix(payload, balanceRefundPrefix); ok {
			paid, _ := strconv.ParseInt(cents, 10, 64)
			return mailDoc{Subject: "Your payment is refunded " + code,
				Lead: []string{greeting(b), "Your payment of " + formatMoney(paid, b.Currency) + " for the balance of booking " + code +
					" could not be used, because the balance was paid already or the booking is cancelled. We refunded it in full."},
				Rows: stayRows(b), Foot: hotelFoot(s)}, true
		}
		return mailDoc{Subject: "Your payment is refunded " + code,
			Lead: []string{greeting(b), "Your payment arrived after the room was released, and no room was free for your dates. " +
				"We refunded " + formatMoney(b.PayNowCents, b.Currency) + " in full. We are sorry."},
			Rows: stayRows(b), Foot: hotelFoot(s)}, true
	case mailExtrasRefund:
		if b.GuestEmail == "" {
			return mailDoc{}, false
		}
		return mailDoc{Subject: "Your payment is refunded " + code,
			Lead: []string{greeting(b), "An extra you chose is no longer available for your dates, so we could not confirm your booking. " +
				"We refunded " + formatMoney(b.PayNowCents, b.Currency) + " in full. We are sorry."},
			Rows: stayRows(b), Foot: hotelFoot(s)}, true
	case mailOwnerNew:
		if !isConfirmed(b.Status) {
			return mailDoc{}, false
		}
		return mailDoc{Subject: "New booking " + code,
			Lead: []string{"A booking was confirmed."}, Rows: append(guestRows(b), stayRows(b)...)}, true
	case mailOwnerCancel:
		if b.Status != "cancelled" {
			return mailDoc{}, false
		}
		return mailDoc{Subject: "Booking cancelled " + code,
			Lead: []string{"A guest cancelled a booking."},
			Rows: append(append(guestRows(b), stayRows(b)...), [2]string{"Refunded", formatMoney(b.RefundedCents, b.Currency)})}, true
	case mailAsk:
		return mailDoc{Subject: "Guest request about booking " + code,
			Lead: []string{"A guest asks about a booking after the free cancellation date.", capRunes(plainText(payload, false), 500)},
			Rows: append(guestRows(b), stayRows(b)...)}, true
	case mailBalanceDue, mailBalanceReminder, mailBalancePaid, mailOwnerBalanceUnpaid:
		return balanceMailDoc(kind, b, s, payload, fact)
	case mailOwnerAlert:
		why := attentionText[b.Problem]
		if why == "" {
			why = "The booking needs a look."
		}
		return mailDoc{Subject: "Booking needs attention " + code,
			Lead: []string{why}, Rows: append(guestRows(b), stayRows(b)...)}, true
	}
	return mailDoc{}, false
}

// owesBalance is true while a confirmed booking has a stored balance date and
// an unpaid balance.
func owesBalance(b *bookingView) bool {
	return b.BalanceDue != "" && b.BalancePaidAt == "" && b.BalanceCents > 0 && (b.Status == "confirmed" || b.Status == "arrived")
}

// balanceLine is the wording of the balance of a booking with a balance step:
// "Balance due by 10 Feb" and the amount while unpaid, "Balance paid" once
// paid. ok is false for a booking without one (hotel, pay at the hotel, full).
func balanceLine(b *bookingView) (label, value string, ok bool) {
	switch {
	case b.BalanceDue == "":
		return "", "", false
	case b.BalancePaidAt != "":
		return "Balance paid", shortMoney(b.BalanceCents, b.Currency), true
	}
	return "Balance due by " + shortDate(b.BalanceDue), shortMoney(b.BalanceCents, b.Currency), true
}

// fullDate writes 2027-02-10 as "10 February".
func fullDate(day string) string {
	d, err := time.Parse(dateLayout, day)
	if err != nil {
		return day
	}
	return d.Format("2 January")
}

// balanceMailDoc is the content of the four balance mails. Each is skipped
// (false) unless the booking is in the state it speaks of: balance still owed,
// or for balance_paid, paid. payload of a reminder is the days left, of
// balance_paid the cents paid.
func balanceMailDoc(kind string, b *bookingView, s flowSettings, payload string, fact func() roomFact) (mailDoc, bool) {
	amount := formatMoney(b.BalanceCents, b.Currency)
	due := fullDate(b.BalanceDue)
	rows := append(stayRows(b), [2]string{"Balance", amount}, [2]string{"Due by", due})
	var doc mailDoc
	switch kind {
	case mailBalanceDue, mailBalanceReminder:
		if !owesBalance(b) {
			return mailDoc{}, false
		}
		doc = mailDoc{Subject: "Balance due by " + shortDate(b.BalanceDue) + " " + b.Code,
			Lead:  []string{greeting(b), "The balance of " + amount + " for your stay is due by " + due + "."},
			Rows:  rows,
			After: []string{"We send a reminder 7 days and 1 day before the due date."},
			Foot:  hotelFoot(s)}
		if kind == mailBalanceReminder {
			days, _ := strconv.Atoi(payload)
			when := "in " + plural(days, "day")
			if days == 1 {
				when = "tomorrow"
			}
			doc.Subject = "Reminder: balance due by " + shortDate(b.BalanceDue) + " " + b.Code
			doc.Lead[1] = "Reminder: the balance of " + amount + " is due " + when + " (by " + due + ")."
			doc.After = nil
		}
		if link := manageLink(b); link != "" {
			doc.Links = [][2]string{{"Pay the balance", link}}
		}
	case mailBalancePaid:
		if b.BalancePaidAt == "" || b.BalanceDue == "" {
			return mailDoc{}, false
		}
		paid, _ := strconv.ParseInt(payload, 10, 64) // the booking's own balance is 0 once paid
		amount = formatMoney(paid, b.Currency)
		doc = mailDoc{Subject: "Balance received " + b.Code,
			Lead: []string{greeting(b), "Thank you. We received the balance of " + amount + ". Nothing more is due before your stay."},
			Rows: stayRows(b), Foot: hotelFoot(s)}
	case mailOwnerBalanceUnpaid:
		if !owesBalance(b) || b.BalanceDue >= hotelToday(s.Loc) {
			return mailDoc{}, false
		}
		doc = mailDoc{Subject: "Balance not paid " + b.Code,
			Lead: []string{greeting(b), "Balance not paid: " + b.Code + ", " + plainText(b.GuestName, false) + ", " + amount + ", due " + due +
				". The guest can still pay from their booking link. Nothing was cancelled."},
			Rows: append(guestRows(b), rows...)}
		doc = withEmailText(kind, doc, b, "", fact)
		doc.Lead = doc.Lead[1:] // the owner is not greeted as the guest
		return doc, true
	}
	return withEmailText(kind, doc, b, "", fact), true
}

// greeting is "Hello Ana,".
func greeting(b *bookingView) string {
	if first, _, _ := strings.Cut(strings.TrimSpace(b.GuestName), " "); first != "" {
		return "Hello " + plainText(capRunes(first, 40), false) + ","
	}
	return "Hello,"
}

func stayRows(b *bookingView) [][2]string {
	guests := plural(b.Adults, "adult")
	if b.Children > 0 {
		guests += ", " + plural(b.Children, "child")
	}
	rows := [][2]string{{"Booking", b.Code}, {"Dates", dateRange(b.CheckIn, b.CheckOut)}, {"Guests", guests}}
	if b.RatePlanName != "" {
		rows = append(rows, [2]string{"Rate", plainText(b.RatePlanName, false)})
	}
	return rows
}

func guestRows(b *bookingView) [][2]string {
	rows := [][2]string{{"Guest", plainText(b.GuestName, false)}, {"Email", plainText(b.GuestEmail, false)}}
	if b.GuestPhone != "" {
		rows = append(rows, [2]string{"Phone", plainText(b.GuestPhone, false)})
	}
	if b.ArrivalTime != "" {
		rows = append(rows, [2]string{"Arriving around", plainText(b.ArrivalTime, false)})
	}
	return rows
}

// hotelFoot is the hotel's contact: the mail cannot carry a reply-to, so the
// address is printed and the guest is asked to write to it.
func hotelFoot(s flowSettings) []string {
	var foot []string
	if s.Base.HotelName != "" {
		foot = append(foot, plainText(s.Base.HotelName, false))
	}
	if s.Address != "" {
		foot = append(foot, plainText(s.Address, false))
	}
	if s.Phone != "" {
		foot = append(foot, "Phone: "+plainText(s.Phone, false))
	}
	if s.ContactEmail != "" {
		foot = append(foot, "Email: "+s.ContactEmail, "Reply to "+s.ContactEmail)
	}
	return foot
}

// lazyFact is factFor, looked up on first use only: one lookup per mail.
func lazyFact(roomTypeID string) func() roomFact {
	var f roomFact
	var done bool
	return func() roomFact {
		if !done {
			f, done = factFor(roomTypeID), true
		}
		return f
	}
}

// confirmDoc is the booking confirmation: the stay, the price lines, what was
// paid and what is left, the times, the links and the hotel contact. A whole
// home says "on arrival", names its own check-in times and shows its
// registration number; f is the zero fact when the entry is unknown.
func confirmDoc(b *bookingView, s flowSettings, f roomFact) mailDoc {
	at := nounsOf(f.Kind).AtPlace
	rows := stayRows(b)
	if f.home() && f.Registration != "" {
		rows = append(rows, [2]string{"Registration no.", f.Registration})
	}
	for _, l := range breakdownLines(b, at) {
		rows = append(rows, [2]string{l["label"], l["amount"]})
	}
	rows = append(rows, [2]string{"Total", formatMoney(b.TotalCents, b.Currency)})
	if b.PaidCents > 0 {
		rows = append(rows, [2]string{"Paid", formatMoney(b.PaidCents, b.Currency)})
		if label, _, ok := balanceLine(b); ok && b.BalanceCents > 0 {
			rows = append(rows, [2]string{label, formatMoney(b.BalanceCents, b.Currency)})
		} else if b.BalanceCents > 0 {
			rows = append(rows, [2]string{"To pay " + at, formatMoney(b.BalanceCents, b.Currency)})
		}
	} else {
		rows = append(rows, [2]string{"To pay " + at, formatMoney(b.BalanceCents, b.Currency)})
	}
	in, out := s.Base.CheckinFrom, s.Base.CheckoutBy
	if f.home() {
		in, out = cmp.Or(f.CheckInFrom, in), cmp.Or(f.CheckOutBy, out)
	}
	rows = append(rows, [2]string{"Check-in", "from " + in}, [2]string{"Check-out", "by " + out})
	after := []string{"We will email you a link for online check-in before you arrive."}
	if b.CancelDeadline != "" {
		after = append(after, "Free cancellation until "+shortDate(b.CancelDeadline)+".")
	} else {
		after = append(after, "This rate cannot be refunded.")
	}
	doc := mailDoc{Subject: "Booking confirmed " + b.Code,
		Lead: []string{greeting(b), "Your booking " + b.Code + " is confirmed."}, Rows: rows, After: after, Foot: hotelFoot(s)}
	if origin := originOf(b.SiteOrigin); origin != "" {
		if key, err := hmacSecret(); err == nil {
			manage := stepState{Token: signCode(key, kindBooking, b.Secret)}.query()
			doc.Links = [][2]string{
				{"Manage or cancel your booking", origin + pathManage + "?" + manage.Encode()},
				{"Add to your calendar", origin + routePrefix + "/ics/" + url.PathEscape(signCode(key, kindICS, b.Secret))},
			}
			if guideReady(f) {
				doc.Links = append(doc.Links, [2]string{"Your stay and house guide", stayURL(origin, signCode(key, kindBooking, b.Secret))})
			}
		}
	}
	return doc
}
