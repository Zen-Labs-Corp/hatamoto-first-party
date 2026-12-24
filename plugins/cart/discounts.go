package main

import (
	"strconv"
	"strings"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

// maxCodeInput caps the discount code a form sends, in runes.
const maxCodeInput = 64

// discountLiveWhere keeps the discounts that may apply at $2 (an RFC 3339
// time): on, inside their dates and not used up. A used-up one is also
// refused by the hold statement; this only keeps it from being priced.
const discountLiveWhere = `d.active AND (d.max_uses = 0 OR d.uses < d.max_uses)
  AND (d.starts_at IS NULL OR d.starts_at <= $2::timestamptz) AND (d.ends_at IS NULL OR d.ends_at > $2::timestamptz)`

// sqlLiveDiscounts reads every live automatic offer and the live discount
// whose code is $1, case-folded.
const sqlLiveDiscounts = `SELECT COALESCE(jsonb_agg(to_jsonb(d) ORDER BY d.id), '[]'::jsonb) FROM discounts d
WHERE ` + discountLiveWhere + ` AND (d.code IS NULL OR lower(d.code) = lower($1))`

// sqlAnyLiveDiscount tells whether any code or offer is live at $1.
var sqlAnyLiveDiscount = `SELECT jsonb_build_object('live', EXISTS (SELECT 1 FROM discounts d WHERE ` + strings.ReplaceAll(discountLiveWhere, "$2", "$1") + `))`

// discountRow is a row of the discounts table.
type discountRow struct {
	ID           int64      `json:"id"`
	Code         *string    `json:"code"`
	Title        string     `json:"title"`
	Type         string     `json:"type"`
	Scope        string     `json:"scope"`
	Value        int64      `json:"value"`
	ScopeIDs     []string   `json:"scope_ids"`
	MinSpend     int64      `json:"min_spend"`
	MinQty       int        `json:"min_qty"`
	StartsAt     *time.Time `json:"starts_at"`
	EndsAt       *time.Time `json:"ends_at"`
	MaxUses      int        `json:"max_uses"`
	Uses         int        `json:"uses"`
	OncePerEmail bool       `json:"once_per_email"`
	Active       bool       `json:"active"`
	AccessLevel  string     `json:"access_level"`
	AccessTiers  []string   `json:"access_tiers"`
}

// engine is the row as the pure engine needs it.
func (r discountRow) engine() cartmath.Discount {
	d := cartmath.Discount{
		ID: r.ID, Title: r.Title, Type: r.Type, Scope: r.Scope, Value: r.Value,
		ScopeIDs: r.ScopeIDs, MinSpend: r.MinSpend, MinQty: r.MinQty, OncePerEmail: r.OncePerEmail,
		AccessLevel: r.AccessLevel, AccessTiers: r.AccessTiers,
	}
	if r.Code != nil {
		d.Code = *r.Code
	}
	if r.StartsAt != nil {
		d.StartsAt = *r.StartsAt
	}
	if r.EndsAt != nil {
		d.EndsAt = *r.EndsAt
	}
	return d
}

// loadDiscounts reads, in one statement, the live automatic offers and the
// live discount whose code is code (nil when none matches). rows holds both by id.
func loadDiscounts(code string, at time.Time) (autos []cartmath.Discount, codeD *cartmath.Discount, rows map[int64]discountRow, err error) {
	var list []discountRow
	if err = dbJSON(sqlLiveDiscounts, &list, code, stamp(at)); err != nil {
		return nil, nil, nil, err
	}
	rows = make(map[int64]discountRow, len(list))
	for _, r := range list {
		rows[r.ID] = r
		d := r.engine()
		if r.Code == nil {
			autos = append(autos, d)
		} else {
			codeD = &d
		}
	}
	return autos, codeD, rows, nil
}

// anyLiveDiscount reports whether a code or an automatic offer is live at at.
func anyLiveDiscount(at time.Time) (bool, error) {
	var res struct {
		Live bool `json:"live"`
	}
	err := dbJSON(sqlAnyLiveDiscount, &res, stamp(at))
	return res.Live, err
}

// basketDLines is the basket as the engine sees it: per line the amount and
// the keys a scope matches (the product id, "c:<id>" per collection holding
// it). A gift card line is empty. A manual collection holds its entries, a rule collection what
// matchStatic says; the built-in "all" has no id and is no scope.
func basketDLines(b basket, cs []collection, at time.Time) []cartmath.DLine {
	out := make([]cartmath.DLine, len(b.Lines))
	for i, l := range b.Lines {
		if l.V.giftCard() {
			// A gift card is never discounted: no amount, no keys, no share.
			continue
		}
		keys := []string{l.Line.ProductID}
		for _, c := range cs {
			if c.ID == 0 {
				continue
			}
			in := containsID(c.EntryIDs, l.Line.ProductID)
			if c.Kind != kindManual {
				in, _ = matchStatic(c, l.P, at)
			}
			if in {
				keys = append(keys, "c:"+strconv.FormatInt(c.ID, 10))
			}
		}
		out[i] = cartmath.DLine{Amount: l.V.Price * int64(l.Line.Qty), Qty: l.Line.Qty, Keys: keys}
	}
	return out
}

// discountFor prices the best discount for the basket: the best live
// automatic offer, replaced by code only when strictly better. The bool says
// the code itself is valid for this basket. With the setting off nothing
// applies. A read error is returned: pages show no discount, /checkout and
// /pay refuse (plan D16). who reads the visitor, and is called only when a
// loaded discount is limited to members; nil is an anonymous visitor. A scoped
// offer the visitor does not match is dropped, a scoped code answers as an
// unknown code.
func discountFor(f flow, b basket, code string, at time.Time, who func() visitor) (cartmath.Applied, bool, error) {
	if !f.DiscountCodes || len(b.Lines) == 0 {
		return cartmath.Applied{}, false, nil
	}
	code = capRunes(strings.TrimSpace(code), maxCodeInput)
	autos, codeD, rows, err := loadDiscounts(code, at)
	if err != nil {
		return cartmath.Applied{}, false, err
	}
	var cs []collection
	for _, r := range rows {
		if r.Scope == cartmath.ScopeCollections {
			if cs, err = readCollections(false); err != nil {
				return cartmath.Applied{}, false, err
			}
			break
		}
	}
	autos, codeD = admitted(autos, codeD, who)
	best, codeOK := cartmath.Choose(autos, codeD, basketDLines(b, cs, at), at)
	return best, codeOK, nil
}

// admitted drops the discounts the visitor may not use. The visitor is read
// only when one of them is limited to members.
func admitted(autos []cartmath.Discount, codeD *cartmath.Discount, who func() visitor) ([]cartmath.Discount, *cartmath.Discount) {
	scoped := codeD != nil && codeD.Scoped()
	for _, d := range autos {
		scoped = scoped || d.Scoped()
	}
	if !scoped {
		return autos, codeD
	}
	v := visitor{Level: levelPublic}
	if who != nil {
		v = who()
	}
	var out []cartmath.Discount
	for _, d := range autos {
		if cartmath.Admits(d, v.Level, v.Tiers) {
			out = append(out, d)
		}
	}
	if codeD != nil && !cartmath.Admits(*codeD, v.Level, v.Tiers) {
		codeD = nil
	}
	return out, codeD
}

// discountHolds checks that the discount a stored order carries still gives
// the same amounts on its lines: the same discount, live, with the same total
// and shares. It never filters by member scope: /pay and the webhook have no
// visitor, and the scope was enforced when the order was made. free says it now gives free shipping. An order without a
// discount always holds (a new offer only makes a cheaper price, never a dearer one).
func discountHolds(o orderView, f flow, held basket) (free, same bool) {
	if o.DiscountID == nil {
		return false, o.DiscountTotal == 0
	}
	if !f.DiscountCodes {
		return false, false
	}
	at := now()
	autos, codeD, rows, err := loadDiscounts(o.DiscountCode, at)
	if err != nil {
		return false, false
	}
	var d *cartmath.Discount
	for i := range autos {
		if autos[i].ID == *o.DiscountID {
			d = &autos[i]
		}
	}
	if codeD != nil && codeD.ID == *o.DiscountID {
		d = codeD
	}
	if d == nil {
		return false, false
	}
	var cs []collection
	if rows[d.ID].Scope == cartmath.ScopeCollections {
		if cs, err = readCollections(false); err != nil {
			return false, false
		}
	}
	ap, ok := cartmath.Evaluate(*d, basketDLines(held, cs, at), at)
	if !ok || ap.Off != o.DiscountTotal || len(o.Lines) != len(ap.Alloc) {
		return false, false
	}
	for i, l := range o.Lines {
		if l.Discount != ap.Alloc[i] {
			return false, false
		}
	}
	return ap.FreeShipping, true
}

// withDiscount prices the basket after ap: rates, free_over and the order
// total read the items net of it (plan D14).
func (b *basket) withDiscount(ap cartmath.Applied) {
	b.Applied, b.Discount = ap, ap.Off
}

// cartDiscount sets the discount the cart's stored code and the automatic
// offers give on b.
func cartDiscount(f flow, b *basket, cartID string, who func() visitor) error {
	code, err := loadCartCode(cartID)
	if err != nil {
		return err
	}
	ap, _, err := discountFor(f, *b, code, now(), who)
	if err != nil {
		return err
	}
	b.withDiscount(ap)
	return nil
}

// emailHash is what discount_uses stores for once-per-email: the hex sha-256
// of the lower-cased, trimmed address.
func emailHash(email string) string { return emailScope(email) }
