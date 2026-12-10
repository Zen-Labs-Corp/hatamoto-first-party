package main

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

// maxTrackingURL is the longest tracking link stored and mailed.
const maxTrackingURL = 500

// validTrackingURL accepts "" (no link) or an http(s) address with a host, at
// most 500 characters and no space or control character.
func validTrackingURL(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > maxTrackingURL || strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// customerDoc is the mail a buyer gets for a queue kind. Only the kinds the
// customer mails name reach it.
func customerDoc(kind string, o *orderView, f flow, ref, detail string) mailDoc {
	switch kind {
	case mailOrderShipped:
		return shippedDoc(o, f, ref)
	case mailOrderReady:
		return readyDoc(o, f, ref)
	case mailOrderCollected:
		return collectedDoc(o, f, ref)
	case mailOrderRefunded:
		return refundedDoc(o, f, ref, detail)
	case mailOrderCancelled:
		return cancelledDoc(o, f, ref)
	}
	return confirmedDoc(o, f, ref)
}

// orderLink is the buyer's own link to the order page, "" when the site
// address is not known.
func orderLink(o *orderView) [][2]string {
	if origin := siteOrigin(); origin != "" {
		return [][2]string{{"Your order", origin + pathOrder + "?" + qT + "=" + o.Token}}
	}
	return nil
}

func shippedDoc(o *orderView, f flow, ref string) mailDoc {
	d := mailDoc{Subject: "Your order " + ref + " is on its way"}
	d.Lead = []string{"Order " + ref + " has left the shop."}
	if where := strings.Join(nonEmpty(plainText(o.ShipName, false), plainText(o.ShipLine1, false), plainText(o.ShipCity, false)), ", "); where != "" {
		d.After = append(d.After, "Going to "+where+".")
	}
	if validTrackingURL(o.TrackingURL) && o.TrackingURL != "" {
		d.Links = append(d.Links, [2]string{"Track your parcel", o.TrackingURL})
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
	var low []struct {
		Product string `json:"p"`
		Variant string `json:"v"`
		Left    int    `json:"left"`
	}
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
	seen := map[string]bool{}
	d := mailDoc{To: f.OwnerEmail}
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
	return d.out()
}
