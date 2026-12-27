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

var sqlLineComment = regexp.MustCompile(`(?m)--.*$`)

// Real-Postgres tests run against the database named by MEMBERS_TEST_DATABASE_URL
// and skip when it is unset. The role must be NOSUPERUSER NOCREATEROLE with
// CREATE on the database, as the plugin role of the host is. Each test gets a
// fresh schema, owned by that role, dropped when the test ends. pgx is used in
// test files only: the plugin itself talks to the host.
const pgEnvVar = "MEMBERS_TEST_DATABASE_URL"

type pgEnv struct {
	pool   *pgxpool.Pool
	schema string
	// settings is the JSON the fake host answers for settings.get.
	settings string
	// entities answers entities.get by id; tagPaths answers entities.list.
	entities []map[string]any
	tagPaths []string
	mu       sync.Mutex
	mails    int
}

// openPG connects, creates the schema, applies the migrations and installs the
// fake host (callHost) once; set it before any goroutine starts.
func openPG(t *testing.T) *pgEnv {
	t.Helper()
	e := openPGBare(t)
	e.migrate(t)
	return e
}

// openPGBare is openPG without the migrations, for tests that apply them in steps.
func openPGBare(t *testing.T) *pgEnv {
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
		t.Fatal("use a NOSUPERUSER NOCREATEROLE role in " + pgEnvVar)
	}
	var rnd [6]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	e := &pgEnv{pool: pool, schema: "members_t_" + hex.EncodeToString(rnd[:])}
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
	return e
}

var goosePart = regexp.MustCompile(`(?s)-- \+goose Up(.*?)(-- \+goose Down|$)`)

// migrate applies every migration, then drops the seeded default list: tests
// written before 005 assume a site with no list.
func (e *pgEnv) migrate(t *testing.T) {
	t.Helper()
	e.migrateFresh(t)
	seed(t, e, `DELETE FROM segments WHERE kind = 'list' AND slug = 'newsletter'`)
}

// migrateFresh applies the Up part of every migration, in file order.
func (e *pgEnv) migrateFresh(t *testing.T) {
	t.Helper()
	e.applyMigrations(t, "migrations/*.sql")
}

// applyMigrations applies the Up part of the migrations matching glob, in file
// order, one statement at a time (core splits on ";" after dropping "--" comments).
func (e *pgEnv) applyMigrations(t *testing.T, glob string) {
	t.Helper()
	files, err := filepath.Glob(glob)
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations match %s: %v", glob, err)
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
func (e *pgEnv) host(fn string, args, out any) error {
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
		return fakeSeal(fn, args, out, false)
	case sdk.FnDBQuery, sdk.FnDBExec:
		return e.run(fn, args, out)
	case sdk.FnEntitiesGet:
		var a struct {
			ID string `json:"id"`
		}
		b, _ := json.Marshal(args)
		_ = json.Unmarshal(b, &a)
		for _, ent := range e.entities {
			if ent["id"] == a.ID {
				b, _ := json.Marshal(ent)
				return json.Unmarshal(b, out)
			}
		}
		return &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such entry"}
	case sdk.FnEntitiesList:
		items := make([]map[string]string, len(e.tagPaths))
		for i, p := range e.tagPaths {
			items[i] = map[string]string{"path": p}
		}
		b, _ := json.Marshal(map[string]any{"items": items, "next_cursor": nil})
		return json.Unmarshal(b, out)
	case sdk.FnMailSend:
		e.mu.Lock()
		e.mails++
		e.mu.Unlock()
		return nil
	case "permissions":
		return json.Unmarshal([]byte(`{"granted":[],"requested":[]}`), out)
	}
	return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "fake host: unsupported call " + fn}
}

// run executes one statement in its own transaction with the search path set,
// as the host does.
func (e *pgEnv) run(fn string, args, out any) error {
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
func seed(t *testing.T, e *pgEnv, sql string, args ...any) {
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
func count(t *testing.T, e *pgEnv, sql string, args ...any) int64 {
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

// useOffsetClock runs the plugin clock on real time plus an offset the test
// moves: the database stamps rows with its own now(), so a fixed clock would
// make fresh rows look due in the future.
func useOffsetClock(t *testing.T) *time.Duration {
	t.Helper()
	var off time.Duration
	orig := now
	now = func() time.Time { return time.Now().Add(off) }
	t.Cleanup(func() { now = orig })
	return &off
}

// pgNewsletter opens the schema with the newsletter's fixtures: a published
// post, settings that allow sending, and one issue (id returned) sending to
// n active members, every send queued.
func pgNewsletter(t *testing.T, n int) (*pgEnv, int64) {
	t.Helper()
	e := openPG(t)
	e.settings = `{"postal_address":"1 Main St"}`
	e.entities = []map[string]any{composeEntity("published", map[string]any{attrBody: "<p>Hi</p>"})}
	seed(t, e, `INSERT INTO members (email, status, added_by, confirmed_at) SELECT 'm' || g || '@example.com', 'active', 'form', now() FROM generate_series(1, $1::int) g`, n)
	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider) VALUES ('e1', 'Hello', '{"kind":"everyone"}', 'now', 'sending', 'site')`)
	issueID := count(t, e, `SELECT id FROM issues`)
	seed(t, e, `INSERT INTO sends (issue_id, member_id, code, variant, state) SELECT $1::bigint, id, md5(id::text) || md5(email), 'full', 'queued' FROM members`, issueID)
	return e, issueID
}

func sendStates(t *testing.T, e *pgEnv) string {
	t.Helper()
	ctx := context.Background()
	rows, err := e.pool.Query(ctx, `SELECT state || '=' || count(*) FROM `+e.schema+`.sends GROUP BY state ORDER BY state`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// TestMigration003AppliesOnPG: 001 and 003 apply; the pair (issue, member) is
// unique; deleting a member removes its sends and welcome.
func TestMigration003AppliesOnPG(t *testing.T) {
	e, _ := pgNewsletter(t, 3)
	for _, tbl := range []string{"issues", "issue_links", "sends", "suppressions", "webhook_events", "welcomes", "email_segments", "newsletter_meta"} {
		if count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2`, e.schema, tbl) != 1 {
			t.Errorf("table %s missing", tbl)
		}
	}
	ctx := context.Background()
	_, err := e.pool.Exec(ctx, `INSERT INTO `+e.schema+`.sends (issue_id, member_id, code, variant, state) SELECT issue_id, member_id, 'x' || code, variant, state FROM `+e.schema+`.sends LIMIT 1`)
	if err == nil {
		t.Error("duplicate (issue, member) accepted")
	}
	seed(t, e, `INSERT INTO welcomes (member_id, code, state) SELECT id, 'w' || id, 'queued' FROM members`)
	seed(t, e, `DELETE FROM members WHERE email = 'm1@example.com'`)
	if n := count(t, e, `SELECT count(*) FROM sends`); n != 2 {
		t.Errorf("%d sends after the member was deleted, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM welcomes`); n != 2 {
		t.Errorf("%d welcomes after the member was deleted, want 2", n)
	}
}

// TestQueueResumePG is TestQueueResume on real SQL: a tick that runs out of
// budget after three sends leaves the rest queued, the next tick sends them.
func TestQueueResumePG(t *testing.T) {
	off := useOffsetClock(t)
	e, _ := pgNewsletter(t, 10)
	p := &qprov{claim: 10, batch: 1, step: 2500 * time.Millisecond, off: off}
	providerFn = func(nlSettings) (provider, error) { return p, nil }
	t.Cleanup(func() { providerFn = pickProvider })
	sendTick(newBudget())
	if got := sendStates(t, e); got != "queued=7 sent=3" {
		t.Fatalf("after tick 1: %s", got)
	}
	p.step = 0
	sendTick(newBudget())
	if got := sendStates(t, e); got != "sent=10" {
		t.Fatalf("after tick 2: %s", got)
	}
	if len(p.sent) != 10 || len(uniq(p.sent)) != 10 {
		t.Fatalf("%d calls, %d distinct", len(p.sent), len(uniq(p.sent)))
	}
	if st := count(t, e, `SELECT count(*) FROM issues WHERE state = 'done' AND finished_at IS NOT NULL`); st != 1 {
		t.Errorf("issue not done")
	}
}

// TestQueueIdempotentPG: a finished issue is not sent again; a row left
// sending whose lease ran out becomes unknown and is never sent.
func TestQueueIdempotentPG(t *testing.T) {
	off := useOffsetClock(t)
	e, _ := pgNewsletter(t, 5)
	p := &qprov{claim: 10, batch: 5, off: off}
	providerFn = func(nlSettings) (provider, error) { return p, nil }
	t.Cleanup(func() { providerFn = pickProvider })
	seed(t, e, `UPDATE sends SET state = 'sending', lease_until = now() + interval '1 minute' WHERE id = (SELECT min(id) FROM sends)`)
	*off = time.Hour
	sendTick(newBudget())
	if got := sendStates(t, e); got != "sent=4 unknown=1" {
		t.Fatalf("after tick: %s", got)
	}
	calls := len(p.sent)
	sendTick(newBudget())
	sendTick(newBudget())
	if len(p.sent) != calls || len(p.sent) != 4 {
		t.Fatalf("provider called again: %d messages", len(p.sent))
	}
	if got := sendStates(t, e); got != "sent=4 unknown=1" {
		t.Fatalf("after replay: %s", got)
	}
}

// TestQueueConcurrentClaimPG: two claimers at once get disjoint rows.
func TestQueueConcurrentClaimPG(t *testing.T) {
	useOffsetClock(t)
	_, issueID := pgNewsletter(t, 200)
	var wg sync.WaitGroup
	got := make([][]queueRow, 2)
	errs := make([]error, 2)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = dbJSON(sqlClaim, &got[i], timeArg(now()), timeArg(now().Add(leaseTime)), 150, idsJSON([]int64{issueID}))
		}()
	}
	wg.Wait()
	seen := map[int64]bool{}
	total := 0
	for i := range got {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		for _, r := range got[i] {
			if seen[r.ID] {
				t.Fatalf("row %d claimed twice", r.ID)
			}
			seen[r.ID] = true
			total++
		}
	}
	if total != 200 {
		t.Errorf("claimed %d of 200", total)
	}
}

// TestQueueDrains20kPG: the real SQL drains 20,000 rows in the number of ticks
// the claim arithmetic gives.
func TestQueueDrains20kPG(t *testing.T) {
	off := useOffsetClock(t)
	e, _ := pgNewsletter(t, 20000)
	const claim = 500
	p := &qprov{claim: claim, batch: claim, off: off}
	providerFn = func(nlSettings) (provider, error) { return p, nil }
	t.Cleanup(func() { providerFn = pickProvider })
	ticks := 0
	for count(t, e, `SELECT count(*) FROM sends WHERE state <> 'sent'`) > 0 && ticks < 50 {
		sendTick(newBudget())
		ticks++
	}
	if want := (20000 + claim*maxCallsPerTick - 1) / (claim * maxCallsPerTick); ticks != want {
		t.Errorf("%d ticks, want %d", ticks, want)
	}
	if len(uniq(p.sent)) != 20000 {
		t.Errorf("%d distinct messages", len(uniq(p.sent)))
	}
}

// pgAudience seeds members, lists and labels for the segment tests.
func pgAudience(t *testing.T) *pgEnv {
	t.Helper()
	e := openPG(t)
	seed(t, e, `INSERT INTO members (email, status, source, added_by) VALUES `+
		`('a@example.com', 'active', '/s1', 'form'), ('b@example.com', 'active', '/s1', 'form'), ('c@example.com', 'active', '/s2', 'form'), `+
		`('d@example.com', 'pending', '/s1', 'form'), ('e@example.com', 'active', '', 'form')`)
	seed(t, e, `INSERT INTO segments (kind, slug, name) VALUES ('list', 'weekly', 'Weekly'), ('list', 'daily', 'Daily'), ('label', 'vip', 'VIP')`)
	seed(t, e, `INSERT INTO member_segments (member_id, segment_id) SELECT m.id, g.id FROM members m, segments g WHERE `+
		`(m.email IN ('a@example.com', 'b@example.com', 'd@example.com') AND g.slug = 'weekly') OR (m.email = 'c@example.com' AND g.slug = 'daily') OR (m.email = 'a@example.com' AND g.slug = 'vip')`)
	return e
}

// TestAudienceSegmentsPG runs the segment table against real rows.
func TestAudienceSegmentsPG(t *testing.T) {
	e := pgAudience(t)
	e.tagPaths = []string{"/s1"}
	for _, tc := range []struct {
		a    audience
		want int
	}{
		{audience{"everyone", ""}, 3}, // a, b, c: active and on a list (e is on none)
		{audience{"free", ""}, 3},
		{audience{"paid", ""}, 0},
		{audience{"list", "weekly"}, 2},
		{audience{"list", "daily"}, 1},
		{audience{"label", "vip"}, 1},
		{audience{"source", "/s1"}, 2}, // d is pending
		{audience{"tag", "news"}, 2},
	} {
		total, full, teaser, err := countAudience(tc.a, postAccess{Level: "members"})
		if err != nil || total != tc.want || full != tc.want || teaser != 0 {
			t.Errorf("%+v: %d/%d/%d %v, want %d", tc.a, total, full, teaser, err, tc.want)
		}
	}
	if total, full, teaser, _ := countAudience(audience{"everyone", ""}, postAccess{Level: "paid"}); total != 3 || full != 0 || teaser != 3 {
		t.Errorf("paid post: %d/%d/%d", total, full, teaser)
	}
	// With no lists on the site every active member is a recipient.
	seed(t, e, `DELETE FROM segments WHERE kind = 'list'`)
	if total, _, _, _ := countAudience(audience{"everyone", ""}, postAccess{Level: "public"}); total != 4 {
		t.Errorf("no lists: %d, want 4", total)
	}
}

// TestFanoutPG pages through a 2,500 member audience, twice: the rows are the
// same; suppressed members are rows in state suppressed.
func TestFanoutPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO members (email, status, added_by) SELECT 'm' || g || '@example.com', 'active', 'form' FROM generate_series(1, 2500) g`)
	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider) VALUES ('e1', 'Hello', '{"kind":"everyone"}', 'now', 'started', 'site')`)
	key, err := nlKey()
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO suppressions (hash, reason) VALUES ($1, 'bounce')`, suppressHash(key, "M7@example.com"))
	seed(t, e, `INSERT INTO suppressions (hash, reason) VALUES ($1, 'unsubscribe')`, suppressHash(key, "m8@example.com"))
	// The unsubscribe is older than a later confirmed consent: ignored.
	seed(t, e, `INSERT INTO consents (member_id, kind, text_version, how, confirmed, confirmed_at) SELECT id, 'prefs', 'v1', 'form', true, now() + interval '1 hour' FROM members WHERE email = 'm8@example.com'`)
	run := func() int {
		is := issue{ID: count(t, e, `SELECT id FROM issues`), Audience: audience{"everyone", ""}}
		pages := 0
		for {
			done, err := fanoutPage(&is, key, postAccess{Level: "members"})
			if err != nil {
				t.Fatal(err)
			}
			pages++
			if done {
				return pages
			}
		}
	}
	if pages := run(); pages != 3 {
		t.Errorf("%d pages, want 3", pages)
	}
	if n := count(t, e, `SELECT count(*) FROM sends`); n != 2500 {
		t.Errorf("%d sends, want 2500", n)
	}
	run()
	if n := count(t, e, `SELECT count(*) FROM sends`); n != 2500 {
		t.Errorf("%d sends after the second run, want 2500", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sends WHERE state = 'suppressed'`); n != 1 {
		t.Errorf("%d suppressed, want 1 (the bounce)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sends s JOIN members m ON m.id = s.member_id WHERE m.email = 'm8@example.com' AND s.state = 'queued'`); n != 1 {
		t.Errorf("the re-subscribed member is not queued")
	}
	if n := count(t, e, `SELECT count(*) FROM issues WHERE fanout_after <> ''`); n != 1 {
		t.Errorf("cursor not stored")
	}
}

// TestStopIssuePG: stop drops the queued rows unsent and keeps the sent ones.
// An issue someone received stays in the one-issue-per-post index as stopped; one
// nobody received is cancelled and frees its post.
func TestStopIssuePG(t *testing.T) {
	useOffsetClock(t)
	e, id := pgNewsletter(t, 5)
	seed(t, e, `UPDATE sends SET state = 'sent' WHERE id IN (SELECT id FROM sends ORDER BY id LIMIT 2)`)
	if code, msg := stopIssue(id); code != 200 {
		t.Fatalf("stop: %d %s", code, msg)
	}
	if got := sendStates(t, e); got != "cancelled=3 sent=2" {
		t.Fatalf("after stop: %s", got)
	}
	if count(t, e, `SELECT count(*) FROM issues WHERE state = 'stopped' AND finished_at IS NOT NULL`) != 1 {
		t.Fatal("issue not stopped")
	}
	p := &qprov{claim: 10, batch: 10}
	providerFn = func(nlSettings) (provider, error) { return p, nil }
	t.Cleanup(func() { providerFn = pickProvider })
	sendTick(newBudget())
	if len(p.sent) != 0 {
		t.Fatalf("a stopped issue sent %d", len(p.sent))
	}
	if code, _ := stopIssue(id); code != 200 {
		t.Errorf("second stop: %d", code)
	}
	// The post cannot be planned again.
	ctx := context.Background()
	_, err := e.pool.Exec(ctx, `INSERT INTO `+e.schema+`.issues (entity_id, subject, audience, mode, state, provider) VALUES ('e1', 'Again', '{"kind":"everyone"}', 'now', 'started', 'site')`)
	if err == nil {
		t.Error("a stopped issue let its post be planned again")
	}

	// Nothing received: cancelled, and the post is free.
	seed(t, e, `UPDATE issues SET state = 'cancelled' WHERE id = $1`, id)
	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider) VALUES ('e2', 'Two', '{"kind":"everyone"}', 'now', 'sending', 'site')`)
	id2 := count(t, e, `SELECT id FROM issues WHERE entity_id = 'e2'`)
	seed(t, e, `INSERT INTO sends (issue_id, member_id, code, variant, state) SELECT $1::bigint, id, 'z' || md5(id::text) || md5(email), 'full', 'queued' FROM members LIMIT 2`, id2)
	if code, msg := stopIssue(id2); code != 200 {
		t.Fatalf("stop 2: %d %s", code, msg)
	}
	if count(t, e, `SELECT count(*) FROM issues WHERE id = $1 AND state = 'cancelled'`, id2) != 1 {
		t.Error("an issue nobody received was not cancelled")
	}
}

// TestPlannedNotStarvedPG: ten or more paused issues do not keep the tick from
// starting a planned "send when published" issue whose post is published.
func TestPlannedNotStarvedPG(t *testing.T) {
	useOffsetClock(t)
	e := openPG(t)
	e.settings = `{"postal_address":"1 Main St"}`
	e.entities = []map[string]any{composeEntity("published", map[string]any{attrBody: "<p>Hi</p>"})}
	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider, blocked_reason) `+
		`SELECT 'gone' || g, 'Paused', '{"kind":"everyone"}', 'now', 'sending', 'site', 'paused' FROM generate_series(1, 12) g`)
	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider) VALUES ('e1', 'Hello', '{"kind":"everyone"}', 'on_publish', 'planned', 'site')`)
	providerFn = func(nlSettings) (provider, error) { return &qprov{claim: 10, batch: 10}, nil }
	t.Cleanup(func() { providerFn = pickProvider })
	sendTick(newBudget())
	if n := count(t, e, `SELECT count(*) FROM issues WHERE entity_id = 'e1' AND state = 'started' AND started_at IS NOT NULL`); n != 1 {
		t.Fatalf("the planned issue was not started: %d", n)
	}
}

// TestBlockAndPromotePG runs the block update on real SQL: a paused issue and
// an account refusal write their reason, the first tick that sends clears it,
// and a planned issue starts once its post is published.
func TestBlockAndPromotePG(t *testing.T) {
	useOffsetClock(t)
	e, id := pgNewsletter(t, 4)
	reason := func() string {
		ctx := context.Background()
		var s string
		if err := e.pool.QueryRow(ctx, `SELECT blocked_reason FROM `+e.schema+`.issues WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	p := &qprov{claim: 10, batch: 10}
	providerFn = func(nlSettings) (provider, error) { return p, nil }
	t.Cleanup(func() { providerFn = pickProvider })

	e.entities[0]["status"] = "draft"
	sendTick(newBudget())
	if reason() != pausedReason || len(p.sent) != 0 {
		t.Fatalf("paused: %q, %d sent", reason(), len(p.sent))
	}
	e.entities[0]["status"] = "published"
	p.outcome, p.reason = outBlocked, accountDenied
	sendTick(newBudget())
	if reason() != accountDenied || sendStates(t, e) != "queued=4" {
		t.Fatalf("refused: %q, %s", reason(), sendStates(t, e))
	}
	p.outcome = ""
	sendTick(newBudget())
	if reason() != "" || sendStates(t, e) != "sent=4" {
		t.Fatalf("fixed: %q, %s", reason(), sendStates(t, e))
	}

	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider) VALUES ('e2', 'Two', '{"kind":"everyone"}', 'on_publish', 'planned', 'site')`)
	e.entities = append(e.entities, composeEntity("scheduled", map[string]any{attrBody: "<p>Two</p>"}))
	e.entities[1]["id"] = "e2"
	sendTick(newBudget())
	if count(t, e, `SELECT count(*) FROM issues WHERE entity_id = 'e2' AND state = 'planned'`) != 1 {
		t.Fatal("a scheduled post started its issue")
	}
	e.entities[1]["status"] = "published"
	sendTick(newBudget())
	if count(t, e, `SELECT count(*) FROM issues WHERE entity_id = 'e2' AND state = 'started'`) != 1 {
		t.Fatal("a published post did not start its issue")
	}
}

// TestStopDuringTickPG: a tick read the issue as started, then the issue was
// stopped. Its fan-out inserts nothing, its claim and its mark send nothing,
// and the issue ends cancelled (nothing was sent) with no row left to send.
func TestStopDuringTickPG(t *testing.T) {
	useOffsetClock(t)
	e := openPG(t)
	seed(t, e, `INSERT INTO members (email, status, added_by) SELECT 'm' || g || '@example.com', 'active', 'form' FROM generate_series(1, 20) g`)
	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider) VALUES ('e1', 'Hello', '{"kind":"everyone"}', 'now', 'started', 'site')`)
	id := count(t, e, `SELECT id FROM issues`)
	stale := issue{ID: id, State: "started", Audience: audience{"everyone", ""}}
	if code, msg := stopIssue(id); code != 200 {
		t.Fatalf("stop: %d %s", code, msg)
	}
	key, err := nlKey()
	if err != nil {
		t.Fatal(err)
	}
	is := stale
	if _, err := fanoutPage(&is, key, postAccess{Level: "members"}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sends`); n != 0 {
		t.Fatalf("fan-out of a stopped issue inserted %d rows", n)
	}
	// A row that exists anyway (inserted before the stop, or by hand) is not
	// claimed or marked either.
	seed(t, e, `INSERT INTO sends (issue_id, member_id, code, variant, state) SELECT $1::bigint, id, md5(id::text) || md5(email), 'full', 'queued' FROM members`, id)
	p := &qprov{claim: 10, batch: 10}
	providerFn = func(nlSettings) (provider, error) { return p, nil }
	t.Cleanup(func() { providerFn = pickProvider })
	s := nlSettings{}
	_, _ = drain(p, s, nil, []int64{id}, map[int64]issueBody{id: {}}, map[int64]string{id: "Hello"}, newBudget())
	if len(p.sent) != 0 {
		t.Fatalf("a stopped issue sent %d", len(p.sent))
	}
	if got := sendStates(t, e); got != "queued=20" {
		t.Errorf("states: %s", got)
	}
	if count(t, e, `SELECT count(*) FROM issues WHERE id = $1 AND state = 'cancelled'`, id) != 1 {
		t.Error("issue not cancelled")
	}
	// A mark of a claimed row after the stop moves nothing.
	if got, err := markSending([]outMsg{{SendID: count(t, e, `SELECT min(id) FROM sends`)}}); err != nil || len(got) != 0 {
		t.Errorf("mark after stop: %v %v", got, err)
	}
}

// TestDefaultListPG: migration 005 seeds one default list on a fresh site, puts
// the active members on it, and leaves a site that already uses lists alone.
func TestDefaultListPG(t *testing.T) {
	const onNewsletter = `SELECT count(*) FROM member_segments ms JOIN segments g ON g.id = ms.segment_id WHERE g.slug = 'newsletter' AND ms.member_id = (SELECT id FROM members WHERE email = $1)`
	t.Run("fresh", func(t *testing.T) {
		e := openPGBare(t)
		e.migrateFresh(t)
		if n := count(t, e, `SELECT count(*) FROM segments WHERE kind = 'list' AND slug = 'newsletter' AND name = 'Newsletter' AND default_on`); n != 1 {
			t.Fatalf("%d default lists, want 1", n)
		}
	})
	t.Run("active members join", func(t *testing.T) {
		e := openPGBare(t)
		e.applyMigrations(t, "migrations/00[1-4]_*.sql")
		for _, m := range [][2]string{{"a@x.test", "active"}, {"b@x.test", "active"}, {"c@x.test", "unsubscribed"}, {"d@x.test", "pending"}, {"e@x.test", "active"}} {
			seed(t, e, `INSERT INTO members (email, status) VALUES ($1, $2)`, m[0], m[1])
		}
		// e unsubscribed by link: still active, with a prefs event.
		seed(t, e, `INSERT INTO events (member_id, kind, ref) SELECT id, 'prefs', 'unsubscribe' FROM members WHERE email = 'e@x.test'`)
		e.applyMigrations(t, "migrations/005_*.sql")
		for email, want := range map[string]int64{"a@x.test": 1, "b@x.test": 1, "c@x.test": 0, "d@x.test": 0, "e@x.test": 0} {
			if n := count(t, e, onNewsletter, email); n != want {
				t.Errorf("%s on newsletter: %d, want %d", email, n, want)
			}
		}
	})
	t.Run("existing lists untouched", func(t *testing.T) {
		e := openPGBare(t)
		e.applyMigrations(t, "migrations/00[1-4]_*.sql")
		seed(t, e, `INSERT INTO members (email, status) VALUES ('a@x.test', 'active'), ('b@x.test', 'active')`)
		seed(t, e, `INSERT INTO segments (kind, slug, name) VALUES ('list', 'weekly', 'Weekly')`)
		seed(t, e, `INSERT INTO member_segments (member_id, segment_id) SELECT m.id, g.id FROM members m, segments g WHERE m.email = 'a@x.test' AND g.slug = 'weekly'`)
		e.applyMigrations(t, "migrations/005_*.sql")
		if n := count(t, e, `SELECT count(*) FROM segments WHERE slug = 'newsletter'`); n != 0 {
			t.Errorf("%d newsletter lists, want 0", n)
		}
		if n := count(t, e, `SELECT count(*) FROM member_segments`); n != 1 {
			t.Errorf("%d memberships, want 1", n)
		}
	})
}
