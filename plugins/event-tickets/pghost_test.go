package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// A real-Postgres harness without a driver: every db.query and db.exec of the
// plugin runs as its own psql process (its own connection), in the shape of
// core's PluginDB transaction: search_path, statement and lock timeouts, and
// the statement prepared with server-side parameter types. Tests that need it
// skip when EVENT_TICKETS_PG (a libpq conninfo) or psql is missing, as in CI.

// pgDB is a temporary schema in the database named by EVENT_TICKETS_PG.
type pgDB struct {
	conn, schema, psql string
	applied            map[string]bool
}

var pgSeq atomic.Int64

// needPG returns a fresh schema with no migration applied, or skips the test.
func needPG(t *testing.T) *pgDB {
	t.Helper()
	conn := os.Getenv("EVENT_TICKETS_PG")
	if conn == "" {
		t.Skip("EVENT_TICKETS_PG not set: real Postgres tests skipped")
	}
	bin, err := exec.LookPath("psql")
	if err != nil {
		t.Skip("psql not on PATH")
	}
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	d := &pgDB{conn: conn, schema: "et_" + hex.EncodeToString(b[:]), psql: bin, applied: map[string]bool{}}
	if _, err := d.run("CREATE SCHEMA " + d.schema + ";"); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := d.run("DROP SCHEMA " + d.schema + " CASCADE;"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
	})
	return d
}

func (d *pgDB) cmd() *exec.Cmd {
	return exec.Command(d.psql, "-X", "-q", "-A", "-t", "-d", d.conn)
}

// run executes a script in one psql process and returns its output. A failing
// statement stops the script and returns an error (nothing is committed).
func (d *pgDB) run(script string) (string, error) {
	c := d.cmd()
	c.Args = append(c.Args, "-v", "ON_ERROR_STOP=1")
	c.Stdin = strings.NewReader(script)
	out, err := c.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("psql: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// applyMigrations applies the migration files not applied yet whose name
// sorts at or before upTo (for example "006"); an empty upTo applies all.
func (d *pgDB) applyMigrations(t *testing.T, upTo string) {
	t.Helper()
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	sort.Strings(files)
	for _, f := range files {
		if d.applied[f] || (upTo != "" && filepath.Base(f)[:len(upTo)] > upTo) {
			continue
		}
		d.applied[f] = true
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.run("SET search_path = " + d.schema + ";\n" + string(b)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
}

// sql runs a plain statement in the schema (test setup and assertions).
func (d *pgDB) sql(t *testing.T, stmt string) string {
	t.Helper()
	out, err := d.run("SET search_path = " + d.schema + ";\n" + stmt)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// lit renders a host argument as the host would receive it (a JSON round
// trip) and as a SQL literal whose type PREPARE infers.
func lit(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	var x any
	if err := json.Unmarshal(b, &x); err != nil {
		return "", err
	}
	switch x := x.(type) {
	case nil:
		return "NULL", nil
	case string:
		return "'" + strings.ReplaceAll(x, "'", "''") + "'", nil
	case float64:
		return "'" + strconv.FormatFloat(x, 'f', -1, 64) + "'", nil
	case bool:
		return "'" + strconv.FormatBool(x) + "'", nil
	}
	return "", fmt.Errorf("unsupported argument %T", x)
}

// call renders one host call as the statements of one transaction body.
// The echo marker lets exec read the row count before COMMIT resets it.
func (d *pgDB) call(sql string, args []any, exec bool) (string, error) {
	n := pgSeq.Add(1)
	var lits []string
	for _, a := range args {
		l, err := lit(a)
		if err != nil {
			return "", err
		}
		lits = append(lits, l)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "PREPARE q%d AS %s;\n", n, sql)
	if len(lits) > 0 {
		fmt.Fprintf(&b, "EXECUTE q%d(%s);\n", n, strings.Join(lits, ", "))
	} else {
		fmt.Fprintf(&b, "EXECUTE q%d;\n", n)
	}
	if exec {
		b.WriteString("\\echo ROWS :ROW_COUNT\n")
	}
	return b.String(), nil
}

const pgTxHead = "BEGIN;\nSET LOCAL search_path = %s;\nSET LOCAL statement_timeout = '5s';\nSET LOCAL lock_timeout = '2s';\n"

// install routes the plugin's host calls to Postgres; settings is the JSON
// answer of settings.get. Anything else is an error.
func (d *pgDB) install(t *testing.T, settings string) {
	t.Helper()
	origHost, origNow := callHost, now
	t.Cleanup(func() { callHost, now = origHost, origNow })
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return jsonInto(settings, out)
		}
		if fn != sdk.FnDBQuery && fn != sdk.FnDBExec {
			return errors.New("not in pg harness: " + fn)
		}
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		isExec := fn == sdk.FnDBExec
		body, err := d.call(sql, ar, isExec)
		if err != nil {
			return err
		}
		res, err := d.run(fmt.Sprintf(pgTxHead, d.schema) + body + "COMMIT;\n")
		if err != nil {
			return err
		}
		if out == nil {
			return nil
		}
		if isExec {
			n, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(res, "ROWS")))
			return jsonInto(fmt.Sprintf(`{"rows_affected":%d}`, n), out)
		}
		rows := []string{}
		for _, line := range strings.Split(res, "\n") {
			if line == "" {
				continue
			}
			if !json.Valid([]byte(line)) {
				q, _ := json.Marshal(line)
				line = string(q)
			}
			rows = append(rows, "["+line+"]")
		}
		return jsonInto(`{"rows":[`+strings.Join(rows, ",")+`]}`, out)
	}
}

// lockWaiters counts sessions waiting on a lock in this database. Test-only:
// the plugin's own SQL may not name the lock-wait view.
func (d *pgDB) lockWaiters(t *testing.T) int {
	t.Helper()
	out, err := d.run("SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database();")
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(out)
	return n
}

// pgSession is one long-lived connection for the deterministic tests: A holds
// a row lock in an open transaction while B, in another session, waits on it.
type pgSession struct {
	d     *pgDB
	cmd   *exec.Cmd
	in    io.WriteCloser
	lines chan string
}

const pgDone = "__done__"

func (d *pgDB) session(t *testing.T) *pgSession {
	t.Helper()
	c := d.cmd()
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	c.Stdout, c.Stderr = w, w
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	s := &pgSession{d: d, cmd: c, in: in, lines: make(chan string, 256)}
	go func() {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			s.lines <- sc.Text()
		}
		close(s.lines)
	}()
	t.Cleanup(func() { in.Close(); c.Wait() })
	return s
}

// send writes statements and a sentinel; recv reads the output up to it.
func (s *pgSession) send(script string) {
	io.WriteString(s.in, script+"\n\\echo "+pgDone+"\n")
}

func (s *pgSession) recv(timeout time.Duration) (string, error) {
	var out []string
	tm := time.After(timeout)
	for {
		select {
		case l, ok := <-s.lines:
			if !ok {
				return strings.Join(out, "\n"), errors.New("session closed")
			}
			if l == pgDone {
				return strings.Join(out, "\n"), nil
			}
			out = append(out, l)
		case <-tm:
			return strings.Join(out, "\n"), errors.New("timeout")
		}
	}
}

func (s *pgSession) begin(t *testing.T) {
	t.Helper()
	s.send(fmt.Sprintf(pgTxHead, s.d.schema))
	if _, err := s.recv(10 * time.Second); err != nil {
		t.Fatal(err)
	}
}

// execCaptured runs one statement in the open transaction and returns its output.
func (s *pgSession) execCaptured(t *testing.T, sql string, args ...any) string {
	t.Helper()
	body, err := s.d.call(sql, args, false)
	if err != nil {
		t.Fatal(err)
	}
	s.send(body)
	out, err := s.recv(10 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (s *pgSession) commit(t *testing.T) {
	t.Helper()
	s.send("COMMIT;")
	if _, err := s.recv(10 * time.Second); err != nil {
		t.Fatal(err)
	}
}

func (s *pgSession) rollback(t *testing.T) {
	t.Helper()
	s.send("ROLLBACK;")
	if _, err := s.recv(10 * time.Second); err != nil {
		t.Fatal(err)
	}
}

// TestPGMigrationsKeepEventsUnchanged: 0.6 rows survive migration 007 with a
// null slot and one place each, and holdCart still sells to capacity.
func TestPGMigrationsKeepEventsUnchanged(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "006")
	d.sql(t, `INSERT INTO events (entity_id, name) VALUES ('e1', 'Walk');
INSERT INTO ticket_types (event_id, name, capacity, taken) VALUES ('e1', 'Adult', 2, 1);
INSERT INTO orders (event_id, name, email) VALUES ('e1', 'A', 'a@example.org');
INSERT INTO attendees (order_id, event_id, type_id, code) SELECT o.id, 'e1', t.id, 'c0' FROM orders o, ticket_types t;`)
	d.applyMigrations(t, "")
	if got := d.sql(t, `SELECT count(*) FROM orders WHERE slot_id IS NULL AND manage_hash IS NULL;`); got != "1" {
		t.Errorf("orders with null slot: %s", got)
	}
	if got := d.sql(t, `SELECT count(*) FROM attendees WHERE slot_id IS NULL AND places = 1;`); got != "1" {
		t.Errorf("attendees with null slot and one place: %s", got)
	}
	typeID := func() int64 {
		n, _ := strconv.ParseInt(d.sql(t, `SELECT id FROM ticket_types WHERE event_id = 'e1';`), 10, 64)
		return n
	}()
	d.install(t, `{}`)
	in := func(code string) holdIn {
		return holdIn{
			EventID:  "e1",
			Buyer:    orderIn{Name: "B", Email: "b@example.org"},
			Q:        quote{Lines: []cartLine{{Type: typeID, Name: "Adult", Qty: 1, Unit: 0}}, Currency: "EUR"},
			Codes:    []holdCode{{Type: typeID, Code: code}},
			Provider: "none",
		}
	}
	res, err := holdCart(in("c1"))
	if err != nil || res.OrderID == nil {
		t.Fatalf("holdCart: %+v, %v", res, err)
	}
	res, err = holdCart(in("c2"))
	if err != nil {
		t.Fatal(err)
	}
	if res.OrderID != nil || len(res.Full) != 1 || res.Full[0] != typeID {
		t.Errorf("a full type must be reported: %+v", res)
	}
	if got := d.sql(t, `SELECT taken FROM ticket_types WHERE id = `+strconv.FormatInt(typeID, 10)+`;`); got != "2" {
		t.Errorf("taken %s, want 2", got)
	}
}
