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
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"hatamoto.dev/sdk"
)

// Real-Postgres tests run against the database named by CG_TEST_DATABASE_URL
// and skip when it is unset. The role must be NOSUPERUSER NOCREATEROLE with
// CREATE on the database, as the plugin role of the host is. Each test gets a
// fresh schema, owned by that role, dropped when the test ends. pgx is used in
// test files only: the plugin itself talks to the host.
const pgEnv = "CG_TEST_DATABASE_URL"

type pgEnvT struct {
	pool   *pgxpool.Pool
	schema string
	// settings is the JSON the fake host answers for settings.get; empty means {}.
	settings string
	// other answers every non-db, non-settings host call (entities.*, media.list); nil = unavailable.
	other func(fn string, args map[string]any) (string, error)
	calls []string // fn names of non-db calls, in order
	mu    sync.Mutex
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
	e := &pgEnvT{pool: pool, schema: "cg_t_" + hex.EncodeToString(rnd[:])}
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
	case sdk.FnDBQuery, sdk.FnDBExec:
		return e.run(fn, args, out)
	}
	e.mu.Lock()
	e.calls = append(e.calls, fn)
	other := e.other
	e.mu.Unlock()
	if other == nil {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "fake host: unsupported call " + fn}
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	res, err := other(fn, m)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal([]byte(res), out)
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

// TestPGMigrationsApply checks migration 001 creates every contract table
// and that a query through the fake host works.
func TestPGMigrationsApply(t *testing.T) {
	e := openPG(t)
	for _, tbl := range contractTables {
		if n := count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2`, e.schema, tbl); n != 1 {
			t.Errorf("table %s missing", tbl)
		}
	}
	var res struct {
		Rows [][]any `json:"rows"`
	}
	if err := callHost(sdk.FnDBQuery, map[string]any{"sql": "SELECT count(*) FROM cg_galleries", "args": []any{}}, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 1 || res.Rows[0][0] != float64(0) {
		t.Fatalf("rows = %v", res.Rows)
	}
}
