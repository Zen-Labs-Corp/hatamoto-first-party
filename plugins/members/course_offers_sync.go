package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	sqlOfferSetProduct = `UPDATE course_offers SET stripe_product_id = $2 WHERE id = $1::bigint`
	sqlOfferSetPrice   = `UPDATE course_offers SET stripe_price_id = $2, price_amount = $3::bigint, price_currency = $4, synced_at = $5::timestamptz WHERE id = $1::bigint`
	sqlOfferMarkSynced = `UPDATE course_offers SET synced_at = $2::timestamptz WHERE id = $1::bigint`
)

// courseIdem is the Idempotency-Key of one course call to Stripe: the parts
// joined under one prefix, replaced by a hash when over Stripe's limit.
func courseIdem(kind string, parts ...string) string {
	k := "hm-course-" + kind + "-" + strings.Join(parts, "-")
	if len(k) > maxIdemKey {
		sum := sha256.Sum256([]byte(k))
		k = "hm-course-" + kind + "-h-" + hex.EncodeToString(sum[:])
	}
	return k
}

// syncOffer makes Stripe match a paid offer: one product and one one-time
// price for the stored amount and currency. Prices are immutable at Stripe, so
// a changed amount is a new price and the old one is archived. Every id is
// stored the moment Stripe answers, so a sync cut short continues on the next
// run. Only the stored row is ever sent, never a request value.
func syncOffer(s settings, o offer, dl deadline) (syncResult, error) {
	res := syncResult{}
	again := func() syncResult { res.Reason = "again"; return res }
	id := strconv.FormatInt(o.ID, 10)

	if o.ProductID == "" {
		if dl.left() < minCallLeftMS {
			return again(), nil
		}
		form := url.Values{"name": {o.Title}, "metadata[hm_course_offer]": {id}}
		var out struct {
			ID string `json:"id"`
		}
		if err := stripeCall(s, "POST", "/v1/products", form, courseIdem("product", id), dl, &out); err != nil {
			return res, err
		}
		if !stripeIDRe.MatchString(out.ID) {
			return res, errProviderBadAnswer
		}
		if err := dbExec(sqlOfferSetProduct, o.ID, out.ID); err != nil {
			return res, err
		}
		o.ProductID = out.ID
		res.Created = append(res.Created, "product")
	} else if stripeIDRe.MatchString(o.ProductID) && dl.left() >= minCallLeftMS {
		form := url.Values{"name": {o.Title}}
		if err := stripeCall(s, "POST", "/v1/products/"+o.ProductID, form, courseIdem("product", id, attemptHash(form)), dl, nil); err != nil {
			logWarn("admin: offer product name " + syncReason(err)) // best effort: a stale name is not a failed sync
		}
	}

	if o.priceReady() {
		if err := dbExec(sqlOfferMarkSynced, o.ID, timeArg(now())); err != nil {
			return res, err
		}
		res.Synced = true
		return res, nil
	}
	if dl.left() < minCallLeftMS {
		return again(), nil
	}
	form := url.Values{
		"currency":    {strings.ToLower(o.Currency)},
		"unit_amount": {strconv.FormatInt(o.Amount, 10)},
		"product":     {o.ProductID},

		"metadata[hm_course_offer]": {id},
	}
	var out struct {
		ID string `json:"id"`
	}
	old := o.PriceID
	if old == "" {
		old = "none"
	}
	key := courseIdem("price", id, strconv.FormatInt(o.Amount, 10), o.Currency, old)
	if err := stripeCall(s, "POST", "/v1/prices", form, key, dl, &out); err != nil {
		return res, err
	}
	if !stripeIDRe.MatchString(out.ID) {
		return res, errProviderBadAnswer
	}
	if err := dbExec(sqlOfferSetPrice, o.ID, out.ID, o.Amount, o.Currency, timeArg(now())); err != nil {
		return res, err
	}
	res.Created = append(res.Created, "price")
	if o.PriceID != "" && stripeIDRe.MatchString(o.PriceID) && dl.left() >= minCallLeftMS {
		archive := url.Values{"active": {"false"}}
		if err := stripeCall(s, "POST", "/v1/prices/"+o.PriceID, archive, courseIdem("price", o.PriceID, "archive"), dl, nil); err != nil {
			logWarn("admin: offer price archive " + syncReason(err)) // best effort: the old price only stops being offered
		}
	}
	res.Synced = true
	return res, nil
}

// runOfferSync syncs an offer when it can be sold. A failure is a result, not
// an HTTP error: the offer is saved and the owner can sync again.
func runOfferSync(s settings, o offer) syncResult {
	switch {
	case o.Amount == 0:
		return syncResult{Reason: "free"}
	case !s.stripeReady():
		return syncResult{Reason: "not_configured"}
	}
	res, err := syncOffer(s, o, newDeadline(adminStripeWait))
	if err != nil {
		logWarn("admin: offer sync " + syncReason(err))
		return syncResult{Reason: syncReason(err)}
	}
	return res
}

func serveAdminOfferSync(r sdk.HTTPRequest) sdk.HTTPResponse {
	return ownerRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		cfg, bad := coursesGuard()
		if bad != nil {
			return *bad
		}
		id, ok := memberID(r)
		if !ok {
			return badRequest("bad id")
		}
		o, err := offerByID(id)
		if err != nil {
			logWarn("admin: offer " + hostCode(err))
			return unavailable()
		}
		if o == nil {
			return failReply(http.StatusNotFound, "not found")
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "sync": runOfferSync(cfg, *o)})
	})
}
