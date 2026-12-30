package main

import (
	"net/url"
	"strings"
	"testing"
)

func i64p(v int64) *int64 { return &v }

func viewSpec(t *testing.T, extra map[string]any) searchSpec {
	t.Helper()
	props := map[string]any{
		"filters": []any{
			map[string]any{"key": "min", "label": "Min"},
			map[string]any{"key": "type", "attr": "kind", "label": "Kind", "any": "Any kind", "options": []any{"semi", "flat"}},
			map[string]any{"key": "f2", "attr": "garden", "kind": "bool", "label": "Garden"},
			map[string]any{"key": "area", "label": "Place"},
		},
		"per_page": 12.0,
		"text":     map[string]any{"enquire": "Enquire"},
	}
	for k, v := range extra {
		props[k] = v
	}
	return parseSpec(props, defaultSettings())
}

func cardsOf(v map[string]any) []map[string]any { return v["cards"].([]map[string]any) }

func TestSearchViewReducedBadge(t *testing.T) {
	spec := viewSpec(t, nil)
	res := searchResult{Total: 4, Rows: []searchRow{
		{ID: "a", Name: "A", PriceMinor: i64p(100), PreviousPriceMinor: i64p(200)},
		{ID: "b", Name: "B", PriceMinor: i64p(200), PreviousPriceMinor: i64p(200)},
		{ID: "c", Name: "C", PriceMinor: i64p(300), PreviousPriceMinor: i64p(200)},
		{ID: "d", Name: "D", PriceMinor: i64p(300)},
	}}
	cards := cardsOf(searchView("/entries-page", spec, readQuery(nil, spec, nil), res, nil, nil, false, defaultSettings(), false))
	for i, want := range []string{"Reduced", "", "", ""} {
		if cards[i]["reduced"] != want {
			t.Errorf("card %d reduced = %q, want %q", i, cards[i]["reduced"], want)
		}
	}
}

func TestSearchViewArchiveCards(t *testing.T) {
	spec := viewSpec(t, map[string]any{"similar_path": "/entries-page", "fixed": map[string]any{"status": "sold"}})
	s := defaultSettings()
	res := searchResult{Total: 2, Rows: []searchRow{
		{ID: "a", Name: "A", Path: "/entries/a", Status: "sold", AreaID: "a1 b"},
		{ID: "b", Name: "B", Path: "/entries/b", Status: "sold"},
	}}
	cards := cardsOf(searchView("/entries-page", spec, readQuery(nil, spec, nil), res, nil, nil, isArchive(spec, s), s, false))
	if cards[0]["cta_text"] != "See similar entries" || cards[0]["cta_href"] != "/entries-page?area=a1+b" {
		t.Errorf("card a cta = %v %v", cards[0]["cta_text"], cards[0]["cta_href"])
	}
	if cards[1]["cta_href"] != "/entries-page" {
		t.Errorf("card b cta = %v", cards[1]["cta_href"])
	}
	for _, c := range cards {
		if c["cta_text"] == "Enquire" || c["cta_href"] == "/entries/a" {
			t.Errorf("archive card carries the enquiry link: %v", c)
		}
	}
	// Without a similar path there is no link at all.
	spec.SimilarPath = ""
	if c := cardsOf(searchView("/p", spec, readQuery(nil, spec, nil), res, nil, nil, true, s, false)); c[0]["cta_href"] != "" {
		t.Error("similar link without similar_path")
	}
}

func TestSearchViewEnquiryLink(t *testing.T) {
	spec := viewSpec(t, nil)
	res := searchResult{Total: 2, Rows: []searchRow{{ID: "a", Name: "A", Path: "/entries/a"}, {ID: "b", Name: "B"}}}
	cards := cardsOf(searchView("/p", spec, readQuery(nil, spec, nil), res, nil, nil, false, defaultSettings(), false))
	if cards[0]["cta_text"] != "Enquire" || cards[0]["cta_href"] != "/entries/a" || cards[0]["href"] != "/entries/a" {
		t.Errorf("card a = %v", cards[0])
	}
	if cards[1]["href"] != "" || cards[1]["cta_href"] != "" {
		t.Errorf("card without a path = %v", cards[1])
	}
	spec.Text["enquire"] = ""
	if c := cardsOf(searchView("/p", spec, readQuery(nil, spec, nil), res, nil, nil, false, defaultSettings(), false)); c[0]["cta_href"] != "" {
		t.Error("enquiry link without the text")
	}
}

func TestSearchViewCardText(t *testing.T) {
	spec := viewSpec(t, map[string]any{
		"labels": map[string]any{"available": map[string]any{"label": "For sale", "tone": "positive"}},
		"text":   map[string]any{"qualifiers": map[string]any{"guide": "Guide price"}, "periods": map[string]any{"monthly": "a month"}},
	})
	res := searchResult{Total: 4, Rows: []searchRow{
		{Name: "4 Orchard Row", Status: "available", PriceMinor: i64p(42500000), Currency: "GBP", Qualifier: "guide", Address: "4 Orchard Row", Town: "Kingsbridge", Precision: "exact"},
		{Name: "B", Status: "under_offer", PriceMinor: i64p(95000), Currency: "GBP", Period: "monthly"},
		{Name: "C", PriceMinor: i64p(95000), Currency: "GBP", Qualifier: "on_request"},
		{Name: "D", PriceMinor: i64p(95000), Currency: "GBP", Qualifier: "none", Period: "none"},
	}}
	c := cardsOf(searchView("/p", spec, readQuery(nil, spec, nil), res, nil, nil, false, defaultSettings(), false))
	for i, want := range []string{"Guide price £425,000", "£950 a month", "On request", "£950"} {
		if c[i]["price"] != want {
			t.Errorf("card %d price = %q, want %q", i, c[i]["price"], want)
		}
	}
	if c[0]["status"] != "For sale" || c[0]["tone_class"] != "lst-tone-positive" || c[0]["place"] != "4 Orchard Row, Kingsbridge" {
		t.Errorf("card 0 = %v", c[0])
	}
	if c[1]["status"] != "Under offer" || c[1]["tone_class"] != "lst-tone-neutral" {
		t.Errorf("card 1 = %v", c[1])
	}
}

func TestSearchViewHints(t *testing.T) {
	spec := viewSpec(t, nil)
	q := readQuery(map[string]string{"min": "300000", "type": "flat", "f2": "1", "sort": "newest", "page": "3"}, spec, nil)
	// Active filters in order: min (h0), type (h1), f2 (h2).
	v := searchView("/xx/entries-page", spec, q, searchResult{}, map[string]int{"h0": 0, "h1": 5, "h2": 9}, nil, false, defaultSettings(), false)
	hints := v["hints"].([]map[string]any)
	if len(hints) != 2 || hints[0]["text"] != "Garden: Any" || hints[1]["text"] != "Kind: Any kind" {
		t.Fatalf("hints = %v", hints)
	}
	if hints[0]["href"] != "/xx/entries-page?min=300000&type=flat" {
		t.Errorf("hint 0 href = %v", hints[0]["href"])
	}
	if hints[1]["href"] != "/xx/entries-page?f2=1&min=300000" {
		t.Errorf("hint 1 href = %v", hints[1]["href"])
	}
	if v["none_text"] != "No entries match. Try:" || v["count_text"] != "0 entries" {
		t.Errorf("none/count = %v / %v", v["none_text"], v["count_text"])
	}
	// More than three drops: only the best three, and q counts as one.
	q = readQuery(map[string]string{"q": "orchard", "min": "1", "type": "flat", "f2": "1"}, spec, nil)
	v = searchView("/p", spec, q, searchResult{}, map[string]int{"h0": 1, "h1": 2, "h2": 3, "h3": 4}, nil, false, defaultSettings(), false)
	if h := v["hints"].([]map[string]any); len(h) != 3 || h[0]["text"] != "Garden: Any" {
		t.Errorf("hints = %v", h)
	}
	// Results: no hints key.
	v = searchView("/p", spec, q, searchResult{Total: 3}, nil, nil, false, defaultSettings(), false)
	if _, ok := v["hints"]; ok {
		t.Error("hints with results")
	}
}

func TestSearchViewPager(t *testing.T) {
	spec := viewSpec(t, nil)
	q := readQuery(map[string]string{"page": "2", "view": "list", "type": "semi", "q": "a&b<c"}, spec, nil)
	v := searchView("/xx/entries-page", spec, q, searchResult{Total: 42}, nil, nil, false, defaultSettings(), false)
	p := v["pager"].(map[string]any)
	if v["count_text"] != "42 entries" {
		t.Errorf("count = %v", v["count_text"])
	}
	prev, next := p["prev_href"].(string), p["next_href"].(string)
	if prev != "/xx/entries-page?q=a%26b%3Cc&type=semi&view=list" {
		t.Errorf("prev = %q", prev)
	}
	u, err := url.Parse(next)
	if err != nil || u.Path != "/xx/entries-page" || u.Query().Get("page") != "3" || u.Query().Get("q") != "a&b<c" || u.Query().Get("view") != "list" {
		t.Errorf("next = %q", next)
	}
	pages := p["pages"].([]map[string]any)
	if len(pages) != 4 || pages[1]["cur"] != true || pages[0]["n"] != 1 || pages[3]["n"] != 4 {
		t.Errorf("pages = %v", pages)
	}
	if first := searchView("/p", spec, readQuery(nil, spec, nil), searchResult{Total: 42}, nil, nil, false, defaultSettings(), false)["pager"].(map[string]any); first["prev_href"] != "" || first["next_href"] != "/p?page=2" {
		t.Errorf("first page pager = %v", first)
	}
	if _, ok := searchView("/p", spec, readQuery(nil, spec, nil), searchResult{Total: 12}, nil, nil, false, defaultSettings(), false)["pager"]; ok {
		t.Error("pager with one page")
	}
}

func TestSearchViewFiltersViewsAndCount(t *testing.T) {
	spec := viewSpec(t, nil)
	areas := []option{{Value: "a1", Text: "a1", Label: "Kingsbridge"}, {Value: "a2", Text: "a2", Label: "Dartmouth"}}
	q := readQuery(map[string]string{"type": "flat", "f2": "1", "area": "a2", "min": "100"}, spec, map[string]bool{"a1": true, "a2": true})
	v := searchView("/p", spec, q, searchResult{Total: 1}, nil, areas, false, defaultSettings(), false)
	if v["count_text"] != "1 entry" || v["action"] != "/p" || v["view_keep"] != "" {
		t.Errorf("view = %v", v)
	}
	f := v["filters"].([]map[string]any)
	if f[0]["kind_number"] != true || f[0]["value"] != "100" || f[0]["kind_select"] != false {
		t.Errorf("min filter = %v", f[0])
	}
	if f[1]["kind_select"] != true || f[1]["any_label"] != "Any kind" || f[1]["options"].([]map[string]any)[0]["sel"] != false || f[1]["options"].([]map[string]any)[1]["sel"] != true {
		t.Errorf("type filter = %v", f[1])
	}
	if f[2]["kind_bool"] != true || f[2]["checked"] != true {
		t.Errorf("bool filter = %v", f[2])
	}
	if o := f[3]["options"].([]map[string]any); f[3]["kind_select"] != true || len(o) != 2 || o[1]["sel"] != true || o[0]["l"] != "Kingsbridge" {
		t.Errorf("area filter = %v", f[3])
	}
	views := v["views"].([]map[string]any)
	if views[0]["cur"] != true || !strings.Contains(views[1]["href"].(string), "view=list") || strings.Contains(views[0]["href"].(string), "view=") {
		t.Errorf("views = %v", views)
	}
	if groupDigits(1234567) != "1,234,567" || groupDigits(12) != "12" {
		t.Error("groupDigits")
	}
	list := readQuery(map[string]string{"view": "list"}, spec, nil)
	if lv := searchView("/p", spec, list, searchResult{}, nil, nil, false, defaultSettings(), false); lv["view_keep"] != "list" || lv["results_class"] != "lst-results lst-list" {
		t.Errorf("list view = %v", lv["results_class"])
	}
}

func TestSearchViewMapToggle(t *testing.T) {
	spec := viewSpec(t, nil)
	q := readQuery(map[string]string{"view": "map", "type": "flat", "page": "3"}, spec, nil)
	if q.View != "map" {
		t.Fatalf("view = %q", q.View)
	}
	v := searchView("/p", spec, q, searchResult{Total: 42}, nil, nil, false, defaultSettings(), true)
	views := v["views"].([]map[string]any)
	if len(views) != 3 || views[2]["l"] != "Map" || views[2]["cur"] != true || views[0]["cur"] != false || views[2]["v"] != "map" {
		t.Fatalf("views = %v", views)
	}
	if views[2]["href"] != "/p?type=flat&view=map" || views[0]["href"] != "/p?type=flat" {
		t.Errorf("hrefs = %v %v", views[2]["href"], views[0]["href"])
	}
	if v["map_slot"] != true || v["map_note"] != "The map needs JavaScript." || v["view_keep"] != "map" || v["results_class"] != "lst-results lst-grid" {
		t.Errorf("view = %v", v)
	}
	if next := v["pager"].(map[string]any)["next_href"]; next != "/p?page=4&type=flat&view=map" {
		t.Errorf("pager keeps the view: %v", next)
	}

	// grid view on a page with a map: no note
	g := searchView("/p", spec, readQuery(nil, spec, nil), searchResult{Total: 1}, nil, nil, false, defaultSettings(), true)
	if _, ok := g["map_note"]; ok || g["views"].([]map[string]any)[0]["cur"] != true {
		t.Errorf("grid view = %v", g)
	}

	// no map on the page: no Map link, and view=map falls back to the grid
	n := searchView("/p", spec, q, searchResult{Total: 1}, nil, nil, false, defaultSettings(), false)
	nv := n["views"].([]map[string]any)
	if len(nv) != 2 || n["map_slot"] != false || n["view_keep"] != "" || nv[0]["cur"] != true {
		t.Errorf("view without a map = %v", n)
	}
	if _, ok := n["map_note"]; ok {
		t.Error("a map note without a map")
	}
}

func TestReadQueryAcceptsMapView(t *testing.T) {
	spec := viewSpec(t, nil)
	if readQuery(map[string]string{"view": "map"}, spec, nil).View != "map" || readQuery(map[string]string{"view": "x"}, spec, nil).View != "grid" {
		t.Error("view parsing")
	}
}

func TestSearchViewRatingRounds(t *testing.T) {
	res := searchResult{Total: 1, Rows: []searchRow{{Name: "A", RatingAvg: f64p(4.25), RatingCount: 3}}}
	on := viewSpec(t, map[string]any{"ratings": true})
	c := cardsOf(searchView("/p", on, readQuery(nil, on, nil), res, nil, nil, false, defaultSettings(), false))
	if c[0]["rating"] != "4.3" {
		t.Errorf("4.25 shows %v, want 4.3", c[0]["rating"])
	}
}

func TestSearchViewRatings(t *testing.T) {
	res := searchResult{Total: 3, Rows: []searchRow{
		{Name: "A", RatingAvg: f64p(4.26), RatingCount: 1234},
		{Name: "B", RatingCount: 0},
		{Name: "C", RatingAvg: f64p(1), RatingCount: 2},
	}}
	off := viewSpec(t, nil)
	for i, c := range cardsOf(searchView("/p", off, readQuery(nil, off, nil), res, nil, nil, false, defaultSettings(), false)) {
		for _, k := range []string{"rating", "stars", "rating_count", "no_reviews"} {
			if _, ok := c[k]; ok {
				t.Errorf("card %d has %q without the ratings prop", i, k)
			}
		}
	}
	on := viewSpec(t, map[string]any{"ratings": true})
	c := cardsOf(searchView("/p", on, readQuery(nil, on, nil), res, nil, nil, false, defaultSettings(), false))
	if c[0]["rating"] != "4.3" || c[0]["stars"] != "★★★★☆" || c[0]["rating_count"] != "(1,234)" {
		t.Errorf("rated card = %v", c[0])
	}
	if _, ok := c[1]["rating"]; ok || c[1]["no_reviews"] != "No reviews yet" {
		t.Errorf("unrated card = %v", c[1])
	}
	if c[2]["stars"] != "★☆☆☆☆" {
		t.Errorf("stars = %v", c[2]["stars"])
	}
	html := renderSection(t, "listing_search", map[string]any{"lst": map[string]any{"action": "/p", "cards": c}})
	for _, want := range []string{`<p class="lst-rating" aria-label="4.3 / 5">★★★★☆ 4.3 (1,234)</p>`, `<p class="lst-rating">No reviews yet</p>`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %s:\n%s", want, html)
		}
	}
}

func f64p(v float64) *float64 { return &v }

func TestSearchViewRankingLink(t *testing.T) {
	res := searchResult{Total: 0}
	spec := viewSpec(t, nil)
	if v := searchView("/p", spec, readQuery(nil, spec, nil), res, nil, nil, false, defaultSettings(), false); v["ranking_href"] != nil || v["ranking_text"] != nil {
		t.Errorf("link without the prop: %v", v)
	}
	for _, bad := range []any{"//evil.example/x", "https://evil.example", "/a?b=1", "/a#b", "no-slash", 5.0} {
		spec = viewSpec(t, map[string]any{"text": map[string]any{"ranking_path": bad}})
		if v := searchView("/p", spec, readQuery(nil, spec, nil), res, nil, nil, false, defaultSettings(), false); v["ranking_href"] != nil {
			t.Errorf("accepted %v", bad)
		}
	}
	spec = viewSpec(t, map[string]any{"text": map[string]any{"ranking_path": "/how-we-rank", "ranking": "How we rank"}})
	v := searchView("/p", spec, readQuery(nil, spec, nil), res, nil, nil, false, defaultSettings(), false)
	if v["ranking_href"] != "/how-we-rank" || v["ranking_text"] != "How we rank" {
		t.Errorf("view = %v", v)
	}
	html := renderSection(t, "listing_search", map[string]any{"lst": v})
	if !strings.Contains(html, `<a class="lst-ranking" href="/how-we-rank">How we rank</a>`) {
		t.Errorf("html = %s", html)
	}
	if strings.Contains(renderSection(t, "listing_search", map[string]any{"lst": sampleLst()}), "lst-ranking") {
		t.Error("ranking link without the view keys")
	}
}

func TestSearchViewJobCard(t *testing.T) {
	spec := viewSpec(t, nil)
	pay := i64p(4500000)
	res := searchResult{Total: 1, Rows: []searchRow{{ID: "j", Name: "Tinsmith", Path: "/jobs/tinsmith", Status: "open", PriceMinor: pay, Currency: "GBP", Featured: true,
		Card: &entryCard{Company: "Tinsmith Labs", Place: "Leeds", Chips: []string{"Remote", "Full time"}, Period: "year"}}}}
	c := cardsOf(searchView("/jobs", spec, readQuery(nil, spec, nil), res, nil, nil, false, defaultSettings(), false))[0]
	chips, _ := c["chips"].([]string)
	if c["company"] != "Tinsmith Labs" || c["place"] != "Leeds" || c["featured"] != "Featured" || c["price"] != "£45,000 a year" || len(chips) != 2 {
		t.Errorf("card = %v", c)
	}
	plain := cardsOf(searchView("/jobs", spec, readQuery(nil, spec, nil), searchResult{Total: 1, Rows: []searchRow{{ID: "p", Name: "P"}}}, nil, nil, false, defaultSettings(), false))[0]
	if plain["company"] != "" || plain["featured"] != "" {
		t.Errorf("plain card = %v", plain)
	}
}

func TestSearchViewPagerAndFrequencyLabels(t *testing.T) {
	res := searchResult{Total: 40, Rows: []searchRow{{ID: "a", Name: "A"}}}
	view := func(spec searchSpec) map[string]any {
		return searchView("/entries-page", spec, readQuery(map[string]string{"page": "2"}, spec, nil), res, nil, nil, false, defaultSettings(), false)
	}
	v := view(viewSpec(t, nil))
	p, _ := v["pager"].(map[string]any)
	if p == nil || p["label"] != "Pages" {
		t.Fatalf("pager = %v", v["pager"])
	}
	for _, pg := range p["pages"].([]map[string]any) {
		if pg["n"] == 2 && pg["label"] != "Page 2" {
			t.Errorf("page 2 label = %v", pg["label"])
		}
	}
	custom := viewSpec(t, map[string]any{"text": map[string]any{"pages": "Seiten", "page": "Seite {n}"}})
	p, _ = view(custom)["pager"].(map[string]any)
	if p["label"] != "Seiten" || p["pages"].([]map[string]any)[0]["label"] == "Page 1" {
		t.Errorf("text prop ignored: %v", p)
	}
	a := alertView([]byte("k"), "/entries-page", viewSpec(t, nil), searchQuery{}, nil, defaultSettings())
	if a["freq_label"] != "How often" {
		t.Errorf("freq_label = %v", a["freq_label"])
	}
}
