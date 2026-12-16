package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// tryExec runs one statement in the test schema and returns its error.
func tryExec(t *testing.T, e *pgEnvT, sql string, args ...any) error {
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

func TestPGSuggestionsSchema(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "maker@example.com")
	const ins = `INSERT INTO lst_suggestions (entity_id, contributor_id, fields, status) VALUES ($1, $2, $3::jsonb, $4)`

	seed(t, e, ins, "e1", c, `{"phone":"01234 567890"}`, "open")
	if err := tryExec(t, e, ins, "e1", c, `{"phone":"1"}`, "open"); err == nil {
		t.Error("a second open row for one entity was accepted")
	}
	if err := tryExec(t, e, ins, "e1", c, `{"phone":"1"}`, "sent"); err == nil {
		t.Error("an open and a sent row for one entity were accepted")
	}
	seed(t, e, ins, "e2", c, `{"phone":"1"}`, "published")
	seed(t, e, ins, "e2", c, `{"phone":"2"}`, "open")

	seed(t, e, `INSERT INTO lst_suggestions (entity_id, contributor_id, fields) VALUES ($1, $2, $3::jsonb)
		ON CONFLICT (entity_id) WHERE status IN ('open','sent') DO UPDATE SET fields = EXCLUDED.fields`,
		"e1", c, `{"phone":"replaced"}`)
	if n := count(t, e, `SELECT count(*) FROM lst_suggestions WHERE entity_id = 'e1' AND fields->>'phone' = 'replaced'`); n != 1 {
		t.Errorf("replaced rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_suggestions WHERE entity_id = 'e1'`); n != 1 {
		t.Errorf("rows for e1 = %d, want 1", n)
	}

	big := `{"body":"` + strings.Repeat("x", 3600) + `"}`
	if err := tryExec(t, e, ins, "e3", c, big, "open"); err == nil {
		t.Error("fields over 3500 bytes were accepted")
	}

	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug) VALUES ('e1', 'listing') ON CONFLICT DO NOTHING`)
	const claim = `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ('e1', $1, $2, $3, $4)`
	seed(t, e, claim, c, "submission", "approved", 1)
	c2 := pgContributor(t, e, "other@example.com")
	if err := tryExec(t, e, claim, c2, "bogus", "approved", 2); err == nil {
		t.Error("claim method bogus was accepted")
	}

	seed(t, e, `INSERT INTO lst_submissions (contributor_id, fields, name_key) VALUES ($1, '{}'::jsonb, 'corrananddaughters')`, c)
	seed(t, e, `DELETE FROM lst_contributors WHERE id = $1`, c)
	if n := count(t, e, `SELECT (SELECT count(*) FROM lst_suggestions) + (SELECT count(*) FROM lst_submissions)`); n != 0 {
		t.Errorf("rows left after deleting the contributor = %d", n)
	}
}
