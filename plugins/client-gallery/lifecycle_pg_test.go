package main

import (
	"net/http"
	"testing"
	"time"
)

// TestPGLifecycle checks extend moves the closing date and live session ends (capped at 30 days from the start),
// close ends every session and sets closed_at, and reopen clears it and drops only the reminder rows (ISC-8).
func TestPGLifecycle(t *testing.T) {
	e := openPG(t)
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC) }
	gid := seedLockGallery(t, e, "lifecycle1")
	other := seedLockGallery(t, e, "lifecycle2")
	seed(t, e, `UPDATE cg_galleries SET closes_on = '2026-05-20' WHERE id = $1`, gid)
	// A fresh session, an old one (30 day cap) and a preview; one session of another gallery.
	seed(t, e, `INSERT INTO cg_sessions (token_hash, gallery_id, preview, expires_at, created_at) VALUES
	  ('fresh', $1, false, '2026-05-20T00:00:00Z', '2026-05-01T09:00:00Z'),
	  ('old', $1, false, '2026-05-20T00:00:00Z', '2026-04-25T09:00:00Z'),
	  ('prev', $1, true, '2026-05-01T10:15:00Z', '2026-05-01T10:00:00Z'),
	  ('other', $2, false, '2026-05-20T00:00:00Z', '2026-05-01T09:00:00Z')`, gid, other)

	id := idString(gid)
	if code, body := adminRequest(t, lifeReq("extend", id, `{}`)); code != http.StatusOK || body["closes_on"] != "2026-06-19" {
		t.Fatalf("extend = %d %v", code, body)
	}
	if got := count(t, e, `SELECT closes_on - date '2026-05-20' FROM cg_galleries WHERE id = $1`, gid); got != 30 {
		t.Errorf("closes_on moved %d days", got)
	}
	end := func(token string) string {
		return time.Unix(count(t, e, `SELECT extract(epoch FROM expires_at)::bigint FROM cg_sessions WHERE token_hash = $1`, token), 0).UTC().Format(time.RFC3339)
	}
	if end("fresh") != "2026-05-31T09:00:00Z" || end("old") != "2026-05-25T09:00:00Z" {
		t.Errorf("session ends: fresh %s old %s", end("fresh"), end("old"))
	}
	if end("prev") != "2026-05-01T10:15:00Z" || end("other") != "2026-05-20T00:00:00Z" {
		t.Errorf("preview or other gallery moved: %s %s", end("prev"), end("other"))
	}

	seed(t, e, `INSERT INTO cg_mail_log (gallery_id, kind, recipient_hash, reminder_days, closes_on) VALUES
	  ($1, 'invite', 'h1', NULL, NULL), ($1, 'reminder', 'h1', 7, '2026-06-19'), ($2, 'reminder', 'h2', 7, '2026-06-19')`, gid, other)
	for i := 0; i < 2; i++ { // close is idempotent
		if code, body := adminRequest(t, lifeReq("close", id, ``)); code != http.StatusOK || body["status"] != "closed" {
			t.Fatalf("close = %d %v", code, body)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cg_sessions WHERE gallery_id = $1`, gid); n != 0 {
		t.Errorf("%d sessions left after close", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_sessions WHERE gallery_id = $1`, other); n != 1 {
		t.Errorf("other gallery has %d sessions", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_galleries WHERE id = $1 AND closed_at IS NOT NULL`, gid); n != 1 {
		t.Error("closed_at not set")
	}
	if code, _ := adminRequest(t, lifeReq("extend", id, `{}`)); code != http.StatusConflict {
		t.Errorf("extend after close = %d", code)
	}

	if code, body := adminRequest(t, lifeReq("reopen", id, `{}`)); code != http.StatusOK || body["closes_on"] != "2026-05-31" || body["status"] != "open" {
		t.Fatalf("reopen = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_galleries WHERE id = $1 AND closed_at IS NULL AND closes_on = '2026-05-31'`, gid); n != 1 {
		t.Error("gallery not reopened")
	}
	if n := count(t, e, `SELECT count(*) FROM cg_mail_log WHERE gallery_id = $1 AND kind = 'invite'`, gid); n != 1 {
		t.Error("the invite row was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM cg_mail_log WHERE gallery_id = $1 AND kind = 'reminder'`, gid); n != 0 {
		t.Errorf("%d reminder rows left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_mail_log WHERE gallery_id = $1 AND kind = 'reminder'`, other); n != 1 {
		t.Error("another gallery's reminder row was deleted")
	}
}

// TestPGLifecycleClosedByDate checks a gallery past its closing date counts as closed and reopens.
func TestPGLifecycleClosedByDate(t *testing.T) {
	e := openPG(t)
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC) }
	gid := seedLockGallery(t, e, "lifecycle3")
	seed(t, e, `UPDATE cg_galleries SET closes_on = '2026-04-01' WHERE id = $1`, gid)
	if code, _ := adminRequest(t, lifeReq("extend", idString(gid), `{}`)); code != http.StatusConflict {
		t.Errorf("extend = %d", code)
	}
	if code, body := adminRequest(t, lifeReq("reopen", idString(gid), `{}`)); code != http.StatusOK || body["closes_on"] != "2026-05-31" {
		t.Errorf("reopen = %d %v", code, body)
	}
}
