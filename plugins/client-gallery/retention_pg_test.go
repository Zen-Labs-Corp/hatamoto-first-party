package main

import (
	"strconv"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// retentionTables are the tables the retention job empties for a gallery past retention.
var retentionTables = []string{"cg_visitors", "cg_picks", "cg_notes", "cg_sends", "cg_downloads", "cg_visits", "cg_sessions", "cg_mail_log"}

// seedRetention gives the gallery two visitors, each with a pick, a note, a send, a single and a bundle download,
// a visit, a session and a visitor mail log row, plus the client's invite row in the mail log.
func seedRetention(t *testing.T, e *pgEnvT, gid int64) {
	t.Helper()
	seed(t, e, `INSERT INTO cg_sets (gallery_id, folder, folder_key, set_key, label, position) VALUES ($1, 'f', $2, 'party', 'Party', 0)`, gid, "fk"+strconv.FormatInt(gid, 10))
	seed(t, e, `INSERT INTO cg_files (gallery_id, set_id, pos, media_id, filename) SELECT $1, id, 0, 'm1', 'a.jpg' FROM cg_sets WHERE gallery_id = $1`, gid)
	for i, email := range []string{"one@example.com", "two@example.com"} {
		seed(t, e, `WITH v AS (INSERT INTO cg_visitors (gallery_id, email) VALUES ($1, $2) RETURNING id),
  s AS (INSERT INTO cg_sessions (token_hash, gallery_id, visitor_id, expires_at) SELECT $3, $1, v.id, now() + interval '1 day' FROM v),
  p AS (INSERT INTO cg_picks (gallery_id, visitor_id, media_id) SELECT $1, v.id, 'm1' FROM v),
  n AS (INSERT INTO cg_notes (gallery_id, visitor_id, media_id, body) SELECT $1, v.id, 'm1', 'note' FROM v),
  d AS (INSERT INTO cg_sends (gallery_id, visitor_id, pick_count) SELECT $1, v.id, 1 FROM v),
  w AS (INSERT INTO cg_downloads (gallery_id, visitor_id, media_id, size) SELECT $1, v.id, 'm1', 'original' FROM v),
  b AS (INSERT INTO cg_downloads (gallery_id, visitor_id, bundle, what, size) SELECT $1, v.id, true, 'all', 'large' FROM v),
  vs AS (INSERT INTO cg_visits (gallery_id, visitor_id, day) SELECT $1, v.id, current_date FROM v)
INSERT INTO cg_mail_log (gallery_id, visitor_id, kind, recipient_hash, reminder_days, closes_on) SELECT $1, v.id, 'reminder', $4, 7, '2026-01-01' FROM v`,
			gid, email, "t"+strconv.FormatInt(gid, 10)+"-"+strconv.Itoa(i), "h"+strconv.FormatInt(gid, 10)+"-"+strconv.Itoa(i))
	}
	seed(t, e, `INSERT INTO cg_mail_log (gallery_id, kind, recipient_hash) VALUES ($1, 'invite', $2), ($1, 'picks_sent_owner', $3)`,
		gid, "ci"+strconv.FormatInt(gid, 10), "co"+strconv.FormatInt(gid, 10))
	seed(t, e, `INSERT INTO cg_downloads (gallery_id, bundle, what, size) VALUES ($1, true, 'all', 'large')`, gid)
}

// retentionCounts reads the row count of every retention table for the gallery.
func retentionCounts(t *testing.T, e *pgEnvT, gid int64) map[string]int64 {
	t.Helper()
	m := map[string]int64{}
	for _, tbl := range append([]string{"cg_galleries", "cg_sets", "cg_files"}, retentionTables...) {
		m[tbl] = galleryRows(t, e, tbl, gid)
	}
	return m
}

// TestPGRetention checks (A6) with retention_months 12: the gallery closed 13 months ago loses every visitor row
// and keeps its shell, sets and files; the one closed 11 months ago, an open one and one without a closing date
// are unchanged; a second run changes nothing.
func TestPGRetention(t *testing.T) {
	e := openPG(t)
	e.settings = `{"retention_months":12}`
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 5, 2, 10, 0, 0, 0, time.UTC) }

	a := seedLockGallery(t, e, "retain0001")
	b := seedLockGallery(t, e, "retain0002")
	open := seedLockGallery(t, e, "retain0003")
	never := seedLockGallery(t, e, "retain0004")
	seed(t, e, `UPDATE cg_galleries SET closed_at = '2025-04-01T00:00:00Z' WHERE id = $1`, a)
	seed(t, e, `UPDATE cg_galleries SET closed_at = '2025-06-01T00:00:00Z' WHERE id = $1`, b)
	seed(t, e, `UPDATE cg_galleries SET closes_on = '2026-06-01' WHERE id = $1`, open)
	for _, g := range []int64{a, b, open, never} {
		seedRetention(t, e, g)
	}
	want := map[string]int64{"cg_galleries": 1, "cg_sets": 1, "cg_files": 1, "cg_visitors": 2, "cg_picks": 2, "cg_notes": 2, "cg_sends": 2,
		"cg_downloads": 5, "cg_visits": 2, "cg_sessions": 2, "cg_mail_log": 4}
	for _, g := range []int64{a, b, open, never} {
		for k, v := range retentionCounts(t, e, g) {
			if v != want[k] {
				t.Fatalf("seed: %s has %d rows, want %d", k, v, want[k])
			}
		}
	}

	for run := 1; run <= 2; run++ {
		if err := retentionJob(sdk.CronEvent{}); err != nil {
			t.Fatal(err)
		}
		for k, v := range retentionCounts(t, e, a) {
			switch k {
			case "cg_galleries", "cg_sets", "cg_files":
				if v != 1 {
					t.Errorf("run %d: gallery A %s has %d rows, want 1", run, k, v)
				}
			default:
				if v != 0 {
					t.Errorf("run %d: gallery A %s has %d rows, want 0", run, k, v)
				}
			}
		}
		for _, g := range []int64{b, open, never} {
			for k, v := range retentionCounts(t, e, g) {
				if v != want[k] {
					t.Errorf("run %d: gallery %d %s has %d rows, want %d", run, g, k, v, want[k])
				}
			}
		}
	}
}

// TestPGRetentionBatched checks more rows than one batch are deleted in one run.
func TestPGRetentionBatched(t *testing.T) {
	e := openPG(t)
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 5, 2, 10, 0, 0, 0, time.UTC) }
	g := seedLockGallery(t, e, "retain0005")
	seed(t, e, `UPDATE cg_galleries SET closed_at = '2024-01-01T00:00:00Z' WHERE id = $1`, g)
	seed(t, e, `INSERT INTO cg_visitors (gallery_id, email) SELECT $1, 'v' || i || '@example.com' FROM generate_series(1, $2::int) i`, g, retainBatch*2+7)
	seed(t, e, `INSERT INTO cg_downloads (gallery_id, bundle, what, size) SELECT $1, true, 'all', 'large' FROM generate_series(1, $2::int)`, g, retainBatch+3)
	if err := retentionJob(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if n := galleryRows(t, e, "cg_visitors", g) + galleryRows(t, e, "cg_downloads", g); n != 0 {
		t.Errorf("%d rows left", n)
	}
}
