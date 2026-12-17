package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// TestManifestMatchesCreditsContract reads the rows of CONTRACT.md section 25:
// every setting and route it names exists in plugin.json, and the counts it
// states are the manifest's.
func TestManifestMatchesCreditsContract(t *testing.T) {
	m := loadManifest(t)
	contract := readFile(t, "CONTRACT.md")
	idx := strings.Index(contract, "\n## 25. Credit plans and the credit ledger\n")
	if idx < 0 {
		t.Fatal("CONTRACT has no section 25")
	}
	section := contract[idx:]
	for _, want := range []string{"The manifest has 57 routes after this part (no new route).", "The manifest has 78 settings after this part (75 before)."} {
		if !strings.Contains(section, want) {
			t.Errorf("section 25 lacks %q", want)
		}
	}
	// the later sections add routes and settings; sections, cookies and query keys stay at their budgets
	if len(m.Routes) < 57 || len(m.Settings.Properties) < 78 || len(m.RenderPage.Sections) != 8 || len(m.PageQuery) != 16 || !slices.Equal(m.Cookies, []string{"sid"}) {
		t.Errorf("routes %d, settings %d, sections %d, query keys %d, cookies %v", len(m.Routes), len(m.Settings.Properties), len(m.RenderPage.Sections), len(m.PageQuery), m.Cookies)
	}
	routes := map[string]bool{}
	for _, r := range m.Routes {
		routes[r.Method+" "+r.Path] = true
	}
	settings, tracked := 0, 0
	for _, line := range strings.Split(section, "\n") {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "| "), "|")
		if len(cells) < 3 || strings.TrimSpace(cells[2]) != "packages" {
			continue
		}
		name := strings.TrimSpace(cells[0])
		switch {
		case strings.HasPrefix(name, "setting `"):
			settings++
			key := strings.Trim(strings.TrimPrefix(name, "setting "), "`")
			if _, ok := m.Settings.Properties[key]; !ok {
				t.Errorf("contract setting %q missing from plugin.json", key)
			}
		case strings.HasPrefix(name, "`GET /") || strings.HasPrefix(name, "`POST /"):
			tracked++
			route, _, _ := strings.Cut(strings.TrimPrefix(name, "`"), "`")
			if !routes[route] {
				t.Errorf("contract route %q missing from plugin.json", route)
			}
		}
	}
	if settings != 3 || tracked != 9 {
		t.Errorf("rows checked: %d settings, %d routes; want 3 and 9", settings, tracked)
	}
	for _, name := range []string{"free_first_entry", "stripe_tax", "stripe_invoices"} {
		p, ok := m.Settings.Properties[name]
		if !ok {
			t.Errorf("setting %s missing", name)
			continue
		}
		if p.Type != "boolean" || p.Default != false {
			t.Errorf("setting %s is %v default %v, want a boolean that defaults to false", name, p.Type, p.Default)
		}
	}
}

func TestCreditsContractNames(t *testing.T) {
	if _, err := os.Stat("migrations/107_credits.sql"); err != nil {
		t.Errorf("migration 107_credits.sql: %v", err)
	}
	contract := readFile(t, "CONTRACT.md")
	for _, key := range []string{"`107_credits.sql`", "`lst_credits`", "`credit_id`", "`lcr-<id>`", "`remove_credits`", "`feature`", "`kind` value `credits`", "`entry_featuring`", "`no_feature_credit`"} {
		if !strings.Contains(contract, key) {
			t.Errorf("CONTRACT section 25 lacks %s", key)
		}
	}
	if !strings.Contains(readFile(t, "entry_actions.go"), `action != "feature"`) {
		t.Error("entryAction does not handle the action feature")
	}
	if strings.Contains(contract, "charge.refunded") {
		t.Error("CONTRACT mentions charge.refunded")
	}
}
