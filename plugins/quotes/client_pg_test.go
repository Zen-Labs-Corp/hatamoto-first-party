package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// seedErr runs one statement in the test schema and returns its error.
func seedErr(t *testing.T, e *pgEnvT, sql string, args ...any) error {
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
		return err
	}
	return tx.Commit(ctx)
}

// sentQuote seeds a request with one quote whose version 1 is frozen and sent.
func sentQuote(t *testing.T, e *pgEnvT) int64 {
	t.Helper()
	reqID := seedRequest(t, e, "new")
	id, err := createQuote(reqID, "Q-")
	if err != nil {
		t.Fatal(err)
	}
	draft := draftInput{ValidUntil: "2027-01-07", Lines: []quoteLine{{Description: "Blueprint", QtyH: 100, UnitPriceMinor: 1000}}}
	if ok, err := saveDraft(id, 1, draft); err != nil || !ok {
		t.Fatalf("save = %v, %v", ok, err)
	}
	if ok, err := freezeDraft(pgFreeze(id, 2, "new", 1, newToken())); err != nil || !ok {
		t.Fatalf("freeze = %v, %v", ok, err)
	}
	return id
}

func TestPGAcceptanceConstraints(t *testing.T) {
	e := openPG(t)
	id := sentQuote(t, e)
	hash := strings.Repeat("a", 64)

	// A pending acceptance needs the time, the name and the hash.
	err := seedErr(t, e, `INSERT INTO acceptances (quote_id, version, state) VALUES ($1::bigint, 1, 'pending')`, id)
	if err == nil {
		t.Error("a pending acceptance without accepted_at was stored")
	}
	// An acceptance of a version that does not exist is refused.
	if err := seedErr(t, e, `INSERT INTO acceptances (quote_id, version) VALUES ($1::bigint, 9)`, id); err == nil {
		t.Error("an acceptance of an unknown version was stored")
	}
	seed(t, e, `INSERT INTO acceptances (quote_id, version, state, typed_name, version_hash, accepted_at)
		VALUES ($1::bigint, 1, 'pending', 'Priya Shah', $2::text, $3::timestamptz)`, id, hash, time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC))
	if err := seedErr(t, e, `INSERT INTO acceptances (quote_id, version) VALUES ($1::bigint, 1)`, id); err == nil {
		t.Error("a second acceptance for one version was stored")
	}
	accID := count(t, e, `SELECT id FROM acceptances`)

	pay := `INSERT INTO payments (acceptance_id, attempt, session_id, amount_minor, currency, expires_at)
		VALUES ($1::bigint, $2::int, $3::text, 240, 'GBP', $4::timestamptz)`
	at := time.Date(2027, 1, 2, 11, 0, 0, 0, time.UTC)
	if err := seedErr(t, e, pay, accID, 0, "bad", at); err == nil {
		t.Error("a payment with session \"bad\" was stored")
	}
	seed(t, e, pay, accID, 0, "cs_test_1", at)
	if err := seedErr(t, e, pay, accID, 1, "cs_test_1", at); err == nil {
		t.Error("a session id was stored twice")
	}
	if err := seedErr(t, e, pay, accID, 0, "cs_test_2", at); err == nil {
		t.Error("an attempt number was stored twice")
	}

	ev := `INSERT INTO webhook_events (event_id, type) VALUES ($1::text, 'checkout.session.completed')`
	seed(t, e, ev, "evt_1")
	if err := seedErr(t, e, ev, "evt_1"); err == nil {
		t.Error("an event id was stored twice")
	}
	if err := seedErr(t, e, ev, "bad"); err == nil {
		t.Error("an event id without the evt_ prefix was stored")
	}

	fu := `INSERT INTO followups (quote_id, version, kind, day, sent_at) VALUES ($1::bigint, 1, 'followup', 3, $2::timestamptz)`
	seed(t, e, fu, id, at)
	if err := seedErr(t, e, fu, id, at); err == nil {
		t.Error("a follow-up was claimed twice")
	}
}
