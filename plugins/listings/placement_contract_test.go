package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestManifestMatchesPlacementsContract reads the rows of CONTRACT.md section
// 22: every route, setting, section and cron job it names exists in
// plugin.json, and the counts it states are the manifest's.
func TestManifestMatchesPlacementsContract(t *testing.T) {
	m := loadManifest(t)
	contract := readFile(t, "CONTRACT.md")
	for _, want := range []string{
		"The manifest has 46 routes after this part", "The manifest has 68 settings after this part",
		"The manifest has 8 sections after this part, the host maximum, and 6 cron jobs",
	} {
		if !strings.Contains(contract, want) {
			t.Errorf("section 22 lacks %q", want)
		}
	}
	// the later sections add routes, settings and a cron job; the section list stays at the host maximum
	if len(m.Routes) < 46 || len(m.Settings.Properties) < 68 || len(m.RenderPage.Sections) != 8 || len(m.Cron) < 6 {
		t.Errorf("routes %d, settings %d, sections %d, cron %d; want at least 46, 68, 8 and 6", len(m.Routes), len(m.Settings.Properties), len(m.RenderPage.Sections), len(m.Cron))
	}
	routes := map[string]bool{}
	for _, r := range m.Routes {
		routes[r.Method+" "+r.Path] = true
	}
	word := regexp.MustCompile("^(setting|section|cron) `([a-z_]+)`$")
	seen := 0
	idx := strings.Index(contract, "\n## 22.")
	if idx < 0 {
		t.Fatal("CONTRACT has no section 22")
	}
	for _, line := range strings.Split(contract[idx:], "\n") {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "| "), "|")
		if len(cells) < 3 || strings.TrimSpace(cells[2]) != "placements" {
			continue
		}
		name := strings.TrimSpace(cells[0])
		switch w := word.FindStringSubmatch(name); {
		case w != nil && w[1] == "setting":
			seen++
			if _, ok := m.Settings.Properties[w[2]]; !ok {
				t.Errorf("contract setting %q missing from plugin.json", w[2])
			}
		case w != nil && w[1] == "section":
			seen++
			if !slices.Contains(m.RenderPage.Sections, w[2]) {
				t.Errorf("contract section %q missing from render_page", w[2])
			}
		case w != nil && w[1] == "cron":
			seen++
			if !slices.ContainsFunc(m.Cron, func(c struct {
				Name  string `json:"name"`
				Every string `json:"every"`
			}) bool {
				return c.Name == w[2]
			}) {
				t.Errorf("contract cron %q missing from plugin.json", w[2])
			}
		case strings.HasPrefix(name, "`GET /") || strings.HasPrefix(name, "`POST /"):
			seen++
			route := strings.Trim(name, "`")
			if !routes[route] {
				t.Errorf("contract route %q missing from plugin.json", route)
			}
		}
	}
	// 9 routes, 6 settings, 1 section (placement_plans also serves the site spots), 1 cron job.
	if seen != 17 {
		t.Errorf("section 22 rows checked = %d, want 17", seen)
	}
	hosts := slices.Contains(m.AllowedHosts, "api.stripe.com") && strings.Contains(contract, "| `api.stripe.com` | host | placements |")
	if !hosts {
		t.Error("api.stripe.com is not in both allowed_hosts and CONTRACT section 3")
	}
}
