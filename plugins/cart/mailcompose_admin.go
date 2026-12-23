package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

// maxTrackingURL is the longest tracking link stored and mailed.
const maxTrackingURL = 500

// validTrackingURL accepts "" (no link) or an https address with a host and no
// user name, at most 500 characters and no space or control character.
func validTrackingURL(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > maxTrackingURL || strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

// customerDoc is the mail a buyer gets for a queue kind. Only the kinds the
// customer mails name reach it.
func customerDoc(kind string, o *orderView, f flow, ref, detail string, p *parcel) mailDoc {
	switch kind {
	case mailOrderShipped:
		return shippedDoc(o, f, ref, p)
	case mailOrderReady:
		return readyDoc(o, f, ref)
	case mailOrderCollected:
		return collectedDoc(o, f, ref)
	case mailOrderRefunded:
		return refundedDoc(o, f, ref, detail)
	case mailOrderCancelled:
		return cancelledDoc(o, f, ref)
	case mailDownloadReady:
		return downloadDoc(o, ref)
	case mailGiftCardReceipt:
		return giftReceiptDoc(o, ref)
	}
	return confirmedDoc(o, f, ref)
}

// downloadDoc is the mail that says the files of a paid order are ready. It
// links the order page only: the page holds the download links, a mail never
// carries one.
func downloadDoc(o *orderView, ref string) mailDoc {
	d := mailDoc{Subject: "Your downloads for order " + ref}
	d.Lead = []string{"Your files for order " + ref + " are ready."}
	if len(o.Downloads) > 0 {
		first := o.Downloads[0]
		d.Lead = append(d.Lead, fmt.Sprintf("Each file can be downloaded %d times until %s.", first.MaxUses, dayText(first.Until)))
	}
	if o.DigitalConsentAt != nil {
		d.After = append(d.After, consentText(*o.DigitalConsentAt))
	}
	if origin := siteOrigin(); origin != "" {
		d.Links = [][2]string{{"Your downloads", origin + pathOrder + "?" + qT + "=" + o.Token}}
	}
	return d
}

// orderLink is the buyer's own link to the order page, "" when the site
// address is not known.
func orderLink(o *orderView) [][2]string {
	if origin := siteOrigin(); origin != "" {
		return [][2]string{{"Your order", origin + pathOrder + "?" + qT + "=" + o.Token}}
	}
	return nil
}

// parcel is one fulfilment of an order as its mail lists it.
type parcel struct {
	TrackingURL string `json:"tracking_url"`
	// More is true when units of the order are still not shipped after this
	// parcel; only then the mail speaks of part of the order.
	More  bool `json:"more"`
	Lines []struct {
		Name         string `json:"name"`
		VariantLabel string `json:"variant_label"`
		Qty          int    `json:"qty"`
	} `json:"lines"`
}

// sqlParcel reads the fulfilment $2 of order $1 with the names of its lines;
// null when the order has no such parcel.
const sqlParcel = `SELECT COALESCE((SELECT jsonb_build_object('tracking_url', f.tracking_url, 'more', EXISTS (
  SELECT 1 FROM order_lines l WHERE l.order_id = f.order_id AND GREATEST(0, l.qty - l.restocked - COALESCE((
    SELECT sum((e->>'qty')::int) FROM fulfilments g, jsonb_array_elements(g.lines) e
    WHERE g.order_id = f.order_id AND g.id <= f.id AND (e->>'pos')::int = l.pos), 0)) > 0), 'lines', COALESCE((
  SELECT jsonb_agg(jsonb_build_object('name', l.name, 'variant_label', l.variant_label, 'qty', (e->>'qty')::int) ORDER BY l.pos)
  FROM jsonb_array_elements(f.lines) e JOIN order_lines l ON l.order_id = f.order_id AND l.pos = (e->>'pos')::int), '[]'::jsonb))
  FROM fulfilments f WHERE f.order_id = $1::bigint AND f.id = $2::bigint), 'null'::jsonb)`

// loadParcel reads the parcel a shipped mail is about; nil when there is none.
func loadParcel(orderID, id int64) (*parcel, error) {
	var p *parcel
	err := dbJSON(sqlParcel, &p, orderID, id)
	return p, err
}

// shippedDoc says what left the shop. With a parcel it lists that parcel's
// lines and its tracking link, and speaks of part of the order only while
// units remain unshipped after it; without a parcel (a mail queued by 0.1) it
// speaks of the whole order.
func shippedDoc(o *orderView, f flow, ref string, p *parcel) mailDoc {
	d := mailDoc{Subject: "Your order " + ref + " is on its way"}
	d.Lead = []string{"Order " + ref + " has left the shop."}
	link := o.TrackingURL
	if p != nil {
		if p.More {
			d.Subject = "Part of your order " + ref + " is on its way"
			d.Lead = []string{"Part of order " + ref + " has left the shop."}
		}
		for _, l := range p.Lines {
			name := plainText(l.Name, false)
			if l.VariantLabel != "" {
				name += ", " + plainText(l.VariantLabel, false)
			}
			d.Rows = append(d.Rows, [2]string{name, "× " + strconv.Itoa(l.Qty)})
		}
		link = p.TrackingURL
	}
	if where := strings.Join(nonEmpty(plainText(o.ShipName, false), plainText(o.ShipLine1, false), plainText(o.ShipCity, false)), ", "); where != "" {
		d.After = append(d.After, "Going to "+where+".")
	}
	if validTrackingURL(link) && link != "" {
		d.Links = append(d.Links, [2]string{"Track your parcel", link})
	}
	d.Links = append(d.Links, orderLink(o)...)
	return d
}

func readyDoc(o *orderView, f flow, ref string) mailDoc {
	d := mailDoc{Subject: "Your order " + ref + " is ready to collect"}
	d.Lead = []string{"Order " + ref + " is ready to collect."}
	d.After = []string{"Collect from: " + strings.Join(nonEmpty(
		plainText(o.Pickup.Name, false), plainText(o.Pickup.Address, false),
		plainText(o.Pickup.Hours, false), plainText(o.Pickup.Instructions, false)), ", ") + "."}
	if t := plainText(o.Pickup.ReadyText, true); t != "" {
		d.After = append(d.After, t)
	}
	d.Links = orderLink(o)
	return d
}

func collectedDoc(o *orderView, f flow, ref string) mailDoc {
	d := mailDoc{Subject: "Your order " + ref + " was collected"}
	d.Lead = []string{"Order " + ref + " has been collected. Thank you."}
	d.Links = orderLink(o)
	return d
}

// refundedDoc says what was given back. detail is the amount refunded so far,
// in minor units; anything else leaves the amounts out.
func refundedDoc(o *orderView, f flow, ref, detail string) mailDoc {
	d := mailDoc{Subject: "Refund for your order " + ref}
	d.Lead = []string{"We have refunded order " + ref + "."}
	if refunded, err := strconv.ParseInt(detail, 10, 64); err == nil && refunded > 0 {
		paid := o.Total
		if o.PaidAmount != nil {
			paid = *o.PaidAmount
		}
		d.Rows = [][2]string{{"Refunded so far", cartmath.Full(refunded, o.Currency) + " of " + cartmath.Full(paid, o.Currency)}}
	}
	d.After = []string{"It goes back to the card you paid with and can take a few days to show."}
	d.Links = orderLink(o)
	return d
}

func cancelledDoc(o *orderView, f flow, ref string) mailDoc {
	d := mailDoc{Subject: "Your order " + ref + " is cancelled"}
	d.Lead = []string{"Order " + ref + " is cancelled."}
	d.After = []string{"If you were charged, the money goes back to the card you paid with."}
	d.Links = orderLink(o)
	return d
}

// maxLowStockRows is the most variants the low-stock mail lists.
const maxLowStockRows = 50

// sqlLowStock lists the tracked variants at or under the threshold $1, the
// fewest left first.
const sqlLowStock = `SELECT COALESCE(jsonb_agg(jsonb_build_object('p', product_id, 'v', variant_key, 'left', on_hand - reserved)
  ORDER BY on_hand - reserved, product_id, variant_key), '[]'::jsonb) FROM stock WHERE tracked AND on_hand - reserved <= $1::int`

// lowStockMail is the owner's daily list of low variants as it stands now.
// There is nothing to send without an owner email or with an empty list.
func lowStockMail() (outMail, bool, error) {
	f, err := readFlow()
	if err != nil {
		return outMail{}, false, err
	}
	if f.OwnerEmail == "" {
		logLine("cart mail " + mailOwnerLowStock + " skipped: no owner email")
		return outMail{}, false, nil
	}
	var low []lowRow
	if err := dbJSON(sqlLowStock, &low, f.LowStock); err != nil {
		return outMail{}, false, err
	}
	if len(low) == 0 {
		return outMail{}, false, nil
	}
	names := map[string]listedProduct{}
	if products, err := listAllProducts(); err == nil {
		for _, p := range products {
			names[p.ID] = p
		}
	} else {
		logStep("low stock names", err)
	}
	d := lowStockDoc(f, low, names)
	d.To = f.OwnerEmail
	t, err := loadMailText(mailOwnerLowStock)
	if err != nil {
		return outMail{}, false, err
	}
	return t.apply(d, mailVars{Shop: shopLabel(f)}).out()
}

// giftReceiptDoc is the mail that tells a buyer what their gift cards are and
// when each goes out. It carries no code and no part of one.
func giftReceiptDoc(o *orderView, ref string) mailDoc {
	d := mailDoc{Subject: "Your gift cards"}
	d.Lead = []string{"Your gift cards from order " + ref + " are paid."}
	for _, c := range o.SoldCards {
		d.Rows = append(d.Rows, [2]string{plainText(giftLineText(c, 1), false), cartmath.Full(c.Initial, o.Currency)})
	}
	d.After = []string{"Each card goes to its recipient by email, with its code, on the day shown."}
	d.Links = orderLink(o)
	return d
}

// giftAlarmMail is the owner's alarm for a flood of wrong gift card codes. It
// is not tied to an order and never names a code.
func giftAlarmMail() (outMail, bool, error) {
	f, err := readFlow()
	if err != nil {
		return outMail{}, false, err
	}
	if f.OwnerEmail == "" {
		logLine("cart mail " + mailOwnerGiftAlarm + " skipped: no owner email")
		return outMail{}, false, nil
	}
	d := giftAlarmDoc()
	d.To = f.OwnerEmail
	t, err := loadMailText(mailOwnerGiftAlarm)
	if err != nil {
		return outMail{}, false, err
	}
	return t.apply(d, mailVars{Shop: shopLabel(f)}).out()
}

// giftAlarmDoc is the built-in gift card alarm. It makes no host call.
func giftAlarmDoc() mailDoc {
	return mailDoc{Subject: "Many wrong gift card codes were tried",
		Lead:  []string{"Many wrong gift card codes were tried in the last hour."},
		After: []string{"No buyer is blocked by this message."}}
}

// lowRow is one tracked variant at or under the threshold.
type lowRow struct {
	Product string `json:"p"`
	Variant string `json:"v"`
	Left    int    `json:"left"`
}

// lowStockDoc is the built-in low stock mail. It makes no host call.
func lowStockDoc(f flow, low []lowRow, names map[string]listedProduct) mailDoc {
	seen := map[string]bool{}
	var d mailDoc
	for i, l := range low {
		seen[l.Product] = true
		if i >= maxLowStockRows {
			continue
		}
		p := names[l.Product]
		name := plainText(p.Name, false)
		if name == "" {
			name = l.Product
		}
		if l.Variant != "" {
			label := l.Variant
			for _, v := range p.Variants {
				if v.Key == l.Variant {
					label = plainText(v.Label, false)
				}
			}
			name += ", " + label
		}
		d.Rows = append(d.Rows, [2]string{name, strconv.Itoa(max(l.Left, 0)) + " left"})
	}
	noun := " products"
	if len(seen) == 1 {
		noun = " product"
	}
	d.Subject = "Low stock: " + strconv.Itoa(len(seen)) + noun
	d.Lead = []string{"These variants are at or under " + strconv.Itoa(f.LowStock) + " units."}
	if more := len(low) - maxLowStockRows; more > 0 {
		d.After = []string{"and " + strconv.Itoa(more) + " more"}
	}
	return d
}
