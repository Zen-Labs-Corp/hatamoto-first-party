package main

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// visitorRows counts the rows of the tables a visitor owns, keyed by table.
func visitorRows(t *testing.T, e *pgEnvT, vid int64) map[string]int64 {
	t.Helper()
	m := map[string]int64{}
	for _, tbl := range []string{"cg_visitors", "cg_picks", "cg_notes", "cg_sends", "cg_downloads", "cg_visits", "cg_sessions", "cg_mail_log"} {
		col := "visitor_id"
		if tbl == "cg_visitors" {
			col = "id"
		}
		m[tbl] = count(t, e, "SELECT count(*) FROM "+tbl+" WHERE "+col+" = $1", vid)
	}
	return m
}

// TestPGDeleteVisitor checks (A6) deleting one visitor removes exactly its picks, notes, sends, downloads, visits,
// sessions and mail log rows, leaves the other visitor and the gallery, and 404s a visitor of another gallery.
func TestPGDeleteVisitor(t *testing.T) {
	e := openPG(t)
	a := seedLockGallery(t, e, "delete0001")
	other := seedLockGallery(t, e, "delete0002")
	seedRetention(t, e, a)
	seedRetention(t, e, other)
	ids := func(g int64) []int64 {
		return []int64{count(t, e, `SELECT min(id) FROM cg_visitors WHERE gallery_id = $1`, g), count(t, e, `SELECT max(id) FROM cg_visitors WHERE gallery_id = $1`, g)}
	}
	va, vo := ids(a), ids(other)
	before := visitorRows(t, e, va[1])

	path := func(g, v int64) sdk.HTTPRequest {
		return deleteReq(asOwner, deleteRoutes[0].pattern, map[string]string{"id": strconv.FormatInt(g, 10), "visitor": strconv.FormatInt(v, 10)})
	}
	if res, _ := serve(path(a, vo[0])); res.Status != http.StatusNotFound {
		t.Errorf("visitor of another gallery = %d, want 404", res.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_visitors WHERE id = $1`, vo[0]); n != 1 {
		t.Error("a visitor of another gallery was deleted")
	}
	if res, _ := serve(path(a, va[0])); res.Status != http.StatusOK {
		t.Fatalf("delete = %d", res.Status)
	}
	for k, v := range visitorRows(t, e, va[0]) {
		if v != 0 {
			t.Errorf("deleted visitor: %s has %d rows", k, v)
		}
	}
	for k, v := range visitorRows(t, e, va[1]) {
		if v != before[k] {
			t.Errorf("other visitor: %s has %d rows, want %d", k, v, before[k])
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cg_visitors WHERE gallery_id = $1`, other); n != 2 {
		t.Errorf("another gallery has %d visitors, want 2", n)
	}
	if res, _ := serve(path(a, va[0])); res.Status != http.StatusNotFound {
		t.Errorf("second delete = %d, want 404", res.Status)
	}
}

// TestPGDeleteData checks (A6) deleting a gallery's data empties every personal table of it, keeps the gallery,
// its sets and files, leaves another gallery alone, and the door still renders.
func TestPGDeleteData(t *testing.T) {
	e := openPG(t)
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 5, 2, 10, 0, 0, 0, time.UTC) }
	a := seedLockGallery(t, e, "delete0003")
	other := seedLockGallery(t, e, "delete0004")
	for _, g := range []int64{a, other} {
		seedRetention(t, e, g)
		seed(t, e, `INSERT INTO cg_door_fails (gallery_id, scope, kind) VALUES ($1, 'gallery', 'password')`, g)
	}
	seed(t, e, `UPDATE cg_galleries SET picks_open = false WHERE id = $1`, a)
	before := retentionCounts(t, e, other)

	req := deleteReq(asOwner, deleteRoutes[1].pattern, map[string]string{"id": strconv.FormatInt(a, 10)})
	if res, _ := serve(req); res.Status != http.StatusOK {
		t.Fatalf("delete data = %d", res.Status)
	}
	for k, v := range retentionCounts(t, e, a) {
		switch k {
		case "cg_galleries", "cg_sets", "cg_files":
			if v != 1 {
				t.Errorf("%s has %d rows, want 1", k, v)
			}
		default:
			if v != 0 {
				t.Errorf("%s has %d rows, want 0", k, v)
			}
		}
	}
	if n := galleryRows(t, e, "cg_door_fails", a); n != 0 {
		t.Errorf("%d door counters left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_galleries WHERE id = $1 AND picks_open`, a); n != 1 {
		t.Error("picks did not open again")
	}
	for k, v := range retentionCounts(t, e, other) {
		if v != before[k] {
			t.Errorf("other gallery: %s has %d rows, want %d", k, v, before[k])
		}
	}
	if n := galleryRows(t, e, "cg_door_fails", other); n != 1 {
		t.Errorf("another gallery has %d door counters, want 1", n)
	}
	out, err := pageFilter(sdk.PageContext{Path: "/g/delete0003", Entity: &sdk.EntitySummary{Slug: "delete0003"}})
	if err != nil {
		t.Fatal(err)
	}
	if b := blockOf(t, out); b.Type != sectionDoor {
		t.Errorf("page block = %q, want the door", b.Type)
	}
	if res, _ := serve(req); res.Status != http.StatusOK {
		t.Errorf("second delete = %d, want 200", res.Status)
	}
}
