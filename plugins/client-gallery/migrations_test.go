package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Core refuses a migration file when any statement is not a plain
// select/insert/update/delete/with/values or a create/alter/drop of a table,
// index, view, sequence or type (and refuses a few words anywhere). Its fake
// host does not run that check, so this test copies the rule. Keep the lists
// in sync with the guard in core (backend/internal/pluginhost/sqlguard.go:
// bannedWord, bannedPrefix, ddlObject and the INTO rule).
var (
	sqlLineComment = regexp.MustCompile(`--[^\n]*`)
	sqlLiteral     = regexp.MustCompile(`'(?:[^']|'')*'`)
	sqlWord        = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
)

func TestMigrationsPassCoreGuard(t *testing.T) {
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	dml := map[string]bool{"select": true, "insert": true, "update": true, "delete": true, "with": true, "values": true}
	ddl := map[string]bool{"create": true, "alter": true, "drop": true}
	obj := map[string]bool{"table": true, "index": true, "view": true, "sequence": true, "type": true}
	banned := map[string]bool{
		"set_config": true, "current_setting": true, "copy": true, "public": true,
		"information_schema": true, "session_user": true,
		"lo_import": true, "lo_export": true, "lo_get": true, "lo_put": true, "lo_open": true,
		"lo_create": true, "lo_creat": true, "lo_unlink": true, "lo_from_bytea": true,
		"loread": true, "lowrite": true,
		"ts_stat": true, "ts_rewrite": true,
	}
	bannedPrefix := []string{"pg_", "dblink", "query_to_xml", "cursor_to_xml", "table_to_xml", "schema_to_xml", "database_to_xml"}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		body := sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(string(raw), ""), "''")
		for _, stmt := range strings.Split(body, ";") {
			words := sqlWord.FindAllString(strings.ToLower(stmt), -1)
			if len(words) == 0 {
				continue
			}
			first := words[0]
			switch {
			case dml[first]:
			case ddl[first]:
				i := 1
				for i < len(words) && (words[i] == "unique" || words[i] == "materialized" || words[i] == "concurrently") {
					i++
				}
				if i >= len(words) || !obj[words[i]] {
					t.Errorf("%s: %q: only tables, indexes, views, sequences and types may be created, altered or dropped", f, stmt)
				}
			default:
				t.Errorf("%s: %q statements are refused by core's migration guard: %.60q", f, first, strings.TrimSpace(stmt))
			}
			for i, w := range words {
				refused := banned[w]
				for _, p := range bannedPrefix {
					refused = refused || strings.HasPrefix(w, p)
				}
				if refused {
					t.Errorf("%s: word %q is refused by core's migration guard", f, w)
				}
				if w == "into" && (i == 0 || words[i-1] != "insert") { // INTO is only INSERT INTO
					t.Errorf("%s: SELECT INTO is refused by core's migration guard: %.60q", f, strings.TrimSpace(stmt))
				}
			}
		}
	}
}

// migrationText returns the concatenated text of all migration files.
func migrationText(t *testing.T) string {
	t.Helper()
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	var b strings.Builder
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(raw)
	}
	return b.String()
}

var contractTables = []string{"cg_galleries", "cg_sets", "cg_files", "cg_visitors", "cg_sessions", "cg_picks", "cg_notes", "cg_sends", "cg_downloads", "cg_mail_log", "cg_find_limits", "cg_door_fails", "cg_visits"}

// TestContractTables checks every contract table is created, in one file.
func TestContractTables(t *testing.T) {
	files, _ := filepath.Glob("migrations/*.sql")
	if len(files) != 1 || files[0] != filepath.Join("migrations", "001_init.sql") {
		t.Fatalf("migrations = %v, want only 001_init.sql", files)
	}
	text := migrationText(t)
	for _, tbl := range contractTables {
		if !strings.Contains(text, "CREATE TABLE "+tbl+" (") {
			t.Errorf("missing table %s", tbl)
		}
	}
	if n := strings.Count(text, "CREATE TABLE "); n != len(contractTables) {
		t.Errorf("%d tables, want %d", n, len(contractTables))
	}
}

// TestGalleryRowsCascade checks one DELETE of a gallery removes every other table's rows.
func TestGalleryRowsCascade(t *testing.T) {
	const ref = "REFERENCES cg_galleries (id) ON DELETE CASCADE"
	for _, block := range strings.Split(migrationText(t), "CREATE TABLE ")[1:] {
		name, _, _ := strings.Cut(block, " ")
		if name == "cg_galleries" || name == "cg_find_limits" { // the limit table is keyed by address hash, not by gallery
			continue
		}
		create, _, _ := strings.Cut(block, "\n);")
		if !strings.Contains(create, ref) {
			t.Errorf("%s lacks %q", name, ref)
		}
	}
}

// TestKeyConstraints pins the constraints the routes rely on.
func TestKeyConstraints(t *testing.T) {
	text := migrationText(t)
	for _, want := range []string{"^[a-z0-9]{10}$", "folder_key text NOT NULL UNIQUE", "('password','email','both','link')", "('all','favourites','none')", "WHERE kind = 'reminder'"} {
		if !strings.Contains(text, want) {
			t.Errorf("001_init.sql lacks %q", want)
		}
	}
}

// TestMailLogCommentMatchesRetention checks the mail log comment says 90 days, as README and CONTRACT do.
func TestMailLogCommentMatchesRetention(t *testing.T) {
	b, err := os.ReadFile("migrations/001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "Kept 90 days.") {
		t.Error("cg_mail_log comment does not say 90 days")
	}
}

// TestPGPickCapConstraint checks the visitor counter cannot pass its cap, go negative, and has no limit when the cap is 0.
func TestPGPickCapConstraint(t *testing.T) {
	e := openPG(t)
	gid := seedLockGallery(t, e, "capcheck01")
	const ins = `INSERT INTO cg_visitors (gallery_id, pick_count, pick_cap) VALUES ($1, $2, $3)`
	seed(t, e, ins, gid, 500, 0)
	seed(t, e, ins, gid, 2, 2)
	for _, c := range [][2]int{{3, 2}, {-1, 0}} {
		err := dbExec(ins, gid, c[0], c[1])
		if err == nil || !strings.Contains(err.Error(), "cg_visitors_pick_cap") {
			t.Errorf("count %d cap %d: err = %v, want cg_visitors_pick_cap", c[0], c[1], err)
		}
	}
}

// TestPGDeliverConstraints checks the favourites mode is stored and a reminder is unique per gallery, recipient, day and closing date.
func TestPGDeliverConstraints(t *testing.T) {
	e := openPG(t)
	gid := seedLockGallery(t, e, "delivchk01")
	seed(t, e, `UPDATE cg_galleries SET downloads = 'favourites' WHERE id = $1`, gid)
	const ins = `INSERT INTO cg_mail_log (gallery_id, kind, recipient_hash, reminder_days, closes_on) VALUES ($1, 'reminder', 'h1', 7, $2::date)`
	seed(t, e, ins, gid, "2027-01-10")
	if err := dbExec(ins, gid, "2027-01-10"); err == nil || !strings.Contains(err.Error(), "cg_mail_log_reminder_once_idx") {
		t.Errorf("repeat reminder: err = %v, want cg_mail_log_reminder_once_idx", err)
	}
	seed(t, e, ins, gid, "2027-02-10")
}
