package main

import (
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"slices"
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

// routeKey turns a contract row name such as "GET inbox?day=..." into the
// "METHOD path" form without the query; ok is false for a row that is no route.
func routeKey(name string) (string, bool) {
	name = unquote(name)
	method, _, _ := strings.Cut(name, " ")
	if !slices.Contains([]string{"GET", "POST", "PUT", "DELETE"}, method) {
		return "", false
	}
	key, _, _ := strings.Cut(name, "?")
	return key, true
}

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
	for k := range m.Settings.Properties {
		has("setting", k)
	}
	for _, c := range m.Cron {
		has("cron job", c.Name)
	}
	for _, p := range m.PagePaths {
		has("page path", p)
	}
	for _, g := range regexp.MustCompile(`CREATE TABLE (pti_[a-z_]+) \(`).FindAllStringSubmatch(migrationText(t), -1) {
		has("table", g[1])
	}
	has("migration", "001_scaffold.sql")
	has("sdk range", m.SDK)

	desc := regexp.MustCompile(`\| description \| "([^"]*)"`).FindStringSubmatch(contractSection(t, "1"))
	if desc == nil || desc[1] != m.Description {
		t.Errorf("plugin.json description differs from CONTRACT.md section 1: %q", m.Description)
	}
	if !strings.Contains(contractSection(t, "7"), `Title "Forms"`) || m.UI.Title != "Forms" {
		t.Error("the admin title is Forms (section 7)")
	}
}

// TestContractRoutes: every manifest route is a row of section 7, 22 or 25 (a later row wins) with the
// same access, every scaffold row and the nine builder rows are in the manifest,
// the public routes are section 6 rows declared public without roles, and
// POST /unchanged is declared.
func TestContractRoutes(t *testing.T) {
	access := map[string]string{}
	scaffold := map[string]bool{}
	builder := 0
	for _, sec := range []string{"7", "22", "25"} {
		for _, r := range contractRows(contractSection(t, sec)) {
			key, ok := routeKey(r[0])
			if !ok {
				continue
			}
			access[key] = r[1]
			if r[2] == "scaffold" {
				scaffold[key] = true
			}
			if sec == "7" && r[2] == "fill" {
				scaffold[key] = true
				builder++
			}
		}
	}
	if builder != 9 {
		t.Fatalf("%d fill builder rows in section 7, want 9", builder)
	}
	public := map[string]bool{}
	for _, r := range contractRows(contractSection(t, "6")) {
		if key, ok := routeKey(r[0]); ok {
			public[key] = true
		}
	}
	got := map[string]bool{}
	for _, r := range loadManifest(t).Routes {
		key := r.Method + " " + strings.TrimPrefix(r.Path, "/admin/")
		got[key] = true
		if r.Public {
			pk := r.Method + " " + r.Path
			if !public[pk] || len(r.Roles) != 0 {
				t.Errorf("%s is public but not a section 6 row, or has roles", pk)
			}
			delete(public, pk)
			continue
		}
		switch a, ok := access[key]; {
		case !ok || !strings.HasPrefix(r.Path, "/admin/"):
			t.Errorf("plugin.json declares %s, which CONTRACT.md sections 7, 22 and 25 do not list", key)
		case a == "owner" && len(r.Roles) != 0:
			t.Errorf("%s is owner only: no roles key, got %v", key, r.Roles)
		case a == "owner, editor" && !reflect.DeepEqual(r.Roles, []string{"owner", "editor"}):
			t.Errorf("%s roles = %v, want [owner editor]", key, r.Roles)
		case a != "owner" && a != "owner, editor":
			t.Errorf("%s has access %q, which the scaffold does not serve", key, a)
		}
	}
	for _, r := range contractRows(contractSection(t, "25")) {
		key, ok := routeKey(r[0])
		if ok && (r[1] == "owner" || r[1] == "owner, editor") && !got[key] {
			t.Errorf("plugin.json lacks %s (section 25)", key)
		}
	}
	for key := range scaffold {
		if !got[key] {
			t.Errorf("plugin.json lacks %s", key)
		}
	}
	listed := false
	for _, r := range contractRows(contractSection(t, "23")) {
		listed = listed || strings.HasPrefix(unquote(r[0]), "POST /unchanged")
	}
	if !listed {
		t.Error("section 23 has no POST /unchanged row")
	}
	for _, key := range []string{"GET /start", "POST /step", "POST /sign", "POST /unchanged"} {
		if !got[key] || got[key] && public[key] {
			t.Errorf("section 6 row %s is not declared public in plugin.json", key)
		}
	}
}

// TestContractScaffoldSettings: the four scaffold keys of section 8 are exactly
// the settings_schema properties, with the contract's bounds and defaults.
func TestContractScaffoldSettings(t *testing.T) {
	props := loadManifest(t).Settings.Properties
	want := map[string]bool{}
	for _, r := range scaffoldRows(contractSection(t, "8")) {
		want[unquote(r[0])] = true
	}
	if len(want) != 4 {
		t.Fatalf("%d scaffold settings in CONTRACT.md, want 4", len(want))
	}
	for key := range want {
		if _, ok := props[key]; !ok {
			t.Errorf("settings_schema lacks %s", key)
		}
	}
	for key := range props {
		if !want[key] {
			t.Errorf("settings_schema has %s, which CONTRACT.md does not list", key)
		}
	}
	if g := props["guardian_age"]; g.Default != float64(16) || g.Minimum != 12 || g.Maximum != 21 {
		t.Errorf("guardian_age = default %v, %v to %v; want 16, 12 to 21", g.Default, g.Minimum, g.Maximum)
	}
	if props["demo_banner"].Default != false {
		t.Errorf("demo_banner default = %v, want false", props["demo_banner"].Default)
	}
}

// TestContractPagePathsAndQuery: the section 4 paths and section 5 keys are
// the manifest's page_paths and page_query.
func TestContractPagePathsAndQuery(t *testing.T) {
	m := loadManifest(t)
	var paths, keys []string
	for _, r := range contractRows(contractSection(t, "4")) {
		if strings.HasPrefix(r[0], "`/") {
			paths = append(paths, unquote(r[0]))
		}
	}
	for _, r := range contractRows(contractSection(t, "5")) {
		keys = append(keys, unquote(r[0]))
	}
	if !reflect.DeepEqual(paths, m.PagePaths) {
		t.Errorf("page_paths = %v, CONTRACT.md section 4 has %v", m.PagePaths, paths)
	}
	if !reflect.DeepEqual(keys, m.PageQuery) {
		t.Errorf("page_query = %v, CONTRACT.md section 5 has %v", m.PageQuery, keys)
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

// TestContractScaffoldColumns: every column section 9 names for a scaffold
// table is a column of that table in 001_scaffold.sql.
func TestContractScaffoldColumns(t *testing.T) {
	sql := migrationText(t)
	tables := 0
	for _, r := range scaffoldRows(contractSection(t, "9")) {
		table := unquote(r[0])
		if !strings.HasPrefix(table, "pti_") {
			continue
		}
		tables++
		block := tableBlock(t, sql, table)
		cell := strings.ReplaceAll(parenGroup.ReplaceAllString(r[1], ""), "`", "")
		for _, item := range strings.Split(cell, ",") {
			words := strings.Fields(item)
			if len(words) == 0 {
				t.Errorf("%s: empty column in %q", table, r[1])
				continue
			}
			col := words[0]
			if !regexp.MustCompile(`(?m)^\s+"?` + regexp.QuoteMeta(col) + `"?\s`).MatchString(block) {
				t.Errorf("%s has no column %s (CONTRACT.md section 9)", table, col)
			}
		}
	}
	if tables != 13 {
		t.Errorf("%d scaffold tables in section 9, want 13", tables)
	}
	files, _ := os.ReadDir("migrations")
	if len(files) != 1 || files[0].Name() != "001_scaffold.sql" {
		t.Errorf("migrations holds %d files, want only 001_scaffold.sql", len(files))
	}
}

// TestContractFieldTypes: the field types and props of sections 16 and 22 are
// the ones the form definition has.
func TestContractFieldTypes(t *testing.T) {
	var types, props []string
	for _, r := range contractRows(contractSection(t, "16")) {
		for _, g := range backticked.FindAllStringSubmatch(r[1], -1) {
			switch r[0] {
			case "field types":
				types = append(types, g[1])
			case "field props":
				props = append(props, g[1])
			}
		}
	}
	if !reflect.DeepEqual(types, fieldTypes) {
		t.Errorf("section 16 field types = %v, fieldTypes = %v", types, fieldTypes)
	}
	for _, r := range contractRows(contractSection(t, "22")) {
		if strings.HasPrefix(r[2], "scaffold") && strings.HasPrefix(r[1], "field prop of") {
			props = append(props, unquote(r[0]))
		}
	}
	var tags []string
	ft := reflect.TypeOf(field{})
	for i := 0; i < ft.NumField(); i++ {
		name, _, _ := strings.Cut(ft.Field(i).Tag.Get("json"), ",")
		tags = append(tags, name)
	}
	if len(props) < 9 {
		t.Errorf("%d field props in sections 16 and 22, want at least 9", len(props))
	}
	for _, p := range props {
		if !slices.Contains(tags, p) {
			t.Errorf("field prop %s is not a json tag of field", p)
		}
	}
}

// TestContractSeal: the person key context of section 10 is the one in use.
func TestContractSeal(t *testing.T) {
	rows := contractRows(contractSection(t, "10"))
	has := func(ctx, phase string) bool {
		for _, r := range rows {
			if unquote(r[0]) == ctx && r[2] == phase {
				return true
			}
		}
		return false
	}
	if !has(personKeyContext, "scaffold") {
		t.Errorf("section 10 has no scaffold row for %s", personKeyContext)
	}
	for _, ctx := range []string{linkKeyContext, linkKeyPrevContext} {
		if !has(ctx, "link") {
			t.Errorf("section 10 has no link row for %s", ctx)
		}
	}
}

// TestContractStarters: the starter forms of section 19 are the embedded ones.
func TestContractStarters(t *testing.T) {
	forms, _, err := loadStarters()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, f := range forms {
		got[f.Slug] = f.ValidMonths
	}
	if want := starterRowsFromContract(t); !reflect.DeepEqual(got, want) {
		t.Errorf("starters = %v, CONTRACT.md section 19 has %v", got, want)
	}
}

// TestContractSchemas: the appendix schema equals its kit-schemas file, and the
// settings file carries the url pattern of section 18.
func TestContractSchemas(t *testing.T) {
	_, after, ok := strings.Cut(readFile(t, "CONTRACT.md"), "## Appendix: intake-page schema")
	if !ok {
		t.Fatal("no intake-page appendix")
	}
	_, after, ok = strings.Cut(after, "```json\n")
	if !ok {
		t.Fatal("no json fence")
	}
	body, _, ok := strings.Cut(after, "\n```")
	if !ok {
		t.Fatal("unterminated json fence")
	}
	var appendix, file map[string]any
	if err := json.Unmarshal([]byte(body), &appendix); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(readFile(t, "kit-schemas/intake-page.json")), &file); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(appendix, file) {
		t.Error("the appendix differs from kit-schemas/intake-page.json")
	}
	var settings map[string]string
	if err := json.Unmarshal([]byte(readFile(t, "kit-schemas/intake-page.settings.json")), &settings); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"url_pattern": "/{path}"}; !reflect.DeepEqual(settings, want) {
		t.Errorf("settings file = %v, want %v", settings, want)
	}
}

// TestNoPackedSchemas: a packed schemas/ directory would make core install the
// types itself (CONTRACT.md section 18).
func TestNoPackedSchemas(t *testing.T) {
	if _, err := os.Stat("schemas"); !os.IsNotExist(err) {
		t.Errorf("schemas/ exists (%v): the entry schemas live in kit-schemas/", err)
	}
}
