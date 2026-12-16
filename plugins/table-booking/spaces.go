package main

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// spaceSchema is the content type of a private space (contract/space.json).
const spaceSchema = "space"

// maxSpaceCards is how many spaces the listing section ranges over.
const maxSpaceCards = 24

// spaceView is a published space as the pages, the enquiry form and the admin
// read it.
type spaceView struct {
	Slug, Name, URL, Summary, MinSpend, Photo, AreaCode string
	Seated, Standing                                    int
	Exclusive                                           bool
}

// enquireHref is the link that opens the enquiry form for this space.
func (s spaceView) enquireHref() string { return "/enquire?space=" + url.QueryEscape(s.Slug) }

// listSpaces reads the published spaces, in the owner's order then by name.
func listSpaces() ([]spaceView, error) {
	es, err := listEntries(spaceSchema)
	if err != nil {
		return nil, err
	}
	return buildSpaces(es, readBoardSettings().Currency), nil
}

// buildSpaces turns entries into spaces. It is pure: no host calls. An entry
// without a valid slug or area code is skipped.
func buildSpaces(es []entry, cur string) []spaceView {
	type ordered struct {
		v     spaceView
		order int
	}
	var list []ordered
	for _, e := range es {
		if v, ok := spaceFrom(e, cur); ok {
			list = append(list, ordered{v, e.SortOrder})
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].order != list[j].order {
			return list[i].order < list[j].order
		}
		return list[i].v.Name < list[j].v.Name
	})
	out := make([]spaceView, len(list))
	for i, o := range list {
		out[i] = o.v
	}
	return out
}

// spaceBySlug finds a published space. An unknown slug is not an error and is
// never echoed.
func spaceBySlug(slug string) (spaceView, bool, error) {
	list, err := listSpaces()
	if err != nil {
		return spaceView{}, false, err
	}
	for _, s := range list {
		if s.Slug == slug {
			return s, true, nil
		}
	}
	return spaceView{}, false, nil
}

var spaceSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,199}$`)

// spaceFrom reads one entry. It reports false when the entry has no usable slug
// or area code (the enquiry could not be held without one).
func spaceFrom(e entry, cur string) (spaceView, bool) {
	a := e.Attributes
	code := attrString(a["area_code"])
	if e.Status != "" && e.Status != "published" || !spaceSlugRe.MatchString(e.Slug) || !areaCodeRe.MatchString(code) {
		return spaceView{}, false
	}
	v := spaceView{
		Slug: e.Slug, Name: clip(strings.TrimSpace(e.Name)), URL: e.URL, AreaCode: code,
		Summary: clip(attrString(a["summary"])), Seated: spaceCount(a["seated"]), Standing: spaceCount(a["standing"]),
	}
	if v.URL == "" {
		v.URL = e.Path
	}
	if p := attrString(a["minimum_spend"]); priceRe.MatchString(p) {
		v.MinSpend = moneyText(p, cur)
	}
	if g, _ := a["gallery"].([]any); len(g) > 0 {
		v.Photo = safePhoto(g[0])
	}
	v.Exclusive, _ = a["exclusive"].(bool)
	if v.Name == "" {
		v.Name = e.Slug
	}
	return v, true
}

// spaceCount reads a seat count: a whole number, 0 or more, else 0.
func spaceCount(v any) int {
	f, ok := v.(float64)
	if !ok || f < 0 || f != float64(int(f)) || f > 100000 {
		return 0
	}
	return int(f)
}
