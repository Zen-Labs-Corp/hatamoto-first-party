package main

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// Coverage: a visit at the customer's address is booked only inside a
// published area, an entry of the content type named by the area_type
// setting that lists postcode prefixes. The matching rule is the one the
// quotes plugin uses, copied here (plugins share no code).
const (
	areasTTL         = 60 * time.Second
	maxPostcodeBytes = 10
	areaPageSize     = 100
	maxAreaPages     = 5
	maxListItems     = 50
)

// area is one published service area as the coverage check reads it.
type area struct {
	Title    string
	Prefixes []string
}

// coverage is the answer the booking flow asks for.
type coverage struct {
	Active bool   // false: no type, no published area or the read failed; nothing is checked (fail open)
	OK     bool   // the postcode is inside an area (always true when !Active)
	Area   string // title of the area, for "We cover KF1 (Kelford town)."
	Prefix string // the prefix that matched
	Clean  string // the cleaned postcode, at most 10 bytes
}

var (
	areasSnap []area
	areasType string
	areasAt   time.Time
	areasOK   bool
)

// invalidateAreas drops the snapshot (this instance only).
func invalidateAreas() { areasOK = false }

// currentAreas returns the published areas of the setting's type from a
// snapshot rebuilt after areasTTL. A host error gives ok false and is not
// cached, so the next call retries.
func currentAreas(set settings) (areas []area, ok bool) {
	if areasOK && areasType == set.AreaType && catalogNow().Sub(areasAt) < areasTTL {
		return areasSnap, true
	}
	if set.AreaType == "" {
		return nil, false
	}
	loaded, err := loadAreas(set.AreaType)
	if err != nil {
		return nil, false
	}
	areasSnap, areasType, areasAt, areasOK = loaded, set.AreaType, catalogNow(), true
	return areasSnap, true
}

// checkCoverage tells whether the postcode typed by a customer is inside a
// published area. It reads the areas at most once (snapshot) and never logs.
func checkCoverage(set settings, raw string) coverage {
	c := coverage{OK: true, Clean: cleanPostcode(raw)}
	areas, ok := currentAreas(set)
	if !ok || !anyPrefix(areas) {
		return c
	}
	c.Active = true
	a, prefix, found := matchArea(areas, c.Clean)
	c.OK, c.Area, c.Prefix = found, a.Title, prefix
	return c
}

// anyPrefix reports whether at least one area lists a prefix; areas without
// prefixes would otherwise refuse every postcode.
func anyPrefix(areas []area) bool {
	for _, a := range areas {
		if len(a.Prefixes) > 0 {
			return true
		}
	}
	return false
}

// cleanPostcode uppercases raw, turns every run of characters outside
// [A-Z0-9] into one space, trims it and cuts it to maxPostcodeBytes. It
// returns "" when nothing is left.
func cleanPostcode(raw string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToUpper(raw) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		} else {
			space = true
		}
	}
	s := b.String()
	if len(s) > maxPostcodeBytes {
		s = s[:maxPostcodeBytes]
	}
	return strings.TrimSpace(s)
}

// normalizePostcode is cleanPostcode without spaces: the match key.
func normalizePostcode(raw string) string {
	return strings.ReplaceAll(cleanPostcode(raw), " ", "")
}

// outward returns the first space-separated token of a cleaned postcode, or
// the whole value when it has no space.
func outward(clean string) string {
	first, _, _ := strings.Cut(clean, " ")
	return first
}

// matchArea returns the area holding the longest prefix of the cleaned
// postcode pc and that prefix. With a space in pc only the outward part (the
// text before the space) is matched; without one the whole value is. A prefix
// that ends in a digit does not match when a digit follows it, so KF1 never
// matches KF10. Ties go to the title that sorts first. ok is false for an
// empty pc or when nothing matches.
func matchArea(areas []area, pc string) (a area, prefix string, ok bool) {
	key := outward(pc)
	if key == "" {
		return area{}, "", false
	}
	for _, c := range areas {
		for _, p := range c.Prefixes {
			if !prefixMatches(key, p) {
				continue
			}
			if !ok || len(p) > len(prefix) || (len(p) == len(prefix) && titleBefore(c.Title, a.Title)) {
				a, prefix, ok = c, p, true
			}
		}
	}
	return a, prefix, ok
}

// prefixMatches reports whether p is a prefix of key that does not split a
// run of digits.
func prefixMatches(key, p string) bool {
	if p == "" || !strings.HasPrefix(key, p) {
		return false
	}
	if len(key) == len(p) {
		return true
	}
	last, next := p[len(p)-1], key[len(p)]
	return !(last >= '0' && last <= '9' && next >= '0' && next <= '9')
}

// titleBefore orders titles case-insensitively, then by raw value.
func titleBefore(x, y string) bool {
	lx, ly := strings.ToLower(x), strings.ToLower(y)
	if lx != ly {
		return lx < ly
	}
	return x < y
}

// stringList decodes a JSON array of strings leniently: entries are trimmed,
// empty and non-string ones skipped, duplicates dropped and the list capped.
// Anything that is not an array yields nil.
func stringList(raw json.RawMessage) []string {
	var items []any
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, it := range items {
		s, ok := it.(string)
		s = strings.TrimSpace(s)
		if !ok || s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
		if len(out) == maxListItems {
			break
		}
	}
	return out
}

// loadAreas reads the published areas of a content type, up to maxAreaPages
// pages.
func loadAreas(schema string) ([]area, error) {
	var areas []area
	cursor := ""
	for page := 0; page < maxAreaPages; page++ {
		args := map[string]any{"schema_slug": schema, "status": "published", "limit": areaPageSize}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items []struct {
				Name       string `json:"name"`
				Status     string `json:"status"`
				Attributes struct {
					PostcodePrefixes json.RawMessage `json:"postcode_prefixes"`
				} `json:"attributes"`
			} `json:"items"`
			NextCursor string `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			return nil, err
		}
		for _, it := range res.Items {
			if it.Status != "published" {
				continue
			}
			a := area{Title: it.Name}
			seen := map[string]bool{}
			for _, p := range stringList(it.Attributes.PostcodePrefixes) {
				if n := normalizePostcode(p); n != "" && !seen[n] {
					seen[n] = true
					a.Prefixes = append(a.Prefixes, n)
				}
			}
			sort.Strings(a.Prefixes)
			areas = append(areas, a)
		}
		cursor = res.NextCursor
		if cursor == "" {
			break
		}
	}
	return areas, nil
}
