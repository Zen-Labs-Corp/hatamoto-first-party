package main

import (
	"context"
	"testing"
	"time"
)

// pgTry runs one statement in the test schema and returns its error.
func pgTry(t *testing.T, e *pgEnvT, sql string, args ...any) error {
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

func ledgerSeedContributor(t *testing.T, e *pgEnvT) int64 {
	t.Helper()
	seed(t, e, "INSERT INTO lst_contributors (email, email_hash) VALUES ('a@example.com', 'h1')")
	return count(t, e, "SELECT id FROM lst_contributors WHERE email_hash = 'h1'")
}

func TestPGLedgerMigrationPlanChecks(t *testing.T) {
	e := openPG(t)
	for name, vals := range map[string][3]string{
		"nothing granted": {"0", "30", "0"},
		"days 366":        {"1", "366", "0"},
		"days 0":          {"1", "0", "0"},
		"credits 101":     {"101", "30", "0"},
	} {
		sql := "INSERT INTO lst_credit_plans (title, price_minor, currency, credits, days, featured_days, created_at, updated_at) VALUES ('Plan', 1000, 'GBP', " + vals[0] + ", " + vals[1] + ", " + vals[2] + ", now(), now())"
		if err := pgTry(t, e, sql); err == nil {
			t.Errorf("%s: want a constraint error", name)
		}
	}
	for name, vals := range map[string][3]string{
		"entry credits":  {"5", "30", "0"},
		"feature-only":   {"0", "30", "7"},
		"days 365 limit": {"1", "365", "0"},
	} {
		sql := "INSERT INTO lst_credit_plans (title, price_minor, currency, credits, days, featured_days, created_at, updated_at) VALUES ('Plan', 1000, 'GBP', " + vals[0] + ", " + vals[1] + ", " + vals[2] + ", now(), now())"
		if err := pgTry(t, e, sql); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPGLedgerMigrationRowChecks(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	ins := "INSERT INTO lst_credits (contributor_id, delta, reason, kind, remaining, status, created_at, updated_at) VALUES ($1, $2, 'purchase', 'entry', $3, 'paid', now(), now())"
	if err := pgTry(t, e, ins, cid, 5, 6); err == nil {
		t.Error("remaining above delta: want an error")
	}
	if err := pgTry(t, e, ins, cid, 0, 0); err == nil {
		t.Error("delta 0: want an error")
	}
	if err := pgTry(t, e, ins, cid, -3, 1); err == nil {
		t.Error("remaining on a negative delta: want an error")
	}
	if err := pgTry(t, e, ins, cid, 5, 5); err != nil {
		t.Errorf("valid grant: %v", err)
	}
	if err := pgTry(t, e, ins, cid, -1, 0); err != nil {
		t.Errorf("valid spend: %v", err)
	}
}

func TestPGLedgerMigrationUniqueIndexes(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	free := "INSERT INTO lst_credits (contributor_id, delta, reason, kind, remaining, status, created_at, updated_at) VALUES ($1, 1, 'free', 'entry', 1, 'done', now(), now())"
	seed(t, e, free, cid)
	if err := pgTry(t, e, free, cid); err == nil {
		t.Error("second free row for one contributor: want a unique error")
	}
	seed(t, e, "INSERT INTO lst_credits (contributor_id, delta, reason, kind, remaining, status, created_at, updated_at) VALUES ($1, 3, 'purchase', 'entry', 3, 'paid', now(), now())", cid)
	grant := count(t, e, "SELECT id FROM lst_credits WHERE reason = 'purchase'")
	addon := "INSERT INTO lst_credits (contributor_id, grant_id, delta, reason, kind, remaining, status, created_at, updated_at) VALUES ($1, $2, 1, 'addon', 'feature', 1, 'done', now(), now())"
	seed(t, e, addon, cid, grant)
	if err := pgTry(t, e, addon, cid, grant); err == nil {
		t.Error("two addon rows for one grant: want a unique error")
	}
	sess := "INSERT INTO lst_credits (contributor_id, delta, reason, kind, status, session_id, created_at, updated_at) VALUES ($1, 1, 'purchase', 'entry', 'open', 'cs_x', now(), now())"
	seed(t, e, sess, cid)
	if err := pgTry(t, e, sess, cid); err == nil {
		t.Error("one session id twice: want a unique error")
	}
}
