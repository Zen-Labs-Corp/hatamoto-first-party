package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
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

func jsonInto(raw string, out any) error { return json.Unmarshal([]byte(raw), out) }

// sealFake answers data.seal and data.open for the fake hosts. A sealed value
// opens only with the context it was sealed with. It is safe for concurrent use.
type sealFake struct {
	mu     sync.Mutex
	sealed map[string][2]string // sealed text -> context, plaintext
}

func (s *sealFake) handle(fn string, args, out any) (ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch fn {
	case sdk.FnDataSeal:
		a := args.(sdk.DataSealArgs)
		sum := sha256.Sum256([]byte(a.Context + "\x00" + a.Plaintext))
		text := "fake-seal:" + hex.EncodeToString(sum[:])[:40]
		if s.sealed == nil {
			s.sealed = map[string][2]string{}
		}
		s.sealed[text] = [2]string{a.Context, a.Plaintext}
		return true, jsonInto(`{"sealed":"`+text+`"}`, out)
	case sdk.FnDataOpen:
		a := args.(sdk.DataOpenArgs)
		e, found := s.sealed[a.Sealed]
		if !found || e[0] != a.Context {
			return true, &sdk.HostError{Code: sdk.ErrUnavailable, Message: "cannot open"}
		}
		b, _ := json.Marshal(sdk.DataOpenResult{Plaintext: e[1]})
		return true, jsonInto(string(b), out)
	}
	return false, nil
}

// Real-Postgres tests run against the database named by PTI_TEST_DATABASE_URL
// and skip when it is unset. The role must be NOSUPERUSER NOCREATEROLE with
// CREATE on the database, as the plugin role of the host is. Each test gets a
// fresh schema, owned by that role, dropped when the test ends. pgx is used in
// test files only: the plugin itself talks to the host.
const pgEnv = "PTI_TEST_DATABASE_URL"

type pgEnvT struct {
	pool   *pgxpool.Pool
	schema string
	// settings is the JSON the fake host answers for settings.get; empty means
	// {}.
	settings string
	// seal answers data.seal and data.open.
	seal sealFake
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
	e := &pgEnvT{pool: pool, schema: "pti_t_" + hex.EncodeToString(rnd[:])}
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
	case sdk.FnDataSeal, sdk.FnDataOpen:
		_, err := e.seal.handle(fn, args, out)
		return err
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
	// The real host binds a JSON array as its JSON text, so ANY($1::text[])
	// on a Go slice fails there with "malformed array literal". Do the same.
	for i, v := range a.Args {
		switch v.(type) {
		case []any, map[string]any:
			enc, err := json.Marshal(v)
			if err != nil {
				return err
			}
			a.Args[i] = string(enc)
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
	for _, tbl := range []string{
		"pti_meta", "pti_forms", "pti_form_versions", "pti_consent_texts", "pti_people",
		"pti_responses", "pti_response_steps", "pti_consents", "pti_links", "pti_readers",
		"pti_access_requests", "pti_access_log", "pti_mail_queue",
	} {
		n := count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2`, e.schema, tbl)
		if n != 1 {
			t.Errorf("table %s missing in schema %s", tbl, e.schema)
		}
	}
	// The fake host reaches the same schema.
	var got struct{ N int }
	if err := dbJSON(`SELECT jsonb_build_object('n', (SELECT count(*) FROM pti_forms))`, &got); err != nil || got.N != 0 {
		t.Fatalf("dbJSON through the fake host = %+v, %v", got, err)
	}
	// A starter can never be live.
	err := dbExec(`INSERT INTO pti_forms (slug, title, status, starter, retention_months) VALUES ('a', 'A', 'live', true, 12)`)
	if err == nil {
		t.Error("a live starter was accepted")
	}
	// A live form needs a retention period.
	if err := dbExec(`INSERT INTO pti_forms (slug, title, status) VALUES ('b', 'B', 'live')`); err == nil {
		t.Error("a live form without retention was accepted")
	}
	// One draft per form.
	if err := dbExec(`INSERT INTO pti_forms (slug, title) VALUES ('c', 'C')`); err != nil {
		t.Fatal(err)
	}
	const draft = `INSERT INTO pti_form_versions (form, version, definition) SELECT id, $1, '{}' FROM pti_forms WHERE slug = 'c'`
	if err := dbExec(draft, 1); err != nil {
		t.Fatal(err)
	}
	err = dbExec(draft, 2)
	if err == nil || !isUniqueViolation(err, "pti_form_versions_draft_idx") {
		t.Errorf("second draft = %v, want a pti_form_versions_draft_idx conflict", err)
	}
}
