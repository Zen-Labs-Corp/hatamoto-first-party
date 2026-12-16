package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

var gooseDown = regexp.MustCompile(`(?s)-- \+goose Down(.*)$`)

// migrateDown runs the Down part of every migration in reverse file order,
// one statement at a time, as goose would.
func (e *pgEnvT) migrateDown(t *testing.T) {
	t.Helper()
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	ctx := context.Background()
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m := gooseDown.FindSubmatch(raw)
		if m == nil {
			t.Fatalf("%s: no goose Down section", f)
		}
		body := sqlLineComment.ReplaceAllString(string(m[1]), "")
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
			t.Fatal(err)
		}
		for _, stmt := range strings.Split(body, ";") {
			if strings.TrimSpace(stmt) == "" {
				continue
			}
			if _, err := tx.Exec(ctx, stmt); err != nil {
				_ = tx.Rollback(ctx)
				t.Fatalf("%s: %v: %.80q", f, err, stmt)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// tableCount counts the tb_ tables in the test schema.
func tableCount(t *testing.T, e *pgEnvT) int64 {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name LIKE 'tb\_%'`, e.schema)
}

func TestPGMigrationsApply(t *testing.T) {
	e := openPG(t)
	for _, tbl := range append(slices.Clone(setupTables), engineTables...) {
		n := count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2`, e.schema, tbl)
		if n != 1 {
			t.Errorf("table %s missing in schema %s", tbl, e.schema)
		}
	}
}

func TestPGMigrationsDownUp(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO tb_services (name, weekdays, first_seating, last_seating, turn_1_2, turn_3_4, turn_5_6, turn_7_plus)
		VALUES ('Dinner', '{1,2,3}', '18:00', '21:00', 90, 105, 120, 150)`)
	seed(t, e, `INSERT INTO tb_areas (name, code) VALUES ('Terrace', 'terrace')`)
	seed(t, e, `INSERT INTO tb_tables (label, area_id, min_seats, max_seats) SELECT 'T1', id, 1, 4 FROM tb_areas`)
	e.migrateDown(t)
	if n := tableCount(t, e); n != 0 {
		t.Fatalf("%d tb_ tables left after Down", n)
	}
	e.migrate(t)
	want := int64(len(setupTables) + len(engineTables))
	if n := tableCount(t, e); n != want {
		t.Fatalf("%d tb_ tables after the second Up, want %d", n, want)
	}
	if n := count(t, e, `SELECT count(*) FROM information_schema.columns WHERE table_schema = $1 AND table_name = 'tb_services' AND column_name = 'confirm_text'`, e.schema); n != 1 {
		t.Errorf("tb_services.confirm_text columns after Down and Up = %d, want 1", n)
	}
	for _, tbl := range append(slices.Clone(setupTables), engineTables...) {
		if n := count(t, e, `SELECT count(*) FROM `+tbl); n != 0 {
			t.Errorf("%s holds %d rows after Down and Up", tbl, n)
		}
	}
}

func TestPGFakeHostReachesSchema(t *testing.T) {
	openPG(t)
	var got struct{ N int }
	if err := dbJSON(`SELECT jsonb_build_object('n', (SELECT count(*) FROM tb_areas))`, &got); err != nil || got.N != 0 {
		t.Fatalf("dbJSON through the fake host = %+v, %v", got, err)
	}
}
