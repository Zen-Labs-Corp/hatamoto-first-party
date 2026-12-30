package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestReadmeSections(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, h := range []string{"Use", "Enquiries", "Search", "Map", "Alerts", "Contributors", "Responses", "Builder sources", "Payment estimate", "Structured data", "Mail", "Settings", "Permissions", "Data kept", "Index updates", "Inventory", "Limits", "Contract", "Build", "License"} {
		if !strings.Contains(readme, "\n## "+h+"\n") {
			t.Errorf("README has no %q section", h)
		}
	}
	for _, bad := range []string{"03:00", "nightly", "reply" + "_to"} {
		if strings.Contains(readme, bad) {
			t.Errorf("README mentions %q", bad)
		}
	}
}

// Every permission is explained in the README.
func TestReadmeExplainsPermissions(t *testing.T) {
	m := loadManifest(t)
	if len(m.Permissions) != 12 {
		t.Fatalf("permissions = %v, want 12", m.Permissions)
	}
	_, after, ok := strings.Cut(readFile(t, "README.md"), "## Permissions")
	if !ok {
		t.Fatal("README has no Permissions section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	for _, p := range m.Permissions {
		if !strings.Contains(section, "- `"+p+"`") {
			t.Errorf("README Permissions does not explain %s", p)
		}
	}
}

// Every setting is in the README table.
func TestReadmeListsSettings(t *testing.T) {
	m := loadManifest(t)
	_, after, ok := strings.Cut(readFile(t, "README.md"), "## Settings")
	if !ok {
		t.Fatal("README has no Settings section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	for key := range m.Settings.Properties {
		if !strings.Contains(section, "| `"+key+"` |") {
			t.Errorf("README Settings does not list %s", key)
		}
	}
}

// Data kept names every column of lst_enquiries.
func TestReadmeExplainsEnquiryColumns(t *testing.T) {
	sql, err := os.ReadFile("migrations/003_enquiries.sql")
	if err != nil {
		t.Fatal(err)
	}
	body := regexp.MustCompile(`(?s)CREATE TABLE lst_enquiries \((.*?)\);`).FindStringSubmatch(string(sql))
	if body == nil {
		t.Fatal("no lst_enquiries table in 003_enquiries.sql")
	}
	_, after, ok := strings.Cut(readFile(t, "README.md"), "\n## Data kept\n")
	if !ok {
		t.Fatal("README has no Data kept section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	cols := 0
	for _, line := range strings.Split(body[1], "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		cols++
		if !strings.Contains(section, "`"+f[0]+"`") {
			t.Errorf("README Data kept does not explain the column %s", f[0])
		}
	}
	if cols != 15 {
		t.Errorf("columns parsed = %d, want 15", cols)
	}
}

// Data kept names every column of lst_alerts, lst_alert_sends and lst_alert_limits,
// and the two status columns added to lst_entries.
func TestReadmeExplainsAlertColumns(t *testing.T) {
	sql, err := os.ReadFile("migrations/004_alerts.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(readFile(t, "README.md"), "\n## Data kept\n")
	if !ok {
		t.Fatal("README has no Data kept section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	cols := 0
	for _, table := range []string{"lst_alerts", "lst_alert_sends", "lst_alert_limits"} {
		body := regexp.MustCompile(`(?s)CREATE TABLE ` + table + ` \((.*?)\n\);`).FindStringSubmatch(string(sql))
		if body == nil {
			t.Fatalf("no %s table in 004_alerts.sql", table)
		}
		for _, line := range strings.Split(body[1], "\n") {
			f := strings.Fields(line)
			if len(f) == 0 || f[0] == "PRIMARY" {
				continue
			}
			cols++
			if !strings.Contains(section, "`"+strings.TrimSuffix(f[0], ",")+"`") {
				t.Errorf("README Data kept does not explain %s.%s", table, f[0])
			}
		}
	}
	if cols != 15+3+4 {
		t.Errorf("columns parsed = %d, want 22", cols)
	}
	for _, col := range []string{"previous_status", "status_changed_at", "refs", "ancestors", "rating_avg", "rating_count", "claimed", "search_text", "ld"} {
		if !strings.Contains(section, "`"+col+"`") {
			t.Errorf("README Data kept does not explain lst_entries.%s", col)
		}
	}
	for _, word := range []string{"7 days", "12 months", "14 days", "400 days", "two days"} {
		if !strings.Contains(section, word) {
			t.Errorf("README Data kept does not state the retention %q", word)
		}
	}
}

// Data kept names every column of the six contributor tables of migration 102
// under the table's own paragraph, and states each retention in words.
func TestReadmeExplainsContributorColumns(t *testing.T) {
	sql, err := os.ReadFile("migrations/102_contributors.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(readFile(t, "README.md"), "\n## Data kept\n")
	if !ok {
		t.Fatal("README has no Data kept section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	tables := []string{"lst_contributors", "lst_signin_tokens", "lst_sessions", "lst_claims", "lst_claim_notes", "lst_claim_codes"}
	cols := 0
	for i, table := range tables {
		start := strings.Index(section, "The table `"+table+"` ")
		if start < 0 {
			t.Fatalf("README Data kept has no paragraph for %s", table)
		}
		block := section[start:]
		if i+1 < len(tables) {
			if end := strings.Index(block, "The table `"+tables[i+1]+"` "); end > 0 {
				block = block[:end]
			}
		} else if end := strings.Index(block, "\nRetention of contributor data"); end > 0 {
			block = block[:end]
		}
		if !strings.Contains(section, "| `"+table+"` |") {
			t.Errorf("README retention table has no row for %s", table)
		}
		body := regexp.MustCompile(`(?s)CREATE TABLE ` + table + ` \((.*?)\n\);`).FindStringSubmatch(string(sql))
		if body == nil {
			t.Fatalf("no %s table in 102_contributors.sql", table)
		}
		for _, line := range strings.Split(body[1], "\n") {
			f := strings.Fields(line)
			if len(f) == 0 || f[0] == "PRIMARY" || f[0] == "CHECK" {
				continue
			}
			cols++
			if !strings.Contains(block, "- `"+strings.TrimSuffix(f[0], ",")+"`") && !strings.Contains(block, "`"+strings.TrimSuffix(f[0], ",")+"`, ") && !strings.Contains(block, ", `"+strings.TrimSuffix(f[0], ",")+"`") {
				t.Errorf("README Data kept does not explain %s.%s", table, f[0])
			}
		}
	}
	if cols != 5+7+5+14+3+4 {
		t.Errorf("columns parsed = %d, want 38", cols)
	}
	for _, word := range []string{"| Table | Holds | Why | Kept |", "24 hours", "30 days", "session_days", "data.seal", "contributors, contact, owner or none"} {
		if !strings.Contains(section, word) {
			t.Errorf("README Data kept lacks %q", word)
		}
	}
}

// The README explains client.key and lists the alert settings in the Alerts
// section's words.
func TestReadmeAndChangelogCoverAlerts(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, key := range []string{"alerts_path", "alert_frequency", "alerts_digest_per_run", "alerts_per_visitor_day", "alerts_per_network_day", "client.key", "List-Unsubscribe"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README does not mention %s", key)
		}
	}
}

// The 0.6.0 release is described: version, changelog, the new permission,
// settings, sources and the estimate wording.
func TestReadmeAndChangelogCoverBlocks(t *testing.T) {
	log := readFile(t, "CHANGELOG.md")
	if !strings.Contains(log, "\n## 0.6.0\n") {
		t.Error("CHANGELOG has no 0.6.0 entry")
	}
	for _, key := range []string{"builder.data", "payment_deposit_percent", "payment_rate_percent", "payment_years", "GET /payment", "payment"} {
		if !strings.Contains(log, key) {
			t.Errorf("CHANGELOG 0.6.0 does not mention %s", key)
		}
	}
	readme := readFile(t, "README.md")
	for _, key := range []string{"builder.data", "payment_deposit_percent", "ext.listings.similar", "estimate only, not advice", "RealEstateListing"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README does not mention %s", key)
		}
	}
	if !strings.Contains(readFile(t, "CONTRACT.md"), "\n## 16. Blocks additions\n") {
		t.Error("CONTRACT has no section 16")
	}
}

// The 0.7.0 release is described: version, changelog, props, markup and kv keys.
func TestReadmeAndChangelogCoverFacets(t *testing.T) {
	if m := loadManifest(t); m.Version != "0.10.0" && m.Version != "0.11.0" && m.Version != "0.12.0" && m.Version != "0.13.0" && m.Version != "0.14.0" && m.Version != "0.14.1" && m.Version != "0.15.0" && m.Version != "0.16.0" && m.Version != "0.16.1" && m.Version != "0.16.2" && m.Version != "0.16.3" && m.Version != "0.16.4" && m.Version != "0.17.0" && m.Version != "0.18.4" && m.Version != "0.18.3" && m.Version != "0.18.2" && m.Version != "0.18.1" && m.Version != "0.18.0" {
		t.Fatalf("version = %s", m.Version)
	}
	log := readFile(t, "CHANGELOG.md")
	if !strings.Contains(log, "\n## 0.7.0\n") {
		t.Error("CHANGELOG has no 0.7.0 entry")
	}
	for _, key := range []string{"depends_on", "auto", "max"} {
		if !strings.Contains(log, key) {
			t.Errorf("CHANGELOG 0.7.0 does not mention %s", key)
		}
	}
	readme := readFile(t, "README.md")
	for _, key := range []string{"depends_on", "data-parent", "index_version", "facets_"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README does not mention %s", key)
		}
	}
	if !strings.Contains(readFile(t, "CONTRACT.md"), "\n## 17. Facets additions\n") {
		t.Error("CONTRACT has no section 17")
	}
}

// The 0.8.0 release is described: version, changelog, settings, func and mode.
func TestReadmeAndChangelogCoverFormsCredit(t *testing.T) {
	if m := loadManifest(t); m.Version != "0.10.0" && m.Version != "0.11.0" && m.Version != "0.12.0" && m.Version != "0.13.0" && m.Version != "0.14.0" && m.Version != "0.14.1" && m.Version != "0.15.0" && m.Version != "0.16.0" && m.Version != "0.16.1" && m.Version != "0.16.2" && m.Version != "0.16.3" && m.Version != "0.16.4" && m.Version != "0.17.0" && m.Version != "0.18.4" && m.Version != "0.18.3" && m.Version != "0.18.2" && m.Version != "0.18.1" && m.Version != "0.18.0" {
		t.Fatalf("version = %s", m.Version)
	}
	log := readFile(t, "CHANGELOG.md")
	if !strings.Contains(log, "\n## 0.8.0\n") {
		t.Error("CHANGELOG has no 0.8.0 entry")
	}
	readme := readFile(t, "README.md")
	for _, key := range []string{"listing-", "reply_finance", "credit_apr", "credit_statement", "disclosure"} {
		if !strings.Contains(log, key) {
			t.Errorf("CHANGELOG does not mention %s", key)
		}
		if !strings.Contains(readme, key) {
			t.Errorf("README does not mention %s", key)
		}
	}
	if !strings.Contains(readFile(t, "CONTRACT.md"), "\n## 18. Forms and credit additions\n") {
		t.Error("CONTRACT has no section 18")
	}
}

// The 0.9.0 release is described: version, changelog and the README sections of
// contributors, with the cookie, settings, job and migration named.
func TestReadmeAndChangelogCoverContributors(t *testing.T) {
	if m := loadManifest(t); m.Version != "0.10.0" && m.Version != "0.11.0" && m.Version != "0.12.0" && m.Version != "0.13.0" && m.Version != "0.14.0" && m.Version != "0.14.1" && m.Version != "0.15.0" && m.Version != "0.16.0" && m.Version != "0.16.1" && m.Version != "0.16.2" && m.Version != "0.16.3" && m.Version != "0.16.4" && m.Version != "0.17.0" && m.Version != "0.18.4" && m.Version != "0.18.3" && m.Version != "0.18.2" && m.Version != "0.18.1" && m.Version != "0.18.0" {
		t.Fatalf("version = %s", m.Version)
	}
	log := readFile(t, "CHANGELOG.md")
	if !strings.Contains(log, "\n## 0.9.0\n") {
		t.Error("CHANGELOG has no 0.9.0 entry")
	}
	for _, key := range []string{"contributor_dashboard", "claimed", "claim_badge", "`sid`", "signin_minutes", "session_days", "claim_max_managers", "claim_code_minutes", "claim_code_tries", "claim_auto_approve", "claim_refused_domains", "`contributors`", "migrations `102`", "golang.org/x/net", "No new permission."} {
		if !strings.Contains(log, key) {
			t.Errorf("CHANGELOG does not mention %s", key)
		}
	}
	readme := readFile(t, "README.md")
	for _, key := range []string{"contributor_dashboard", "claim_badge", "hmp_listings_sid", "claim_refused_domains", "Sign out everywhere", "/claim?t=", "10 per visitor"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README does not mention %s", key)
		}
	}
	contract := readFile(t, "CONTRACT.md")
	if !strings.Contains(contract, "\n## 20. Contributors and claims\n") || !strings.Contains(contract, "POST /c/link") {
		t.Error("CONTRACT has no section 20")
	}
}

// The README explains every column of the suggestion tables and their
// retention.
func TestReadmeExplainsSuggestionColumns(t *testing.T) {
	sql, err := os.ReadFile("migrations/103_suggestions.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(readFile(t, "README.md"), "\n## Data kept\n")
	if !ok {
		t.Fatal("README has no Data kept section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	retention := strings.Index(section, "Retention of contributor data")
	if retention < 0 {
		t.Fatal("README Data kept has no retention paragraph for contributor data")
	}
	tables := []string{"lst_suggestions", "lst_submissions"}
	cols := 0
	for i, table := range tables {
		start := strings.Index(section, "The table `"+table+"` ")
		if start < 0 || start < retention {
			t.Fatalf("README Data kept has no paragraph for %s after the contributor retention paragraph", table)
		}
		block := section[start:]
		if i+1 < len(tables) {
			block, _, _ = strings.Cut(block, "The table `"+tables[i+1]+"` ")
		} else {
			block, _, _ = strings.Cut(block, "\n| Table |")
		}
		if !strings.Contains(section, "| `"+table+"` |") {
			t.Errorf("README retention table has no row for %s", table)
		}
		body := regexp.MustCompile(`(?s)CREATE TABLE ` + table + ` \((.*?)\n\);`).FindStringSubmatch(string(sql))
		if body == nil {
			t.Fatalf("no %s table in 103_suggestions.sql", table)
		}
		for _, line := range strings.Split(body[1], "\n") {
			f := strings.Fields(line)
			if len(f) == 0 || f[0] == "PRIMARY" || f[0] == "CHECK" {
				continue
			}
			col := strings.TrimSuffix(f[0], ",")
			cols++
			if !strings.Contains(block, "`"+col+"`") {
				t.Errorf("README Data kept does not explain %s.%s", table, col)
			}
		}
	}
	if cols != 9+13 {
		t.Errorf("columns parsed = %d, want 22", cols)
	}
	for _, word := range []string{"90 days", "30 days", "never stored"} {
		if !strings.Contains(section, word) {
			t.Errorf("README Data kept lacks %q", word)
		}
	}
}

func TestReadmeAndChangelogCoverSuggestions(t *testing.T) {
	if m := loadManifest(t); m.Version != "0.10.0" && m.Version != "0.11.0" && m.Version != "0.12.0" && m.Version != "0.13.0" && m.Version != "0.14.0" && m.Version != "0.14.1" && m.Version != "0.15.0" && m.Version != "0.16.0" && m.Version != "0.16.1" && m.Version != "0.16.2" && m.Version != "0.16.3" && m.Version != "0.16.4" && m.Version != "0.17.0" && m.Version != "0.18.4" && m.Version != "0.18.3" && m.Version != "0.18.2" && m.Version != "0.18.1" && m.Version != "0.18.0" {
		t.Fatalf("version = %s", m.Version)
	}
	log := readFile(t, "CHANGELOG.md")
	for _, key := range []string{"suggest_fields", "listing_submit", "stage_suggestion", "`103`"} {
		if !strings.Contains(log, key) {
			t.Errorf("CHANGELOG does not mention %s", key)
		}
	}
	readme := readFile(t, "README.md")
	for _, key := range []string{"Mark declined", "Open in editor", "Suggested by"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README does not mention %s", key)
		}
	}
	if !strings.Contains(readFile(t, "CONTRACT.md"), "\n## 21. Suggested edits and new entries\n") {
		t.Error("CONTRACT has no section 21")
	}
}

// The README explains every column of the placement tables and their
// retention.
func TestReadmeExplainsPlacementColumns(t *testing.T) {
	sql, err := os.ReadFile("migrations/105_placements.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(readFile(t, "README.md"), "\n## Data kept\n")
	if !ok {
		t.Fatal("README has no Data kept section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	tables := []string{"lst_plans", "lst_placements", "lst_stripe_events"}
	cols := 0
	for i, table := range tables {
		start := strings.Index(section, "The table `"+table+"` ")
		if start < 0 {
			t.Fatalf("README Data kept has no paragraph for %s", table)
		}
		block := section[start:]
		if i+1 < len(tables) {
			block, _, _ = strings.Cut(block, "The table `"+tables[i+1]+"` ")
		} else {
			block, _, _ = strings.Cut(block, "\n| Table |")
		}
		if !strings.Contains(section, "| `"+table+"` |") {
			t.Errorf("README retention table has no row for %s", table)
		}
		body := regexp.MustCompile(`(?s)CREATE TABLE ` + table + ` \((.*?)\n\);`).FindStringSubmatch(string(sql))
		if body == nil {
			t.Fatalf("no %s table in 105_placements.sql", table)
		}
		for _, line := range strings.Split(body[1], "\n") {
			f := strings.Fields(line)
			if len(f) == 0 || f[0] == "PRIMARY" || f[0] == "CHECK" {
				continue
			}
			col := strings.TrimSuffix(f[0], ",")
			cols++
			if !strings.Contains(block, "`"+col+"`") {
				t.Errorf("README Data kept does not explain %s.%s", table, col)
			}
		}
	}
	if cols != 12+20+4 {
		t.Errorf("columns parsed = %d, want 36", cols)
	}
	for _, word := range []string{"7 years", "90 days", "no card data", "Card details never reach"} {
		if !strings.Contains(readFile(t, "README.md"), word) {
			t.Errorf("README lacks %q", word)
		}
	}
}

func TestReadmeAndChangelogCoverPlacements(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, key := range []string{"\n## Paid placements\n", "Featured · paid placement", "/p/listings/stripe/webhook", "checkout.session.async_payment_failed", "text.ranking_path", "Stripe test mode is on", "`placement`"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README lacks %q", key)
		}
	}
	log, _, _ := strings.Cut(readFile(t, "CHANGELOG.md"), "\n## 0.9.0")
	if !strings.Contains(log, "## 0.10.0") || !strings.Contains(strings.ToLower(log), "paid placements") {
		t.Error("CHANGELOG 0.10.0 does not mention paid placements")
	}
	for _, key := range []string{"api.stripe.com", "stripe-signature", "placed_first", "`105`", "placements"} {
		if !strings.Contains(log, key) {
			t.Errorf("CHANGELOG 0.10.0 lacks %q", key)
		}
	}
	if !strings.Contains(readFile(t, "CONTRACT.md"), "\n## 22. Paid placements\n") {
		t.Error("CONTRACT has no section 22")
	}
}

// The 0.11.0 release is described: version, changelog and the README sections
// of reviews, with the jobs, funcs, sections, routes and migration named.
func TestReadmeAndChangelogCoverReviews(t *testing.T) {
	if m := loadManifest(t); m.Version != "0.11.0" && m.Version != "0.12.0" && m.Version != "0.13.0" && m.Version != "0.14.0" && m.Version != "0.14.1" && m.Version != "0.15.0" && m.Version != "0.16.0" && m.Version != "0.16.1" && m.Version != "0.16.2" && m.Version != "0.16.3" && m.Version != "0.16.4" && m.Version != "0.17.0" && m.Version != "0.18.4" && m.Version != "0.18.3" && m.Version != "0.18.2" && m.Version != "0.18.1" && m.Version != "0.18.0" {
		t.Fatalf("version = %s", m.Version)
	}
	log := readFile(t, "CHANGELOG.md")
	if !strings.Contains(log, "\n## 0.11.0\n") {
		t.Error("CHANGELOG has no 0.11.0 entry")
	}
	for _, key := range []string{"review_hold", "review_min_chars", "review_max_chars", "review_confirm_hours", "reviews_per_visitor_day", "rating_avg", "rating_count", "aggregateRating", "`review`", "`rating`", "`reviews`", "listing_reviews", "`reviews` (every hour)", "10 new routes", "Adds migration `104`.", "No new permission."} {
		if !strings.Contains(log, key) {
			t.Errorf("CHANGELOG does not mention %s", key)
		}
	}
	readme := readFile(t, "README.md")
	for _, key := range []string{"## Reviews", "listing_reviews", "confirm link", "manage link", "review_hold", "Only the site owner removes", "review_dash_path", "lst_reviews", "56 KiB", "`rating <entry id>`"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README does not mention %s", key)
		}
	}
	contract := readFile(t, "CONTRACT.md")
	if !strings.Contains(contract, "\n## 23. Reviews and reports\n") || !strings.Contains(contract, "POST /r/new") {
		t.Error("CONTRACT has no section 23")
	}
}

// Data kept names every column of the four review tables of migration 104
// under the table's own paragraph.
func TestReadmeExplainsReviewColumns(t *testing.T) {
	sql, err := os.ReadFile("migrations/104_reviews.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(readFile(t, "README.md"), "\n## Data kept\n")
	if !ok {
		t.Fatal("README has no Data kept section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	tables := []string{"lst_reviews", "lst_review_replies", "lst_review_reports", "lst_review_limits"}
	cols := 0
	for i, table := range tables {
		start := strings.Index(section, "The table `"+table+"` ")
		if start < 0 {
			t.Fatalf("README Data kept has no paragraph for %s", table)
		}
		block := section[start:]
		if i+1 < len(tables) {
			if end := strings.Index(block, "The table `"+tables[i+1]+"` "); end > 0 {
				block = block[:end]
			}
		} else if end := strings.Index(block, "\nRetention of review data"); end > 0 {
			block = block[:end]
		}
		body := regexp.MustCompile(`(?s)CREATE TABLE ` + table + ` \((.*?)\n\);`).FindStringSubmatch(string(sql))
		if body == nil {
			t.Fatalf("no %s table in 104_reviews.sql", table)
		}
		for _, line := range strings.Split(body[1], "\n") {
			f := strings.Fields(line)
			if len(f) == 0 || f[0] == "PRIMARY" || f[0] == "CHECK" {
				continue
			}
			cols++
			col := strings.TrimSuffix(f[0], ",")
			if !strings.Contains(block, "`"+col+"`") {
				t.Errorf("README Data kept does not explain %s.%s", table, col)
			}
		}
	}
	if cols != 18+5+12+4 {
		t.Errorf("columns parsed = %d, want 39", cols)
	}
	for _, word := range []string{"7 days", "12 months", "2 days", "never shown"} {
		if !strings.Contains(section, word) {
			t.Errorf("README Data kept lacks %q", word)
		}
	}
}

// Data kept names every column of the two post tables of migration 106 under
// the table's own paragraph, and last_active_at under the contributors one.
func TestReadmeExplainsPendingColumns(t *testing.T) {
	sql, err := os.ReadFile("migrations/106_entry_expiry.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(readFile(t, "README.md"), "\n## Data kept\n")
	if !ok {
		t.Fatal("README has no Data kept section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	tables := []string{"lst_pending", "lst_entry_expiry"}
	cols := 0
	for i, table := range tables {
		start := strings.Index(section, "The table `"+table+"` ")
		if start < 0 {
			t.Fatalf("README Data kept has no paragraph for %s", table)
		}
		block := section[start:]
		if i+1 < len(tables) {
			if end := strings.Index(block, "The table `"+tables[i+1]+"` "); end > 0 {
				block = block[:end]
			}
		} else if end := strings.Index(block, "\n\n"); end > 0 {
			// the paragraph and its list end at the first blank line after the list
			if list := strings.Index(block, "\n- "); list > 0 {
				if e2 := strings.Index(block[list:], "\n\n"); e2 > 0 {
					block = block[:list+e2]
				}
			}
		}
		if !strings.Contains(section, "| `"+table+"` |") {
			t.Errorf("README retention table has no row for %s", table)
		}
		body := regexp.MustCompile(`(?s)CREATE TABLE ` + table + ` \((.*?)\n\);`).FindStringSubmatch(string(sql))
		if body == nil {
			t.Fatalf("no %s table in 106_entry_expiry.sql", table)
		}
		for _, line := range strings.Split(body[1], "\n") {
			f := strings.Fields(line)
			if len(f) == 0 || f[0] == "PRIMARY" || f[0] == "CHECK" {
				continue
			}
			cols++
			if col := strings.TrimSuffix(f[0], ","); !strings.Contains(block, "`"+col+"`") {
				t.Errorf("README Data kept does not explain %s.%s", table, col)
			}
		}
	}
	if cols != 16+7 {
		t.Errorf("columns parsed = %d, want 23", cols)
	}
	if !strings.Contains(section, "`last_active_at`") {
		t.Error("README Data kept does not explain lst_contributors.last_active_at")
	}
	for _, word := range []string{"holds no contributor", "7 days", "24 months", "contributor_retention_months"} {
		if !strings.Contains(section, word) {
			t.Errorf("README Data kept lacks %q", word)
		}
	}
}

// The 0.13.0 release is described: version, changelog, README and contract
// section 24 name the route, settings, jobs, run and migration.
func TestReadmeAndChangelogCoverPosts(t *testing.T) {
	if m := loadManifest(t); m.Version != "0.13.0" && m.Version != "0.14.0" && m.Version != "0.14.1" && m.Version != "0.15.0" && m.Version != "0.16.0" && m.Version != "0.16.1" && m.Version != "0.16.2" && m.Version != "0.16.3" && m.Version != "0.16.4" && m.Version != "0.17.0" && m.Version != "0.18.4" && m.Version != "0.18.3" && m.Version != "0.18.2" && m.Version != "0.18.1" && m.Version != "0.18.0" {
		t.Fatalf("version = %s", m.Version)
	}
	log := readFile(t, "CHANGELOG.md")
	if !strings.Contains(log, "\n## 0.13.0\n") {
		t.Error("CHANGELOG has no 0.13.0 entry")
	}
	for _, key := range []string{"`POST /c/entry/{id}/{action}`", "submit_hold", "contributor_retention_months", "`pending` (every minute)", "`publish_entries`", "cron `publish`", "`106_entry_expiry.sql`", "No new permission."} {
		if !strings.Contains(log, key) {
			t.Errorf("CHANGELOG does not mention %s", key)
		}
	}
	readme := readFile(t, "README.md")
	for _, key := range []string{"Posting entries", "Waiting for you", "Automatic updates", "submit_hold", "contributor_retention_months", "lst_pending", "lst_entry_expiry", "12,000 bytes", "55 creates", "190 updates"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README does not mention %s", key)
		}
	}
	contract := readFile(t, "CONTRACT.md")
	for _, key := range []string{"\n## 24. Contributors' entries\n", "`POST /c/entry/{id}/{action}`", "`publish_entries`", "`106_entry_expiry.sql`", "`submit_hold`"} {
		if !strings.Contains(contract, key) {
			t.Errorf("CONTRACT section 24 lacks %s", key)
		}
	}
}

// The README names the host the automatic publish needs.
func TestReadmeNamesTheMinimumHostForAutoPublish(t *testing.T) {
	if !strings.Contains(readFile(t, "README.md"), "`read_store` (SDK 0.34 or newer)") {
		t.Error("README does not name the host that honours read_store")
	}
}

func TestReadmeExplainsLedgerColumns(t *testing.T) {
	sql, err := os.ReadFile("migrations/107_credits.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(readFile(t, "README.md"), "\n## Data kept\n")
	if !ok {
		t.Fatal("README has no Data kept section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	tables := []string{"lst_credit_plans", "lst_credits"}
	cols := 0
	for i, table := range tables {
		start := strings.Index(section, "The table `"+table+"` ")
		if start < 0 {
			t.Fatalf("README Data kept has no paragraph for %s", table)
		}
		block := section[start:]
		if i+1 < len(tables) {
			block, _, _ = strings.Cut(block, "The table `"+tables[i+1]+"` ")
		} else {
			block, _, _ = strings.Cut(block, "\n| Table |")
		}
		if !strings.Contains(section, "| `"+table+"` |") {
			t.Errorf("README retention table has no row for %s", table)
		}
		body := regexp.MustCompile(`(?s)CREATE TABLE ` + table + ` \((.*?)\n\);`).FindStringSubmatch(string(sql))
		if body == nil {
			t.Fatalf("no %s table in 107_credits.sql", table)
		}
		for _, line := range strings.Split(body[1], "\n") {
			f := strings.Fields(line)
			if len(f) == 0 || f[0] == "PRIMARY" || f[0] == "CHECK" || f[0] == "CONSTRAINT" {
				continue
			}
			col := strings.TrimSuffix(f[0], ",")
			cols++
			if !strings.Contains(block, "`"+col+"`") {
				t.Errorf("README Data kept does not explain %s.%s", table, col)
			}
		}
	}
	if cols != 12+28 {
		t.Errorf("columns parsed = %d, want 40", cols)
	}
	for _, word := range []string{"7 years", "no card data", "no billing address", "no email address", "12 months"} {
		if !strings.Contains(section, word) {
			t.Errorf("README Data kept lacks %q", word)
		}
	}
}

// The 0.14.0 release is described: version, changelog, README and contract
// section 25 name the settings, the block, the migration and the missing route.
func TestReadmeAndChangelogCoverCredits(t *testing.T) {
	if m := loadManifest(t); m.Version != "0.14.0" && m.Version != "0.14.1" && m.Version != "0.15.0" && m.Version != "0.16.0" && m.Version != "0.16.1" && m.Version != "0.16.2" && m.Version != "0.16.3" && m.Version != "0.16.4" && m.Version != "0.17.0" && m.Version != "0.18.4" && m.Version != "0.18.3" && m.Version != "0.18.2" && m.Version != "0.18.1" && m.Version != "0.18.0" {
		t.Fatalf("version = %s", m.Version)
	}
	log, _, _ := strings.Cut(readFile(t, "CHANGELOG.md"), "\n## 0.13.0")
	if !strings.Contains(log, "## 0.14.0\n") {
		t.Error("CHANGELOG has no 0.14.0 entry")
	}
	for _, key := range []string{"free_first_entry", "stripe_tax", "stripe_invoices", "No new route.", "`107_credits.sql`", "No new permission.", "`kind` set to `credits`", "Refunds stay in Stripe"} {
		if !strings.Contains(log, key) {
			t.Errorf("CHANGELOG 0.14.0 lacks %q", key)
		}
	}
	readme := readFile(t, "README.md")
	for _, key := range []string{"\n## Credit plans\n", "free_first_entry", "stripe_tax", "stripe_invoices", "Remove credits", "Credits and sales", "lst_credits", "checkout.session.expired", "Refunds happen in Stripe"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README lacks %q", key)
		}
	}
	if strings.Contains(readme+log, "charge.refunded") {
		t.Error("the docs mention charge.refunded")
	}
}

// The 0.14.1 release is described: changelog and README.
func TestRelease0141(t *testing.T) {
	if m := loadManifest(t); m.Version != "0.14.1" && m.Version != "0.15.0" && m.Version != "0.16.0" && m.Version != "0.16.1" && m.Version != "0.16.2" && m.Version != "0.16.3" && m.Version != "0.16.4" && m.Version != "0.17.0" && m.Version != "0.18.4" && m.Version != "0.18.3" && m.Version != "0.18.2" && m.Version != "0.18.1" && m.Version != "0.18.0" {
		t.Fatalf("version = %s", m.Version)
	}
	log := readFile(t, "CHANGELOG.md")
	if !strings.Contains(log, "## 0.14.1\n") {
		t.Fatal("CHANGELOG has no 0.14.1 entry")
	}
	for _, key := range []string{"page_path_prefixes", "claim", "ranking_path"} {
		if !strings.Contains(log, key) {
			t.Errorf("CHANGELOG 0.14.1 lacks %q", key)
		}
	}
	readme := readFile(t, "README.md")
	for _, key := range []string{"page_path_prefixes", "/review-policy"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README lacks %q", key)
		}
	}
}

// Data kept names every column of the three tables of migration 108 under the
// table's own paragraph and has a retention row for each.
func TestReadmeExplainsResponseColumns(t *testing.T) {
	sql, err := os.ReadFile("migrations/108_responses.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(readFile(t, "README.md"), "\n## Data kept\n")
	if !ok {
		t.Fatal("README has no Data kept section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	tables := []string{"lst_responses", "lst_out_clicks", "lst_digest_prefs"}
	cols := 0
	for i, table := range tables {
		start := strings.Index(section, "The table `"+table+"` ")
		if start < 0 {
			t.Fatalf("README Data kept has no paragraph for %s", table)
		}
		block := section[start:]
		if i+1 < len(tables) {
			block, _, _ = strings.Cut(block, "The table `"+tables[i+1]+"` ")
		} else {
			block, _, _ = strings.Cut(block, "\n| Table |")
		}
		if !strings.Contains(section, "| `"+table+"` |") {
			t.Errorf("README retention table has no row for %s", table)
		}
		body := regexp.MustCompile(`(?s)CREATE TABLE ` + table + ` \((.*?)\);\n`).FindStringSubmatch(string(sql))
		if body == nil {
			t.Fatalf("no %s table in 108_responses.sql", table)
		}
		for _, line := range strings.Split(body[1], "\n") {
			f := strings.Fields(line)
			if len(f) == 0 || f[0] == "PRIMARY" || f[0] == "CHECK" || f[0] == "CONSTRAINT" {
				continue
			}
			cols++
			if col := strings.TrimSuffix(f[0], ","); !strings.Contains(block, "`"+col+"`") {
				t.Errorf("README Data kept does not explain %s.%s", table, col)
			}
		}
	}
	if cols != 12+3+5 {
		t.Errorf("columns parsed = %d, want 20", cols)
	}
	for _, word := range []string{"no applicant name", "core submission", "no visitor data", "within a day of the core purge"} {
		if !strings.Contains(section, word) {
			t.Errorf("README Data kept lacks %q", word)
		}
	}
}

// The 0.15.0 release is described: the permission text, the settings, the
// cron job, the routes and the migration in the README, CHANGELOG and CONTRACT.
func TestReadmeAndChangelogCoverResponses(t *testing.T) {
	if m := loadManifest(t); m.Version != "0.15.0" && m.Version != "0.16.0" && m.Version != "0.16.1" && m.Version != "0.16.2" && m.Version != "0.16.3" && m.Version != "0.16.4" && m.Version != "0.17.0" && m.Version != "0.18.4" && m.Version != "0.18.3" && m.Version != "0.18.2" && m.Version != "0.18.1" && m.Version != "0.18.0" {
		t.Fatalf("version = %s", m.Version)
	}
	log, _, _ := strings.Cut(readFile(t, "CHANGELOG.md"), "\n## 0.14.1")
	for _, key := range []string{"## 0.15.0\n", "`forms.files.link` (re-grant)", "response_digest_default", "response_decline_text", "`responses` (every hour)", "`GET /out/{entry}`", "`108_responses.sql`", "every 8 hours"} {
		if !strings.Contains(log, key) {
			t.Errorf("CHANGELOG 0.15.0 lacks %q", key)
		}
	}
	readme := readFile(t, "README.md")
	for _, key := range []string{"Send the person who posted an entry a link to the file uploaded with a response to it. Each link expires after 7 days; every link and download is logged on the submission.", "Existing installs must grant it again.", "response_digest_default", "response_decline_text", "every 8 hours"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README lacks %q", key)
		}
	}
	contract := readFile(t, "CONTRACT.md")
	for _, key := range []string{"\n## 26. Responses\n", "| `forms.files.link` | permission |", "`POST /c/responses/{id}/{action}`", "`GET /c/responses.csv`", "`GET /out/{entry}`", "cron `responses`", "`108_responses.sql`", "`response_digest_default`"} {
		if !strings.Contains(contract, key) {
			t.Errorf("CONTRACT lacks %q", key)
		}
	}
}

// The 0.16.0 release is described: the filter kinds, the feed route and the
// structured data profile in the CHANGELOG, README and CONTRACT.
func TestReadmeAndChangelogCoverSearchFit(t *testing.T) {
	if m := loadManifest(t); m.Version != "0.16.0" && m.Version != "0.16.1" && m.Version != "0.16.2" && m.Version != "0.16.3" && m.Version != "0.16.4" && m.Version != "0.17.0" && m.Version != "0.18.4" && m.Version != "0.18.3" && m.Version != "0.18.2" && m.Version != "0.18.1" && m.Version != "0.18.0" {
		t.Fatalf("version = %s", m.Version)
	}
	log, _, _ := strings.Cut(readFile(t, "CHANGELOG.md"), "\n## 0.15.0")
	for _, key := range []string{"## 0.16.0\n", "`within_days`", "`range_at_least`", "`multi`", "`GET /feed?s=<token>`", "`JobPosting`", "`WebPage`", "No new permission, setting, query key, cookie or migration"} {
		if !strings.Contains(log, key) {
			t.Errorf("CHANGELOG 0.16.0 lacks %q", key)
		}
	}
	readme := readFile(t, "README.md")
	for _, key := range []string{"`within_days`", "`range_at_least`", "`attr_max`", "`multi`", "\n## Feed\n", "/p/listings/feed?s=", "**Type profiles.**", "TELECOMMUTE"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README lacks %q", key)
		}
	}
	contract := readFile(t, "CONTRACT.md")
	for _, key := range []string{"\n## 27. Search fit and feed\n", "The manifest has 61 routes after this part (60 before).", "The manifest has 80 settings after this part (no new setting).", "query keys 16 of 16", "`GET /feed`", "filter kind `within_days`", "filter kind `range_at_least`", "filter kind `multi`", "### Structured data type profiles"} {
		if !strings.Contains(contract, key) {
			t.Errorf("CONTRACT lacks %q", key)
		}
	}
}

// The 0.16.1 release is described: the alert links, the one-click route, the
// no_address message and the alert_all word.
func TestReadmeAndContractCoverAlertLinks(t *testing.T) {
	readme, contract := readFile(t, "README.md"), readFile(t, "CONTRACT.md")
	for _, key := range []string{"`List-Unsubscribe-Post", "`alert_all`", "site address is not set"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README lacks %q", key)
		}
	}
	for _, key := range []string{"`GET /alerts/manage/{token}`", "`POST /alerts/unsubscribe/{token}`", "List-Unsubscribe-Post", "`no_address`", "`stop-`", "\n## 28. Alert links\n", "The manifest has 63 routes after this part (61 before)."} {
		if !strings.Contains(contract, key) {
			t.Errorf("CONTRACT lacks %q", key)
		}
	}
	if m := loadManifest(t); m.Version == "0.16.1" && !strings.Contains(readFile(t, "CHANGELOG.md"), "## 0.16.1\n") {
		t.Error("CHANGELOG lacks 0.16.1")
	}
}

// The 0.16.2 release is described in the CHANGELOG, and the README and the
// CONTRACT name its new words, kinds and limits.
func TestReadmeAndContractCoverListingsJobsFixes(t *testing.T) {
	readme, contract := readFile(t, "README.md"), readFile(t, "CONTRACT.md")
	for _, key := range []string{"`step_form`", "`cost_note`", "`finish_title`", "`signin_limit`", "`balance_one`", "`featured_tag`", "`application`", "`post.js`"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README lacks %q", key)
		}
	}
	for _, key := range []string{"\n## 29. Listings and jobs fixes\n", "`memory_pages`", "`alerts_page_path`", "`post_page_path`", "`ld.card`"} {
		if !strings.Contains(contract, key) {
			t.Errorf("CONTRACT lacks %q", key)
		}
	}
	if m := loadManifest(t); m.Version == "0.16.2" && !strings.Contains(readFile(t, "CHANGELOG.md"), "## 0.16.2\n") {
		t.Error("CHANGELOG lacks 0.16.2")
	}
}

// The 0.16.3 release is described in the CHANGELOG, and the README and the
// CONTRACT name its setting, reasons and words.
func TestReadmeAndContractCoverHoldPrecheck(t *testing.T) {
	readme, contract := readFile(t, "README.md"), readFile(t, "CONTRACT.md")
	for _, key := range []string{"`hold_new_link_hosts`", "`image_markup`", "`post_held_link`", "`new_link_host`", "`hmp_listings_sid`", "nofollow ugc", "10 minutes"} {
		if !strings.Contains(readme, key) {
			t.Errorf("README lacks %q", key)
		}
	}
	for _, key := range []string{"\n## 30. Submit precheck\n", "`hold_new_link_hosts`", "`link_host:`", "`new_link_host`", "`amount_discount`"} {
		if !strings.Contains(contract, key) {
			t.Errorf("CONTRACT lacks %q", key)
		}
	}
	if m := loadManifest(t); m.Version == "0.16.3" && !strings.Contains(readFile(t, "CHANGELOG.md"), "## 0.16.3\n") {
		t.Error("CHANGELOG lacks 0.16.3")
	}
}

func TestReadmeAndContractCoverPrivateMail(t *testing.T) {
	readme, contract := readFile(t, "README.md"), readFile(t, "CONTRACT.md")
	if !strings.Contains(readme, "Every mail is sent private") {
		t.Error("README lacks the private mail rule")
	}
	if !strings.Contains(contract, "\n## 31. Private mail\n") || !strings.Contains(contract, "`private: true`") {
		t.Error("CONTRACT lacks section 31 on private mail")
	}
	if m := loadManifest(t); m.Version == "0.17.0" && !strings.Contains(readFile(t, "CHANGELOG.md"), "## 0.17.0\n") {
		t.Error("CHANGELOG lacks 0.17.0")
	}
}

// The confirmation shows the full address on purpose; the README says so.
func TestReadmeStatesConfirmedViewingAddress(t *testing.T) {
	if !strings.Contains(readFile(t, "README.md"), "carry the full address of the home, also for an entry with the precision `area`") {
		t.Error("README does not say that the confirmed viewing carries the full address")
	}
}

func TestReadmeLeadMailAndConfirmPage(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, want := range []string{"lead mail", "Notification email", "one Confirm button", "site's time zone", "up to eight"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README lacks %q", want)
		}
	}
}
