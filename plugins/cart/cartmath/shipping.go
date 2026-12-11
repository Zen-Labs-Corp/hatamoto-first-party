package cartmath

import (
	"math"
	"strings"
)

// Rate kinds (CONTRACT.md § 24 zones.rates kind).
const (
	KindFlat   = "flat"
	KindWeight = "weight"
	KindValue  = "value"
)

// Limits of a rate (CONTRACT.md § 24).
const (
	MaxRateBands = 8
	MaxPostcodes = 200
)

// Band is one price step of a weight or value rate. From is inclusive and To
// exclusive; To 0 on the last band means no upper limit.
type Band struct {
	From  int64 `json:"from"`
	To    int64 `json:"to"`
	Price int64 `json:"price"`
}

// Rate is one delivery rate of a zone (CONTRACT.md § 24 zones.rates).
type Rate struct {
	Key, Name        string
	Amount, FreeOver int64
	DaysMin, DaysMax int
	Kind             string // "" reads as flat
	Bands            []Band
	Postcodes        []string // normalised prefixes; empty = every postcode
	MinOrder         int64
}

// Basis is what a rate is priced on: the items value in minor units and the
// total weight in grams.
type Basis struct {
	Items   int64
	WeightG int64
}

// RateAmount is what the rate costs for a basis: nothing once the items reach
// a positive free_over threshold, else the flat amount or the band of the
// weight or items value. No band that fits falls back to Amount.
func RateAmount(r Rate, b Basis) int64 {
	if r.FreeOver > 0 && b.Items >= r.FreeOver {
		return 0
	}
	var v int64
	switch r.Kind {
	case KindWeight:
		v = b.WeightG
	case KindValue:
		v = b.Items
	default:
		return r.Amount
	}
	for _, band := range r.Bands {
		if v >= band.From && (band.To == 0 || v < band.To) {
			return band.Price
		}
	}
	return r.Amount
}

// ValidBands is "" for a usable band list, else a plain sentence: 1 to 8
// bands, the first from 0, each next from equal to the previous to, only the
// last without an upper limit, prices from 0 to maxMoney.
func ValidBands(bs []Band, maxMoney int64) string {
	if len(bs) == 0 || len(bs) > MaxRateBands {
		return "Use 1 to 8 bands."
	}
	if bs[0].From != 0 {
		return "The first band starts at 0."
	}
	for i, b := range bs {
		last := i == len(bs)-1
		switch {
		case b.Price < 0 || b.Price > maxMoney:
			return "A band price is out of range."
		case i > 0 && b.From != bs[i-1].To:
			return "Bands must follow each other without gaps or overlaps."
		case last && b.To != 0:
			return "The last band has no upper limit: leave its To empty."
		case !last && b.To <= b.From:
			return "Only the last band can have no upper limit."
		}
	}
	return ""
}

// NormPostcodes normalises postcode prefixes (upper case, no spaces, letters,
// digits and dashes, 1 to 10 long), drops duplicates and refuses more than
// MaxPostcodes. The string is "" or a plain sentence.
func NormPostcodes(in []string) ([]string, string) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range in {
		p := postcodeKey(raw)
		if p == "" || len(p) > 10 {
			return nil, "A postcode prefix is 1 to 10 letters, digits or dashes."
		}
		for _, c := range p {
			if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return nil, "A postcode prefix is 1 to 10 letters, digits or dashes."
			}
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if len(out) > MaxPostcodes {
		return nil, "Use at most 200 postcode prefixes."
	}
	return out, ""
}

// PostcodeMatch reports whether a postcode matches one of the prefixes,
// ignoring case and spaces. No prefixes match every postcode. Without a space
// in the postcode it is a plain prefix match. With one, the text before the
// first space is the outward code and a prefix must respect it: LS1 matches
// "LS1 4AB" but not "LS10 1AA", while LS matches both. A shorter prefix
// is refused only when it would cut a digit run inside a mixed outward code:
// it ends in a digit and the next character is a digit too (LS1 vs "LS10
// 1AA"). So SW1 matches "SW1A 1AA"; an all-digit outward code keeps plain
// prefix matching, so 10 matches "1012 AB".
func PostcodeMatch(prefixes []string, postcode string) bool {
	if len(prefixes) == 0 {
		return true
	}
	k := postcodeKey(postcode)
	outward := ""
	if f := strings.Fields(postcode); len(f) > 1 {
		outward = postcodeKey(f[0])
	}
	numeric := outward != "" && strings.Trim(outward, "0123456789") == ""
	for _, p := range prefixes {
		switch {
		case outward == "":
			if strings.HasPrefix(k, p) {
				return true
			}
		case p == outward:
			return true
		case len(p) > len(outward):
			if strings.HasPrefix(k, p) {
				return true
			}
		default:
			if strings.HasPrefix(outward, p) && (numeric || !(isDigit(p[len(p)-1]) && isDigit(outward[len(p)]))) {
				return true
			}
		}
	}
	return false
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// Offered reports whether a rate can be chosen: the items reach its minimum
// order and, for a local rate whose postcode is known, the postcode matches.
func Offered(r Rate, b Basis, postcode string, known bool) bool {
	if b.Items < r.MinOrder {
		return false
	}
	return len(r.Postcodes) == 0 || !known || PostcodeMatch(r.Postcodes, postcode)
}

// TaxIncluded is the VAT inside a gross total at a percent rate, rounded half
// up: total*rate/(100+rate). The percent is turned into basis points first so
// the sum itself is integer math.
func TaxIncluded(total int64, ratePercent float64) int64 {
	if total <= 0 || ratePercent <= 0 || math.IsNaN(ratePercent) || math.IsInf(ratePercent, 0) || ratePercent > 1000 {
		return 0
	}
	bp := int64(math.Round(ratePercent * 100))
	den := 10000 + bp
	num := total * bp
	return (2*num + den) / (2 * den)
}
