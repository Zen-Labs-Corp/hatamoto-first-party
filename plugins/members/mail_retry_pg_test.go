package main

import (
	"testing"
	"time"
)

// TestMailRetryPG runs the queue statements on a real database: add, take in
// order with a limit, expired rows leave without being handed out, and the
// queue stops growing at 500.
func TestMailRetryPG(t *testing.T) {
	e := openPG(t)
	at := time.Date(2026, 3, 5, 10, 0, 0, 0, time.UTC)
	if err := dbExec(sqlMailRetryAdd, "signin_signin", "old@example.com", "s", "t", "h", timeArg(at.Add(-time.Minute))); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		if err := dbExec(sqlMailRetryAdd, "course_receipt", to, "s", "t", "h", timeArg(at.Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
	var got []waitingMail
	if err := dbJSON(sqlMailRetryTake, &got, timeArg(at), 2); err != nil || len(got) != 2 || got[0].To != "a@example.com" || got[1].To != "b@example.com" {
		t.Fatalf("take: %+v, %v", got, err)
	}
	var left int
	if err := dbJSON(`SELECT count(*) FROM mail_retry`, &left); err != nil || left != 1 {
		t.Fatalf("left %d, %v", left, err)
	}
	if err := dbExec(sqlMailRetryPut, "course_receipt", "b@example.com", "s", "t", "h", 1, timeArg(at.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO mail_retry (kind, to_email, subject, body_text, expires_at) SELECT 'k', 'x@example.com', 's', 't', $1 FROM generate_series(1, 600)`, at.Add(time.Hour))
	var n int
	_ = dbJSON(`SELECT count(*) FROM mail_retry`, &n)
	if err := dbExec(sqlMailRetryAdd, "k", "full@example.com", "s", "t", "h", timeArg(at.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	var after int
	if err := dbJSON(`SELECT count(*) FROM mail_retry`, &after); err != nil || after != n {
		t.Errorf("a full queue grew from %d to %d, %v", n, after, err)
	}
}
