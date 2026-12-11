package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func TestServiceMenuGroups(t *testing.T) {
	h := withCatalog(t, fixtureMenu(), nil)
	out := renderSection(t, "service_menu", nil)
	cats := regexp.MustCompile(`<h3 class="sbk-menu__cat">([^<]*)</h3>`).FindAllStringSubmatch(out, -1)
	if len(cats) != 2 || cats[0][1] != "Colour" || cats[1][1] != "Cuts" {
		t.Fatalf("headings = %v in %s", cats, out)
	}
	if strings.Count(out, "<ul>") != 3 || strings.Count(out, "</ul>") != 3 {
		t.Errorf("lists: %d open, %d close", strings.Count(out, "<ul>"), strings.Count(out, "</ul>"))
	}
	lists := strings.Split(out, "<ul>")[1:]
	for i, want := range [][]string{
		{"Root colour", "Full head highlights", "Gloss"},
		{"Cut and finish", "Skin fade"},
		{"Consultation"},
	} {
		list := lists[i]
		if got := strings.Count(list[:strings.Index(list, "</ul>")], "sbk-menu__item"); got != len(want) {
			t.Errorf("list %d has %d items, want %d", i, got, len(want))
		}
		prev := -1
		for _, name := range want {
			at := strings.Index(list, ">"+name+"</a>")
			if at < prev || at < 0 {
				t.Errorf("list %d: %q out of place", i, name)
			}
			prev = at
		}
	}
	// The services without a category come last, under no heading.
	last := out[strings.LastIndex(out, "<ul>"):]
	if !strings.Contains(last, "Consultation") || strings.Contains(out[strings.Index(out, "Consultation")-200:strings.Index(out, "Consultation")], "sbk-menu__cat") {
		t.Errorf("uncategorised group: %s", last)
	}
	noHostCalls(t, h, out)
}

func TestServiceMenuItem(t *testing.T) {
	withCatalog(t, fixtureMenu(), nil)
	out := renderSection(t, "service_menu", nil)
	item := func(name string) string {
		_, rest, _ := strings.Cut(out, ">"+name+"</a>")
		rest, _, _ = strings.Cut(rest, "</li>")
		return rest
	}
	root := item("Root colour")
	for _, want := range []string{
		`<span class="sbk-menu__price">from 68</span>`,
		`<span class="sbk-menu__time">1 h 30</span> · <span>patch test needed</span>`,
		`<a class="sbk-book-btn" href="/appointments?service=svc-root">Book</a>`,
	} {
		if !strings.Contains(root, want) {
			t.Errorf("Root colour: missing %q in %s", want, root)
		}
	}
	if !strings.Contains(out, `<a href="/services/root-colour">Root colour</a>`) {
		t.Errorf("name is not linked: %s", out)
	}
	if cut := item("Cut and finish"); !strings.Contains(cut, "52 to 64") || !strings.Contains(cut, "Stylist or Senior stylist") {
		t.Errorf("Cut and finish: %s", cut)
	}
	if c := item("Consultation"); strings.Contains(c, "sbk-book-btn") || strings.Contains(c, "sbk-menu__price") || !strings.Contains(c, "15 min") {
		t.Errorf("Consultation: %s", c)
	}
	if g := item("Gloss"); strings.Contains(g, "sbk-menu__time\">45 min</span> ·") {
		t.Errorf("Gloss has a separator without a note: %s", g)
	}
}

func TestServiceMenuCategoryFilter(t *testing.T) {
	withCatalog(t, fixtureMenu(), nil)
	out := renderSection(t, "service_menu", map[string]any{"category": "Cuts"})
	if strings.Count(out, "sbk-menu__cat") != 1 || !strings.Contains(out, ">Cuts</h3>") || strings.Count(out, "sbk-menu__item") != 2 {
		t.Errorf("Cuts: %s", out)
	}
	if out := renderSection(t, "service_menu", map[string]any{"category": "Nope"}); strings.TrimSpace(out) != "" {
		t.Errorf("unknown category: %q", out)
	}
}

func TestServiceMenuTitle(t *testing.T) {
	withCatalog(t, fixtureMenu(), nil)
	if out := renderSection(t, "service_menu", map[string]any{"title": "Our services"}); !strings.Contains(out, "<h2>Our services</h2>") {
		t.Errorf("title: %s", out)
	}
	if out := renderSection(t, "service_menu", nil); strings.Contains(out, "<h2>") {
		t.Errorf("no title: %s", out)
	}
}

func TestServiceMenuEmpty(t *testing.T) {
	withCatalog(t, nil, nil)
	if out := renderSection(t, "service_menu", nil); strings.TrimSpace(out) != "" || strings.Contains(out, "<section") {
		t.Errorf("empty = %q", out)
	}
}

func TestServiceMenuLimit(t *testing.T) {
	var items []menuItem
	for i := range 150 {
		items = append(items, menuItem{ID: fmt.Sprintf("s%d", i), Path: fmt.Sprintf("/services/s%d", i), Name: fmt.Sprintf("Service %d", i)})
	}
	withCatalog(t, items, nil)
	out := renderSection(t, "service_menu", nil)
	if n := strings.Count(out, `class="sbk-menu__item"`); n != 100 {
		t.Errorf("%d items, want 100", n)
	}
}

func TestServiceMenuNoHostCalls(t *testing.T) {
	h := withCatalog(t, fixtureMenu(), nil)
	noHostCalls(t, h, renderSection(t, "service_menu", map[string]any{"title": "x"}))
}

// Two snapshots that disagree on order must never give one row the name of a
// service and the link, price or Book button of another.
func TestServiceMenuRowStaysConsistentAcrossSnapshots(t *testing.T) {
	cut := menuItem{ID: "svc-cut", Slug: "cut", Path: "/services/cut", Name: "Cut", Price: "52", Bookable: true}
	root := menuItem{ID: "svc-root", Slug: "root", Path: "/services/root", Name: "Root", Price: "68", Bookable: true}
	withCatalog(t, nil, nil)
	out := renderWith(t, flipSnapshots(t, []menuItem{cut, root}, []menuItem{root, cut}, nil, nil), "service_menu")
	items := strings.Split(out, `<li class="sbk-menu__item">`)[1:]
	if len(items) == 0 {
		t.Fatalf("no rows: %s", out)
	}
	for _, li := range items {
		for _, s := range []menuItem{cut, root} {
			if strings.Contains(li, ">"+s.Name+"</a>") {
				for _, want := range []string{`href="` + s.Path + `"`, ">" + s.Price + "<", "service=" + s.ID + `"`} {
					if !strings.Contains(li, want) {
						t.Errorf("%s row lacks %q: %s", s.Name, want, li)
					}
				}
			}
		}
	}
}
