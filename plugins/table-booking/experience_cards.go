package main

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// maxExpCards is how many experiences the listing section ranges over.
const maxExpCards = 24

// expCardView is a published experience as the listing section shows it. Price,
// Guests and Duration are ready-to-print text, empty when the entry gives no
// valid value.
type expCardView struct {
	Code, Name, URL, Summary, Price, Guests, Duration, Photo string
}

// bookHref is the link that opens the booking flow for this experience.
func (x expCardView) bookHref() string { return "/reserve?exp=" + url.QueryEscape(x.Code) }

// listExpCards reads the published experiences, in the owner's order then by
// name. It reads entries only, never the database, so the render stays
// cacheable.
func listExpCards() ([]expCardView, error) {
	es, err := listEntries(experienceSchema)
	if err != nil {
		return nil, err
	}
	return buildExpCards(es, readBoardSettings().Currency), nil
}

// buildExpCards turns entries into cards. It is pure: no host calls. An entry
// that is not published, has no valid code, or that /reserve would refuse
// (no valid price_per_person, a bad price option) is skipped, so every card's
// Book link works.
func buildExpCards(es []entry, cur string) []expCardView {
	type ordered struct {
		v     expCardView
		order int
	}
	var list []ordered
	for _, e := range es {
		if v, ok := expCardFrom(e, cur); ok {
			list = append(list, ordered{v, e.SortOrder})
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].order != list[j].order {
			return list[i].order < list[j].order
		}
		return list[i].v.Name < list[j].v.Name
	})
	out := make([]expCardView, len(list))
	for i, o := range list {
		out[i] = o.v
	}
	return out
}

func expCardFrom(e entry, cur string) (expCardView, bool) {
	a := e.Attributes
	code := attrString(a["code"])
	if e.Status != "" && e.Status != "published" || !experienceCodeRe.MatchString(code) {
		return expCardView{}, false
	}
	if !expBookable(a, cur) {
		return expCardView{}, false
	}
	v := expCardView{
		Code: code, Name: clip(strings.TrimSpace(e.Name)), URL: e.URL,
		Summary: clip(attrString(a["summary"])),
		Price:   expLowestPrice(a, cur),
		Guests:  expGuestsText(a["guests_min"], a["guests_max"]),
	}
	if v.URL == "" {
		v.URL = e.Path
	}
	if v.Name == "" {
		v.Name = e.Slug
	}
	if v.Name == "" {
		v.Name = code
	}
	if n, ok := attrNum(a["duration_minutes"], 15, 720); ok {
		v.Duration = fmt.Sprintf("%d min", n)
		if n%60 == 0 {
			v.Duration = fmt.Sprintf("%d h", n/60)
		}
	}
	if g, _ := a["gallery"].([]any); len(g) > 0 {
		v.Photo = safePhoto(g[0])
	}
	return v, true
}

// expBookable applies the price rules loadExperience does: a valid
// price_per_person and a valid label and price on every option.
func expBookable(a map[string]any, cur string) bool {
	if _, ok := toMinor(attrString(a["price_per_person"]), cur); !ok {
		return false
	}
	opts, _ := a["price_options"].([]any)
	for _, o := range opts {
		m, _ := o.(map[string]any)
		label := strings.TrimSpace(attrString(m["label"]))
		if _, ok := toMinor(attrString(m["price"]), cur); label == "" || len(label) > 60 || !ok {
			return false
		}
	}
	return true
}

// expLowestPrice is the lowest valid price among price_per_person and every
// price option, printed for a guest; "" when none is valid.
func expLowestPrice(a map[string]any, cur string) string {
	var best int64
	found := false
	take := func(v any) {
		if c, ok := toMinor(attrString(v), cur); ok && (!found || c < best) {
			best, found = c, true
		}
	}
	take(a["price_per_person"])
	opts, _ := a["price_options"].([]any)
	for _, o := range opts {
		m, _ := o.(map[string]any)
		take(m["price"])
	}
	if !found {
		return ""
	}
	return amountText(best, cur)
}

// expGuestsText prints the party size an experience takes.
func expGuestsText(minV, maxV any) string {
	lo, okLo := attrNum(minV, 1, 50)
	hi, okHi := attrNum(maxV, 1, 50)
	switch {
	case okLo && okHi && lo > hi:
		return ""
	case okLo && okHi && lo == hi:
		return fmt.Sprintf("%d guests", lo)
	case okLo && okHi:
		return fmt.Sprintf("%d to %d guests", lo, hi)
	case okHi:
		return fmt.Sprintf("Up to %d guests", hi)
	case okLo:
		return fmt.Sprintf("From %d guests", lo)
	}
	return ""
}
