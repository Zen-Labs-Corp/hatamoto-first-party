package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"hatamoto.dev/sdk"
)

// Real-Postgres tests run against the database named by FIXTURES_TEST_DATABASE_URL
// and skip when it is unset. The role must be NOSUPERUSER NOCREATEROLE with
// CREATE on the database, as the plugin role of the host is. Each test gets a
// fresh schema, dropped when the test ends. pgx is used in test files only: the
// plugin itself talks to the host.
const pgEnvVar = "FIXTURES_TEST_DATABASE_URL"

var (
	sqlLineComment = regexp.MustCompile(`(?m)--.*$`)
	goosePart      = regexp.MustCompile(`(?s)-- \+goose Up(.*?)(-- \+goose Down|$)`)
)

type pgEnv struct {
	t      *testing.T
	pool   *pgxpool.Pool
	schema string
}

// openPG connects, creates the schema, applies the migrations and installs the
// fake host (callHost) once; set it before any goroutine starts.
func openPG(t *testing.T) *pgEnv {
	t.Helper()
	url := os.Getenv(pgEnvVar)
	if url == "" {
		t.Skip(pgEnvVar + " not set: skipping real-Postgres tests")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("%s: %v", pgEnvVar, err)
	}
	cfg.MaxConns = 4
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
		t.Fatal("use a NOSUPERUSER NOCREATEROLE role in " + pgEnvVar)
	}
	var rnd [6]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	e := &pgEnv{t: t, pool: pool, schema: "fixtures_t_" + hex.EncodeToString(rnd[:])}
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+e.schema); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA "+e.schema+" CASCADE")
		pool.Close()
	})
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = e.host
	e.migrate()
	return e
}

// migrate applies the Up part of every migration, in file order, one statement
// at a time (core splits on ";" after dropping "--" comments).
func (e *pgEnv) migrate() {
	e.t.Helper()
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		e.t.Fatalf("no migrations: %v", err)
	}
	sort.Strings(files)
	ctx := context.Background()
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			e.t.Fatal(err)
		}
		m := goosePart.FindSubmatch(raw)
		if m == nil {
			e.t.Fatalf("%s: no goose Up section", f)
		}
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			e.t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
			e.t.Fatal(err)
		}
		for _, stmt := range strings.Split(sqlLineComment.ReplaceAllString(string(m[1]), ""), ";") {
			if strings.TrimSpace(stmt) == "" {
				continue
			}
			if _, err := tx.Exec(ctx, stmt); err != nil {
				_ = tx.Rollback(ctx)
				e.t.Fatalf("%s: %v: %.80q", f, err, stmt)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			e.t.Fatal(err)
		}
	}
}

// host is the fake host API on the real pool. It is safe for concurrent use.
func (e *pgEnv) host(fn string, args, out any) error {
	switch fn {
	case sdk.FnSettingsGet:
		return json.Unmarshal([]byte(`{}`), out)
	case sdk.FnLog:
		return nil
	case sdk.FnDBQuery, sdk.FnDBExec:
		return e.run(fn, args, out)
	}
	return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "fake host: unsupported call " + fn}
}

// run executes one statement in its own transaction with the search path set,
// as the host does, after the host SQL guard rules.
func (e *pgEnv) run(fn string, args, out any) error {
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
	assertGuard(e.t, a.SQL)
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
		return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: " + pe.Message}
	}
	return &sdk.HostError{Code: sdk.ErrUnavailable, Message: err.Error()}
}

// exec runs fixture SQL directly in the test schema and returns the first
// column of the first row, when the statement returns one.
func (e *pgEnv) exec(sql string, args ...any) (id int64, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		return 0, err
	}
	if strings.Contains(strings.ToUpper(sql), "RETURNING") {
		err = tx.QueryRow(ctx, sql, args...).Scan(&id)
	} else {
		_, err = tx.Exec(ctx, sql, args...)
	}
	if err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

// must is exec for statements that have to work.
func (e *pgEnv) must(sql string, args ...any) int64 {
	e.t.Helper()
	id, err := e.exec(sql, args...)
	if err != nil {
		e.t.Fatalf("seed: %v: %.80q", err, sql)
	}
	return id
}

// count returns the single integer a query selects, in the test schema.
func (e *pgEnv) count(sql string, args ...any) int64 {
	e.t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		e.t.Fatal(err)
	}
	var n int64
	if err := tx.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		e.t.Fatalf("count: %v: %.80q", err, sql)
	}
	return n
}

// text returns the single string a query selects.
func (e *pgEnv) text(sql string, args ...any) string {
	e.t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		e.t.Fatal(err)
	}
	var s string
	if err := tx.QueryRow(ctx, sql, args...).Scan(&s); err != nil {
		e.t.Fatalf("text: %v: %.80q", err, sql)
	}
	return s
}

// league is one season with a competition, a division and n sides.
type league struct {
	season, comp, div int64
	sides             []int64
}

func (e *pgEnv) seedLeague(name string, n int) league {
	e.t.Helper()
	var l league
	l.season = e.must(`INSERT INTO fx_seasons (name) VALUES ($1) RETURNING id`, name)
	l.comp = e.must(`INSERT INTO fx_competitions (season_id, name) VALUES ($1, 'League') RETURNING id`, l.season)
	l.div = e.must(`INSERT INTO fx_divisions (competition_id, name) VALUES ($1, 'Division 1') RETURNING id`, l.comp)
	for i := 1; i <= n; i++ {
		l.sides = append(l.sides, e.must(`INSERT INTO fx_sides (season_id, division_id, name) VALUES ($1, $2, $3) RETURNING id`,
			l.season, l.div, fmt.Sprintf("Side %02d", i)))
	}
	return l
}

// seedMatch adds one pending match between two sides of the league.
func (e *pgEnv) seedMatch(l league, home, away int, job any) int64 {
	e.t.Helper()
	return e.must(`INSERT INTO fx_matches (season_id, competition_id, division_id, home_side_id, away_side_id, kickoff, slug, job_id) `+
		`VALUES ($1, $2, $3, $4, $5, now() + interval '1 day', $6, $7) RETURNING id`,
		l.season, l.comp, l.div, l.sides[home], l.sides[away], fmt.Sprintf("m-%d-%d", home, away), job)
}

func TestPGMigration(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 3)
	e.seedMatch(l, 0, 1, nil)
	e.seedMatch(l, 1, 2, nil)

	if _, err := e.exec(`DELETE FROM fx_sides WHERE id = $1`, l.sides[0]); err == nil {
		t.Fatal("a side with matches was deleted alone")
	}
	if n := e.count(`SELECT count(*) FROM fx_sides`); n != 3 {
		t.Fatalf("sides left = %d, want 3", n)
	}
	if err := dbExec(`DELETE FROM fx_seasons WHERE id = $1`, l.season); err != nil {
		t.Fatalf("season delete: %v", err)
	}
	for _, table := range []string{"fx_competitions", "fx_divisions", "fx_sides", "fx_matches"} {
		if n := e.count(`SELECT count(*) FROM ` + table); n != 0 {
			t.Errorf("%s has %d rows after the season delete", table, n)
		}
	}
}

func TestPGClaim(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 12)
	for i := 0; i < 40; i++ {
		e.seedMatch(l, i%12, (i+1+i/12)%12, nil)
	}
	if n := e.count(`SELECT count(*) FROM fx_matches`); n != 40 {
		t.Fatalf("seeded %d matches", n)
	}

	got := make([][]syncRow, 2)
	var wg sync.WaitGroup
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rows, err := sqlStore{}.claim(15)
			if err != nil {
				t.Error(err)
			}
			got[i] = rows
		}()
	}
	wg.Wait()
	seen := map[int64]bool{}
	for _, rows := range got {
		if len(rows) != 15 {
			t.Errorf("claimed %d rows, want 15", len(rows))
		}
		for _, r := range rows {
			if seen[r.ID] {
				t.Errorf("row %d claimed twice", r.ID)
			}
			seen[r.ID] = true
		}
	}

	// 30 are leased: the next claim gets the other 10, then nothing.
	rest, err := sqlStore{}.claim(15)
	if err != nil || len(rest) != 10 {
		t.Fatalf("third claim = %d rows, %v; want 10", len(rest), err)
	}
	for _, r := range rest {
		if seen[r.ID] {
			t.Errorf("leased row %d claimed again", r.ID)
		}
	}
	if again, err := (sqlStore{}).claim(15); err != nil || len(again) != 0 {
		t.Fatalf("claim with everything leased = %d rows, %v", len(again), err)
	}

	// After release the rows are claimable again.
	var ids []int64
	for _, r := range rest {
		ids = append(ids, r.ID)
	}
	if err := (sqlStore{}).release(ids); err != nil {
		t.Fatal(err)
	}
	if back, err := (sqlStore{}).claim(15); err != nil || len(back) != 10 {
		t.Fatalf("claim after release = %d rows, %v; want 10", len(back), err)
	}
	// An expired lease is claimable too.
	e.must(`UPDATE fx_matches SET claimed_until = now() - interval '1 minute' WHERE id = $1`, ids[0])
	if back, err := (sqlStore{}).claim(15); err != nil || len(back) != 1 || back[0].ID != ids[0] {
		t.Fatalf("claim after lease expiry = %v, %v", back, err)
	}
}

func TestPGRecordAndSync(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 3)
	st := sqlStore{}

	// An edit during the write (version 2 against a create of version 1) stays an update.
	id := e.seedMatch(l, 0, 1, nil)
	e.must(`UPDATE fx_matches SET version = 2 WHERE id = $1`, id)
	if err := st.recordCreated(id, "ent-1", 1); err != nil {
		t.Fatal(err)
	}
	if s := e.text(`SELECT sync FROM fx_matches WHERE id = $1`, id); s != "update" {
		t.Errorf("sync after a stale recordCreated = %q, want update", s)
	}
	if err := st.recordCreated(id, "ent-1", 2); err != nil {
		t.Fatal(err)
	}
	if s := e.text(`SELECT sync FROM fx_matches WHERE id = $1`, id); s != "none" {
		t.Errorf("sync after a current recordCreated = %q, want none", s)
	}

	// Five failures park a row in error.
	bad := e.seedMatch(l, 1, 2, nil)
	for i := 1; i <= 5; i++ {
		if err := st.failRow(bad, "rate_limited"); err != nil {
			t.Fatal(err)
		}
		want := "create"
		if i == 5 {
			want = "error"
		}
		if s := e.text(`SELECT sync FROM fx_matches WHERE id = $1`, bad); s != want {
			t.Fatalf("sync after %d failures = %q, want %s", i, s, want)
		}
	}

	// A job with nothing pending is closed; one with a pending row is not.
	done := e.must(`INSERT INTO fx_jobs (kind, season_id, total) VALUES ('generate', $1, 1) RETURNING id`, l.season)
	e.must(`UPDATE fx_matches SET job_id = $1 WHERE id = $2`, done, id)
	open := e.must(`INSERT INTO fx_jobs (kind, season_id, total) VALUES ('generate', $1, 1) RETURNING id`, l.season)
	e.must(`UPDATE fx_matches SET job_id = $1, sync = 'create', attempts = 0 WHERE id = $2`, open, bad)
	// A season being deleted goes once it has no matches.
	gone := e.must(`INSERT INTO fx_seasons (name, deleting) VALUES ('Old', true) RETURNING id`)
	kept := e.must(`INSERT INTO fx_seasons (name, deleting) VALUES ('Busy', true) RETURNING id`)
	e.must(`INSERT INTO fx_sides (season_id, name) VALUES ($1, 'A') RETURNING id`, kept)
	e.must(`INSERT INTO fx_sides (season_id, name) VALUES ($1, 'B') RETURNING id`, kept)
	e.must(`INSERT INTO fx_matches (season_id, home_side_id, away_side_id, kickoff, slug) `+
		`SELECT $1, a.id, b.id, now(), 'busy' FROM fx_sides a, fx_sides b WHERE a.season_id = $1 AND a.name = 'A' AND b.season_id = $1 AND b.name = 'B' RETURNING id`, kept)
	finishWork()
	if s := e.text(`SELECT status FROM fx_jobs WHERE id = $1`, done); s != "done" {
		t.Errorf("finished job status = %q", s)
	}
	if s := e.text(`SELECT status FROM fx_jobs WHERE id = $1`, open); s != "running" {
		t.Errorf("job with a pending row status = %q", s)
	}
	if n := e.count(`SELECT count(*) FROM fx_seasons WHERE id = $1`, gone); n != 0 {
		t.Error("deleting season without matches was kept")
	}
	if n := e.count(`SELECT count(*) FROM fx_seasons WHERE id = $1`, kept); n != 1 {
		t.Error("deleting season with matches was dropped")
	}

	// Job rows go 7 days after they finish.
	old := e.must(`INSERT INTO fx_jobs (kind, status, finished_at) VALUES ('import', 'done', now() - interval '8 days') RETURNING id`)
	recent := e.must(`INSERT INTO fx_jobs (kind, status, finished_at) VALUES ('import', 'done', now() - interval '6 days') RETURNING id`)
	if err := dbExec(sqlPruneJobs); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM fx_jobs WHERE id = $1`, old); n != 0 {
		t.Error("job older than 7 days was kept")
	}
	if n := e.count(`SELECT count(*) FROM fx_jobs WHERE id = $1`, recent); n != 1 {
		t.Error("job younger than 7 days was pruned")
	}
}

func TestPGGenerateInsert(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 12)
	sides := make([]genSide, len(l.sides))
	for i, id := range l.sides {
		sides[i] = genSide{ID: id, Name: fmt.Sprintf("Side %02d", i+1)}
	}
	loc := time.UTC
	rounds, err := schedule(sides, genOptions{Double: true, FirstDate: "2026-09-05", Time: "14:00", EveryDays: 7}, loc)
	if err != nil {
		t.Fatal(err)
	}
	type record struct {
		Round     int    `json:"round"`
		Home      int64  `json:"home"`
		Away      int64  `json:"away"`
		Kickoff   string `json:"kickoff"`
		VenueID   any    `json:"venue_id"`
		VenueSlug any    `json:"venue_slug"`
		VenueText any    `json:"venue_text"`
		Slug      string `json:"slug"`
	}
	var records []record
	for _, rd := range rounds {
		for _, m := range rd.Matches {
			slug := matchSlug(matchView{HomeName: m.Home.Name, AwayName: m.Away.Name, Kickoff: m.Kickoff}, loc)
			records = append(records, record{m.Round, m.Home.ID, m.Away.ID, timeArg(m.Kickoff), nil, nil, nil, slug})
		}
	}
	if len(records) != 132 {
		t.Fatalf("schedule made %d matches, want 132", len(records))
	}
	body, _ := json.Marshal(records)
	var res struct {
		JobID   *int64 `json:"job_id"`
		Matches int    `json:"matches"`
	}
	if err := dbJSON(sqlGenerate, &res, l.season, l.comp, l.div, string(body), "owner-1"); err != nil {
		t.Fatal(err)
	}
	if res.JobID == nil || res.Matches != 132 {
		t.Fatalf("generate = %+v", res)
	}
	if n := e.count(`SELECT count(*) FROM fx_matches WHERE job_id = $1 AND sync = 'create'`, *res.JobID); n != 132 {
		t.Errorf("%d matches on the job, want 132", n)
	}
	if n := e.count(`SELECT count(*) FROM fx_jobs`); n != 1 {
		t.Errorf("%d jobs, want 1", n)
	}
	if n := e.count(`SELECT total FROM fx_jobs`); n != 132 {
		t.Errorf("job total = %d", n)
	}

	// A second request finds the division taken: no job, no matches.
	var again struct {
		JobID   *int64 `json:"job_id"`
		Matches int    `json:"matches"`
	}
	if err := dbJSON(sqlGenerate, &again, l.season, l.comp, l.div, string(body), "owner-1"); err != nil {
		t.Fatal(err)
	}
	if again.JobID != nil || again.Matches != 0 || e.count(`SELECT count(*) FROM fx_matches`) != 132 {
		t.Errorf("second generate = %+v", again)
	}
}

// A manual match without a division holds a slot the generate guard cannot
// see by division. Generate must leave that slot out and still write the rest,
// and the same slot twice in one statement must not abort it either (the
// planned total then exceeds the inserted rows, which the handler corrects).
func TestPGGenerateAndImportSkipTakenSlots(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 3)
	const kick = "2026-08-15T12:00:00Z"
	e.must(`INSERT INTO fx_matches (season_id, competition_id, home_side_id, away_side_id, kickoff, slug) `+
		`VALUES ($1, $2, $3, $4, $5::timestamptz, 'manual') RETURNING id`, l.season, l.comp, l.sides[0], l.sides[1], kick)
	rec := func(h, a int) string {
		return fmt.Sprintf(`{"round":1,"home":%d,"away":%d,"kickoff":%q,"slug":"s-%d-%d"}`, l.sides[h], l.sides[a], kick, h, a)
	}
	body := "[" + rec(0, 1) + "," + rec(1, 2) + "," + rec(1, 2) + "]"
	var res struct {
		JobID   *int64 `json:"job_id"`
		Total   int    `json:"total"`
		Matches int    `json:"matches"`
	}
	if err := dbJSON(sqlGenerate, &res, l.season, l.comp, l.div, body, "u1"); err != nil {
		t.Fatal(err)
	}
	if res.JobID == nil || res.Total != 2 || res.Matches != 1 {
		t.Fatalf("generate %+v, want a job planned for 2 with 1 inserted", res)
	}
	if n := e.count(`SELECT count(*) FROM fx_matches WHERE season_id = $1`, l.season); n != 2 {
		t.Fatalf("%d matches, want 2", n)
	}
}
