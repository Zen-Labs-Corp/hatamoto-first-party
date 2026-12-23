package main

import (
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// CONTRACT.md is the source of every name. These tests read it and
// kit-schemas/ and never write them. They are hard tests: a missing file fails.

// contractSection is the text of CONTRACT.md from "## <n>. " to the next "## ".
func contractSection(t *testing.T, n string) string {
	t.Helper()
	_, after, ok := strings.Cut(readFile(t, "CONTRACT.md"), "\n## "+n+". ")
	if !ok {
		t.Fatalf("CONTRACT.md has no section %s", n)
	}
	body, _, _ := strings.Cut(after, "\n## ")
	return body
}

// contractRows returns the cells of every table row of sec, backticks kept.
func contractRows(sec string) [][]string {
	var rows [][]string
	for _, line := range strings.Split(sec, "\n") {
		if !strings.HasPrefix(line, "| ") {
			continue
		}
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if len(cells) >= 3 && !strings.HasPrefix(cells[0], "---") && cells[0] != "Name" {
			rows = append(rows, cells)
		}
	}
	return rows
}

// scaffoldRows keeps the rows whose third column is exactly "scaffold".
func scaffoldRows(sec string) [][]string {
	var out [][]string
	for _, r := range contractRows(sec) {
		if r[2] == "scaffold" {
			out = append(out, r)
		}
	}
	return out
}

func unquote(s string) string { return strings.Trim(s, "` ") }

var backticked = regexp.MustCompile("`([^`]+)`")

// TestContractNames: everything plugin.json and the migration ship is named in
// CONTRACT.md in backticks.
func TestContractNames(t *testing.T) {
	contract := readFile(t, "CONTRACT.md")
	m := loadManifest(t)
	has := func(kind, name string) {
		if !strings.Contains(contract, "`"+name+"`") {
			t.Errorf("CONTRACT.md does not name %s %s in backticks", kind, name)
		}
	}
	for _, p := range m.Permissions {
		has("permission", p)
	}
	for _, h := range m.AllowedHosts {
		has("allowed host", h)
	}
	for _, h := range m.RequestHeaders {
		has("request header", h)
	}
	for k := range m.Settings.Properties {
		has("setting", k)
	}
	for _, c := range m.Cron {
		has("cron job", c.Name)
	}
	for _, r := range m.Routes {
		has("route", r.Method+" "+r.Path)
	}
	for _, p := range m.PagePaths {
		has("page path", p)
	}
	for _, f := range m.Funcs {
		has("func", f)
	}
	sql := migrationText(t)
	for _, g := range regexp.MustCompile(`CREATE TABLE (sbk_[a-z_]+) \(`).FindAllStringSubmatch(sql, -1) {
		has("table", g[1])
	}
	has("migration", "001_scaffold.sql")
	has("sdk range", m.SDK)

	desc := regexp.MustCompile(`\| description \| "([^"]*)"`).FindStringSubmatch(contractSection(t, "1"))
	if desc == nil || desc[1] != m.Description {
		t.Errorf("plugin.json description differs from CONTRACT.md section 1: %q", m.Description)
	}
	if !strings.Contains(contractSection(t, "7"), `"title": "Appointments"`) || m.UI.Title != "Appointments" {
		t.Error("the admin title is Appointments (section 7)")
	}
}

// TestContractScaffoldRoutes: the section 7 rows owned by the scaffold, pay, desk
// or vouchers and the section 6 rows owned by book, pay or vouchers are exactly
// plugin.json's routes, with the same access (the routes in section 6 are
// public, with no roles).
func TestContractScaffoldRoutes(t *testing.T) {
	want := map[string]string{}
	for _, r := range scaffoldRows(contractSection(t, "7")) {
		if strings.HasPrefix(unquote(r[0]), "GET ") || strings.HasPrefix(unquote(r[0]), "POST ") {
			want[unquote(r[0])] = r[1]
		}
	}
	if len(want) != 16 {
		t.Fatalf("%d scaffold routes in CONTRACT.md, want 16", len(want))
	}
	for _, r := range contractRows(contractSection(t, "6")) {
		if k := unquote(r[0]); r[2] == "book" || r[2] == "pay" || r[2] == "vouchers" {
			want[k] = "public"
		}
	}
	for _, r := range contractRows(contractSection(t, "7")) {
		if k := unquote(r[0]); (r[2] == "pay" || r[2] == "desk" || r[2] == "vouchers") && (strings.HasPrefix(k, "GET ") || strings.HasPrefix(k, "POST ")) {
			want[k] = r[1]
		}
	}
	if len(want) != 44 {
		t.Fatalf("%d scaffold, book, pay, desk and vouchers routes in CONTRACT.md, want 44", len(want))
	}
	got := map[string]bool{}
	for _, r := range loadManifest(t).Routes {
		key := r.Method + " " + r.Path
		got[key] = true
		switch access, ok := want[key]; {
		case !ok:
			t.Errorf("plugin.json declares %s, which CONTRACT.md does not give the scaffold, book, pay, desk or vouchers", key)
		case access == "public" && (!r.Public || len(r.Roles) != 0):
			t.Errorf("%s is public with no roles, got public=%v roles=%v", key, r.Public, r.Roles)
		case access != "public" && r.Public:
			t.Errorf("%s is not public", key)
		case access == "owner" && len(r.Roles) != 0:
			t.Errorf("%s is owner only: no roles key, got %v", key, r.Roles)
		case access == "owner+editor" && !reflect.DeepEqual(r.Roles, []string{"owner", "editor"}):
			t.Errorf("%s roles = %v, want [owner editor]", key, r.Roles)
		}
	}
	for key := range want {
		if !got[key] {
			t.Errorf("plugin.json lacks %s", key)
		}
	}
}

// TestContractScaffoldSettings: every section 8 key is a settings_schema
// property with the contract's default, write-only keys are write-only, and
// there is no other property.
func TestContractScaffoldSettings(t *testing.T) {
	props := loadManifest(t).Settings.Properties
	want := map[string]bool{}
	var rows [][]string
	for _, r := range contractRows(contractSection(t, "8")) {
		if r[2] == "scaffold" || r[2] == "visits" || r[2] == "clinic-ready" {
			rows = append(rows, r)
		}
	}
	for _, r := range rows {
		key := unquote(r[0])
		want[key] = true
		p, ok := props[key]
		if !ok {
			t.Errorf("settings_schema lacks %s", key)
			continue
		}
		switch v := r[1]; {
		case v == "WO":
			if !p.WriteOnly {
				t.Errorf("%s must be writeOnly", key)
			}
		case strings.HasPrefix(v, `"`):
			if p.Default != strings.Trim(v, `"`) {
				t.Errorf("%s default = %v, want %s", key, p.Default, v)
			}
		case v == "false" || v == "true":
			if p.Default != (v == "true") {
				t.Errorf("%s default = %v, want %s", key, p.Default, v)
			}
		default:
			var n float64
			if err := json.Unmarshal([]byte(v), &n); err != nil || p.Default != n {
				t.Errorf("%s default = %v, want %s", key, p.Default, v)
			}
		}
		if p.WriteOnly != (r[1] == "WO") {
			t.Errorf("%s writeOnly = %v", key, p.WriteOnly)
		}
	}
	for key := range props {
		if !want[key] {
			t.Errorf("settings_schema has %s, which CONTRACT.md does not list", key)
		}
	}
	if enum := props["anyone_rule"].Enum; len(enum) != 1 || enum[0] != "first_free" {
		t.Errorf("anyone_rule enum = %v, want [first_free]", enum)
	}
}

// TestContractPagePathsAndFuncs: the six section 4 paths and the funcs of
// sections 1 and 22.
func TestContractPagePathsAndFuncs(t *testing.T) {
	m := loadManifest(t)
	var paths []string
	for _, r := range contractRows(contractSection(t, "4")) {
		if strings.HasPrefix(r[0], "`/") {
			paths = append(paths, unquote(r[0]))
		}
	}
	if !reflect.DeepEqual(paths, m.PagePaths) {
		t.Errorf("page_paths = %v, CONTRACT.md section 4 has %v", m.PagePaths, paths)
	}
	// The funcs of section 1, then the funcs section 22 adds.
	var funcs []string
	for _, sec := range []string{"1", "22"} {
		for _, r := range contractRows(contractSection(t, sec)) {
			if r[0] == "funcs" {
				for _, g := range backticked.FindAllStringSubmatch(r[1], -1) {
					funcs = append(funcs, g[1])
				}
			}
		}
	}
	if !reflect.DeepEqual(funcs, m.Funcs) {
		t.Errorf("funcs = %v, CONTRACT.md sections 1 and 22 have %v", m.Funcs, funcs)
	}
	for _, f := range m.Funcs {
		if !strings.Contains(readFile(t, "exports_wasip1.go"), "//go:wasmexport func_"+f+"\n") {
			t.Errorf("no wasm export for func %s", f)
		}
	}
}

// tableBlock is the CREATE TABLE body of one table in the migration.
func tableBlock(t *testing.T, sql, table string) string {
	t.Helper()
	_, after, ok := strings.Cut(sql, "CREATE TABLE "+table+" (")
	if !ok {
		t.Errorf("001_scaffold.sql does not create %s", table)
		return ""
	}
	body, _, _ := strings.Cut(after, "\n);")
	return body
}

var parenGroup = regexp.MustCompile(`\([^()]*\)`)

// TestContractScaffoldColumns: every key column section 9 names for a
// scaffold table is a column of that table in 001_scaffold.sql, and so are the
// section 8 service rule columns.
func TestContractScaffoldColumns(t *testing.T) {
	sql := migrationText(t)
	columnOf := func(block, col string) bool {
		return regexp.MustCompile(`(?m)^\s+` + col + `\s`).MatchString(block)
	}
	tables := 0
	for _, r := range scaffoldRows(contractSection(t, "9")) {
		table := unquote(r[0])
		if !strings.HasPrefix(table, "sbk_") {
			continue
		}
		tables++
		block := tableBlock(t, sql, table)
		cell, _, _ := strings.Cut(r[1], ";")
		cell = parenGroup.ReplaceAllString(parenGroup.ReplaceAllString(cell, ""), "")
		cols := backticked.FindAllStringSubmatch(cell, -1)
		if len(cols) == 0 {
			t.Errorf("%s: no columns parsed from %q", table, r[1])
		}
		for _, c := range cols {
			if !columnOf(block, c[1]) {
				t.Errorf("%s has no column %s (CONTRACT.md section 9)", table, c[1])
			}
		}
	}
	if tables != 16 {
		t.Errorf("%d scaffold tables in section 9, want 16", tables)
	}
	for _, c := range []string{"payment_mode", "deposit_percent", "deposit_cents", "noshow_fee_cents", "buffer_after_minutes",
		"bookable_online", "requires_service_id", "requires_lead_hours", "requires_valid_days"} {
		if !columnOf(tableBlock(t, sql, "sbk_services"), c) {
			t.Errorf("sbk_services has no column %s (CONTRACT.md section 8)", c)
		}
	}
	if !regexp.MustCompile(`UNIQUE \(owner_kind, owner_id, cell_start\)`).MatchString(tableBlock(t, sql, "sbk_cells")) {
		t.Error("sbk_cells lacks UNIQUE (owner_kind, owner_id, cell_start)")
	}
	if !strings.Contains(contractSection(t, "9"), "UNIQUE (owner_kind, owner_id, cell_start)") {
		t.Error("CONTRACT.md no longer names the sbk_cells unique key")
	}
	files, _ := os.ReadDir("migrations")
	for _, f := range files {
		if n := f.Name(); n != "001_scaffold.sql" && n != "003_book.sql" && n != "004_pay.sql" && n != "005_vouchers.sql" && n != "006_desk.sql" && n != "007_visits.sql" && n != "008_mode.sql" {
			t.Errorf("unexpected migration %s (002 belongs to other parts)", n)
		}
	}
}

// TestContractSchemas: each appendix schema equals its kit-schemas file, and
// the settings files carry the url patterns of section 18.
func TestContractSchemas(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	cases := []struct{ slug, heading, pattern, archive string }{
		{"service", "## Appendix: service schema", "/services/{slug}", "/services"},
		{"team-member", "## Appendix: team-member schema", "/team/{slug}", "/team"},
		{"service-booking-page", "## Appendix: service-booking-page schema", "/{path}", ""},
	}
	for _, c := range cases {
		_, after, ok := strings.Cut(doc, c.heading)
		if !ok {
			t.Errorf("no %q", c.heading)
			continue
		}
		_, after, ok = strings.Cut(after, "```json\n")
		if !ok {
			t.Errorf("%s: no json fence", c.slug)
			continue
		}
		body, _, ok := strings.Cut(after, "\n```")
		if !ok {
			t.Errorf("%s: unterminated json fence", c.slug)
			continue
		}
		var appendix, file map[string]any
		if err := json.Unmarshal([]byte(body), &appendix); err != nil {
			t.Fatalf("%s appendix: %v", c.slug, err)
		}
		if err := json.Unmarshal([]byte(readFile(t, "kit-schemas/"+c.slug+".json")), &file); err != nil {
			t.Fatalf("kit-schemas/%s.json: %v", c.slug, err)
		}
		if !reflect.DeepEqual(appendix, file) {
			t.Errorf("the %s appendix differs from kit-schemas/%s.json", c.slug, c.slug)
		}
		var settings map[string]string
		if err := json.Unmarshal([]byte(readFile(t, "kit-schemas/"+c.slug+".settings.json")), &settings); err != nil {
			t.Fatalf("kit-schemas/%s.settings.json: %v", c.slug, err)
		}
		want := map[string]string{"url_pattern": c.pattern}
		if c.archive != "" {
			want["archive_path"] = c.archive
		}
		if !reflect.DeepEqual(settings, want) {
			t.Errorf("kit-schemas/%s.settings.json = %v, want %v", c.slug, settings, want)
		}
		for _, v := range want {
			if !strings.Contains(contractSection(t, "18"), "`"+v+"`") && !strings.Contains(contractSection(t, "18"), v+"`") {
				t.Errorf("CONTRACT.md section 18 does not name %s", v)
			}
		}
	}
}

// TestNoPackedSchemas: a packed schemas/ directory would make core install the
// types itself (CONTRACT.md section 18).
func TestNoPackedSchemas(t *testing.T) {
	if _, err := os.Stat("schemas"); !os.IsNotExist(err) {
		t.Errorf("schemas/ exists (%v): the entry schemas live in kit-schemas/", err)
	}
}

// TestContractVouchers: section 25 exists, sits after section 24 and before
// the appendices, and names what the voucher part introduced.
func TestContractVouchers(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	at := func(h string) int { return strings.Index(doc, "\n"+h) }
	s24, s25, app := at("## 24. Pay additions"), at("## 25. Vouchers additions"), at("## Appendix: service schema")
	if s24 < 0 || s25 < s24 || app < s25 {
		t.Fatalf("section 25 is not between section 24 and the appendices (%d, %d, %d)", s24, s25, app)
	}
	sec := contractSection(t, "25")
	for _, want := range []string{"voucher_sell", "voucher_redeem", "voucher_receipt", "voucher_gift", "redeemVoucher", "voucher_active", "voucher_changed",
		"voucher_blocked", "voucher_paying", "voucher_nodeposit", "voucher_expired", "voucher_ok", "voucher_bad", "sbk_voucher_fails", "sbk_payments_voucher_fk",
		"LEAST(voucher_cents, deposit_cents - paid_cents)", "sbk-voucher-<voucher id>-<attempt>", "retention_voucher_years"} {
		if !strings.Contains(sec, want) {
			t.Errorf("section 25 does not name %s", want)
		}
	}
}

// TestContractDesk: section 26 exists and names the eleven audit words, the
// migration and the seal contexts the desk uses.
func TestContractDesk(t *testing.T) {
	sec := contractSection(t, "26")
	for _, w := range []string{actArrived, actDone, actNoShow, actPaidDesk, actMove, actCancel, actNoteAdd, actTestAdd, actClientOpen, actExportClients, actExportBookings} {
		if !strings.Contains(sec, "`"+w+"`") {
			t.Errorf("section 26 does not name the audit word %q", w)
		}
	}
	for _, want := range []string{"006_desk.sql", "sbk_client_notes", "client:<id>:note", "client:<id>:test", "ON DELETE CASCADE"} {
		if !strings.Contains(sec, want) {
			t.Errorf("section 26 does not mention %q", want)
		}
	}
}

// TestContractClinic: every name of section 28 exists where it is promised:
// the settings, the migration columns, the query key, the seal contexts and
// the team member fields.
func TestContractClinic(t *testing.T) {
	var m struct {
		Settings struct {
			Properties map[string]any `json:"properties"`
		} `json:"settings_schema"`
		PageQuery []string `json:"page_query"`
	}
	if err := json.Unmarshal([]byte(readFile(t, "plugin.json")), &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"discreet_messages", "ask_birth_date", "intake_link_key", "accepting_new"} {
		if _, ok := m.Settings.Properties[k]; !ok {
			t.Errorf("plugin.json has no setting %q", k)
		}
	}
	if !strings.Contains(strings.Join(m.PageQuery, ","), "mode") {
		t.Error("page_query has no mode")
	}
	for _, col := range []string{"ADD COLUMN mode ", "ADD COLUMN intake_form ", "ADD COLUMN requires_mode ", "ADD COLUMN video_link ", "ADD COLUMN birth_date "} {
		if !strings.Contains(readFile(t, "migrations/008_mode.sql"), col) {
			t.Errorf("008_mode.sql has no %q", col)
		}
	}
	if n := strings.Count(readFile(t, "migrations/008_mode.sql"), "ADD COLUMN"); n != 6 {
		t.Errorf("008_mode.sql adds %d columns, want the six of section 28", n)
	}
	seal := readFile(t, "seal.go")
	for _, want := range []string{`"video_link"`, `"birth_date"`, "staff:", "client:"} {
		if !strings.Contains(seal, want) {
			t.Errorf("seal.go has no %s", want)
		}
	}
	var schema struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal([]byte(readFile(t, "kit-schemas/team-member.json")), &schema); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"profession", "regulator", "registration_number", "register_url", "languages", "offers_video"} {
		if _, ok := schema.Properties[p]; !ok {
			t.Errorf("team-member schema has no %q", p)
		}
	}
	if sec := contractSection(t, "28"); !strings.Contains(sec, "`mode`") {
		t.Error("section 28 does not name mode")
	}
}
