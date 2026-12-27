package main

import (
	"fmt"
	"math"
	"strings"
)

// product is one row of cb_products.
type product struct {
	ID              int64   `json:"id"`
	Name            string  `json:"name"`
	Kind            string  `json:"kind"`
	Credits         *int    `json:"credits"`
	ValidityDays    *int    `json:"validity_days"`
	AllowanceCount  *int    `json:"allowance_count"`
	AllowancePeriod *string `json:"allowance_period"`
	PriceCents      int64   `json:"price_cents"`
	Currency        string  `json:"currency"`
	AppliesTo       string  `json:"applies_to"`
	StripeProductID *string `json:"stripe_product_id"`
	StripePriceID   *string `json:"stripe_price_id"`
	StripePriceKey  string  `json:"stripe_price_key"`
	Active          bool    `json:"active"`
	// Membership plans (E3). MemberInfo is for My account only: no public
	// page reads it.
	Includes   []planGrant    `json:"includes"`
	Discounts  []planDiscount `json:"discounts"`
	MemberInfo string         `json:"member_info"`
}

// kindOrder is the order products are listed in.
var kindOrder = map[string]int{"drop-in": 0, "pack": 1, "intro": 2, "membership": 3}

const (
	maxProductName = 120
	maxCategory    = 80
	maxPriceCents  = 99999999
)

// productInput is the admin JSON body (decodeBody refuses unknown keys). The
// currency is never in it: it is the currency setting at every save.
type productInput struct {
	ID              int64   `json:"id"` // 0 = new
	Name            string  `json:"name"`
	Kind            string  `json:"kind"`
	Credits         *int    `json:"credits"`
	ValidityDays    *int    `json:"validity_days"`
	AllowanceCount  *int    `json:"allowance_count"`
	AllowancePeriod *string `json:"allowance_period"`
	PriceCents      int64   `json:"price_cents"`
	AppliesTo       string  `json:"applies_to"`
	Active          *bool   `json:"active"`
	// Membership plans only (E3).
	Includes   []planGrant    `json:"includes"`
	Discounts  []planDiscount `json:"discounts"`
	MemberInfo string         `json:"member_info"`
}

func intIn(v *int, lo, hi int) bool { return v != nil && *v >= lo && *v <= hi }

// validate checks the input for the currency of the save and returns a plain
// message, "" when it is fine. A drop-in without credits gets 1.
func (in *productInput) validate(currency string) string {
	in.Name = strings.TrimSpace(in.Name)
	if !validText(in.Name, maxProductName) {
		return "give the product a name of up to 120 characters"
	}
	if _, ok := kindOrder[in.Kind]; !ok {
		return "choose drop-in, pack, intro or membership"
	}
	switch in.Kind {
	case "drop-in":
		if in.Credits == nil {
			one := 1
			in.Credits = &one
		}
		if *in.Credits != 1 {
			return "a drop-in is one class"
		}
		if in.ValidityDays != nil && !intIn(in.ValidityDays, 1, 3650) {
			return "validity is 1 to 3650 days"
		}
	case "pack":
		if !intIn(in.Credits, 2, 1000) {
			return "a pack has 2 to 1000 classes"
		}
		if !intIn(in.ValidityDays, 1, 3650) {
			return "a pack needs a validity of 1 to 3650 days"
		}
	case "intro":
		if !intIn(in.Credits, 1, 1000) {
			return "an intro offer has 1 to 1000 classes"
		}
		if !intIn(in.ValidityDays, 1, 3650) {
			return "an intro offer needs a validity of 1 to 3650 days"
		}
	case "membership":
		if in.Credits != nil || in.ValidityDays != nil {
			return "a membership has no classes or validity: it renews monthly"
		}
		if in.AllowanceCount == nil && in.AllowancePeriod == nil {
			break // unlimited
		}
		if !intIn(in.AllowanceCount, 1, 1000) || in.AllowancePeriod == nil || (*in.AllowancePeriod != "week" && *in.AllowancePeriod != "month") {
			return "a limit needs a count of 1 to 1000 and a period of week or month"
		}
	}
	if in.Kind != "membership" && (in.AllowanceCount != nil || in.AllowancePeriod != nil) {
		return "only a membership has a limit per period"
	}
	if in.PriceCents < 1 || in.PriceCents > maxPriceCents {
		return "the price is more than zero"
	}
	if currencyExp(currency) == 3 && in.PriceCents%10 != 0 {
		return "this currency has no thousandths in a price"
	}
	switch {
	case in.AppliesTo == "all":
	case in.AppliesTo == appliesDay:
		if in.Kind != "drop-in" && in.Kind != "pack" {
			return "a day pass is a drop-in or a pack"
		}
	case strings.HasPrefix(in.AppliesTo, "room:"):
		return "rooms are not supported yet"
	case strings.HasPrefix(in.AppliesTo, "category:"):
		if c := strings.TrimPrefix(in.AppliesTo, "category:"); !validText(c, maxCategory) || strings.TrimSpace(c) != c {
			return "name a class category of up to 80 characters"
		}
	default:
		return "applies to all classes, one category or desk days"
	}
	return in.validPlan()
}

// priceMode is how Stripe bills the product: monthly for a membership.
func priceMode(kind string) string {
	if kind == "membership" {
		return "month"
	}
	return "once"
}

// priceKey records what a Stripe Price was made for. A Price is charged only
// while the key equals the current row.
func priceKey(p product) string {
	return fmt.Sprintf("%d:%s:%s", p.PriceCents, p.Currency, priceMode(p.Kind))
}

// priceKeySQL is priceKey as an expression over the alias pr.
const priceKeySQL = `pr.price_cents || ':' || pr.currency || ':' || CASE pr.kind WHEN 'membership' THEN 'month' ELSE 'once' END`

// sellable: active, has a Stripe Price made for the current price, and is not
// a reserved room product.
func (p product) sellable() bool {
	return p.Active && p.StripePriceID != nil && *p.StripePriceID != "" &&
		p.StripePriceKey == priceKey(p) && !strings.HasPrefix(p.AppliesTo, "room:")
}

// validityWords writes a validity in plain words: whole calendar years and
// months read as "1 year" or "6 months" (the days of such a span differ by a
// day or three: 30 or 31, 90 to 92, 365 or 366), anything else as days.
func validityWords(days int) string {
	d := float64(days)
	if y := math.Round(d / 365.25); y >= 1 && math.Abs(d-y*365.25) <= 1 {
		return plural(int(y), "year")
	}
	if m := int(math.Round(d / 30.44)); m >= 1 && m <= 11 && days >= 30*m && days <= int(math.Round(float64(m)*30.44))+1 {
		return plural(m, "month")
	}
	return plural(days, "day")
}

func plural(n int, unit string) string {
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s", n, unit)
}

func classes(n int) string {
	if n == 1 {
		return "1 class"
	}
	return fmt.Sprintf("%d classes", n)
}

// planTerms is the one plain-words line of a product: what it gives, how long
// it lasts, and for a membership how it renews and ends. The pricing pages,
// the pay step and the receipt all print this.
func planTerms(p product) string {
	credits := 1
	if p.Credits != nil {
		credits = *p.Credits
	}
	var t string
	switch p.Kind {
	case "drop-in":
		t = "one class"
		if p.ValidityDays != nil {
			t += ", valid " + validityWords(*p.ValidityDays)
		}
	case "pack":
		t = classes(credits)
		if p.ValidityDays != nil {
			t += ", valid " + validityWords(*p.ValidityDays)
		}
	case "intro":
		t = classes(credits)
		if p.ValidityDays != nil {
			t += fmt.Sprintf(" in %d days", *p.ValidityDays)
		}
		t += ", first visit only"
	case "membership":
		switch {
		case p.AllowanceCount != nil && p.AllowancePeriod != nil:
			t = fmt.Sprintf("%d a %s", *p.AllowanceCount, *p.AllowancePeriod)
		case len(p.Includes) == 0:
			t = "unlimited classes"
		}
		if lines := planLines(p); len(lines) > 0 {
			if t != "" {
				t += " · "
			}
			t += strings.Join(lines, " · ")
		}
	}
	if c, ok := strings.CutPrefix(p.AppliesTo, "category:"); ok {
		t += " (" + c + " classes only)"
	}
	return t
}

// renewalTerms is the sentence a membership buyer reads before paying and on
// the receipt; empty for any other product.
func renewalTerms(p product, s settings) string {
	if p.Kind != "membership" {
		return ""
	}
	cur := p.Currency
	if cur == "" {
		cur = s.Currency
	}
	return "Renews every month at " + shortMoney(p.PriceCents, cur) +
		" until you cancel. Cancel any time from My account; it ends at the end of the paid month."
}

// sameCustomerSQL is the ids of the customer $2 and of every row with the
// same email key.
const sameCustomerSQL = `(SELECT k.id FROM cb_customers k WHERE k.id = $2::bigint
   OR (k.email_key IS NOT NULL AND k.email_key = (SELECT m.email_key FROM cb_customers m WHERE m.id = $2::bigint)))`

// introUsedSQL is an expression over the argument $2 (a customer id): true
// when the customer may NOT buy an intro offer, because they have a paid,
// refunded or just-started intro purchase (any method, so a desk sale counts)
// or have been to a class. It counts every account of the same person: the
// customer rows with the same email key (emailKey), among them a deleted
// account that used the offer. One definition for the pages and the checkout.
const introUsedSQL = `(EXISTS (SELECT 1 FROM cb_purchases ip JOIN cb_products ipr ON ipr.id = ip.product_id
        WHERE ip.customer_id IN ` + sameCustomerSQL + ` AND ipr.kind = 'intro'
          AND (ip.status IN ('paid', 'refunded') OR (ip.status = 'pending' AND ip.created_at > now() - interval '35 minutes')))
   OR EXISTS (SELECT 1 FROM cb_bookings ib WHERE ib.customer_id IN ` + sameCustomerSQL + `
          AND (ib.status IN ('attended', 'no_show', 'late_cancelled') OR (ib.status = 'booked' AND ib.starts_at < now()))))`

// introUsed reports that the customer may not buy an intro offer.
func introUsed(customerID int64) (bool, error) {
	var used bool
	err := dbJSON(`SELECT to_jsonb(CASE WHEN $1::bigint = 0 THEN `+introUsedSQL+` END)`, &used, 0, customerID)
	return used, err
}

// productJSON is one product as the jsonb the structs above decode; p is the
// cb_products alias.
const productJSON = `jsonb_build_object('id', p.id, 'name', p.name, 'kind', p.kind, 'credits', p.credits,
   'validity_days', p.validity_days, 'allowance_count', p.allowance_count, 'allowance_period', p.allowance_period,
   'price_cents', p.price_cents, 'currency', p.currency, 'applies_to', p.applies_to, 'stripe_product_id', p.stripe_product_id,
   'stripe_price_id', p.stripe_price_id, 'stripe_price_key', p.stripe_price_key, 'active', p.active,
   'includes', COALESCE((SELECT jsonb_agg(jsonb_build_object('kind', g.kind, 'quantity', g.quantity, 'rollover_cap', g.rollover_cap) ORDER BY g.kind)
                         FROM cb_plan_grants g WHERE g.product_id = p.id), '[]'::jsonb),
   'discounts', COALESCE((SELECT jsonb_agg(jsonb_build_object('applies_to', d.applies_to, 'percent', d.percent) ORDER BY d.applies_to)
                          FROM cb_discounts d WHERE d.product_id = p.id), '[]'::jsonb),
   'member_info', p.member_info)`

// productsSQL lists every product, in listing order, as one jsonb array. The
// admin list and the pages share it; pages keep the active ones.
const productsSQL = `SELECT COALESCE(jsonb_agg(` + productJSON + `
   ORDER BY CASE p.kind WHEN 'drop-in' THEN 0 WHEN 'pack' THEN 1 WHEN 'intro' THEN 2 ELSE 3 END, p.price_cents, p.id), '[]'::jsonb)
FROM (SELECT * FROM cb_products ORDER BY id LIMIT 200) p`

// productSQL reads one product by $1, null when it does not exist.
const productSQL = `SELECT (SELECT ` + productJSON + ` FROM cb_products p WHERE p.id = $1::bigint)`

// loadProduct reads one product; nil when it does not exist.
func loadProduct(id int64) (*product, error) {
	var p *product
	if err := dbJSON(productSQL, &p, id); err != nil {
		return nil, err
	}
	return p, nil
}

// loadProducts reads every product.
func loadProducts() ([]product, error) {
	var ps []product
	if err := dbJSON(productsSQL, &ps); err != nil {
		return nil, err
	}
	return ps, nil
}
