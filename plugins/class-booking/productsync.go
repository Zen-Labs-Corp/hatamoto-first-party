package main

import (
	"net/url"
	"strconv"
	"strings"
)

// The Stripe side of a product, kept in step on every owner save (and by the
// maintain cron). Each id is stored the moment Stripe answers, so a deadline
// or an error half way leaves a resumable state.
const (
	setStripeProductSQL = `UPDATE cb_products SET stripe_product_id = $2::text WHERE id = $1::bigint AND stripe_product_id IS NULL`
	// setStripePriceSQL stores the Price only while the row still has the
	// price key the Price was made for: a newer save wins and is synced next.
	setStripePriceSQL = `UPDATE cb_products pr SET stripe_price_id = $2::text, stripe_price_key = $3::text
 WHERE pr.id = $1::bigint AND (` + priceKeySQL + `) = $3::text`
)

// syncState is what the admin sees: "synced" when the stored Price was made
// for the current price, "pending" otherwise.
func syncState(p product) string {
	if p.StripePriceID != nil && *p.StripePriceID != "" && p.StripePriceKey == priceKey(p) {
		return "synced"
	}
	return "pending"
}

// syncProduct makes Stripe match the row: the Product once, then a Price when
// the row's price key differs from the one the stored Price was made for. The
// old Price is archived best effort. It returns "synced", or "pending" when
// the deadline is short or the row changed under it; an error is Stripe's
// (a fixed string) or the host's.
func syncProduct(c stripeConfig, p product, dl deadline) (string, error) {
	id := strconv.FormatInt(p.ID, 10)
	productID := ""
	if p.StripeProductID != nil {
		productID = *p.StripeProductID
	}
	if productID == "" {
		if dl.left() < minCallLeftMS {
			return "pending", nil
		}
		form := url.Values{"name": {p.Name}, "metadata[cb_product]": {id}}
		var out struct {
			ID string `json:"id"`
		}
		if err := stripeCall(c, "POST", "/v1/products", form, idemKey("cbp", id, "product", attemptHash(form)), dl, &out); err != nil {
			return "pending", err
		}
		if !stripeIDRe.MatchString(out.ID) {
			return "pending", errProviderBadAnswer
		}
		if err := dbExec(setStripeProductSQL, p.ID, out.ID); err != nil {
			return "pending", err
		}
		productID = out.ID
	}

	key := priceKey(p)
	if p.StripePriceID != nil && *p.StripePriceID != "" && p.StripePriceKey == key {
		return "synced", nil
	}
	if dl.left() < minCallLeftMS {
		return "pending", nil
	}
	form := url.Values{
		"product":              {productID},
		"currency":             {strings.ToLower(p.Currency)},
		"unit_amount":          {strconv.FormatInt(p.PriceCents, 10)},
		"metadata[cb_product]": {id},
	}
	if p.Kind == "membership" {
		form.Set("recurring[interval]", "month")
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := stripeCall(c, "POST", "/v1/prices", form, idemKey("cbp", id, "price", key, attemptHash(form)), dl, &out); err != nil {
		return "pending", err
	}
	if !stripeIDRe.MatchString(out.ID) {
		return "pending", errProviderBadAnswer
	}
	n, err := dbExecN(setStripePriceSQL, p.ID, out.ID, key)
	if err != nil {
		return "pending", err
	}
	if n == 0 {
		return "pending", nil // the row changed while Stripe worked
	}
	if p.StripePriceID != nil && *p.StripePriceID != "" && dl.left() >= minCallLeftMS {
		if err := archivePrice(c, *p.StripePriceID, dl); err != nil {
			logStep("price archive", err)
		}
	}
	return "synced", nil
}

// archivePrice stops Stripe offering a Price; existing subscriptions keep it.
func archivePrice(c stripeConfig, id string, dl deadline) error {
	if !stripeIDRe.MatchString(id) {
		return errProviderRefused
	}
	form := url.Values{"active": {"false"}}
	return stripeCall(c, "POST", "/v1/prices/"+id, form, idemKey("cbp", id, "archive"), dl, nil)
}
