package main

import (
	"html/template"
	"strconv"
	"strings"
	"time"
)

// A mail is built from one small document: paragraphs, label and value rows,
// links and the salon's contact. The same document gives the text and the HTML
// part, so the two never differ. Every mail is a service message about one
// booking: facts and links, nothing else.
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

// compose builds the message of one queue row. ok is false when there is
// nothing to send: the ref does not read, the booking is gone or not in the
// state the mail needs, or the recipient is not an address. The mail is built
// from the booking as it is now, never from what it was when the row was
// queued.
func compose(kind, ref, to string, env mailEnv) (outMail, bool, error) {
	if kind == mailVoucherReceipt || kind == mailVoucherGift { // the ref is a voucher id, not a booking
		return composeVoucher(kind, ref, to, env)
	}
	id, rest, ok := splitMailRef(ref)
	if !ok || to == "" || !validEmail(to) {
		return outMail{}, false, nil
	}
	var b *flowBooking
	if err := dbJSON(bookingByIDSQL, &b, id); err != nil {
		return outMail{}, false, err
	}
	if b == nil && kind == mailReminder { // the reminder of a test visit
		if err := dbJSON(testVisitByIDSQL, &b, id); err != nil {
			return outMail{}, false, err
		}
	}
	if b == nil {
		return outMail{}, false, nil
	}
	var doc mailDoc
	switch kind {
	case mailPaymentLink, mailNoShowFee:
		var err error
		if doc, ok, err = feeDoc(kind, rest, b, env); err != nil {
			return outMail{}, false, err
		}
	default:
		doc, ok = composeDoc(kind, rest, b, env)
	}
	if !ok {
		return outMail{}, false, nil
	}
	doc.To = to
	m, ok, err := doc.out()
	m.Private = privateKind(kind) && (b.IntakeForm != "" || (b.ServiceMode != "" && b.ServiceMode != modeInPerson))
	return m, ok, err
}

// splitMailRef cuts "<id>" or "<id>:<rest>" into the booking id and the rest.
func splitMailRef(ref string) (int64, string, bool) {
	idText, rest, _ := strings.Cut(ref, ":")
	id, err := strconv.ParseInt(idText, 10, 64)
	return id, rest, err == nil && id > 0
}

// composeDoc is the content of each kind; rest is the part of the ref after
// the booking id.
func composeDoc(kind, rest string, b *flowBooking, env mailEnv) (mailDoc, bool) {
	set := env.set
	start := b.start()
	switch kind {
	case mailConfirmation:
		if b.Status != "confirmed" {
			return mailDoc{}, false
		}
		doc := clientDoc("Your appointment on "+b.whenText(set.Loc), "Your appointment is booked.", b, env)
		doc.After = []string{reminderText(set.ReminderHours), "You can move it online until " + whenText(freeUntil(b.policyStart(), set), set.Loc) +
			". You can cancel at any time."}
		return withVideo(withForm(withLinks(doc, b, env), b, env), b), true
	case mailChanged:
		if b.Status != "confirmed" {
			return mailDoc{}, false
		}
		doc := clientDoc("Your appointment moved to "+b.whenText(set.Loc), "Your appointment is moved to a new time.", b, env)
		return withForm(withLinks(doc, b, env), b, env), true
	case mailReminder:
		at, err := strconv.ParseInt(rest, 10, 64)
		if b.Status != "confirmed" || err != nil || at != start.Unix() || !start.After(now()) {
			return mailDoc{}, false
		}
		doc := clientDoc("Reminder: your appointment on "+b.whenText(set.Loc), "This is a reminder of your appointment.", b, env)
		return withVideo(withForm(withLinks(doc, b, env), b, env), b), true
	case mailCancelled:
		if b.Status != "cancelled" {
			return mailDoc{}, false
		}
		b.Tests = nil // a cancelled treatment cancels its test visit too
		doc := clientDoc("Your appointment on "+b.whenText(set.Loc)+" is cancelled", "Your appointment is cancelled.", b, env)
		if line := b.depositAfterCancel(); line != "" {
			doc.After = append(doc.After, line)
		}
		return doc, true
	case mailOwner:
		return ownerDoc(rest, b, env)
	case mailAfterVisit:
		return afterVisitDoc(b, env)
	}
	return mailDoc{}, false
}

// afterVisitDoc is the thank-you mail with one link to the review page. It is
// dropped when the visit did not happen as booked or the owner has switched
// the mail off, or removed the review address, since it was queued.
func afterVisitDoc(b *flowBooking, env mailEnv) (mailDoc, bool) {
	switch b.Status {
	case "confirmed", "arrived", "done":
	default:
		return mailDoc{}, false
	}
	if !env.set.AfterVisitEmail || env.set.ReviewURL == "" {
		return mailDoc{}, false
	}
	return mailDoc{Subject: "Thank you for your visit", Foot: salonFoot(env.set),
		Lead:  []string{greeting(b), "Thank you for choosing us. If you have a minute, a short review helps others find us."},
		Links: [][2]string{{"Leave a review", env.set.ReviewURL}}}, true
}

// feeRowSQL reads the no-show fee row a mail is about. $1 the row, $2 the
// booking, $3 the time now.
const feeRowSQL = `SELECT (SELECT jsonb_build_object('status', status, 'amount', amount_cents, 'currency', currency, 'url', checkout_url,
   'open', session_expires_at > $3::timestamptz)
 FROM sbk_payments WHERE id = $1::bigint AND booking_id = $2::bigint AND kind = 'fee')`

// feeDoc is the payment_link and no_show_fee mail. rest is the id of the fee
// row. Unlike the other kinds it reads that row, so a database error comes back
// (the row waits for the next run) instead of dropping the mail. ok is false
// when the mail is not due any more: the link lapsed or the fee is settled, or
// the row is not this booking's fee.
func feeDoc(kind, rest string, b *flowBooking, env mailEnv) (mailDoc, bool, error) {
	payID, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || payID < 1 {
		return mailDoc{}, false, nil
	}
	var row *struct {
		Status   string  `json:"status"`
		Amount   int64   `json:"amount"`
		Currency string  `json:"currency"`
		URL      *string `json:"url"`
		Open     *bool   `json:"open"`
	}
	if err := dbJSON(feeRowSQL, &row, payID, b.ID, now().UTC().Format(time.RFC3339)); err != nil || row == nil {
		return mailDoc{}, false, err
	}
	when := b.whenText(env.set.Loc)
	amt := amountText(row.Amount, row.Currency)
	switch kind {
	case mailPaymentLink:
		if b.Status != "no_show" || row.Status != "requires_action" || row.URL == nil || row.Open == nil || !*row.Open || !checkoutURLOK(*row.URL) {
			return mailDoc{}, false, nil
		}
		doc := clientDoc("Please confirm the no-show fee for your visit on "+when,
			"You missed your appointment on "+when+". As agreed when you booked, a no-show fee of "+amt+
				" applies. Your bank asked you to confirm the payment:", b, env)
		doc.Links = [][2]string{{"Confirm the payment", *row.URL}}
		return doc, true, nil
	default:
		if row.Status != "paid" {
			return mailDoc{}, false, nil
		}
		return clientDoc("No-show fee for your visit on "+when,
			"As agreed when you booked, a no-show fee of "+amt+" was charged to your saved card.", b, env), true, nil
	}
}

// ownerDoc is the notice to the contact address. rest is "new",
// "moved:<n>" or "cancelled".
func ownerDoc(rest string, b *flowBooking, env mailEnv) (mailDoc, bool) {
	when := whenText(b.start(), env.set.Loc)
	who := mailText(capRunes(b.ClientName, 80))
	var subject, lead string
	switch {
	case rest == "new" && b.Status == "confirmed":
		subject, lead = "New booking: "+who+", "+when, "A client booked online."
	case strings.HasPrefix(rest, "moved:") && b.Status == "confirmed":
		subject, lead = "Booking moved: "+who+", "+when, "A client moved a booking."
	case rest == "cancelled" && b.Status == "cancelled":
		b.Tests = nil
		subject, lead = "Booking cancelled: "+who+", "+when, "A client cancelled a booking."
	case rest == "refunded" && b.Status == "expired":
		subject, lead = "Payment refunded: "+who+", "+when, "A payment could not be used for this booking, so it was refunded in full."
	default:
		return mailDoc{}, false
	}
	rows := append([][2]string{{"Client", who}}, visitRows(b, env, true)...)
	return mailDoc{Subject: subject, Lead: []string{lead}, Rows: rows}, true
}

// clientDoc is the mail every client kind starts from: the greeting, the
// facts of the visit and the salon's address and phone.
func clientDoc(subject, lead string, b *flowBooking, env mailEnv) mailDoc {
	return mailDoc{Subject: subject, Lead: []string{greeting(b), lead}, Rows: visitRows(b, env, false), Foot: salonFoot(env.set)}
}

// greeting is "Hello Ana,".
func greeting(b *flowBooking) string {
	if first := mailText(firstName(b.ClientName)); first != "" {
		return "Hello " + first + ","
	}
	return "Hello,"
}

// visitRows are the facts of the booking: services, time, person, room, the
// test visits and the reference. The client's mail names the arrival window
// and the address of a visit at the customer's address; the owner's has the
// assigned start, the window and the postcode, and no address.
func visitRows(b *flowBooking, env mailEnv, owner bool) [][2]string {
	loc := env.set.Loc
	rows := [][2]string{{"Services", mailText(b.serviceNames())}}
	if env.set.DiscreetMessages {
		rows[0] = [2]string{"Appointment", mailText(discreetTitle(b))}
	}
	switch {
	case !b.hasWindow() || owner:
		rows = append(rows, [2]string{"When", whenText(b.start(), loc) + " to " + b.end().In(loc).Format("15:04")})
	default:
		rows = append(rows, [2]string{"When", "Arrival " + windowText(parseUTC(b.WindowStart), parseUTC(b.WindowEnd), loc) + " on " + parseUTC(b.WindowStart).In(loc).Format("Mon 2 Jan")})
	}
	switch {
	case owner && b.hasWindow():
		rows = append(rows, [2]string{"Arrival window", windowText(parseUTC(b.WindowStart), parseUTC(b.WindowEnd), loc)})
	case !owner && b.where() != "":
		rows = append(rows, [2]string{"Where", mailText(b.where())})
	}
	if owner && b.atCustomer() && b.Postcode != "" {
		rows = append(rows, [2]string{"Postcode", mailText(b.Postcode)})
	}
	if owner && b.Mode == modeVideo { // the word only, never the link
		rows = append(rows, [2]string{"Mode", "Video"})
	}
	if b.StaffName != "" {
		rows = append(rows, [2]string{"With", mailText(b.StaffName)})
	}
	var rooms []string
	for _, it := range b.Items {
		if it.Room != "" && !containsString(rooms, it.Room) {
			rooms = append(rooms, mailText(it.Room))
		}
	}
	if len(rooms) > 0 {
		rows = append(rows, [2]string{"Room", strings.Join(rooms, ", ")})
	}
	for _, t := range b.Tests {
		rows = append(rows, [2]string{"Test visit", mailText(testLabel(env.set, b, t)) + ", " + whenText(parseUTC(t.StartsAt), loc)})
	}
	return append(rows, [2]string{"Booking", mailText(b.Ref)})
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// withLinks adds the manage and calendar links. Without a site address or a
// key the mail goes out without them.
func withLinks(doc mailDoc, b *flowBooking, env mailEnv) mailDoc {
	if env.origin == "" || env.key == nil || b.Secret == "" {
		return doc
	}
	doc.Links = [][2]string{
		{"Move or cancel your appointment", env.origin + manageHref(env.key, b.Secret)},
		{"Add to your calendar", env.origin + icsHref(env.key, b.Secret)},
	}
	return doc
}

// privateKind reports whether a mail of this kind is sent as private when its
// service has a form or is not in person: the ones that carry a link.
func privateKind(kind string) bool {
	return kind == mailConfirmation || kind == mailChanged || kind == mailReminder
}

// withForm adds the form link of the booking: a paragraph and the link. The
// calendar file and the owner notice never call it.
func withForm(doc mailDoc, b *flowBooking, env mailEnv) mailDoc {
	if link := formLinkOf(env.set, env.origin, b); link != "" {
		doc.After = append(doc.After, "One more step: your form. It takes a few minutes. Your answers are encrypted and only our team reads them. Skip this if you have done it.")
		doc.Links = append(doc.Links, [2]string{"Fill in your form", link})
	}
	return doc
}

// withVideo puts the video link of a video booking first among the links. Only
// the confirmation and the reminder call it.
func withVideo(doc mailDoc, b *flowBooking) mailDoc {
	if link := videoLinkOf(b); link != "" {
		doc.Links = append([][2]string{{"Join by video", link}}, doc.Links...)
	}
	return doc
}

// salonFoot is the address and phone from the settings.
func salonFoot(set settings) []string {
	var foot []string
	if set.Address != "" {
		foot = append(foot, mailText(set.Address))
	}
	if set.Phone != "" {
		foot = append(foot, "Phone: "+mailText(set.Phone))
	}
	return foot
}
