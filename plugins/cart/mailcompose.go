package main

import (
	"html/template"
	"strconv"
	"strings"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

// A mail is one small document: paragraphs, label and value rows and links.
// The same document gives the text and the HTML part, so the two never differ.
type mailDoc struct {
	Subject      string
	To           string
	Intro        []string // the owner's intro, first
	Lead         []string
	Rows         [][2]string
	After        []string
	DefaultIntro []string    // the built-in intro at its 0.1 place; an owner intro replaces it
	Links        [][2]string // label, URL
	Footer       []string    // the owner's footer, last
}

var mailTmpl = template.Must(template.New("mail").Parse(`{{range .Intro}}<p>{{.}}</p>
{{end}}{{range .Lead}}<p>{{.}}</p>
{{end}}{{if .Rows}}<table>{{range .Rows}}<tr><td>{{index . 0}}</td><td>{{index . 1}}</td></tr>
{{end}}</table>
{{end}}{{range .After}}<p>{{.}}</p>
{{end}}{{range .DefaultIntro}}<p>{{.}}</p>
{{end}}{{range .Links}}<p>{{index . 0}}: <a href="{{index . 1}}">{{index . 1}}</a></p>
{{end}}{{range .Footer}}<p>{{.}}</p>
{{end}}`))

func (d mailDoc) text() string {
	var b strings.Builder
	for _, l := range d.Intro {
		b.WriteString(l + "\n\n")
	}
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
	for _, l := range d.DefaultIntro {
		b.WriteString(l + "\n\n")
	}
	for _, l := range d.Links {
		b.WriteString(l[0] + ": " + l[1] + "\n")
	}
	if len(d.Links) > 0 && len(d.Footer) > 0 {
		b.WriteString("\n")
	}
	for _, l := range d.Footer {
		b.WriteString(l + "\n\n")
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

// compose builds the message of a queue entry. ok is false when there is
// nothing to send: an unknown kind (logged by code, the queue must not stick),
// an order that is gone or has no number yet, or no recipient (a customer
// without an email, an owner mail without an owner email).
//
// The three recovery mails (checkout_reminder, stock_alert_confirm and
// stock_alert_back) are not queue kinds: recoverMail builds and sends them
// from the mail cron, with their own claim and hourly budget.
func compose(kind string, orderID int64, detail string) (outMail, bool, error) {
	switch kind {
	case mailOrderConfirmed, mailOwnerNewOrder, mailOwnerPaidShort, mailOwnerAddressCheck, mailOwnerDoublePaid,
		mailWithdrawalReceived, mailOwnerWithdrawal,
		mailOrderShipped, mailOrderReady, mailOrderCollected, mailOrderRefunded, mailOrderCancelled,
		mailOwnerLowStock, mailDownloadReady, mailGiftCardSent, mailGiftCardReceipt, mailOwnerGiftAlarm:
	default:
		logLine("cart mail skipped: mail_kind")
		return outMail{}, false, nil
	}
	if kind == mailOwnerLowStock {
		return lowStockMail()
	}
	if kind == mailOwnerGiftAlarm {
		return giftAlarmMail()
	}
	if kind == mailGiftCardSent {
		return giftSentMail(orderID, detail)
	}
	o, err := loadOrder(orderID)
	if err != nil || o == nil || o.Number == 0 {
		return outMail{}, false, err
	}
	f, err := readFlow()
	if err != nil {
		return outMail{}, false, err
	}
	ref := f.OrderPrefix + strconv.FormatInt(o.Number, 10)
	// A withdrawal mail prints the stored row, so it reads the same instant as
	// the page. No row (it can not happen once queued) means nothing to send.
	var w *withdrawal
	if kind == mailWithdrawalReceived || kind == mailOwnerWithdrawal {
		if w, err = loadWithdrawal(o.ID); err != nil || w == nil {
			return outMail{}, false, err
		}
	}
	var to string
	var p *parcel
	switch kind {
	case mailWithdrawalReceived:
		if !validEmail(o.Email) {
			return outMail{}, false, nil
		}
		to = o.Email
	case mailOrderConfirmed, mailOrderShipped, mailOrderReady, mailOrderCollected, mailOrderRefunded, mailOrderCancelled, mailDownloadReady, mailGiftCardReceipt:
		if o.AnonymisedAt != nil || !validEmail(o.Email) || kind == mailDownloadReady && len(o.Downloads) == 0 || kind == mailGiftCardReceipt && len(o.SoldCards) == 0 {
			return outMail{}, false, nil
		}
		// A shipped mail names its parcel in the dedupe key. A key without one
		// (queued by 0.1) or without a stored parcel speaks of the whole order.
		if fid, err := strconv.ParseInt(detail, 10, 64); kind == mailOrderShipped && err == nil && fid > 0 {
			if p, err = loadParcel(o.ID, fid); err != nil {
				return outMail{}, false, err
			}
		}
		to = o.Email
	default:
		if f.OwnerEmail == "" {
			logLine("cart mail " + kind + " skipped: no owner email")
			return outMail{}, false, nil
		}
		to = f.OwnerEmail
	}
	doc := buildDoc(kind, o, f, ref, detail, w, p)
	t, err := loadMailText(kind)
	if err != nil {
		return outMail{}, false, err
	}
	doc = t.apply(doc, mailVars{Order: ref, Name: plainText(o.Name, false), Shop: shopLabel(f)})
	doc.To = to
	return doc.out()
}

// buildDoc is the built-in mail of kind for an order already read. It makes no
// host call, so a preview can use it on a sample order.
func buildDoc(kind string, o *orderView, f flow, ref, detail string, w *withdrawal, p *parcel) mailDoc {
	switch kind {
	case mailWithdrawalReceived:
		return withdrawalDoc(o, f, ref, w)
	case mailOwnerWithdrawal:
		return ownerWithdrawalDoc(o, ref, w)
	case mailOrderConfirmed, mailOrderShipped, mailOrderReady, mailOrderCollected, mailOrderRefunded, mailOrderCancelled, mailDownloadReady, mailGiftCardReceipt:
		return customerDoc(kind, o, f, ref, detail, p)
	}
	return ownerDoc(kind, o, ref, detail)
}

// orderRows are the lines of an order with their prices, the delivery or
// collection line and the total paid.
func orderRows(o *orderView) [][2]string {
	var rows [][2]string
	for _, l := range o.Lines {
		name := plainText(l.Name, false)
		if l.VariantLabel != "" {
			name += ", " + plainText(l.VariantLabel, false)
		}
		if l.Qty > 1 {
			name += " × " + strconv.Itoa(l.Qty)
		}
		rows = append(rows, [2]string{name, cartmath.Full(l.Unit*int64(l.Qty), o.Currency)})
	}
	if name, amount, ok := o.discountRow(); ok {
		rows = append(rows, [2]string{plainText(name, false), amount})
	}
	if o.Method != methodDigital {
		label := plainText(o.RateName, false)
		if o.Method == methodCollection {
			label = "Collect from " + plainText(o.Pickup.Name, false)
		}
		rows = append(rows, [2]string{label, priceText(o.ShippingTotal, o.Currency)})
	}
	if t := o.exclusiveTax(); t > 0 {
		rows = append(rows, [2]string{"Tax", cartmath.Full(t, o.Currency)})
	}
	paid := o.Total
	if o.PaidAmount != nil {
		paid = *o.PaidAmount
	}
	if o.GiftcardTotal > 0 {
		// The card's part and the Stripe part together are the total.
		label := "Gift card"
		if o.GiftLast4 != "" {
			label += " \u2022\u2022\u2022\u2022" + plainText(o.GiftLast4, false)
		}
		rows = append(rows, [2]string{label, "-" + cartmath.Full(o.GiftcardTotal, o.Currency)})
		if paid > 0 {
			rows = append(rows, [2]string{"Paid by card (Stripe)", cartmath.Full(paid, o.Currency)})
		}
		return rows
	}
	return append(rows, [2]string{"Paid", cartmath.Full(paid, o.Currency)})
}

func confirmedDoc(o *orderView, f flow, ref string) mailDoc {
	d := mailDoc{Subject: "Your order " + ref}
	d.Lead = []string{thanksText(o.Name), "Order " + ref + " is paid."}
	d.Rows = orderRows(o)
	if o.Method == methodCollection {
		d.After = append(d.After, "Collect from: "+strings.Join(nonEmpty(
			plainText(o.Pickup.Name, false), plainText(o.Pickup.Address, false),
			plainText(o.Pickup.Hours, false), plainText(o.Pickup.Instructions, false)), ", ")+".")
	} else if where := strings.Join(nonEmpty(plainText(o.ShipLine1, false), plainText(o.ShipCity, false)), ", "); where != "" && o.Method != methodDigital {
		d.After = append(d.After, "Going to "+where+". We'll email the tracking link when it leaves the shop.")
	}
	if f.Confirmation != "" {
		d.DefaultIntro = []string{plainText(f.Confirmation, true)}
	}
	if origin := siteOrigin(); origin != "" {
		d.Links = [][2]string{{"Your order", origin + pathOrder + "?" + qT + "=" + o.Token}}
	}
	return d
}

func ownerDoc(kind string, o *orderView, ref, detail string) mailDoc {
	d := mailDoc{}
	switch kind {
	case mailOwnerNewOrder:
		d.Subject = "New order " + ref
		if n := plainText(o.Name, false); n != "" {
			d.Subject += " from " + n
		}
		d.Lead = []string{"Order " + ref + " is paid."}
		d.Rows = orderRows(o)
	case mailOwnerPaidShort:
		d.Subject = "Order " + ref + " is paid, stock ran out"
		d.Lead = []string{"Order " + ref + " is paid, but stock ran out. Refund or back-order."}
		d.Rows = orderRows(o)
	case mailOwnerDoublePaid:
		d.Subject = "Order " + ref + " was paid twice"
		d.Lead = []string{"Order " + ref + " was paid a second time and booked once. Refund the extra payment in Stripe: payment intent " +
			capRunes(plainText(detail, false), maxContactText) + ". It was not refunded automatically."}
	default: // mailOwnerAddressCheck
		d.Subject = "Order " + ref + ": check the address"
		d.Lead = []string{"Order " + ref + " is paid, but the delivery address is outside the regions this delivery zone serves. Refund it or offer collection."}
	}
	return d
}

// withdrawnRows are the lines the buyer withdrew, as the order lists them.
func withdrawnRows(o *orderView, w *withdrawal) [][2]string {
	var rows [][2]string
	for _, wl := range w.Lines {
		for _, l := range o.Lines {
			if l.Pos != wl.Pos {
				continue
			}
			name := plainText(l.Name, false)
			if l.VariantLabel != "" {
				name += ", " + plainText(l.VariantLabel, false)
			}
			if l.Qty > 1 {
				name += " × " + strconv.Itoa(l.Qty)
			}
			rows = append(rows, [2]string{name, cartmath.Full(l.Unit*int64(l.Qty)-l.Discount, o.Currency)})
		}
	}
	return rows
}

func withdrawalDoc(o *orderView, f flow, ref string, w *withdrawal) mailDoc {
	d := mailDoc{Subject: "Withdrawal received: order " + ref}
	d.Lead = []string{"We received your withdrawal from order " + ref + " on " + receiptTime(w.RequestedAt) + "."}
	d.Rows = withdrawnRows(o, w)
	d.After = returnText(f, o)
	if origin := siteOrigin(); origin != "" {
		d.Links = [][2]string{{"Your order", origin + orderURL(o.Token, wDone)}}
	}
	return d
}

func ownerWithdrawalDoc(o *orderView, ref string, w *withdrawal) mailDoc {
	return mailDoc{
		Subject: "Withdrawal received " + ref,
		Lead:    []string{"A withdrawal for order " + ref + " was received on " + receiptTime(w.RequestedAt) + ". Refund it from the order once the items are back."},
		Rows:    withdrawnRows(o, w),
	}
}
