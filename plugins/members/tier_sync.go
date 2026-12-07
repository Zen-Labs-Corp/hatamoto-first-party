package main

import (
	"net/url"
	"strconv"
	"strings"
)

// syncResult says how far a sync got. Reason is "again" when the deadline ran
// out: running the sync again continues where it stopped.
type syncResult struct {
	Synced  bool     `json:"synced"`
	Reason  string   `json:"reason,omitempty"`
	Created []string `json:"created,omitempty"`
}

const (
	sqlSetProduct     = `UPDATE tiers SET stripe_product_id = $2 WHERE id = $1::bigint`
	sqlSetMonthly     = `UPDATE tiers SET monthly_price_id = $2, monthly_price_amount = $3::bigint, price_currency = $4 WHERE id = $1::bigint`
	sqlSetAnnual      = `UPDATE tiers SET annual_price_id = $2, annual_price_amount = $3::bigint, price_currency = $4 WHERE id = $1::bigint`
	sqlClearMonthly   = `UPDATE tiers SET monthly_price_id = NULL, monthly_price_amount = NULL WHERE id = $1::bigint`
	sqlClearAnnual    = `UPDATE tiers SET annual_price_id = NULL, annual_price_amount = NULL WHERE id = $1::bigint`
	sqlClearCurrency  = `UPDATE tiers SET price_currency = NULL WHERE id = $1::bigint`
	sqlMarkTierSynced = `UPDATE tiers SET synced_at = $2::timestamptz WHERE id = $1::bigint`
)

// priceSide is one billing interval of a tier: what is wanted and what Stripe
// holds. Prices are immutable at Stripe, so a changed amount is a new price.
type priceSide struct {
	interval string
	want     *int64
	id       string
	amount   *int64
	set      string // SQL that records a new price
	clear    string // SQL that forgets the price
}

func (t tier) sides() []priceSide {
	return []priceSide{
		{"month", t.Monthly, t.MonthlyPriceID, t.MonthlyPriceAmount, sqlSetMonthly, sqlClearMonthly},
		{"year", t.Annual, t.AnnualPriceID, t.AnnualPriceAmount, sqlSetAnnual, sqlClearAnnual},
	}
}

// firstLine is the text up to the first line break.
func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}

// syncTier makes Stripe match a tier: one product, and one recurring price per
// interval that has an amount. Every id is stored the moment Stripe answers,
// so a sync cut short (deadline, Stripe error) continues on the next run and
// never creates a duplicate: the idempotency key covers every parameter.
// Trial days are not part of a price; Checkout applies them.
func syncTier(s settings, t tier, dl deadline) (syncResult, error) {
	res := syncResult{}
	again := func() syncResult { res.Reason = "again"; return res }

	if t.ProductID == "" {
		if dl.left() < minCallLeftMS {
			return again(), nil
		}
		form := url.Values{"name": {t.Name}, "metadata[hm_tier]": {t.Slug}}
		if d := firstLine(t.Benefits); d != "" {
			form.Set("description", d)
		}
		var out struct {
			ID string `json:"id"`
		}
		if err := stripeCall(s, "POST", "/v1/products", form, idemKey("tier", t.Slug, "product", attemptHash(form)), dl, &out); err != nil {
			return res, err
		}
		if !stripeIDRe.MatchString(out.ID) {
			return res, errProviderBadAnswer
		}
		if err := dbExec(sqlSetProduct, t.ID, out.ID); err != nil {
			return res, err
		}
		t.ProductID = out.ID
		res.Created = append(res.Created, "product")
	}

	// A price lives in one currency. After a currency change every price is
	// stale: archive and forget them all, then create fresh ones below.
	if t.PriceCurrency != "" && t.PriceCurrency != t.Currency {
		for _, side := range t.sides() {
			if side.id == "" {
				continue
			}
			if dl.left() < minCallLeftMS {
				return again(), nil
			}
			if err := archivePrice(s, side.id, dl); err != nil {
				return res, err
			}
			if err := dbExec(side.clear, t.ID); err != nil {
				return res, err
			}
		}
		if err := dbExec(sqlClearCurrency, t.ID); err != nil {
			return res, err
		}
		t.MonthlyPriceID, t.AnnualPriceID, t.MonthlyPriceAmount, t.AnnualPriceAmount = "", "", nil, nil
	}

	for _, side := range t.sides() {
		switch {
		case side.want == nil && side.id != "":
			if dl.left() < minCallLeftMS {
				return again(), nil
			}
			if err := archivePrice(s, side.id, dl); err != nil {
				return res, err
			}
			if err := dbExec(side.clear, t.ID); err != nil {
				return res, err
			}
		case side.want != nil && (side.id == "" || side.amount == nil || *side.amount != *side.want):
			if dl.left() < minCallLeftMS {
				return again(), nil
			}
			form := url.Values{
				"currency":            {strings.ToLower(t.Currency)},
				"unit_amount":         {strconv.FormatInt(*side.want, 10)},
				"recurring[interval]": {side.interval},
				"product":             {t.ProductID},
				"metadata[hm_tier]":   {t.Slug},
			}
			if t.Founding {
				form.Set("metadata[hm_founding]", "1")
			}
			var out struct {
				ID string `json:"id"`
			}
			key := idemKey("tier", t.Slug, side.interval, strconv.FormatInt(*side.want, 10), t.Currency, side.id, attemptHash(form))
			if err := stripeCall(s, "POST", "/v1/prices", form, key, dl, &out); err != nil {
				return res, err
			}
			if !stripeIDRe.MatchString(out.ID) {
				return res, errProviderBadAnswer
			}
			if err := dbExec(side.set, t.ID, out.ID, *side.want, t.Currency); err != nil {
				return res, err
			}
			res.Created = append(res.Created, side.interval)
			if side.id != "" && dl.left() >= minCallLeftMS {
				_ = archivePrice(s, side.id, dl) // best effort: the old price only stops being offered
			}
		}
	}

	if err := dbExec(sqlMarkTierSynced, t.ID, timeArg(now())); err != nil {
		return res, err
	}
	res.Synced = true
	return res, nil
}

// archivePrice stops Stripe offering a price; existing subscriptions keep it.
func archivePrice(s settings, id string, dl deadline) error {
	if !stripeIDRe.MatchString(id) {
		return errProviderRefused
	}
	form := url.Values{"active": {"false"}}
	return stripeCall(s, "POST", "/v1/prices/"+id, form, idemKey("price", id, "archive"), dl, nil)
}
