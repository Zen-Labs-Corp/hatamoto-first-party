package main

import (
	"bytes"
	"strings"
)

// bookingFacts is what the two booking mails say about the booking: the name
// and time of its entry or event, and where to link.
type bookingFacts struct {
	Name     string
	When     string
	ZoneLine string // slots only
	Entry    slotEntry
	Found    bool // a slot entry that is readable and published
	Origin   string
}

// readBookingFacts reads the entry and time of an order. A slot or entry that
// is gone leaves a generic name and no time; err is a host or database error
// worth retrying.
func readBookingFacts(o *orderMail, s settings) (bookingFacts, error) {
	if o.SlotID != 0 {
		b, ok, err := readSlotBooking(o.EventID, o.SlotID, s.SiteURL)
		if err != nil {
			return bookingFacts{}, err
		}
		f := bookingFacts{Name: "your booking", Entry: b.Entry, Found: b.Found, Origin: b.Origin}
		if b.Found && b.Entry.Name != "" {
			f.Name = plainText(b.Entry.Name, false)
		}
		if ok {
			f.When, f.ZoneLine = b.When, b.ZoneLine
		}
		return f, nil
	}
	e, err := eventFacts(o.EventID, s)
	if err != nil {
		return bookingFacts{}, err
	}
	f := bookingFacts{Name: plainText(eventTitle(e), false), Origin: originOf(e.URL, s.SiteURL)}
	if !e.Start.IsZero() {
		f.When = whenText(e)
	}
	return f, nil
}

// onWhen is " on <when>" or nothing when the time is not known.
func onWhen(when string) string {
	if when == "" {
		return ""
	}
	return " on " + when
}

// subjectWhen is ", <when>" or nothing when the time is not known.
func subjectWhen(when string) string {
	if when == "" {
		return ""
	}
	return ", " + when
}

// renderBookingMail renders a transactional booking mail: no unsubscribe link
// and no manage link.
func renderBookingMail(o *orderMail, d autoData, subject string) (outMail, bool, error) {
	var buf bytes.Buffer
	if err := slotCancelledTmpl.Execute(&buf, d); err != nil {
		return outMail{}, false, err
	}
	var text strings.Builder
	text.WriteString(d.Greeting + "\n\n")
	for _, l := range d.Lines {
		if l != "" {
			text.WriteString(l + "\n")
		}
	}
	for _, l := range d.Links {
		text.WriteString("\n" + l.Text + ": " + l.Href + "\n")
	}
	if d.Signature != "" {
		text.WriteString("\n" + d.Signature + "\n")
	}
	return outMail{To: o.Email, Subject: subject, Text: text.String(), HTML: buf.String()}, true, nil
}

// composeBookingCancelled builds the mail to a guest who cancelled online. It
// is not sent when the order is gone, anonymised, has no address or is not
// cancelled or refunded.
func composeBookingCancelled(orderID int64) (outMail, bool, error) {
	o, err := readOrderMail(orderID)
	if err != nil || o == nil || o.Anonymised || o.Email == "" || (o.Status != "cancelled" && o.Status != "refunded") {
		return outMail{}, false, err
	}
	s := loadSettings()
	f, err := readBookingFacts(o, s)
	if err != nil {
		return outMail{}, false, err
	}
	d := autoData{Greeting: greeting(o.Name), Signature: s.SenderName}
	d.Lines = append(d.Lines, f.Name+onWhen(f.When)+" is cancelled, as you asked.", f.ZoneLine)
	switch {
	case o.Status == "refunded" && o.Refunded > 0:
		d.Lines = append(d.Lines, formatMoney(o.Refunded, o.Currency)+" goes back to the card or account you paid with, usually within 5 to 10 days.")
	case o.Total > 0:
		d.Lines = append(d.Lines, "This booking is not refunded.")
	}
	if link := entryLink(f.Entry, s.SiteURL); f.Found && link != "" {
		d.Links = append(d.Links, pageLink{link, "Pick another time"})
	}
	return renderBookingMail(o, d, "Cancelled: "+f.Name+subjectWhen(f.When))
}

// composeBookingMoved builds the mail to a guest whose booking was moved to
// another time. It carries the tickets unchanged and is not sent for an order
// that is gone, anonymised, not live or not a booked time.
func composeBookingMoved(orderID int64) (outMail, bool, error) {
	o, err := readOrderMail(orderID)
	if err != nil || o == nil || o.Anonymised || o.Email == "" || o.SlotID == 0 || len(o.Tickets) == 0 ||
		(o.Status != "paid" && o.Status != "confirmed") {
		return outMail{}, false, err
	}
	key, err := hmacSecret()
	if err != nil {
		return outMail{}, false, err
	}
	s := loadSettings()
	f, err := readBookingFacts(o, s)
	if err != nil {
		return outMail{}, false, err
	}
	d := autoData{Greeting: greeting(o.Name), Signature: s.SenderName}
	d.Lines = append(d.Lines, "Your booking for "+f.Name+" is now on "+f.When+".", f.ZoneLine, "Your tickets stay the same.")
	if f.Origin != "" {
		for _, t := range o.Tickets {
			d.Links = append(d.Links, pageLink{ticketURL(f.Origin, signCode(key, kindTicket, t.Code)), "Ticket (" + plainText(t.TypeName, false) + ")"})
		}
		d.Links = append(d.Links, pageLink{ticketURL(f.Origin, signCode(key, kindTicket, o.Tickets[0].Code)) + "/event.ics", "Add to calendar"})
	}
	return renderBookingMail(o, d, "Moved: "+f.Name+subjectWhen(f.When))
}
