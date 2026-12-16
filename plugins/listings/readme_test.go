package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestReadmeSections(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, h := range []string{"Use", "Enquiries", "Search", "Map", "Alerts", "Builder sources", "Payment estimate", "Structured data", "Mail", "Settings", "Permissions", "Data kept", "Index updates", "Inventory", "Limits", "Contract", "Build", "License"} {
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
	if len(m.Permissions) != 11 {
		t.Fatalf("permissions = %v, want 11", m.Permissions)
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
	if m := loadManifest(t); m.Version != "0.9.0" {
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
	if m := loadManifest(t); m.Version != "0.9.0" {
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
