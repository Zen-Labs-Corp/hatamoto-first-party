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

// Real-Postgres tests run against the database named by QUOTES_PG_URL
// and skip when it is unset. The role must be NOSUPERUSER NOCREATEROLE with
// CREATE on the database, as the plugin role of the host is. Each test gets a
// fresh schema, owned by that role, dropped when the test ends. pgx is used in
// test files only: the plugin itself talks to the host.
const pgEnv = "QUOTES_PG_URL"

type pgEnvT struct {
	pool   *pgxpool.Pool
	schema string
	// settings is the JSON the fake host answers for settings.get; empty means {}.
	settings string
	// mails holds the arguments of each mail.send call; mailMu guards it for
	// the parallel tests.
	mails  []map[string]any
	mailMu sync.Mutex
	// zone is the site time zone the fake host reports; empty means UTC.
	zone string
}

// openPG connects, creates the schema, applies the migrations and installs the
// fake host (callHost) once; set it before any goroutine starts.
func openPG(t *testing.T) *pgEnvT {
	t.Helper()
	e := openPGBare(t)
	e.migrate(t)
	orig := callHost
	resetMemo()
	t.Cleanup(func() { callHost = orig; resetMemo() })
	callHost = e.host
	return e
}

// openPGBare connects and creates the schema, with no tables and no fake host.
func openPGBare(t *testing.T) *pgEnvT {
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
	e := &pgEnvT{pool: pool, schema: "quotes_t_" + hex.EncodeToString(rnd[:])}
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+e.schema); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA "+e.schema+" CASCADE")
		pool.Close()
	})
	return e
}

var sqlLineComment = regexp.MustCompile(`(?m)--[^\n]*$`)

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
	e.applyMigrations(t, files)
}

// applyMigrations applies the Up part of the given files, in order.
func (e *pgEnvT) applyMigrations(t *testing.T, files []string) {
	t.Helper()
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
	case sdk.FnMailSend:
		a, _ := args.(map[string]any)
		e.mailMu.Lock()
		e.mails = append(e.mails, a)
		e.mailMu.Unlock()
		return nil
	case sdk.FnSiteInfo:
		zone := e.zone
		if zone == "" {
			zone = "UTC"
		}
		return json.Unmarshal([]byte(`{"title":"Test site","time_zone":"`+zone+`"}`), out)
	case sdk.FnEntitiesGet:
		return json.Unmarshal([]byte(`{"url":"https://example.com/quote"}`), out)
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

func TestPGMigrationsApply(t *testing.T) {
	e := openPG(t)
	for _, tbl := range []string{"customers", "requests", "request_events", "quotes", "quote_versions", "quote_lines",
		"acceptances", "payments", "webhook_events", "followups", "review_requests", "templates", "template_lines", "quote_minimums"} {
		n := count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2`, e.schema, tbl)
		if n != 1 {
			t.Errorf("table %s missing in schema %s", tbl, e.schema)
		}
	}
	// The fake host reaches the same schema.
	var got struct{ N int }
	if err := dbJSON(`SELECT jsonb_build_object('n', (SELECT count(*) FROM requests))`, &got); err != nil || got.N != 0 {
		t.Fatalf("dbJSON through the fake host = %+v, %v", got, err)
	}
}

// TestPGUpgradeFrom050 applies the 0.5.0 migrations (001-004), seeds a
// request, a quote and a payment, then applies 005 and checks nothing moved.
func TestPGUpgradeFrom050(t *testing.T) {
	url := os.Getenv(pgEnv)
	if url == "" {
		t.Skip(pgEnv + " not set: skipping real-Postgres tests")
	}
	e := openPGBare(t)
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) < 5 {
		t.Fatalf("migrations = %v, %v", files, err)
	}
	sort.Strings(files)
	e.applyMigrations(t, files[:4])
	seed(t, e, `INSERT INTO customers (name, email, email_key) VALUES ('Priya Shah', 'priya@example.com', 'priya@example.com')`)
	seed(t, e, `INSERT INTO requests (id, form_id, form_slug, submission_id, customer_id, status, submitted_at)
		SELECT 1, 'f', 'quote-request', 's1', id, 'quoted', now() FROM customers`)
	seed(t, e, `INSERT INTO quotes (id, request_id, number, prefix) VALUES (1, 1, 1001, 'Q-')`)
	seed(t, e, `INSERT INTO quote_versions (quote_id, version, rev, currency) VALUES (1, 1, 1, 'GBP')`)
	seed(t, e, `INSERT INTO acceptances (id, quote_id, version, state, typed_name, version_hash, accepted_at)
		VALUES (1, 1, 1, 'accepted', 'A', $1, now())`, strings.Repeat("a", 64))
	seed(t, e, `INSERT INTO payments (acceptance_id, attempt, session_id, amount_minor, currency, status, expires_at)
		VALUES (1, 1, 'cs_test_1', 5000, 'GBP', 'paid', now())`)
	e.applyMigrations(t, files[4:])
	if n := count(t, e, `SELECT count(*) FROM payments WHERE session_id = 'cs_test_1' AND date_id IS NULL AND lost_date_at IS NULL AND refunded_at IS NULL AND refund_id IS NULL`); n != 1 {
		t.Fatalf("payment after upgrade: %d rows with null new columns, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM quotes WHERE id = 1 AND date_resource IS NULL AND date_on IS NULL`); n != 1 {
		t.Fatalf("quote after upgrade: %d rows with null new columns, want 1", n)
	}
	for _, tbl := range []string{"resources_cache", "dates", "date_queue", "seasons", "date_prices", "special_dates", "cal_tokens"} {
		if n := count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2`, e.schema, tbl); n != 1 {
			t.Errorf("table %s missing after upgrade", tbl)
		}
	}
}

// TestPGUpgradeFrom051 applies 001-005, seeds a request and a quote, then
// applies 006 and checks the request kept its row with empty new columns.
func TestPGUpgradeFrom051(t *testing.T) {
	url := os.Getenv(pgEnv)
	if url == "" {
		t.Skip(pgEnv + " not set: skipping real-Postgres tests")
	}
	e := openPGBare(t)
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) < 6 {
		t.Fatalf("migrations = %v, %v", files, err)
	}
	sort.Strings(files)
	e.applyMigrations(t, files[:5])
	seed(t, e, `INSERT INTO customers (name, email, email_key) VALUES ('Priya Shah', 'priya@example.com', 'priya@example.com')`)
	seed(t, e, `INSERT INTO requests (id, form_id, form_slug, submission_id, customer_id, status, submitted_at)
		SELECT 1, 'f', 'quote-request', 's1', id, 'quoted', now() FROM customers`)
	seed(t, e, `INSERT INTO quotes (id, request_id, number, prefix) VALUES (1, 1, 1001, 'Q-')`)
	e.applyMigrations(t, files[5:])
	if n := count(t, e, `SELECT count(*) FROM requests WHERE id = 1 AND asked_date IS NULL AND units IS NULL AND resource = '' AND budget = ''`); n != 1 {
		t.Fatalf("request after upgrade: %d rows with empty new columns, want 1", n)
	}
	for _, tbl := range []string{"templates", "template_lines", "quote_minimums"} {
		if n := count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2`, e.schema, tbl); n != 1 {
			t.Errorf("table %s missing after upgrade", tbl)
		}
	}
}
