package cartmath

import (
	"math/bits"
	"slices"
	"sort"
	"time"
)

// Discount types and scopes, as stored in the discounts table.
const (
	DiscPercent      = "percent"
	DiscFixed        = "fixed"
	DiscFreeShipping = "free_shipping"

	ScopeOrder       = "order"
	ScopeProducts    = "products"
	ScopeCollections = "collections"
)

// Discount is one code or automatic offer as the engine needs it.
type Discount struct {
	ID       int64
	Code     string // "" is an automatic offer
	Title    string
	Type     string
	Scope    string
	Value    int64 // basis points for percent, minor units for fixed
	ScopeIDs []string
	MinSpend int64
	MinQty   int
	StartsAt time.Time // zero is open
	EndsAt   time.Time // zero is open
	// OncePerEmail limits the discount to one use per buyer email (codes only).
	OncePerEmail bool
	// AccessLevel and AccessTiers limit the discount to members: "" is anyone, "members" a members or
	// paid visitor, "paid" a paid visitor; a non-empty AccessTiers also needs one of those tiers.
	AccessLevel string
	AccessTiers []string
}

// Scoped reports a discount limited to members.
func (d Discount) Scoped() bool { return d.AccessLevel != "" || len(d.AccessTiers) > 0 }

// Admits reports that a visitor with level and tiers may use d.
func Admits(d Discount, level string, tiers []string) bool {
	switch d.AccessLevel {
	case "":
	case "members":
		if level != "members" && level != "paid" {
			return false
		}
	case "paid":
		if level != "paid" {
			return false
		}
	default:
		return false
	}
	if len(d.AccessTiers) == 0 {
		return true
	}
	for _, t := range d.AccessTiers {
		if slices.Contains(tiers, t) {
			return true
		}
	}
	return false
}

// DLine is one basket line: Amount is unit price times quantity in minor
// units; Keys are the product id and "c:<collection id>" for every collection
// that holds the product.
type DLine struct {
	Amount int64
	Qty    int
	Keys   []string
}

// Applied is the outcome of a discount on a basket. Alloc has one entry per
// input line and sums to Off.
type Applied struct {
	Discount     Discount
	Off          int64
	FreeShipping bool
	Alloc        []int64
}

// None reports that no discount applies.
func (a Applied) None() bool { return a.Discount.ID == 0 }

func inScope(d Discount, l DLine) bool {
	var prefix string
	switch d.Scope {
	case ScopeProducts:
	case ScopeCollections:
		prefix = "c:"
	default:
		return true
	}
	for _, id := range d.ScopeIDs {
		for _, k := range l.Keys {
			if k == prefix+id {
				return true
			}
		}
	}
	return false
}

// Live reports whether now is inside the dates: StartsAt <= now < EndsAt,
// a zero bound is open.
func Live(d Discount, now time.Time) bool {
	if !d.StartsAt.IsZero() && now.Before(d.StartsAt) {
		return false
	}
	return d.EndsAt.IsZero() || now.Before(d.EndsAt)
}

// Evaluate prices d on the lines. The minimums are measured on the in-scope
// lines before the discount. It reports false when d is not live, nothing is
// in scope, a minimum is not reached, or a percent or fixed discount comes to
// nothing. Percent is half up on the in-scope total; fixed never exceeds it.
func Evaluate(d Discount, lines []DLine, now time.Time) (Applied, bool) {
	if !Live(d, now) {
		return Applied{}, false
	}
	weights := make([]int64, len(lines))
	var amount int64
	var qty int
	for i, l := range lines {
		if l.Amount > 0 && l.Qty > 0 && inScope(d, l) {
			weights[i] = l.Amount
			amount += l.Amount
			qty += l.Qty
		}
	}
	if qty == 0 || amount < d.MinSpend || qty < d.MinQty {
		return Applied{}, false
	}
	a := Applied{Discount: d, Alloc: make([]int64, len(lines))}
	switch d.Type {
	case DiscFreeShipping:
		a.FreeShipping = true
		return a, true
	case DiscPercent:
		bp := min(max(d.Value, 0), MaxBP)
		a.Off = (amount*bp + MaxBP/2) / MaxBP
	case DiscFixed:
		a.Off = min(max(d.Value, 0), amount)
	default:
		return Applied{}, false
	}
	if a.Off <= 0 {
		return Applied{}, false
	}
	a.Alloc = Allocate(a.Off, weights)
	return a, true
}

// better reports that a is strictly better than b: Off first, then free shipping.
func better(a, b Applied) bool {
	if a.Off != b.Off {
		return a.Off > b.Off
	}
	return a.FreeShipping && !b.FreeShipping
}

// Choose applies the best live automatic offer (ties go to the lower ID); the
// code replaces it only when strictly better. codeOK reports that the code
// itself is valid for the basket, even when the offer wins.
func Choose(autos []Discount, code *Discount, lines []DLine, now time.Time) (best Applied, codeOK bool) {
	for _, d := range autos {
		a, ok := Evaluate(d, lines, now)
		if !ok {
			continue
		}
		if best.None() || better(a, best) || (!better(best, a) && a.Discount.ID < best.Discount.ID) {
			best = a
		}
	}
	if code != nil {
		if a, ok := Evaluate(*code, lines, now); ok {
			codeOK = true
			if best.None() || better(a, best) {
				best = a
			}
		}
	}
	return best, codeOK
}

// Allocate splits total over weights by largest remainder: every weight gets
// the floor of its share, then the units left go one each to the largest
// remainders, ties to the lower index. A weight of zero (or less) gets 0. The
// shares sum to total whenever any weight is positive.
func Allocate(total int64, weights []int64) []int64 {
	out := make([]int64, len(weights))
	var sum uint64
	for _, w := range weights {
		if w > 0 {
			sum += uint64(w)
		}
	}
	if total <= 0 || sum == 0 {
		return out
	}
	rem := make([]uint64, len(weights))
	var given int64
	for i, w := range weights {
		if w <= 0 {
			continue
		}
		// w <= sum, so the high word is below sum and Div64 cannot overflow.
		hi, lo := bits.Mul64(uint64(total), uint64(w))
		q, r := bits.Div64(hi, lo, sum)
		out[i], rem[i] = int64(q), r
		given += int64(q)
	}
	idx := make([]int, 0, len(weights))
	for i, w := range weights {
		if w > 0 {
			idx = append(idx, i)
		}
	}
	sort.SliceStable(idx, func(a, b int) bool { return rem[idx[a]] > rem[idx[b]] })
	for _, i := range idx {
		if given >= total {
			break
		}
		out[i]++
		given++
	}
	return out
}

// PartNet is the net amount of k of qty units of a line with gross amount
// gross and discount share discount: floor(net*k/qty), so the remainder lands
// on the last units and all qty units add up to the net amount.
func PartNet(gross, discount int64, qty, k int) int64 {
	net := max(gross-discount, 0)
	switch {
	case qty <= 0 || k <= 0:
		return 0
	case k >= qty:
		return net
	}
	return net * int64(k) / int64(qty)
}
