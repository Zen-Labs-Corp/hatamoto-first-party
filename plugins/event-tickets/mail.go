package main

import (
	"bytes"
	"errors"
	"html/template"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	kindConfirm          = "confirm"
	kindWaitlistJoined   = "waitlist_joined"
	kindWaitlistOffer    = "waitlist_offer"
	kindRefund           = "refund"
	kindBookingCancelled = "booking_cancelled"
	kindBookingMoved     = "booking_moved"

	maxMailAttempts = 10
	mailBackoff     = 5 * time.Minute
	maxMailBackoff  = 24 * time.Hour
	maxSubject      = 200
)

func init() {
	guest.OnCron("mail", func(sdk.CronEvent) error {
		mailCron()
		return nil
	})
}

// mailCron runs the one-minute cron: lapsed holds (2 s), the refunds of cancelled
// times (4 s), then every queued mail it can send in what is left of 8.5 s (a peak of bookings drains within a few minutes).
func mailCron() {
	start := now()
	expireHoldsStep(2 * time.Second)
	slotCancelStep(4 * time.Second)
	drainMail(max(time.Second, 8500*time.Millisecond-now().Sub(start)), 100)
}

// outMail is one message, ready for mail.send.
type outMail struct{ To, Subject, Text, HTML string }

// plainText trims s and turns control characters into spaces; keepLines lets
// line breaks and tabs stay.
func plainText(s string, keepLines bool) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case keepLines && (r == '\n' || r == '\t'):
			return r
		case r == '\r' && keepLines:
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// capRunes shortens s to at most n runes.
func capRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// sendMail sends one message to one recipient. The subject is one line.
func sendMail(m outMail) error {
	args := map[string]any{
		"to":      []string{m.To},
		"subject": capRunes(plainText(m.Subject, false), maxSubject),
		"text":    m.Text,
		"html":    m.HTML,
	}
	return callHost(sdk.FnMailSend, args, nil)
}

// confirmData is what the confirmation mail says.
type confirmData struct {
	Greeting  string
	EventName string
	When      string
	Zone      string // "All times are in Lisbon time." for a booked time
	OnlineURL string
	Tickets   []mailTicket
	Receipt   []receiptRow // what was paid, empty for a free order

	// The invoice details of the order; Company is empty when none were given.
	Company      string
	CompanyLines []string // the address, one entry per line
	TaxID        string
	Notes        []string // the confirmation_text, one entry per line
	Signature    string

	// The meeting point and links of a booked time; empty for a plain event.
	MeetName, MeetAddress, MeetDirections string
	MapURL, CalendarURL                   string
	ManageURL                             string // set by the manage link; empty until then
}

// receiptRow is one line of the receipt in the confirmation of a paid order.
type receiptRow struct{ Label, Value string }

// mailTicket is one ticket of a mail. Img is empty when no origin is known.
type mailTicket struct {
	Type, Code, Link, Img string
}

var confirmTmpl = template.Must(template.New("confirm").Parse(`<p>{{.Greeting}}</p>
<p>Your booking for <strong>{{.EventName}}</strong> is confirmed.</p>
{{if .When}}<p>When: {{.When}}</p>
{{end}}{{if .Zone}}<p>{{.Zone}}</p>
{{end}}{{if or .MeetName .MeetAddress}}<p>Meet at {{.MeetName}}{{if and .MeetName .MeetAddress}}, {{end}}{{.MeetAddress}}.{{if .MeetDirections}} {{.MeetDirections}}{{end}}</p>
{{end}}{{if .MapURL}}<p><a href="{{.MapURL}}">Open in maps</a></p>
{{end}}{{if .CalendarURL}}<p><a href="{{.CalendarURL}}">Add to calendar</a></p>
{{end}}{{if .ManageURL}}<p><a href="{{.ManageURL}}">Change or cancel</a></p>
{{end}}{{if .OnlineURL}}<p>Join online: <a href="{{.OnlineURL}}">{{.OnlineURL}}</a></p>
{{end}}{{range .Tickets}}<hr>
<p><strong>{{.Type}}</strong><br>Ticket code: {{.Code}}<br>Ticket page: <a href="{{.Link}}">{{.Link}}</a></p>
{{if .Img}}<p><img src="{{.Img}}" width="240" height="240" alt="QR code for ticket {{.Code}}"></p>
{{end}}{{end}}{{if .Receipt}}<hr>
<p><strong>Receipt</strong></p>
<table>{{range .Receipt}}<tr><td>{{.Label}}</td><td align="right">{{.Value}}</td></tr>
{{end}}</table>
{{end}}{{if .Company}}<hr>
<p><strong>Invoice to</strong><br>{{.Company}}{{range .CompanyLines}}<br>{{.}}{{end}}{{if .TaxID}}<br>Tax ID: {{.TaxID}}{{end}}</p>
{{end}}{{if .Notes}}<hr>
{{range .Notes}}<p>{{.}}</p>
{{end}}{{end}}{{if .Signature}}<p>{{.Signature}}</p>{{end}}
`))

func (d confirmData) text() string {
	var b strings.Builder
	b.WriteString(d.Greeting + "\n\nYour booking for " + d.EventName + " is confirmed.\n")
	if d.When != "" {
		b.WriteString("\nWhen: " + d.When + "\n")
	}
	if d.Zone != "" {
		b.WriteString(d.Zone + "\n")
	}
	if meet := (meetPoint{Name: d.MeetName, Address: d.MeetAddress}).text(); meet != "" {
		b.WriteString("\nMeet at " + meet + "." + spaced(d.MeetDirections) + "\n")
	}
	if d.MapURL != "" {
		b.WriteString("Open in maps: " + d.MapURL + "\n")
	}
	if d.CalendarURL != "" {
		b.WriteString("Add to calendar: " + d.CalendarURL + "\n")
	}
	if d.ManageURL != "" {
		b.WriteString("Change or cancel: " + d.ManageURL + "\n")
	}
	if d.OnlineURL != "" {
		b.WriteString("\nJoin online: " + d.OnlineURL + "\n")
	}
	for _, t := range d.Tickets {
		b.WriteString("\n" + t.Type + "\nTicket code: " + t.Code + "\nTicket page: " + t.Link + "\n")
	}
	if len(d.Receipt) > 0 {
		b.WriteString("\nReceipt\n")
		for _, r := range d.Receipt {
			b.WriteString(r.Label + ": " + r.Value + "\n")
		}
	}
	if d.Company != "" {
		b.WriteString("\nInvoice to\n" + d.Company + "\n")
		for _, l := range d.CompanyLines {
			b.WriteString(l + "\n")
		}
		if d.TaxID != "" {
			b.WriteString("Tax ID: " + d.TaxID + "\n")
		}
	}
	if len(d.Notes) > 0 {
		b.WriteString("\n" + strings.Join(d.Notes, "\n") + "\n")
	}
	if d.Signature != "" {
		b.WriteString("\n" + d.Signature + "\n")
	}
	return b.String()
}

// ticketNameSQL is what every ticket list prints as a ticket's name: the type,
// and for a seated ticket the seat after it ("Std, Stalls A-12"). It needs the
// attendee as a and the ticket type as t. Waitlist rows have no seat and keep
// the plain type name.
const ticketNameSQL = "t.name || coalesce(', ' || a.seat_label, '')"

// spaced puts a space before a non-empty s.
func spaced(s string) string {
	if s == "" {
		return ""
	}
	return " " + s
}

// orderMail is an order as the confirmation reads it.
type orderMail struct {
	EventID    string `json:"event_id"`
	SlotID     int64  `json:"slot_id"` // 0 for a plain event
	Name       string `json:"name"`
	Email      string `json:"email"`
	Anonymised bool   `json:"anonymised"`
	Tickets    []struct {
		Code     string `json:"code"`
		TypeName string `json:"type_name"`
	} `json:"tickets"`

	// Money, for the receipt and the refund mail. Amounts are minor units.
	Status      string     `json:"status"`
	Lines       []cartLine `json:"lines"`
	Subtotal    int64      `json:"subtotal_cents"`
	Discount    int64      `json:"discount_cents"`
	Fee         int64      `json:"fee_cents"`
	Total       int64      `json:"total_cents"`
	Refunded    int64      `json:"refunded_cents"`
	Currency    string     `json:"currency"`
	FeeAbsorbed bool       `json:"fee_absorbed"`
	RefundedFor []string   `json:"refunded_for"` // type names of the tickets a refund took back

	// Invoice details the buyer gave; empty when none.
	Company        string `json:"company"`
	CompanyAddress string `json:"company_address"`
	TaxID          string `json:"tax_id"`
}

// readOrderMail loads an order; nil when it is gone.
func readOrderMail(orderID int64) (*orderMail, error) {
	var o *orderMail
	err := dbJSON(`SELECT coalesce((SELECT jsonb_build_object('event_id', o.event_id, 'name', o.name, 'email', o.email,
    'anonymised', o.anonymised_at IS NOT NULL, 'slot_id', coalesce(o.slot_id, 0),
    'tickets', (SELECT coalesce(jsonb_agg(jsonb_build_object('code', a.code, 'type_name', `+ticketNameSQL+`) ORDER BY a.id), '[]'::jsonb)
                FROM attendees a JOIN ticket_types t ON t.id = a.type_id
                WHERE a.order_id = o.id AND a.status = 'active'),
    'status', o.status, 'lines', o.lines, 'subtotal_cents', o.subtotal_cents, 'discount_cents', o.discount_cents,
    'fee_cents', o.fee_cents, 'total_cents', o.total_cents, 'refunded_cents', o.refunded_cents,
    'currency', coalesce(o.currency, ''), 'fee_absorbed', o.fee_absorbed,
    'company', coalesce(o.company, ''), 'company_address', coalesce(o.company_address, ''), 'tax_id', coalesce(o.tax_id, ''),
    'refunded_for', (SELECT coalesce(jsonb_agg(`+ticketNameSQL+` ORDER BY a.id), '[]'::jsonb)
                FROM attendees a JOIN ticket_types t ON t.id = a.type_id
                WHERE a.order_id = o.id AND a.status = 'refunded'))
FROM orders o WHERE o.id = $1), 'null'::jsonb)`, &o, orderID)
	return o, err
}

// eventFacts reads the event for a mail. An event that is gone or not
// published is not an error: the mail goes out without its details.
func eventFacts(eventID string, s settings) (event, error) {
	e, ok, err := readEvent(eventID, s)
	if err != nil {
		return event{}, err
	}
	if !ok {
		return event{ID: eventID}, nil
	}
	return e, nil
}

func greeting(name string) string {
	if name = plainText(name, false); name != "" {
		return "Hello " + name + ","
	}
	return "Hello,"
}

func eventTitle(e event) string {
	if e.Name != "" {
		return e.Name
	}
	return "the event"
}

// composeConfirm builds the confirmation of an order: one QR, link and code
// per active ticket. ok is false when there is nothing to send (the order is
// gone, anonymised or has no active ticket); err is a host or database error
// worth retrying.
func composeConfirm(orderID int64) (m outMail, ok bool, err error) {
	o, err := readOrderMail(orderID)
	if err != nil || o == nil || o.Anonymised || o.Email == "" || len(o.Tickets) == 0 {
		return outMail{}, false, err
	}
	key, err := hmacSecret()
	if err != nil {
		return outMail{}, false, err
	}
	s := loadSettings()
	var (
		d       confirmData
		origin  string
		subject string
	)
	if o.SlotID != 0 {
		b, found, err := readSlotBooking(o.EventID, o.SlotID, s.SiteURL)
		if err != nil {
			return outMail{}, false, err
		}
		name := "your booking"
		if found && b.Entry.Name != "" {
			name = b.Entry.Name
		}
		origin = b.Origin
		subject = "Your booking: " + name
		d = confirmData{Greeting: greeting(o.Name), EventName: name, Notes: paragraphs(s.ConfirmationText), Signature: s.SenderName}
		if found { // a slot that is gone leaves a plain confirmation of the tickets
			d.When, d.Zone = b.When, b.ZoneLine
			m := b.Entry.Meet
			d.MeetName, d.MeetAddress, d.MeetDirections, d.MapURL = m.Name, m.Address, m.Directions, m.mapURL()
			subject += ", " + b.When
		}
	} else {
		e, err := eventFacts(o.EventID, s)
		if err != nil {
			return outMail{}, false, err
		}
		origin = originOf(e.URL, s.SiteURL)
		d = confirmData{Greeting: greeting(o.Name), EventName: eventTitle(e), Notes: paragraphs(s.ConfirmationText), Signature: s.SenderName}
		if !e.Start.IsZero() {
			d.When = whenText(e)
		}
		if e.OnlineURL != "" && (e.Mode == "online" || e.Mode == "hybrid") {
			d.OnlineURL = e.OnlineURL
		}
		subject = "Your tickets for " + eventTitle(e)
	}
	if o.Total > 0 {
		d.Receipt = receiptRows(o)
	}
	if o.Company != "" {
		d.Company, d.TaxID = plainText(o.Company, false), plainText(o.TaxID, false)
		for _, l := range strings.Split(plainText(o.CompanyAddress, true), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				d.CompanyLines = append(d.CompanyLines, l)
			}
		}
	}
	for i, t := range o.Tickets {
		tok := signCode(key, kindTicket, t.Code)
		mt := mailTicket{Type: t.TypeName, Code: groupCode(t.Code), Link: ticketURL(origin, tok)}
		if origin != "" {
			mt.Img = ticketURL(origin, tok) + "/qr.png"
			if i == 0 && o.SlotID != 0 {
				d.CalendarURL = ticketURL(origin, tok) + "/event.ics"
			}
		}
		d.Tickets = append(d.Tickets, mt)
	}
	if s.CancelOn && origin != "" && (o.Status == "paid" || o.Status == "confirmed") {
		// Every compose rotates the hash, so a resend or a retry invalidates the
		// older link. A failed issue sends the mail without the link.
		if tok, hash, err := newManageToken(); err == nil {
			if dbExec(`UPDATE orders SET manage_hash = $2 WHERE id = $1`, orderID, hash) == nil {
				d.ManageURL = manageURL(origin, tok)
			}
		}
	}
	var buf bytes.Buffer
	if err := confirmTmpl.Execute(&buf, d); err != nil {
		return outMail{}, false, err
	}
	return outMail{To: o.Email, Subject: subject, Text: d.text(), HTML: buf.String()}, true, nil
}

// receiptRows is what a paid order cost: a row per ticket type, the discount,
// the fee when the buyer paid it, and the total.
func receiptRows(o *orderMail) []receiptRow {
	var rows []receiptRow
	for _, l := range o.Lines {
		rows = append(rows, receiptRow{plainText(l.Name, false) + " x " + strconv.Itoa(l.Qty), formatMoney(l.Unit*int64(l.Qty), o.Currency)})
	}
	if o.Discount > 0 {
		rows = append(rows, receiptRow{"Discount", "-" + formatMoney(o.Discount, o.Currency)})
	}
	if o.Fee > 0 && !o.FeeAbsorbed {
		rows = append(rows, receiptRow{"Fee", formatMoney(o.Fee, o.Currency)})
	}
	return append(rows, receiptRow{"Total", formatMoney(o.Total, o.Currency)})
}

var refundTmpl = template.Must(template.New("refund").Parse(`<p>{{.Greeting}}</p>
<p>We refunded <strong>{{.Amount}}</strong> for <strong>{{.EventName}}</strong> to your original payment method. It can take a few days to show on your statement.</p>
{{if .Tickets}}<p>Tickets that are no longer valid:</p>
<ul>{{range .Tickets}}<li>{{.}}</li>
{{end}}</ul>
{{end}}{{if .Signature}}<p>{{.Signature}}</p>{{end}}
`))

type refundData struct {
	Greeting  string
	EventName string
	Amount    string
	Tickets   []string
	Signature string
}

func (d refundData) text() string {
	var b strings.Builder
	b.WriteString(d.Greeting + "\n\nWe refunded " + d.Amount + " for " + d.EventName + " to your original payment method. It can take a few days to show on your statement.\n")
	if len(d.Tickets) > 0 {
		b.WriteString("\nTickets that are no longer valid:\n")
		for _, t := range d.Tickets {
			b.WriteString("- " + t + "\n")
		}
	}
	if d.Signature != "" {
		b.WriteString("\n" + d.Signature + "\n")
	}
	return b.String()
}

// composeRefund builds the mail of a refund: the amount and the tickets it took
// back. Nothing is sent for an order that is gone, anonymised or refunded nothing.
func composeRefund(orderID int64) (m outMail, ok bool, err error) {
	o, err := readOrderMail(orderID)
	if err != nil || o == nil || o.Anonymised || o.Email == "" || o.Refunded <= 0 {
		return outMail{}, false, err
	}
	s := loadSettings()
	e, err := eventFacts(o.EventID, s)
	if err != nil {
		return outMail{}, false, err
	}
	d := refundData{Greeting: greeting(o.Name), EventName: eventTitle(e), Amount: formatMoney(o.Refunded, o.Currency), Signature: s.SenderName}
	for _, name := range o.RefundedFor {
		d.Tickets = append(d.Tickets, plainText(name, false))
	}
	var buf bytes.Buffer
	if err := refundTmpl.Execute(&buf, d); err != nil {
		return outMail{}, false, err
	}
	return outMail{To: o.Email, Subject: "Your refund for " + eventTitle(e), Text: d.text(), HTML: buf.String()}, true, nil
}

// waitlistMail is a waitlist entry as its mails read it.
type waitlistMail struct {
	EventID   string `json:"event_id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	Code      string `json:"code"`
	Status    string `json:"status"`
	TypeName  string `json:"type_name"`
	ExpiresAt string `json:"expires_at"`
	EventOpen bool   `json:"event_open"`
}

func readWaitlistMail(id int64) (*waitlistMail, error) {
	var w *waitlistMail
	err := dbJSON(`SELECT coalesce((SELECT jsonb_build_object('event_id', w.event_id, 'name', w.name, 'email', w.email,
    'code', w.code, 'status', w.status, 'type_name', t.name,
    'expires_at', coalesce(to_char(w.expires_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI'), ''),
    'event_open', `+eventOpenSQL("w.event_id")+`)
FROM waitlist w JOIN ticket_types t ON t.id = w.type_id WHERE w.id = $1), 'null'::jsonb)`, &w, id)
	return w, err
}

var waitlistTmpl = template.Must(template.New("waitlist").Parse(`<p>{{.Greeting}}</p>
{{range .Lines}}<p>{{.}}</p>
{{end}}{{range .Links}}<p>{{.Text}}: <a href="{{.Href}}">{{.Href}}</a></p>
{{end}}{{if .Signature}}<p>{{.Signature}}</p>{{end}}
`))

type waitlistData struct {
	Greeting  string
	Lines     []string
	Links     []pageLink
	Signature string
}

func (d waitlistData) text() string {
	var b strings.Builder
	b.WriteString(d.Greeting + "\n\n")
	for _, l := range d.Lines {
		b.WriteString(l + "\n")
	}
	for _, l := range d.Links {
		b.WriteString("\n" + l.Text + ": " + l.Href + "\n")
	}
	if d.Signature != "" {
		b.WriteString("\n" + d.Signature + "\n")
	}
	return b.String()
}

// composeWaitlist builds the mail of a waitlist entry: kindWaitlistJoined
// while it waits, kindWaitlistOffer while a seat is held for it. ok is false
// when the entry no longer is in that state.
func composeWaitlist(kind string, waitID int64) (m outMail, ok bool, err error) {
	w, err := readWaitlistMail(waitID)
	if err != nil || w == nil || w.Email == "" {
		return outMail{}, false, err
	}
	if (kind == kindWaitlistJoined && w.Status != "waiting" && w.Status != "offered") ||
		(kind == kindWaitlistOffer && (w.Status != "offered" || !w.EventOpen)) {
		return outMail{}, false, nil
	}
	key, err := hmacSecret()
	if err != nil {
		return outMail{}, false, err
	}
	s := loadSettings()
	e, err := eventFacts(w.EventID, s)
	if err != nil {
		return outMail{}, false, err
	}
	origin := originOf(e.URL, s.SiteURL)
	base := origin + "/p/event-tickets/waitlist/" + signCode(key, kindWait, w.Code)
	d := waitlistData{Greeting: greeting(w.Name), Signature: s.SenderName}
	title := eventTitle(e)
	subject := "You are on the waitlist for " + title
	leave := pageLink{base + "/leave", "Leave the waitlist"}
	if kind == kindWaitlistOffer {
		subject = "A ticket is available for " + title
		d.Lines = []string{
			"A " + w.TypeName + " ticket for " + title + " has become available.",
			"It is held for you until " + w.ExpiresAt + " UTC. After that it goes to the next person.",
		}
		d.Links = []pageLink{{base + "/claim", "Claim your ticket"}, leave}
	} else {
		d.Lines = []string{"You are on the waitlist for " + w.TypeName + " tickets for " + title + ". We will email you if a ticket becomes available."}
		d.Links = []pageLink{leave}
	}
	var buf bytes.Buffer
	if err := waitlistTmpl.Execute(&buf, d); err != nil {
		return outMail{}, false, err
	}
	return outMail{To: w.Email, Subject: subject, Text: d.text(), HTML: buf.String()}, true, nil
}

// compose builds the mail of a queue entry.
func compose(kind string, ref int64) (outMail, bool, error) {
	switch kind {
	case kindConfirm:
		return composeConfirm(ref)
	case kindRefund:
		return composeRefund(ref)
	case kindBookingCancelled:
		return composeBookingCancelled(ref)
	case kindBookingMoved:
		return composeBookingMoved(ref)
	case kindWaitlistJoined, kindWaitlistOffer:
		return composeWaitlist(kind, ref)
	}
	return outMail{}, false, nil
}

// deliver composes and sends one entry. sent is false when there was nothing
// to send; err is set when it should be tried again.
func deliver(kind string, ref int64) (sent bool, err error) {
	m, ok, err := compose(kind, ref)
	if err != nil || !ok {
		return false, err
	}
	if err := sendMail(m); err != nil {
		return false, err
	}
	if kind == kindConfirm {
		_ = dbExec(`UPDATE orders SET mailed_at = now() WHERE id = $1`, ref)
	}
	return true, nil
}

// enqueue puts a mail on the queue; the cron sends it.
func enqueue(kind string, ref int64) error {
	return dbExec(`INSERT INTO mail_queue (kind, ref_id) VALUES ($1, $2)`, kind, ref)
}

// sendNow tries a mail at once and queues it when that fails, so a mail error
// never fails the request that asked for it.
func sendNow(kind string, ref int64) {
	if _, err := deliver(kind, ref); err != nil {
		_ = enqueue(kind, ref)
	}
}

type queuedMail struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	RefID    int64  `json:"ref_id"`
	Attempts int    `json:"attempts"`
}

// mailLease is how long a claimed entry is hidden from other drains while it
// is being sent.
const mailLease = "2 minutes"

// claimMail takes the oldest due entry in one statement: the lease moves its
// next_at forward, so a drain running at the same time (the cron, an inline
// drain, another instance) skips it. nil when nothing is due.
func claimMail() (*queuedMail, error) {
	var q *queuedMail
	err := dbJSON(`WITH c AS (SELECT id FROM mail_queue WHERE next_at <= now() ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED),
 u AS (UPDATE mail_queue m SET next_at = now() + interval '`+mailLease+`' FROM c WHERE m.id = c.id
    RETURNING m.id, m.kind, m.ref_id, m.attempts)
SELECT coalesce((SELECT to_jsonb(u) FROM u), 'null'::jsonb)`, &q)
	return q, err
}

// drainMail sends queued mail in order, at most max entries within budget.
// It stops at the first rate-limit or unavailable answer, leaving the rest
// queued; any other error backs that entry off, and one that keeps failing
// is dropped.
func drainMail(budget time.Duration, max int) {
	deadline := now().Add(budget)
	for done := 0; done < max && !now().After(deadline); done++ {
		q, err := claimMail()
		if err != nil || q == nil {
			return
		}
		_, err = deliver(q.Kind, q.RefID)
		var he *sdk.HostError
		switch {
		case err == nil:
			_ = dbExec(`DELETE FROM mail_queue WHERE id = $1`, q.ID)
		case errors.As(err, &he) && (he.Code == sdk.ErrRateLimited || he.Code == sdk.ErrUnavailable):
			return // the lease runs out and the entry is tried again
		case q.Attempts+1 >= maxMailAttempts:
			_ = dbExec(`DELETE FROM mail_queue WHERE id = $1`, q.ID)
		default:
			delay := min(mailBackoff<<q.Attempts, maxMailBackoff)
			_ = dbExec(`UPDATE mail_queue SET attempts = attempts + 1, next_at = now() + $2 * interval '1 second' WHERE id = $1`,
				q.ID, int64(delay/time.Second))
		}
	}
}

// paragraphs splits text into its non-empty lines.
func paragraphs(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, plainText(l, false))
		}
	}
	return out
}
