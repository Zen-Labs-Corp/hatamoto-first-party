package main

import (
	"context"
	"strings"
	"testing"
)

func pgContributor(t *testing.T, e *pgEnvT, email string) int64 {
	t.Helper()
	var id int64
	err := e.pool.QueryRow(context.Background(),
		"INSERT INTO "+e.schema+".lst_contributors (email, email_hash) VALUES ($1, $2) RETURNING id", email, "h-"+email).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPGSessionLiveExpiredAndCascade(t *testing.T) {
	e := openPG(t)
	id := pgContributor(t, e, "jo@example.com")
	sid, err := startSession(id, 30)
	if err != nil {
		t.Fatal(err)
	}
	got := sessionOf(map[string]string{"sid": sid})
	if got == nil || got.ID != id || got.Email != "jo@example.com" {
		t.Fatalf("live session = %+v", got)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_sessions WHERE expires_at > now() + interval '29 days'`); n != 1 {
		t.Errorf("expiry rows = %d", n)
	}
	if err := dbExec(`UPDATE lst_sessions SET expires_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if got := sessionOf(map[string]string{"sid": sid}); got != nil {
		t.Errorf("expired session = %+v", got)
	}
	if got := sessionOf(map[string]string{"sid": strings.Repeat("0", 64)}); got != nil {
		t.Errorf("unknown session = %+v", got)
	}
	if err := dbExec(`DELETE FROM lst_contributors WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_sessions`); n != 0 {
		t.Errorf("sessions after contributor delete = %d", n)
	}
}
