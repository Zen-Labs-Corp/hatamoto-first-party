package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestUISafe: the page sets text only, never markup, and runs no code from strings.
func TestUISafe(t *testing.T) {
	files, err := filepath.Glob("ui/*.js")
	if err != nil || len(files) == 0 {
		t.Fatalf("no ui scripts: %v", err)
	}
	banned := []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "eval(", "new Function", "document.write", `setAttribute("on`}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.js") {
			continue
		}
		src := readFile(t, f)
		for _, b := range banned {
			if strings.Contains(src, b) {
				t.Errorf("%s uses %q", f, b)
			}
		}
	}
}

var uiRoute = regexp.MustCompile(`"(GET|POST) (/admin/[^"]*)"`)

// TestUIRoutesInManifest: every route string of the page is declared in
// plugin.json, the page uses all of them, and one function calls the host.
func TestUIRoutesInManifest(t *testing.T) {
	js := readFile(t, "ui/app.js")
	declared := map[string]bool{}
	for _, r := range loadManifest(t).Routes {
		if !r.Public { // the public routes are for the site's pages, not the admin page
			declared[r.Method+" "+r.Path] = true
		}
	}
	used := map[string]bool{}
	for _, m := range uiRoute.FindAllStringSubmatch(js, -1) {
		key := m[1] + " " + m[2]
		if !declared[key] {
			t.Errorf("ui/app.js calls %q, which plugin.json does not declare", key)
		}
		used[key] = true
	}
	if len(used) != 34 {
		t.Errorf("ui/app.js names %d distinct routes, want 34", len(used))
	}
	for key := range declared {
		if !used[key] {
			t.Errorf("plugin.json declares %q, the page never calls it", key)
		}
	}
	if n := strings.Count(js, "hatamoto.route("); n != 1 {
		t.Errorf("hatamoto.route( appears %d times, want once", n)
	}
}

// TestUIOwnerRoutes: OWNER_ROUTES names exactly the admin routes without a roles
// key (the public routes have none either and are not the admin page's).
func TestUIOwnerRoutes(t *testing.T) {
	js := readFile(t, "ui/app.js")
	routes := map[string]string{}
	for _, m := range regexp.MustCompile(`(\w+): "((?:GET|POST) /admin/[^"]*)"`).FindAllStringSubmatch(js, -1) {
		routes[m[1]] = m[2]
	}
	list := regexp.MustCompile(`OWNER_ROUTES = \[([^\]]*)\]`).FindStringSubmatch(js)
	if list == nil {
		t.Fatal("OWNER_ROUTES not found")
	}
	owner := map[string]bool{}
	for _, k := range regexp.MustCompile(`"(\w+)"`).FindAllStringSubmatch(list[1], -1) {
		route, ok := routes[k[1]]
		if !ok {
			t.Errorf("OWNER_ROUTES names %q, which ROUTES does not have", k[1])
		}
		owner[route] = true
	}
	for _, r := range loadManifest(t).Routes {
		key := r.Method + " " + r.Path
		if r.Public {
			continue
		}
		if (len(r.Roles) == 0) != owner[key] {
			t.Errorf("%s: roles %v but in OWNER_ROUTES = %v", key, r.Roles, owner[key])
		}
	}
}

// TestUITabs: every tab has a button and a panel, none is hidden, and the
// page is titled Appointments.
func TestUITabs(t *testing.T) {
	html := readFile(t, "ui/index.html")
	list := regexp.MustCompile(`TABS = \[([^\]]*)\]`).FindStringSubmatch(readFile(t, "ui/app.js"))
	if list == nil {
		t.Fatal("TABS not found")
	}
	tabs := regexp.MustCompile(`"(\w+)"`).FindAllStringSubmatch(list[1], -1)
	if len(tabs) != 8 {
		t.Fatalf("%d tabs, want 8", len(tabs))
	}
	for _, m := range tabs {
		if !strings.Contains(html, `id="tab-`+m[1]+`"`) || !strings.Contains(html, `id="panel-`+m[1]+`"`) {
			t.Errorf("index.html lacks the tab or panel %q", m[1])
		}
		if regexp.MustCompile(`id="tab-` + m[1] + `"[^>]*\bhidden\b`).MatchString(html) {
			t.Errorf("tab %q is hidden: editors see every tab", m[1])
		}
	}
	if !strings.Contains(html, "<title>Appointments</title>") || !strings.Contains(html, "<h1>Appointments</h1>") || strings.Contains(html, "Bookings") {
		t.Error("the page is titled Appointments")
	}
	if _, err := os.Stat("ui/app.css"); err != nil {
		t.Error(err)
	}
}

// TestUIVideoLinkWriteOnly: the Team tab has a password-type video link field
// and never reads a link back from the list.
func TestUIVideoLinkWriteOnly(t *testing.T) {
	js := readFile(t, "ui/app.js")
	if !strings.Contains(js, `STRINGS.videoLink, video`) || !strings.Contains(js, `type: "password"`) {
		t.Error("the Team tab lacks the video link field")
	}
	if strings.Contains(js, "p.video_link") {
		t.Error("ui/app.js reads a video link from the list")
	}
	if !strings.Contains(js, "has_video_link") {
		t.Error("ui/app.js does not use has_video_link")
	}
}
