package main

import (
	"hatamoto.dev/sdk"
	"strings"
	"testing"
)

// TestPGNoteStoresAndDeletes checks 500 characters are stored, a new note replaces the old, and an empty one deletes.
func TestPGNoteStoresAndDeletes(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "notestore1", "client@example.com", 5, 3)
	c := sessionFor(t, gid, "client@example.com")
	long := strings.Repeat("é", 500)
	if res := notePostTo(t, "notestore1", "file=m1&note="+strings.Repeat("%C3%A9", 500), c); res.Status != 303 {
		t.Fatalf("status %d", res.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_notes WHERE gallery_id = $1 AND media_id = 'm1' AND body = $2`, gid, long); n != 1 {
		t.Fatalf("stored 500-character notes = %d, want 1", n)
	}
	notePostTo(t, "notestore1", "file=m1&note=Second", c)
	if n := count(t, e, `SELECT count(*) FROM cg_notes WHERE gallery_id = $1 AND body = 'Second'`, gid); n != 1 {
		t.Errorf("replaced notes = %d, want 1", n)
	}
	notePostTo(t, "notestore1", "file=m1&note=+", c)
	if n := count(t, e, `SELECT count(*) FROM cg_notes`); n != 0 {
		t.Errorf("notes after an empty post = %d, want 0", n)
	}
	notePostTo(t, "notestore1", "file=m1&note="+strings.Repeat("a", 501), c)
	if n := count(t, e, `SELECT count(*) FROM cg_notes`); n != 0 {
		t.Errorf("a 501-character note was stored")
	}
}

// TestPGNoteRefusals checks a foreign file stores nothing, nor does a shut gallery, and a note never reaches another visitor's row.
func TestPGNoteRefusals(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "noterefus1", "client@example.com", 5, 3)
	other := seedPickGallery(t, e, "noterefus2", "client@example.com", 5, 3)
	seed(t, e, `UPDATE cg_files SET media_id = 'only-other' WHERE gallery_id = $1 AND media_id = 'm2'`, other)
	c := sessionFor(t, gid, "client@example.com")
	notePostTo(t, "noterefus1", "file=only-other&note=hi", c)
	if n := count(t, e, `SELECT count(*) FROM cg_notes`); n != 0 {
		t.Errorf("foreign file note stored: %d", n)
	}
	notePostTo(t, "noterefus2", "file=m1&note=hi", c)
	if n := count(t, e, `SELECT count(*) FROM cg_notes`); n != 0 {
		t.Errorf("cross-gallery note stored: %d", n)
	}
	notePostTo(t, "noterefus1", "file=m1&note=kept", c)
	seed(t, e, `UPDATE cg_galleries SET picks_open = false WHERE id = $1`, gid)
	notePostTo(t, "noterefus1", "file=m1&note=changed", c)
	notePostTo(t, "noterefus1", "file=m1&note=", c)
	if n := count(t, e, `SELECT count(*) FROM cg_notes WHERE body = 'kept'`); n != 1 {
		t.Errorf("a note changed after the picks were shut: kept = %d", n)
	}
	seed(t, e, `UPDATE cg_galleries SET picks_open = true WHERE id = $1`, gid)
	notePostTo(t, "noterefus1", "file=m1&note=changed", c)
	if n := count(t, e, `SELECT count(*) FROM cg_notes WHERE body = 'changed'`); n != 1 {
		t.Errorf("after reopening the note was not saved")
	}
}

// notePostTo posts a note form for gallery code.
func notePostTo(t *testing.T, code, body, cookie string) sdk.HTTPResponse {
	t.Helper()
	return publicPost(t, "/note/{code}", map[string]string{"code": code}, body, map[string]string{"s": cookie}, "")
}
