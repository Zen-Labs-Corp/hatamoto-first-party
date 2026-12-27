package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"hatamoto.dev/sdk"
)

// Real-Postgres tests run against the database named by CLASS_TEST_DATABASE_URL
// and skip when it is unset. The role must be NOSUPERUSER NOCREATEROLE with
// CREATE on the database, as the plugin role of the host is. Each test gets a
// fresh schema, owned by that role, dropped when the test ends. pgx is used in
// test files only: the plugin itself talks to the host.
const pgEnv = "CLASS_TEST_DATABASE_URL"

type pgEnvT struct {
	pool   *pgxpool.Pool
	schema string
	// settings is the JSON the fake host answers for settings.get; empty means
	// the contract defaults (empty object).
	settings string
	// entries are the entities the fake host serves, by schema slug.
	entries map[string][]fakeEntry
}

// fakeEntry is one class, instructor or space entry of the fake host. Slug and
// Attributes are optional (a space has both).
type fakeEntry struct {
	ID, Name   string
	Slug       string
	Attributes map[string]any
}

// openPG connects, creates the schema, applies the migrations and installs the
// fake host (callHost) once; set it before any goroutine starts.
func openPG(t *testing.T) *pgEnvT {
	t.Helper()
	url := os.Getenv(pgEnv)
	if url == "" {
		t.Skip(pgEnv + " not set: skipping real-Postgres tests")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("%s: %v", pgEnv, err)
	}
	cfg.MaxConns = 2 // mirrors the host pool
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var privileged bool
	if err := pool.QueryRow(ctx, `SELECT rolsuper OR rolcreaterole FROM pg_roles WHERE rolname = current_user`).Scan(&privileged); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	if privileged {
		pool.Close()
		t.Fatal("use a NOSUPERUSER NOCREATEROLE role in " + pgEnv)
	}
	var rnd [6]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	e := &pgEnvT{pool: pool, schema: "cb_t_" + hex.EncodeToString(rnd[:])}
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+e.schema); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA "+e.schema+" CASCADE")
		pool.Close()
	})
	e.migrate(t)

	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = e.host
	return e
}

var goosePart = regexp.MustCompile(`(?s)-- \+goose Up(.*?)(-- \+goose Down|$)`)

// migrate applies the Up part of every migration, in file order, one
// statement at a time (core splits on ";" after dropping "--" comments).
func (e *pgEnvT) migrate(t *testing.T) {
	t.Helper()
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	sort.Strings(files)
	ctx := context.Background()
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m := goosePart.FindSubmatch(raw)
		if m == nil {
			t.Fatalf("%s: no goose Up section", f)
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

// host is the fake host API on the real pool. It is safe for concurrent use.
func (e *pgEnvT) host(fn string, args, out any) error {
	switch fn {
	case sdk.FnSettingsGet:
		raw := e.settings
		if raw == "" {
			raw = `{}`
		}
		return json.Unmarshal([]byte(raw), out)
	case sdk.FnLog:
		return nil
	case sdk.FnEntitiesGet, sdk.FnEntitiesList:
		return e.entities(fn, args, out)
	case sdk.FnDBQuery, sdk.FnDBExec:
		return e.run(fn, args, out)
	}
	return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "fake host: unsupported call " + fn}
}

// run executes one statement in its own transaction with the search path set,
// as the host does.
func (e *pgEnvT) run(fn string, args, out any) error {
	// Pass the arguments through JSON first: the host receives JSON.
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	var a struct {
		SQL  string `json:"sql"`
		Args []any  `json:"args"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&a); err != nil {
		return err
	}
	for i, v := range a.Args {
		if n, ok := v.(json.Number); ok {
			if iv, err := n.Int64(); err == nil {
				a.Args[i] = iv
			} else if fv, err := n.Float64(); err == nil {
				a.Args[i] = fv
			}
		}
	}
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: err.Error()}
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		return hostErr(err)
	}
	var result any
	if fn == sdk.FnDBExec {
		tag, err := tx.Exec(ctx, a.SQL, a.Args...)
		if err != nil {
			return hostErr(err)
		}
		result = map[string]any{"rows_affected": tag.RowsAffected()}
	} else {
		rows, err := tx.Query(ctx, a.SQL, a.Args...)
		if err != nil {
			return hostErr(err)
		}
		table := [][]any{}
		for rows.Next() {
			vals, err := rows.Values()
			if err != nil {
				rows.Close()
				return hostErr(err)
			}
			table = append(table, vals)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return hostErr(err)
		}
		result = map[string]any{"rows": table}
	}
	if err := tx.Commit(ctx); err != nil {
		return hostErr(err)
	}
	if out == nil {
		return nil
	}
	b, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// hostErr maps a Postgres error as the host does: no SQLSTATE, only the message.
func hostErr(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		if pe.Code == "57014" {
			return &sdk.HostError{Code: sdk.ErrTimeout, Message: "database: " + pe.Message}
		}
		return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: " + pe.Message}
	}
	return &sdk.HostError{Code: sdk.ErrUnavailable, Message: err.Error()}
}

// seed runs fixture SQL directly in the test schema (not through the plugin).
func seed(t *testing.T, e *pgEnvT, sql string, args ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("seed: %v: %.80q", err, sql)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// count returns the single integer a query selects, in the test schema.
func count(t *testing.T, e *pgEnvT, sql string, args ...any) int64 {
	t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := tx.QueryRow(ctx, sql, args...).Scan(&n); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("count: %v: %.80q", err, sql)
	}
	return n
}

// entities answers entities.get ({id} or {slug, schema_slug}) and entities.list ({schema_slug}) from
// e.entries. The list is one page.
func (e *pgEnvT) entities(fn string, args, out any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	var a struct {
		ID         string `json:"id"`
		Slug       string `json:"slug"`
		SchemaSlug string `json:"schema_slug"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	item := func(slug string, f fakeEntry) map[string]any {
		m := map[string]any{"id": f.ID, "name": f.Name, "schema_slug": slug, "status": "published"}
		if f.Slug != "" {
			m["slug"], m["path"] = f.Slug, "/"+f.Slug
		}
		if f.Attributes != nil {
			m["attributes"] = f.Attributes
		}
		return m
	}
	var result any
	if fn == sdk.FnEntitiesGet {
		for slug, list := range e.entries {
			for _, f := range list {
				if (a.ID != "" && f.ID == a.ID) || (a.Slug != "" && f.Slug == a.Slug && (a.SchemaSlug == "" || a.SchemaSlug == slug)) {
					result = item(slug, f)
				}
			}
		}
		if result == nil {
			return &sdk.HostError{Code: sdk.ErrNotFound, Message: "fake host: no such entity"}
		}
	} else {
		items := []map[string]any{}
		for _, f := range e.entries[a.SchemaSlug] {
			items = append(items, item(a.SchemaSlug, f))
		}
		result = map[string]any{"items": items, "next_cursor": ""}
	}
	b, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// tables are the 16 tables of CONTRACT.md section 14.
var tables = []string{
	"cb_rooms", "cb_rules", "cb_sessions", "cb_bookings", "cb_waitlist", "cb_customers",
	"cb_products", "cb_purchases", "cb_credits", "cb_memberships", "cb_signin_tokens",
	"cb_auth_sessions", "cb_terms_acceptances", "cb_mail_queue", "cb_webhook_events", "cb_audit",
}

// TestPGMigrationsApplyTwice applies the Up section a second time (core may
// replay it) and finds every table.
func TestPGMigrationsApplyTwice(t *testing.T) {
	e := openPG(t)
	e.migrate(t)
	for _, tbl := range tables {
		n := count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2`, e.schema, tbl)
		if n != 1 {
			t.Errorf("table %s missing in schema %s", tbl, e.schema)
		}
		if n := count(t, e, "SELECT count(*) FROM "+tbl); n != 0 {
			t.Errorf("%s has %d rows after a fresh migration", tbl, n)
		}
	}
}
