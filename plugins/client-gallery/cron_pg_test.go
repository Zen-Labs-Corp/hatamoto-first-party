package main

import (
	"sync"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// mailSink makes the PG host accept mail.send and counts the mails.
func mailSink(e *pgEnvT) func() int {
	var mu sync.Mutex
	n := 0
	e.other = func(fn string, args map[string]any) (string, error) {
		if fn == sdk.FnMailSend {
			mu.Lock()
			n++
			mu.Unlock()
			return `{"sent":1}`, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "unsupported"}
	}
	return func() int { mu.Lock(); defer mu.Unlock(); return n }
}

// TestPGExpiryCloses checks (ISC-9) a gallery past its closing date is closed once, its sessions go,
// an invited client gets one closed mail and a not invited one none, a second run sends nothing,
// a gallery closing today stays open, and expired preview sessions are deleted while live ones stay.
func TestPGExpiryCloses(t *testing.T) {
	e := openPG(t)
	mails := mailSink(e)
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 5, 2, 10, 0, 0, 0, time.UTC) }

	invited := seedLockGallery(t, e, "expiry0001")
	quiet := seedLockGallery(t, e, "expiry0002")
	today := seedLockGallery(t, e, "expiry0003")
	seed(t, e, `UPDATE cg_galleries SET closes_on = '2026-05-01', client_email = 'client@example.com', invited_at = now() WHERE id = $1`, invited)
	seed(t, e, `UPDATE cg_galleries SET closes_on = '2026-05-01', client_email = 'other@example.com' WHERE id = $1`, quiet)
	seed(t, e, `UPDATE cg_galleries SET closes_on = '2026-05-02', client_email = 'third@example.com', invited_at = now() WHERE id = $1`, today)
	seed(t, e, `INSERT INTO cg_sessions (token_hash, gallery_id, preview, expires_at) VALUES
	  ('s1', $1, false, now() + interval '5 days'), ('s2', $2, true, now() + interval '5 days'), ('s3', $3, false, now() + interval '5 days'),
	  ('old-preview', $3, true, now() - interval '1 hour'), ('live-preview', $3, true, now() + interval '15 minutes')`, invited, quiet, today)

	for i := 0; i < 2; i++ {
		if err := expiryJob(sdk.CronEvent{}); err != nil {
			t.Fatal(err)
		}
		if got := mails(); got != 1 {
			t.Fatalf("run %d: %d mails, want 1", i+1, got)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cg_galleries WHERE id IN ($1, $2) AND closed_at = '2026-05-02T10:00:00Z'`, invited, quiet); n != 2 {
		t.Errorf("%d galleries closed at the clock time, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_galleries WHERE id = $1 AND closed_at IS NULL`, today); n != 1 {
		t.Error("the gallery closing today was closed")
	}
	if n := count(t, e, `SELECT count(*) FROM cg_sessions WHERE gallery_id IN ($1, $2)`, invited, quiet); n != 0 {
		t.Errorf("%d sessions of closed galleries left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_sessions WHERE token_hash IN ('s3', 'live-preview')`); n != 2 {
		t.Error("a live session was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM cg_sessions WHERE token_hash = 'old-preview'`); n != 0 {
		t.Error("the expired preview session stayed")
	}
	if n := count(t, e, `SELECT count(*) FROM cg_mail_log WHERE kind = 'closed' AND gallery_id = $1`, invited); n != 1 {
		t.Errorf("%d closed log rows for the invited gallery, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_mail_log WHERE kind = 'closed'`); n != 1 {
		t.Errorf("%d closed log rows, want 1", n)
	}
}

// TestPGPurgeSessionsBatched checks a purge deletes more than one batch.
func TestPGPurgeSessionsBatched(t *testing.T) {
	e := openPG(t)
	gid := seedLockGallery(t, e, "expiry0004")
	seed(t, e, `INSERT INTO cg_sessions (token_hash, gallery_id, expires_at)
	  SELECT 'x' || g, $1, now() - interval '1 minute' FROM generate_series(1, $2::int) g`, gid, sessionBatch+10)
	purgeSessions(func() bool { return false })
	if n := count(t, e, `SELECT count(*) FROM cg_sessions`); n != 0 {
		t.Errorf("%d sessions left", n)
	}
}
