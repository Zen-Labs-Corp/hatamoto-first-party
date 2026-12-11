package main

import (
	"errors"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the wasm module has no zoneinfo files
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	menuSchema   = "menu"
	maxMenus     = 12
	maxSections  = 40
	maxItems     = 100
	listLimit    = 25  // a page of full menus stays well under core's 2 MiB cap
	maxListItems = 500 // newest first; older published menus are not read

	defaultNotice = "Food allergies? Please ask us before you order."
)

// menuNow is the clock; tests move it.
var menuNow = time.Now

// entry is the part of an entity this plugin reads.
type entry struct {
	ID          string         `json:"id"`
	Slug        string         `json:"slug"`
	Name        string         `json:"name"`
	Status      string         `json:"status"`
	Path        string         `json:"path"`
	URL         string         `json:"url"`
	PublishedAt string         `json:"published_at"`
	UpdatedAt   string         `json:"updated_at"`
	SortOrder   int            `json:"sort_order"`
	Attributes  map[string]any `json:"attributes"`
}

// listEntries reads the published entries of a schema, newest first, page by
// page, up to maxListItems. A page the host refuses as too large is retried
// with half the limit. Reaching the cap is logged and is not an error, so old
// dated menus can never take the board down.
func listEntries(schema string) ([]entry, error) {
	var all []entry
	cursor := ""
	limit := listLimit
	for len(all) < maxListItems {
		args := map[string]any{"schema_slug": schema, "status": "published", "limit": limit}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items      []entry `json:"items"`
			NextCursor *string `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			var he *sdk.HostError
			if errors.As(err, &he) && he.Code == sdk.ErrInvalidArgument && limit > 1 {
				limit /= 2
				continue
			}
			return nil, err
		}
		all = append(all, res.Items...)
		if res.NextCursor == nil || *res.NextCursor == "" {
			return all, nil
		}
		cursor = *res.NextCursor
	}
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "table-booking menus: more than " + strconv.Itoa(maxListItems) + " published menus, the oldest are not read"}, nil)
	return all, nil
}

// safePhoto keeps an http(s) URL or a site-root path, nothing else.
func safePhoto(v any) string {
	s, _ := v.(string)
	s = strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(s, "https://"), strings.HasPrefix(s, "http://"):
	case strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//"):
	default:
		return ""
	}
	if _, err := url.Parse(s); err != nil {
		return ""
	}
	return s
}

type boardSettings struct {
	List, Notice, CheckedOn, Currency string
	Loc                               *time.Location
}

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

// readBoardSettings reads the menu settings. Any problem falls back to the
// defaults: a menu always renders.
func readBoardSettings() boardSettings {
	s := boardSettings{List: "eu14", Currency: "EUR", Loc: time.UTC}
	var raw struct {
		List      string `json:"allergen_list"`
		Notice    string `json:"allergen_notice"`
		CheckedOn string `json:"allergen_checked_on"`
		Currency  string `json:"currency"`
		Timezone  string `json:"timezone"`
	}
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return s
	}
	if raw.List == "us9" {
		s.List = "us9"
	}
	s.Notice = strings.TrimSpace(raw.Notice)
	if _, err := time.Parse("2006-01-02", raw.CheckedOn); err == nil {
		s.CheckedOn = raw.CheckedOn
	}
	if currencyRe.MatchString(raw.Currency) {
		s.Currency = raw.Currency
	}
	if raw.Timezone != "" {
		if loc, err := time.LoadLocation(raw.Timezone); err == nil {
			s.Loc = loc
		}
	}
	return s
}

type itemView struct {
	Name, Description, Price, Photo, Classes, Diets, Allergens string
	SoldOut                                                    bool
	DietKeys, AllergenKeys                                     []string
	// PriceRaw is the validated decimal string, for JSON-LD.
	PriceRaw string
}

type sectionView struct {
	Name  string
	Items []itemView
}

type menuView struct {
	Slug, Name, Path, URL, Served, Notes, When, Updated string
	Sections                                            []sectionView
}

type boardView struct {
	Menus    []menuView
	Notice   string
	Checked  string
	HasDiets bool
	Key      []string
	Currency string
}

// loadBoard reads the published menus and the settings and builds the board.
func loadBoard() (boardView, error) {
	es, err := listEntries(menuSchema)
	if err != nil {
		return boardView{}, err
	}
	return buildBoard(es, readBoardSettings(), menuNow()), nil
}

var (
	dietOrder     = []string{"vegan", "vegetarian", "gluten_free", "dairy_free"}
	dietWords     = map[string]string{"vegan": "Vegan", "vegetarian": "Vegetarian", "gluten_free": "Gluten-free", "dairy_free": "Dairy-free"}
	allergenEnum  = []string{"celery", "gluten", "crustaceans", "eggs", "fish", "lupin", "milk", "molluscs", "mustard", "tree_nuts", "peanuts", "sesame", "soy", "sulphites", "wheat"}
	allergenWords = map[string]string{
		"celery": "Celery", "gluten": "Gluten", "crustaceans": "Crustaceans", "eggs": "Eggs", "fish": "Fish",
		"lupin": "Lupin", "milk": "Milk", "molluscs": "Molluscs", "mustard": "Mustard", "tree_nuts": "Tree nuts",
		"peanuts": "Peanuts", "sesame": "Sesame", "soy": "Soy", "sulphites": "Sulphites", "wheat": "Wheat",
	}
	allergenLists = map[string][]string{
		"eu14": {"celery", "gluten", "crustaceans", "eggs", "fish", "lupin", "milk", "molluscs", "mustard", "tree_nuts", "peanuts", "sesame", "soy", "sulphites"},
		"us9":  {"milk", "eggs", "fish", "crustaceans", "tree_nuts", "peanuts", "wheat", "soy", "sesame"},
	}
	allergenLabels = map[string][]string{
		"eu14": {"Celery", "Cereals containing gluten", "Crustaceans", "Eggs", "Fish", "Lupin", "Milk", "Molluscs", "Mustard", "Tree nuts", "Peanuts", "Sesame", "Soya", "Sulphur dioxide and sulphites"},
		"us9":  {"Milk", "Eggs", "Fish", "Crustacean shellfish", "Tree nuts", "Peanuts", "Wheat", "Soybeans", "Sesame"},
	}
	priceRe = regexp.MustCompile(`^\d{1,6}(\.\d{2})?$`)
)

// buildBoard turns entries into the board. It is pure: no host calls.
func buildBoard(es []entry, s boardSettings, now time.Time) boardView {
	loc := s.Loc
	if loc == nil {
		loc = time.UTC
	}
	today := now.In(loc).Format("2006-01-02")
	b := boardView{Notice: s.Notice, Currency: s.Currency}
	if b.Notice == "" {
		b.Notice = defaultNotice
	}
	if d, err := time.Parse("2006-01-02", s.CheckedOn); err == nil {
		b.Checked = d.Format("2 Jan 2006")
	}
	b.Key = allergenLabels[s.List]

	var shown []entry
	for _, e := range es {
		if e.Status != "" && e.Status != "published" {
			continue
		}
		if v := attrString(e.Attributes["valid_on"]); v != "" {
			if _, err := time.Parse("2006-01-02", v); err == nil && v != today {
				continue
			}
		}
		shown = append(shown, e)
	}
	sortMenus(shown)
	if len(shown) > maxMenus {
		shown = shown[:maxMenus]
	}
	for _, e := range shown {
		m := menuView{
			Slug: e.Slug, Name: strings.TrimSpace(e.Name), Path: e.Path, URL: e.URL,
			Served: attrString(e.Attributes["served"]), Notes: attrString(e.Attributes["notes"]),
		}
		if v := attrString(e.Attributes["valid_on"]); v != "" {
			if d, err := time.Parse("2006-01-02", v); err == nil {
				m.When = "Menu for " + d.Format("Mon 2 Jan")
			}
		}
		if t, err := time.Parse(time.RFC3339, e.UpdatedAt); err == nil {
			m.Updated = t.In(loc).Format("Mon 2 Jan, 15:04")
		}
		m.Sections = buildSections(e.Attributes["items"], s, &b)
		b.Menus = append(b.Menus, m)
	}
	return b
}

func sortMenus(es []entry) {
	pub := func(e entry) time.Time {
		t, _ := time.Parse(time.RFC3339, e.PublishedAt)
		return t
	}
	sort.SliceStable(es, func(i, j int) bool {
		a, c := es[i], es[j]
		if (a.SortOrder > 0) != (c.SortOrder > 0) {
			return a.SortOrder > 0
		}
		if a.SortOrder != c.SortOrder {
			return a.SortOrder < c.SortOrder
		}
		if pa, pc := pub(a), pub(c); !pa.Equal(pc) {
			return pa.Before(pc)
		}
		return a.Name < c.Name
	})
}

// buildSections groups items by the trimmed section name. A named section
// collects every item that carries its name; an empty name makes an unnamed
// group wherever such an item stands.
func buildSections(raw any, s boardSettings, b *boardView) []sectionView {
	list, _ := raw.([]any)
	var secs []sectionView
	named := map[string]int{}
	for _, r := range list {
		obj, _ := r.(map[string]any)
		it, name, ok := buildItem(obj, s)
		if !ok {
			continue
		}
		for _, k := range it.DietKeys {
			if k != "dairy_free" {
				b.HasDiets = true
			}
		}
		idx := -1
		switch {
		case name == "":
			if n := len(secs); n > 0 && secs[n-1].Name == "" {
				idx = n - 1
			}
		default:
			if i, seen := named[name]; seen {
				idx = i
			}
		}
		if idx < 0 {
			if len(secs) >= maxSections {
				continue
			}
			secs = append(secs, sectionView{Name: name})
			idx = len(secs) - 1
			if name != "" {
				named[name] = idx
			}
		}
		if len(secs[idx].Items) < maxItems {
			secs[idx].Items = append(secs[idx].Items, it)
		}
	}
	return secs
}

func buildItem(obj map[string]any, s boardSettings) (it itemView, section string, ok bool) {
	it.Name = attrString(obj["name"])
	if it.Name == "" {
		return it, "", false
	}
	section = attrString(obj["section"])
	it.Description = attrString(obj["description"])
	it.Photo = safePhoto(obj["photo"])
	if p := attrString(obj["price"]); priceRe.MatchString(p) {
		it.PriceRaw = p
		it.Price = moneyText(p, s.Currency)
	}
	it.SoldOut, _ = obj["sold_out"].(bool)

	have := keySet(obj["diets"])
	var words, classes []string
	for _, k := range dietOrder {
		if !have[k] {
			continue
		}
		it.DietKeys = append(it.DietKeys, k)
		words = append(words, dietWords[k])
		classes = append(classes, "tb-d-"+k)
		if k == "vegan" {
			classes = append(classes, "tb-d-vegetarian")
		}
	}
	if it.SoldOut {
		classes = append(classes, "tb-is-soldout")
	}
	it.Diets = strings.Join(words, " · ")
	it.Classes = strings.Join(classes, " ")

	have = keySet(obj["allergens"])
	var aw []string
	seen := map[string]bool{}
	for _, k := range append(append([]string{}, allergenLists[s.List]...), allergenEnum...) {
		if have[k] && !seen[k] {
			seen[k] = true
			it.AllergenKeys = append(it.AllergenKeys, k)
			aw = append(aw, allergenWords[k])
		}
	}
	it.Allergens = strings.Join(aw, ", ")
	return it, section, true
}

// moneyText prints a validated decimal with the currency symbol, ".00" dropped.
func moneyText(price, cur string) string {
	price = strings.TrimSuffix(price, ".00")
	switch cur {
	case "EUR":
		return "€" + price
	case "GBP":
		return "£" + price
	case "USD":
		return "$" + price
	}
	return cur + " " + price
}

func attrString(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

// keySet reads a string array tolerantly.
func keySet(v any) map[string]bool {
	out := map[string]bool{}
	list, _ := v.([]any)
	for _, x := range list {
		if s, ok := x.(string); ok {
			out[s] = true
		}
	}
	return out
}

// menuPageURL is the absolute URL of the site's /menu page, or "" when the
// page does not exist or the site address is not set (the host then answers
// the path only).
func menuPageURL() string {
	var res struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": "/menu"}, &res); err != nil {
		return ""
	}
	if isAbsoluteURL(res.URL) {
		return res.URL
	}
	return ""
}

// isAbsoluteURL reports an http or https URL with a host.
func isAbsoluteURL(s string) bool {
	rest, ok := strings.CutPrefix(s, "https://")
	if !ok {
		rest, ok = strings.CutPrefix(s, "http://")
	}
	return ok && rest != "" && !strings.ContainsAny(s, " \r\n") && rest[0] != '/'
}

const maxBuilderString = 2048

// clip cuts s below the host's 2048-byte builder limit at a rune boundary; one
// string over the limit would drop the whole result.
func clip(s string) string {
	if len(s) < maxBuilderString {
		return strings.ToValidUTF8(s, "")
	}
	s = s[:maxBuilderString-1]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// shortURL keeps a URL only when it fits the limit; a cut URL would be wrong.
func shortURL(s string) string {
	if len(s) >= maxBuilderString {
		return ""
	}
	return s
}
