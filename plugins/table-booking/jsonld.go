package main

import (
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.JSONLDEnrich, enrichMenu) }

// menuGenericTypes are the @types of a document that may become a Menu.
var menuGenericTypes = map[string]bool{"": true, "Thing": true, "WebPage": true, "CreativeWork": true}

// maxLDItems caps every array of the output.
const maxLDItems = 60

var dietURLs = map[string]string{
	"vegan":       "https://schema.org/VeganDiet",
	"vegetarian":  "https://schema.org/VegetarianDiet",
	"gluten_free": "https://schema.org/GlutenFreeDiet",
}

// enrichMenu adds Menu structured data: a menu entry becomes a Menu with its
// sections and items, the /menu page lists the shown menus as parts. Only keys
// the document does not have are added, the input is never changed, and any
// problem returns the document as it came. Core prints the LocalBusiness node
// with its own hasMenu; this never does.
func enrichMenu(d sdk.JSONLDDoc) (out sdk.JSONLDDoc, err error) {
	defer func() {
		if recover() != nil {
			out, err = d, nil
		}
	}()
	isMenu := d.Entity.SchemaSlug == menuSchema
	if !isMenu && !isMenuPage(d) {
		return d, nil
	}
	b, err := loadBoard()
	if err != nil {
		logStep("menus jsonld", err)
		return d, nil
	}
	doc := make(map[string]any, len(d.Doc)+4)
	for k, v := range d.Doc {
		doc[k] = v
	}
	add := func(key string, v any) {
		if _, exists := doc[key]; !exists {
			doc[key] = v
		}
	}
	if isMenu {
		m, ok := findMenuView(b, d.Entity.Slug)
		if !ok {
			return d, nil
		}
		if t, _ := doc["@type"].(string); menuGenericTypes[t] {
			doc["@type"] = "Menu"
		}
		node := menuNode(m, b.Currency)
		add("name", node["name"])
		for _, k := range []string{"hasMenuSection", "hasMenuItem"} {
			if v, ok := node[k]; ok {
				add(k, v)
			}
		}
	} else {
		var parts []any
		for _, m := range b.Menus {
			if len(parts) >= maxLDItems {
				break
			}
			node := menuNode(m, b.Currency)
			if u := menuURL(m, d.BaseURL); u != "" {
				node["url"] = u
			}
			parts = append(parts, node)
		}
		if len(parts) == 0 {
			return d, nil
		}
		add("hasPart", parts)
	}
	d.Doc = doc
	return d, nil
}

func findMenuView(b boardView, slug string) (menuView, bool) {
	for _, m := range b.Menus {
		if m.Slug == slug {
			return m, true
		}
	}
	return menuView{}, false
}

// menuURL is the absolute address of a menu's own page.
func menuURL(m menuView, base string) string {
	if isAbsoluteURL(m.URL) {
		return m.URL
	}
	if base = strings.TrimRight(base, "/"); isAbsoluteURL(base) && strings.HasPrefix(m.Path, "/") {
		return base + m.Path
	}
	return ""
}

// isMenuPage reports the document of the page at /menu.
func isMenuPage(d sdk.JSONLDDoc) bool {
	base := strings.TrimRight(d.BaseURL, "/")
	if d.Entity.SchemaSlug != "page" || d.Entity.Slug != "menu" || !isAbsoluteURL(base) {
		return false
	}
	for _, key := range []string{"url", "@id"} {
		if u, _ := d.Doc[key].(string); u == base+"/menu" || u == base+"/menu/" {
			return true
		}
	}
	return false
}

// menuNode is the Menu node of one menu. Items of an unnamed group hang on
// the Menu itself.
func menuNode(m menuView, cur string) map[string]any {
	node := map[string]any{"@type": "Menu", "name": m.Name}
	var sections, loose []any
	for _, s := range m.Sections {
		var items []any
		for _, it := range s.Items {
			if len(items) < maxLDItems {
				items = append(items, itemNode(it, cur))
			}
		}
		if s.Name == "" {
			loose = append(loose, items...)
			continue
		}
		if len(sections) < maxLDItems {
			sections = append(sections, map[string]any{"@type": "MenuSection", "name": s.Name, "hasMenuItem": items})
		}
	}
	if len(sections) > 0 {
		node["hasMenuSection"] = sections
	}
	if len(loose) > 0 {
		node["hasMenuItem"] = loose[:min(len(loose), maxLDItems)]
	}
	return node
}

func itemNode(it itemView, cur string) map[string]any {
	n := map[string]any{"@type": "MenuItem", "name": it.Name}
	if it.Description != "" {
		n["description"] = it.Description
	}
	if isAbsoluteURL(it.Photo) {
		n["image"] = it.Photo
	}
	if it.PriceRaw != "" {
		avail := "https://schema.org/InStock"
		if it.SoldOut {
			avail = "https://schema.org/SoldOut"
		}
		n["offers"] = map[string]any{"@type": "Offer", "price": it.PriceRaw, "priceCurrency": cur, "availability": avail}
	}
	var diets []any
	for _, k := range it.DietKeys {
		if u, ok := dietURLs[k]; ok {
			diets = append(diets, u)
		}
	}
	if len(diets) > 0 {
		n["suitableForDiet"] = diets
	}
	return n
}
