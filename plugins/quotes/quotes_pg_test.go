package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func seedRequest(t *testing.T, e *pgEnvT, status string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO customers (name, email, email_key) VALUES ('Priya Shah', 'priya@example.com', 'priya@example.com')`)
	seed(t, e, `INSERT INTO requests (form_id, form_slug, submission_id, customer_id, status, submitted_at)
		SELECT 'f', 'quote-request', 's1', id, $1::text, now() FROM customers`, status)
	return count(t, e, `SELECT id FROM requests`)
}

// versionSnapshot is a version row and its lines as one JSON text.
func versionSnapshot(t *testing.T, quoteID int64, version int) string {
	t.Helper()
	var raw json.RawMessage
	err := dbJSON(`SELECT jsonb_build_object(
  'v', (SELECT to_jsonb(v) FROM quote_versions v WHERE v.quote_id = $1::bigint AND v.version = $2::int),
  'lines', (SELECT jsonb_agg(to_jsonb(l) ORDER BY l.id) FROM quote_lines l
     JOIN quote_versions v ON v.id = l.version_id WHERE v.quote_id = $1::bigint AND v.version = $2::int))`, &raw, quoteID, version)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func pgFreeze(quoteID int64, rev int, status string, version int, token string) freezeArgs {
	v := frozenVersion{
		Ref: "Q-1001", Version: version, Currency: "GBP", TaxRateBP: 2000, DepositRule: "percent", DepositPercent: 20,
		ValidUntil: "2027-01-07", Terms: "Terms", Notice: "Notice", SubtotalMinor: 1000 * int64(version), TotalMinor: 1200 * int64(version),
	}
	return freezeArgs{QuoteID: quoteID, Rev: rev, RequestStatus: status, SentBy: "u1", ValidUntil: v.ValidUntil,
		Version: v, Hash: versionHash(v), TokenHash: hashToken(token)}
}

func TestPGQuoteLifecycleFrozenVersions(t *testing.T) {
	e := openPG(t)
	reqID := seedRequest(t, e, "new")
	id, err := createQuote(reqID, "Q-")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := createQuote(reqID, "Q-"); err != nil || again != id {
		t.Fatalf("second create = %d, %v, want %d", again, err, id)
	}
	if n := count(t, e, `SELECT number FROM quotes WHERE id = $1`, id); n != 1001 {
		t.Fatalf("number = %d, want 1001", n)
	}
	if n := count(t, e, `SELECT count(*) FROM quote_versions WHERE quote_id = $1`, id); n != 1 {
		t.Fatalf("versions after two creates = %d", n)
	}
	draft := draftInput{ValidUntil: "2027-01-07", Lines: []quoteLine{
		{Description: "Blueprint", QtyH: 100, UnitPriceMinor: 680000},
		{Description: "Extra", QtyH: 150, Unit: "h", UnitPriceMinor: 34000, Optional: true, Ticked: true},
	}}
	if ok, err := saveDraft(id, 1, draft); err != nil || !ok {
		t.Fatalf("save = %v, %v", ok, err)
	}
	if ok, _ := saveDraft(id, 1, draft); ok {
		t.Error("a stale revision saved")
	}
	draft.Lines = draft.Lines[:2]
	draft.Lines[0].Description = "Blueprint v2"
	if ok, err := saveDraft(id, 2, draft); err != nil || !ok {
		t.Fatalf("second save = %v, %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM quote_lines`); n != 2 {
		t.Fatalf("lines after re-save = %d, want 2", n)
	}
	q, err := loadQuote(id)
	if err != nil || q.Ref != "Q-1001" || q.Draft == nil || q.Draft.Rev != 3 || len(q.Draft.Lines) != 2 ||
		q.Draft.Lines[0].Description != "Blueprint v2" || q.Draft.ValidUntil != "2027-01-07" || q.CustomerEmail != "priya@example.com" {
		t.Fatalf("loaded = %+v, %v", q, err)
	}

	tok1 := newToken()
	if ok, err := freezeDraft(pgFreeze(id, 3, "new", 1, tok1)); err != nil || !ok {
		t.Fatalf("freeze v1 = %v, %v", ok, err)
	}
	snap1 := versionSnapshot(t, id, 1)
	if ok, _ := freezeDraft(pgFreeze(id, 3, "quoted", 1, tok1)); ok {
		t.Fatal("re-freezing a sent version changed a row")
	}
	if ok, _ := saveDraft(id, 3, draft); ok {
		t.Fatal("a sent version was saved over")
	}
	if got := versionSnapshot(t, id, 1); got != snap1 {
		t.Fatal("v1 changed by the failed writes")
	}
	if s := count(t, e, `SELECT count(*) FROM requests WHERE status = 'quoted'`); s != 1 {
		t.Fatalf("request not quoted")
	}

	// Editing after a send is a new draft, version 2.
	if ok, err := saveDraft(id, 0, draft); err != nil || !ok {
		t.Fatalf("save v2 = %v, %v", ok, err)
	}
	if ok, _ := saveDraft(id, 0, draft); ok {
		t.Error("a second draft was created")
	}
	draft.Lines[1].Description = "Changed"
	if ok, err := saveDraft(id, 1, draft); err != nil || !ok {
		t.Fatalf("edit v2 = %v, %v", ok, err)
	}
	tok2 := newToken()
	if ok, _ := freezeDraft(pgFreeze(id, 2, "new", 2, tok2)); ok {
		t.Fatal("freeze with a stale request status worked")
	}
	if ok, err := freezeDraft(pgFreeze(id, 2, "quoted", 2, tok2)); err != nil || !ok {
		t.Fatalf("freeze v2 = %v, %v", ok, err)
	}
	if got := versionSnapshot(t, id, 1); got != snap1 {
		t.Fatal("v1 changed by a later save and send")
	}
	if n := count(t, e, `SELECT count(DISTINCT hash) FROM quote_versions WHERE quote_id = $1 AND sent_at IS NOT NULL`, id); n != 2 {
		t.Fatalf("distinct hashes = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM request_events WHERE to_status = 'quoted'`); n != 2 {
		t.Fatalf("quoted events = %d, want one per send", n)
	}

	// Only the hash of the current token is stored, nowhere the raw token.
	for _, tbl := range []string{"quotes", "quote_versions", "quote_lines", "requests", "request_events"} {
		for _, tok := range []string{tok1, tok2} {
			if n := count(t, e, `SELECT count(*) FROM `+tbl+` x WHERE strpos(row_to_json(x)::text, $1::text) > 0`, tok); n != 0 {
				t.Errorf("table %s holds a raw token", tbl)
			}
		}
	}
	if n := count(t, e, `SELECT count(*) FROM quotes WHERE token_hash = $1`, hashToken(tok2)); n != 1 {
		t.Error("token_hash is not the SHA-256 hex of the latest token")
	}
	if got, ok, err := quoteByToken(tok2); err != nil || !ok || got != id {
		t.Errorf("current token = %d %v %v", got, ok, err)
	}
	if _, ok, _ := quoteByToken(tok1); ok {
		t.Error("the replaced token still resolves")
	}
	if _, ok, _ := quoteByToken(newToken()); ok {
		t.Error("a wrong token resolved")
	}
	if ok, err := setToken(id, hashToken("x")); err != nil || !ok {
		t.Errorf("setToken = %v, %v", ok, err)
	}
	if err := markMailed(id, 2); err != nil {
		t.Error(err)
	}
	if q, _ := loadQuote(id); q == nil || q.MailedVersion == nil || *q.MailedVersion != 2 || len(q.Sent) != 2 || q.Latest == nil || q.Latest.Version != 2 || q.Draft != nil {
		t.Errorf("final quote = %+v", q)
	}
}

func TestPGQuoteConstraints(t *testing.T) {
	e := openPG(t)
	reqID := seedRequest(t, e, "new")
	id, err := createQuote(reqID, "Q-")
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", 201)
	if ok, err := saveDraft(id, 1, draftInput{Lines: []quoteLine{{Description: long, QtyH: 100}}}); err == nil && ok {
		t.Error("a 201-character description saved")
	}
	if ok, err := saveDraft(id, 1, draftInput{Lines: []quoteLine{{Description: "x", QtyH: 100, Ticked: true}}}); err == nil && ok {
		t.Error("ticked without optional saved")
	}
	if n := count(t, e, `SELECT count(*) FROM quote_lines`); n != 0 {
		t.Errorf("lines = %d after refused saves", n)
	}
}

// raceSave holds a transaction that runs first, starts a save at rev 2 that
// blocks on the row it locked, commits first, and returns the save's result.
func raceSave(t *testing.T, e *pgEnvT, id int64, first string, firstArgs ...any) (int64, error) {
	t.Helper()
	ctx := context.Background()
	begin := func(app string) pgx.Tx {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema+"; SET LOCAL application_name = '"+app+"'"); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	holder := begin("quotes-holder")
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, first, firstArgs...); err != nil {
		t.Fatal(err)
	}

	type result struct {
		n   int64
		err error
	}
	done := make(chan result, 1)
	go func() {
		save := begin("quotes-save")
		defer func() { _ = save.Rollback(ctx) }()
		tag, err := save.Exec(ctx, saveDraftSQL, id, 2, "", "percent", 20, int64(0), `[]`)
		if err == nil {
			err = save.Commit(ctx)
		}
		done <- result{tag.RowsAffected(), err}
	}()

	// Wait until the save itself is blocked on the row the holder locked.
	deadline := time.Now().Add(10 * time.Second)
	for {
		// The activity view is cached for the rest of a transaction.
		if _, err := holder.Exec(ctx, `SELECT pg_stat_clear_snapshot()`); err != nil {
			t.Fatal(err)
		}
		var blocked int
		if err := holder.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND application_name = 'quotes-save' AND datname = current_database()`).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the save never blocked")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	r := <-done
	return r.n, r.err
}

func quoteWithDraftAtRev2(t *testing.T, e *pgEnvT) int64 {
	t.Helper()
	id, err := createQuote(seedRequest(t, e, "new"), "Q-")
	if err != nil {
		t.Fatal(err)
	}
	draft := draftInput{Lines: []quoteLine{{Description: "Blueprint", QtyH: 100, UnitPriceMinor: 680000}}}
	if ok, err := saveDraft(id, 1, draft); err != nil || !ok {
		t.Fatalf("save = %v, %v", ok, err)
	}
	return id
}

// A save that starts before a send commits must not delete the lines of the
// version the send froze: the delete follows the rows the update changed.
func TestPGSaveRacingSendKeepsFrozenLines(t *testing.T) {
	e := openPG(t)
	id := quoteWithDraftAtRev2(t, e)
	n, err := raceSave(t, e, id, `UPDATE quote_versions SET sent_at = now(), hash = repeat('a', 64) WHERE quote_id = $1`, id)
	if err != nil || n != 0 {
		t.Fatalf("save after the send = %d rows, %v, want 0", n, err)
	}
	if n := count(t, e, `SELECT count(*) FROM quote_lines`); n != 1 {
		t.Fatalf("lines of the sent version = %d, want 1", n)
	}
}

// Two saves at the same revision: the one that waits loses and changes nothing.
func TestPGSaveRacingSaveAtSameRevLoses(t *testing.T) {
	e := openPG(t)
	id := quoteWithDraftAtRev2(t, e)
	n, err := raceSave(t, e, id, saveDraftSQL, id, 2, "", "percent", 20, int64(0),
		`[{"position":1,"description":"Winner","qty_h":100,"unit":"h","unit_price_minor":1,"optional":false,"ticked":false}]`)
	if err != nil || n != 0 {
		t.Fatalf("second save at the same rev = %d rows, %v, want 0", n, err)
	}
	if n := count(t, e, `SELECT count(*) FROM quote_lines`); n != 1 {
		t.Fatalf("lines = %d, want the winner's 1", n)
	}
	if n := count(t, e, `SELECT rev FROM quote_versions WHERE quote_id = $1`, id); n != 3 {
		t.Fatalf("rev = %d, want 3", n)
	}
}
