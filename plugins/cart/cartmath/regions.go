package cartmath

import (
	"encoding/json"
	"sort"
	"strings"
)

// MaxRegions is the most region rules a zone holds (CONTRACT.md § 17).
const MaxRegions = 50

// Region kinds and modes.
const (
	KindSubdivision = "subdivision"
	KindPostcode    = "postcode"
	ModeInclude     = "include"
	ModeExclude     = "exclude"
)

// Region is one rule of a zone's regions list.
type Region struct{ Kind, Code, Mode string }

// Option is one entry of the region select on /checkout.
type Option struct{ Value, Label string }

// ParseRegions reads a zone's regions JSON. Items that are not a known kind
// and mode with a non-blank code are dropped, and at most MaxRegions are kept.
func ParseRegions(raw []byte) []Region {
	var in []struct {
		Kind string `json:"kind"`
		Code string `json:"code"`
		Mode string `json:"mode"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return nil
	}
	var out []Region
	for _, r := range in {
		code := strings.TrimSpace(r.Code)
		okKind := r.Kind == KindSubdivision || r.Kind == KindPostcode
		okMode := r.Mode == ModeInclude || r.Mode == ModeExclude
		if !okKind || !okMode || code == "" || len(code) > 20 {
			continue
		}
		out = append(out, Region{Kind: r.Kind, Code: code, Mode: r.Mode})
		if len(out) == MaxRegions {
			break
		}
	}
	return out
}

// subdivisionCode normalises a subdivision to its part after the country
// prefix: "US-CA", "us-ca" and "CA" are all "CA".
func subdivisionCode(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if i := strings.IndexByte(s, '-'); i >= 0 {
		s = s[i+1:]
	}
	return s
}

// postcodeKey upper-cases a postcode and drops its spaces.
func postcodeKey(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}

// RegionOptions is the select a zone with regions shows (D14). Include rules
// are offered, minus excluded subdivisions; a zone of exclude rules only
// offers the country's known subdivisions minus the excluded ones, and no
// select at all when the country has no table. No options means no region is
// asked for.
func RegionOptions(country string, rs []Region) []Option {
	var opts []Option
	excluded := map[string]bool{}
	hasInclude := false
	for _, r := range rs {
		switch {
		case r.Mode == ModeExclude && r.Kind == KindSubdivision:
			excluded[subdivisionCode(r.Code)] = true
		case r.Mode == ModeInclude:
			hasInclude = true
		}
	}
	if hasInclude {
		seen := map[string]bool{}
		for _, r := range rs {
			if r.Mode != ModeInclude {
				continue
			}
			switch r.Kind {
			case KindSubdivision:
				c := subdivisionCode(r.Code)
				if excluded[c] || seen["s"+c] {
					continue
				}
				seen["s"+c] = true
				opts = append(opts, Option{Value: c, Label: subdivisionLabel(country, c)})
			case KindPostcode:
				p := postcodeKey(r.Code)
				if seen["p"+p] {
					continue
				}
				seen["p"+p] = true
				opts = append(opts, Option{Value: p, Label: "Postcodes starting " + p})
			}
		}
		return opts
	}
	names := subdivisionNames[strings.ToUpper(country)]
	codes := make([]string, 0, len(names))
	for c := range names {
		if !excluded[c] {
			codes = append(codes, c)
		}
	}
	sort.Slice(codes, func(i, j int) bool { return names[codes[i]] < names[codes[j]] })
	for _, c := range codes {
		opts = append(opts, Option{Value: c, Label: names[c]})
	}
	return opts
}

func subdivisionLabel(country, code string) string {
	if n, ok := subdivisionNames[strings.ToUpper(country)][code]; ok {
		return n
	}
	return code
}

// AddressCheck reports whether a Stripe shipping address misses the zone's
// regions (D15), so the owner should look at the order. A zone without
// regions never flags. A blank state with a subdivision rule, or a blank
// postcode with a postcode rule, flags: the field the zone needs is missing.
// Each kind must pass on its own: not excluded, and in an include rule when
// the zone has any of that kind.
func AddressCheck(rs []Region, state, postcode string) bool {
	st, pc := subdivisionCode(state), postcodeKey(postcode)
	return kindMisses(rs, KindSubdivision, st, func(code string) bool { return subdivisionCode(code) == st }) ||
		kindMisses(rs, KindPostcode, pc, func(code string) bool { return strings.HasPrefix(pc, postcodeKey(code)) })
}

func kindMisses(rs []Region, kind, value string, match func(code string) bool) bool {
	var any, include, included bool
	for _, r := range rs {
		if r.Kind != kind {
			continue
		}
		any = true
		if value == "" {
			continue
		}
		hit := match(r.Code)
		if r.Mode == ModeExclude && hit {
			return true
		}
		if r.Mode == ModeInclude {
			include = true
			included = included || hit
		}
	}
	if !any {
		return false
	}
	if value == "" {
		return true
	}
	return include && !included
}
