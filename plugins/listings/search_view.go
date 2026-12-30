package main

import (
	"encoding/json"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const maxHints = 3

// searchView builds the content key "lst" the section template renders (the
// contract of plan "View model"). path is the page's clean site path; hints
// maps "hN" to the count when active filter N is dropped; areas are the
// options of the area filter.
func searchView(path string, spec searchSpec, q searchQuery, res searchResult, hints map[string]int, areas []option, archive bool, s settings, hasMap bool) map[string]any {
	t := spec.Text
	if q.View == "map" && !hasMap {
		q.View = "grid" // no map on this page: the view is the grid
	}
	view := map[string]any{
		"action": path, "q": q.Q, "q_label": t["q_label"], "q_hint": t["q_hint"], "search_label": t["search"],
		"sort_label": t["sort"], "results_class": "lst-results lst-grid", "none_text": "",
	}
	view["view_keep"] = ""
	switch q.View {
	case "list":
		view["view_keep"] = "list"
		view["results_class"] = "lst-results lst-list"
	case "map":
		view["view_keep"] = "map"
		view["map_note"] = t["map_note"]
	}
	view["map_slot"] = hasMap
	view["filters"] = filterViews(spec, q, areas)
	sorts := make([]map[string]any, 0, len(spec.Sorts))
	for _, id := range spec.Sorts {
		sorts = append(sorts, map[string]any{"v": id, "l": t[id], "sel": id == q.Sort})
	}
	view["sorts"] = sorts

	if res.Total == 1 {
		view["count_text"] = t["count_one"]
	} else {
		view["count_text"] = strings.ReplaceAll(t["count"], "{n}", groupDigits(res.Total))
	}
	grid, list := q, q
	grid.View, grid.Page = "grid", 1
	list.View, list.Page = "list", 1
	views := []map[string]any{
		{"l": t["grid"], "href": hrefFor(path, spec, grid, ""), "cur": q.View == "grid", "v": "grid"},
		{"l": t["list"], "href": hrefFor(path, spec, list, ""), "cur": q.View == "list", "v": "list"},
	}
	if hasMap {
		m := q
		m.View, m.Page = "map", 1
		views = append(views, map[string]any{"l": t["map"], "href": hrefFor(path, spec, m, ""), "cur": q.View == "map", "v": "map"})
	}
	view["views"] = views
	cards := make([]map[string]any, 0, len(res.Rows))
	for _, r := range res.Rows {
		c := cardView(r, spec, archive)
		if q.Near != nil {
			nearView(c, r, spec, *q.Near, s)
		}
		cards = append(cards, c)
	}
	view["cards"] = cards
	if p := pagerView(path, spec, q, res.Total, t); p != nil {
		view["pager"] = p
	}
	if spec.RankingPath != "" && t["ranking"] != "" {
		view["ranking_href"], view["ranking_text"] = spec.RankingPath, t["ranking"]
	}
	if spec.NearMe && hasMap && t["near"] != "" {
		view["near_button"], view["near_label"], view["near_value"] = true, t["near"], ""
		if q.Near != nil {
			view["near_value"] = nearText(*q.Near)
		}
	}
	if res.Total == 0 {
		view["none_text"] = t["none"]
		view["hints"] = hintViews(path, spec, q, hints)
	}
	return view
}

// hrefFor is the page path with the accepted values of q as the query,
// leaving out the key drop and the filters that depend on it. The default sort, the grid view and page 1 are
// not written.
func hrefFor(path string, spec searchSpec, q searchQuery, drop string) string {
	v := url.Values{}
	if q.Q != "" && drop != "q" {
		v.Set("q", q.Q)
	}
	for _, f := range spec.Filters {
		if val, ok := q.Vals[f.Key]; ok && f.Key != drop && (drop == "" || f.DependsOn != drop) {
			v.Set(f.Key, val)
		}
	}
	if q.Near != nil {
		v.Set("near", nearText(*q.Near))
		if q.Sort != "" && q.Sort != "distance" { // with a point the nearest is the default
			v.Set("sort", q.Sort)
		}
	} else if q.Sort != "" && q.Sort != spec.Sort {
		v.Set("sort", q.Sort)
	}
	if q.View == "list" || q.View == "map" {
		v.Set("view", q.View)
	}
	if q.Page > 1 {
		v.Set("page", strconv.Itoa(q.Page))
	}
	if len(v) == 0 {
		return path
	}
	return path + "?" + v.Encode()
}

func filterViews(spec searchSpec, q searchQuery, areas []option) []map[string]any {
	out := make([]map[string]any, 0, len(spec.Filters))
	for _, f := range spec.Filters {
		val := q.Vals[f.Key]
		anyLabel := f.Any
		if anyLabel == "" {
			anyLabel = spec.Text["any"]
		}
		opts := f.Options
		if f.Key == "area" {
			opts = areas
		}
		m := map[string]any{"key": f.Key, "label": f.Label, "any_label": anyLabel, "value": val,
			"kind_select": f.Kind != "bool" && f.Kind != "claimed" && (f.Key == "area" || f.Kind == "ref_any" || len(f.Options) > 0 || (f.Auto && f.Kind == "select")),
			"kind_bool":   f.Kind == "bool" || f.Kind == "claimed", "checked": (f.Kind == "bool" || f.Kind == "claimed") && val == "1"}
		m["kind_number"] = f.Kind != "bool" && f.Kind != "claimed" && !m["kind_select"].(bool)
		if f.Step != "" {
			m["step"] = f.Step
		}
		parentVal := ""
		if f.DependsOn != "" {
			parentVal = q.Vals[f.DependsOn]
			if f.Pending != "" {
				m["pending"] = f.Pending // data-pending for a theme script
			}
		}
		os := make([]map[string]any, 0, len(opts))
		for _, o := range opts {
			if parentVal != "" && o.Parent != parentVal {
				continue
			}
			om := map[string]any{"v": o.Text, "l": o.Label, "sel": o.Text == val}
			if f.DependsOn != "" {
				om["p"] = o.Parent
			}
			os = append(os, om)
		}
		if f.Kind == "ref_any" && strings.Contains(val, ",") && !slices.ContainsFunc(opts, func(o option) bool { return o.Text == val }) {
			// A link may carry several ids; the select shows them as one extra choice.
			var names []string
			for _, id := range strings.Split(val, ",") {
				names = append(names, optionLabel(opts, id))
			}
			os = append(os, map[string]any{"v": val, "l": strings.Join(names, ", "), "sel": true})
		}
		if f.Kind == "multi" {
			os = multiChoices(opts, val)
		}
		m["options"] = os
		out = append(out, m)
	}
	return out
}

// multiChoices are the choices of a multi filter in a plain select, which sends
// one value: the current combination, then each way to add one option and, when
// more than one is chosen, to remove one. Values are comma lists in option
// order; picking a choice and submitting again walks to the next combination.
func multiChoices(opts []option, val string) []map[string]any {
	chosen := map[string]bool{}
	for _, p := range strings.Split(val, ",") {
		if p != "" {
			chosen[p] = true
		}
	}
	// combo is the value and label of the options with the toggle applied.
	combo := func(toggle string) (string, string) {
		var texts, labels []string
		for _, o := range opts {
			if chosen[o.Text] != (o.Text == toggle) { // chosen and not removed, or added
				texts, labels = append(texts, o.Text), append(labels, o.Label)
			}
		}
		return strings.Join(texts, ","), strings.Join(labels, ", ")
	}
	var out []map[string]any
	curVal, cur := combo("")
	if len(chosen) > 0 {
		out = append(out, map[string]any{"v": curVal, "l": cur, "sel": true})
	}
	for _, o := range opts {
		switch {
		case chosen[o.Text] && len(chosen) > 1:
			v, _ := combo(o.Text)
			out = append(out, map[string]any{"v": v, "l": cur + " \u2212 " + o.Label, "sel": false})
		case !chosen[o.Text] && len(chosen) < maxMultiValues: // a longer list would be dropped
			v, l := combo(o.Text)
			if len(chosen) > 0 {
				l = cur + " + " + o.Label
			}
			out = append(out, map[string]any{"v": v, "l": l, "sel": false})
		}
	}
	return out
}

func cardView(r searchRow, spec searchSpec, archive bool) map[string]any {
	t := spec.Text
	place := make([]string, 0, 2)
	for _, v := range []any{r.street(), r.Town} {
		if p := plainText(attrText(v), false); p != "" {
			place = append(place, p)
		}
	}
	if len(place) == 0 && r.Card != nil && r.Card.Place != "" {
		place = append(place, r.Card.Place)
	}
	l, ok := spec.Labels[r.Status]
	if !ok {
		l = statusLabel{Label: humanise(r.Status), Tone: "neutral"}
	}
	c := map[string]any{
		"href": sitePath(r.Path), "photo": r.Photo, "name": plainText(r.Name, false), "place": strings.Join(place, ", "),
		"price": priceWords(r, spec), "reduced": "", "status": l.Label, "tone_class": "lst-tone-" + l.Tone,
		"cta_text": "", "cta_href": "",
	}
	if r.PriceMinor != nil && r.PreviousPriceMinor != nil && *r.PreviousPriceMinor > *r.PriceMinor {
		c["reduced"] = t["reduced"]
	}
	c["company"], c["chips"], c["featured"] = "", []string{}, ""
	if r.Card != nil {
		c["company"] = plainText(r.Card.Company, false)
		if len(r.Card.Chips) > 0 {
			c["chips"] = r.Card.Chips
		}
	}
	if r.Featured {
		c["featured"] = t["featured_tag"]
	}
	if spec.Ratings {
		ratingView(c, r, t)
	}
	switch {
	case archive:
		if spec.SimilarPath != "" && t["similar"] != "" {
			href := spec.SimilarPath
			if r.AreaID != "" {
				href += "?area=" + url.QueryEscape(r.AreaID)
			}
			c["cta_text"], c["cta_href"] = t["similar"], href
		}
	case t["enquire"] != "" && sitePath(r.Path) != "":
		c["cta_text"], c["cta_href"] = t["enquire"], sitePath(r.Path)
	}
	return c
}

// periodWords turn the period of a card (the unit of an amount role) into the
// words after the price.
var periodWords = map[string]string{"year": "a year", "month": "a month", "week": "a week", "day": "a day", "hour": "an hour"}

// priceWords is the price with its qualifier word before and period suffix
// after; "on_request" shows the word alone.
func priceWords(r searchRow, spec searchSpec) string {
	qual, period := attrText(r.Qualifier), attrText(r.Period)
	word := ""
	if qual != "" && qual != "none" {
		if w, ok := spec.Qualifiers[qual]; ok {
			word = w
		} else {
			word = humanise(qual)
		}
	}
	if qual == "on_request" || r.PriceMinor == nil {
		return word
	}
	out := formatPrice(*r.PriceMinor, r.Currency)
	if word != "" {
		out = word + " " + out
	}
	if period != "" && period != "none" {
		if w, ok := spec.Periods[period]; ok {
			out += " " + w
		} else {
			out += " " + strings.ToLower(humanise(period))
		}
	} else if r.Card != nil && period == "" {
		if w, ok := periodWords[r.Card.Period]; ok {
			out += " " + w
		}
	}
	return strings.TrimSpace(out)
}

func pagerView(path string, spec searchSpec, q searchQuery, total int, t map[string]string) map[string]any {
	last := (total + spec.PerPage - 1) / spec.PerPage
	if last <= 1 {
		return nil
	}
	at := func(n int) string {
		p := q
		p.Page = n
		return hrefFor(path, spec, p, "")
	}
	p := map[string]any{"prev_href": "", "next_href": "", "prev_label": t["prev"], "next_label": t["next"], "label": t["pages"]}
	if q.Page > 1 {
		p["prev_href"] = at(min(q.Page-1, last))
	}
	if q.Page < last {
		p["next_href"] = at(q.Page + 1)
	}
	pages := []map[string]any{}
	for n := max(1, q.Page-2); n <= min(last, q.Page+2); n++ {
		pages = append(pages, map[string]any{"n": n, "href": at(n), "cur": n == q.Page, "label": strings.ReplaceAll(t["page"], "{n}", strconv.Itoa(n))})
	}
	p["pages"] = pages
	return p
}

// hintViews are up to maxHints links that each drop one active filter, the
// one that gives the most entries first; a drop that gives none is left out.
func hintViews(path string, spec searchSpec, q searchQuery, hints map[string]int) []map[string]any {
	type active struct {
		key, text string
		n         int
	}
	var list []active
	if q.Q != "" {
		list = append(list, active{key: "q", text: spec.Text["q_label"] + ": " + spec.Text["any"]})
	}
	for _, f := range spec.Filters {
		if _, ok := q.Vals[f.Key]; ok {
			anyLabel := f.Any
			if anyLabel == "" {
				anyLabel = spec.Text["any"]
			}
			list = append(list, active{key: f.Key, text: f.Label + ": " + anyLabel})
		}
	}
	for i := range list {
		list[i].n = hints["h"+strconv.Itoa(i)]
	}
	sort.SliceStable(list, func(a, b int) bool { return list[a].n > list[b].n })
	out := []map[string]any{}
	for _, h := range list {
		if h.n > 0 && len(out) < maxHints {
			p := q
			p.Page = 1
			out = append(out, map[string]any{"text": h.text, "href": hrefFor(path, spec, p, h.key)})
		}
	}
	return out
}

// groupDigits writes n with a comma between thousands.
func groupDigits(n int) string {
	s := strconv.Itoa(n)
	var out []byte
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	return string(out)
}

// alertRoute is the sign-up route, under the plugin's public prefix.
const alertRoute = "/p/listings/alerts"

// feedRoute is the public RSS route, under the plugin's public prefix.
const feedRoute = "/p/listings/feed"

// alertView is the content key "alert" of a search section: the sign-up form
// of the current filters. The hidden field s is the signed snapshot; the
// visitor cannot change it without the form being refused.
func alertView(key []byte, path string, spec searchSpec, q searchQuery, areas []option, s settings) map[string]any {
	raw, err := json.Marshal(snapshot(path, spec, q, areas, s))
	if err != nil {
		return nil
	}
	t := spec.Text
	return map[string]any{
		"action": alertRoute, "s": signFilters(key, raw),
		"summary": t["alert"], "freq_label": t["alert_frequency"], "email_label": t["alert_email"], "daily": t["alert_daily"], "instant": t["alert_instant"],
		"create": t["alert_create"], "note": t["alert_note"], "title": alertTitle(spec, q, areas, s),
		"instant_on": s.AlertFrequency == "instant", "daily_on": s.AlertFrequency != "instant",
	}
}

// feedView is the RSS link of a search: the route with the snapshot signed
// under the feed domain. The snapshot carries no issue time, so the link of one
// search stays the same.
func feedView(key []byte, path string, spec searchSpec, q searchQuery, areas []option, s settings) map[string]any {
	snap := snapshot(path, spec, q, areas, s)
	snap.IAT = 0
	raw, err := json.Marshal(snap)
	if err != nil {
		return nil
	}
	return map[string]any{"href": feedRoute + "?s=" + signFeed(key, raw), "label": spec.Text["feed"]}
}

// ratingView adds the rating of a card: the average with its stars and the
// number of reviews, or the "no reviews" word for an unrated entry.
func ratingView(c map[string]any, r searchRow, t map[string]string) {
	if r.RatingCount <= 0 || r.RatingAvg == nil {
		c["no_reviews"] = t["no_reviews"]
		return
	}
	c["rating"] = ratingText(*r.RatingAvg)
	c["stars"] = starsText(*r.RatingAvg)
	c["rating_count"] = strings.ReplaceAll(t["rating_count"], "{n}", groupDigits(r.RatingCount))
}

// nearView adds the distance of a card, measured to the public point of the
// entry, so the number never reveals a precision the entry does not publish.
// The stored point is not put in the view.
func nearView(c map[string]any, r searchRow, spec searchSpec, near [2]float64, s settings) {
	if r.Lat == nil || r.Lng == nil {
		return
	}
	lat, lng, _ := publicPoint(r.ID, *r.Lat, *r.Lng, r.Precision, s.AreaRadiusM)
	if d := distanceText(greatCircleM(near[0], near[1], lat, lng), spec); d != "" {
		c["distance"] = d
	}
}
