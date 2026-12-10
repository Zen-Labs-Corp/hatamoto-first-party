package main

import (
	"regexp"
	"strings"
	"testing"
)

// TestContractNames: CONTRACT.md is the source of every name. It must name, in
// backticks, everything this release ships. It is a hard test: there is no
// skip when the file is missing (ISC-14).
func TestContractNames(t *testing.T) {
	contract := readFile(t, "CONTRACT.md")
	mf := loadManifest(t)
	has := func(kind, name string) {
		if !strings.Contains(contract, "`"+name+"`") {
			t.Errorf("CONTRACT.md does not name %s %s in backticks", kind, name)
		}
	}
	for _, p := range mf.Permissions {
		has("permission", p)
	}
	for k := range mf.Settings.Properties {
		has("setting", k)
	}
	for _, c := range mf.Cron {
		has("cron job", c.Name)
	}
	for _, r := range mf.Routes {
		has("route", r.Method+" "+r.Path)
	}
	sql := readMigration(t)
	tableNames := regexp.MustCompile(`CREATE TABLE IF NOT EXISTS (cb_[a-z_]+) \(`).FindAllStringSubmatch(sql, -1)
	if len(tableNames) != len(tables) {
		t.Errorf("%d tables in 001_core.sql, want %d", len(tableNames), len(tables))
	}
	for _, g := range tableNames {
		has("table", g[1])
	}
	kinds := regexp.MustCompile(`(?s)CREATE TABLE IF NOT EXISTS cb_mail_queue.*?kind IN \(([^)]*)\)`).FindStringSubmatch(sql)
	if kinds == nil {
		t.Fatal("no kind check on cb_mail_queue")
	}
	values := regexp.MustCompile(`'([a-z_]+)'`).FindAllStringSubmatch(kinds[1], -1)
	if len(values) != 10 {
		t.Errorf("%d mail kinds, want 10", len(values))
	}
	for _, v := range values {
		has("mail kind", v[1])
	}
	has("migration", "001_core.sql")
}
