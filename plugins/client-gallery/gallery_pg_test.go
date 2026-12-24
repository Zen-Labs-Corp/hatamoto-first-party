package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// pgGalleryHost stubs entities.* and media.list on the real-Postgres host like the fake host does.
func pgGalleryHost(e *pgEnvT, folders map[string]int) {
	stub := &fakeHost{media: map[string][]map[string]any{}}
	for name, n := range folders {
		stub.media[name] = privateFiles(n)
	}
	e.other = func(fn string, args map[string]any) (string, error) {
		if fn == sdk.FnMediaList {
			return stub.mediaPage(args), nil
		}
		return stub.defaultEntities(fn, args)
	}
}

// pgCreate creates a gallery through serve and returns its id.
func pgCreate(t *testing.T, title string, sets ...string) (int64, int, map[string]any) {
	t.Helper()
	code, body := adminPost(t, "/admin/galleries", nil, asOwner, createBody(map[string]any{"title": title, "sets": sets, "cover_media_id": ""}))
	id, _ := body["id"].(float64)
	return int64(id), code, body
}

// seedGalleryRows puts one row into every table that holds visitor data for the gallery.
func seedGalleryRows(t *testing.T, e *pgEnvT, gid int64) {
	t.Helper()
	seed(t, e, `WITH v AS (INSERT INTO cg_visitors (gallery_id, email) VALUES ($1, 'visitor@example.com') RETURNING id),
  s AS (INSERT INTO cg_sessions (token_hash, gallery_id, visitor_id, expires_at) SELECT $2, $1, v.id, now() + interval '1 day' FROM v),
  p AS (INSERT INTO cg_picks (gallery_id, visitor_id, media_id) SELECT $1, v.id, 'm1' FROM v),
  n AS (INSERT INTO cg_notes (gallery_id, visitor_id, media_id, body) SELECT $1, v.id, 'm1', 'note' FROM v),
  d AS (INSERT INTO cg_sends (gallery_id, visitor_id, pick_count) SELECT $1, v.id, 1 FROM v),
  w AS (INSERT INTO cg_downloads (gallery_id, visitor_id, size) SELECT $1, v.id, 'original' FROM v),
  vs AS (INSERT INTO cg_visits (gallery_id, visitor_id, day) SELECT $1, v.id, current_date FROM v),
  m AS (INSERT INTO cg_mail_log (gallery_id, visitor_id, kind, recipient_hash) SELECT $1, v.id, 'invite', 'x' FROM v)
INSERT INTO cg_door_fails (gallery_id, scope, kind) VALUES ($1, 'gallery', 'password')`, gid, "h"+strconv.FormatInt(gid, 10))
}

// galleryRows counts the rows a table holds for the gallery.
func galleryRows(t *testing.T, e *pgEnvT, tbl string, gid int64) int64 {
	t.Helper()
	col := "gallery_id"
	if tbl == "cg_galleries" {
		col = "id"
	}
	return count(t, e, "SELECT count(*) FROM "+tbl+" WHERE "+col+" = $1", gid)
}

// TestPGCreateAndDeleteGallery creates two galleries, seeds visitor data, deletes one and checks nothing of it is left and the other is intact.
func TestPGCreateAndDeleteGallery(t *testing.T) {
	e := openPG(t)
	pgGalleryHost(e, map[string]int{"spring one": 3, "spring two": 2, "other": 1})
	a, code, body := pgCreate(t, "First", "Spring One", "Spring Two")
	if code != http.StatusCreated {
		t.Fatalf("create A: %d %v", code, body)
	}
	b, code, body := pgCreate(t, "Second", "Other")
	if code != http.StatusCreated {
		t.Fatalf("create B: %d %v", code, body)
	}
	if n := galleryRows(t, e, "cg_sets", a); n != 2 {
		t.Fatalf("sets of A = %d", n)
	}
	seedGalleryRows(t, e, a)
	seedGalleryRows(t, e, b)
	code, body = adminRequestAt(t, http.MethodPost, "/admin/galleries/{id}/delete", a)
	if code != http.StatusOK {
		t.Fatalf("delete: %d %v", code, body)
	}
	for _, tbl := range contractTables {
		if tbl == "cg_find_limits" { // keyed by address hash, no gallery column
			continue
		}
		if n := galleryRows(t, e, tbl, a); n != 0 {
			t.Errorf("%s: %d rows of the deleted gallery left", tbl, n)
		}
		if n := galleryRows(t, e, tbl, b); n == 0 {
			t.Errorf("%s: rows of the other gallery are gone", tbl)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	deleted := 0
	for _, fn := range e.calls {
		if fn == sdk.FnEntitiesDelete {
			deleted++
		}
	}
	if deleted != 1 {
		t.Errorf("entities.delete calls = %d", deleted)
	}
}

// adminRequestAt runs a request for an id path.
func adminRequestAt(t *testing.T, method, pattern string, id int64) (int, map[string]any) {
	t.Helper()
	return adminRequest(t, idRequest(method, pattern, strconv.FormatInt(id, 10), asOwner))
}

// TestPGFolderUniqueAcrossGalleries checks a folder is in one gallery only, ignoring case.
func TestPGFolderUniqueAcrossGalleries(t *testing.T) {
	e := openPG(t)
	pgGalleryHost(e, map[string]int{"shared one": 2})
	if _, code, body := pgCreate(t, "First", "Shared One"); code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, body)
	}
	_, code, body := pgCreate(t, "Second", "/shared one")
	msg, _ := body["error"].(string)
	if code != http.StatusUnprocessableEntity || !strings.Contains(msg, `already in "First"`) {
		t.Fatalf("%d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_galleries`); n != 1 {
		t.Errorf("galleries = %d", n)
	}
}

// TestPGURLPatternLeavesNothing checks a wrong URL pattern leaves no gallery or set.
func TestPGURLPatternLeavesNothing(t *testing.T) {
	e := openPG(t)
	pgGalleryHost(e, map[string]int{"spring one": 2})
	inner := e.other
	e.other = func(fn string, args map[string]any) (string, error) {
		if fn == sdk.FnEntitiesCreate {
			slug, _ := args["slug"].(string)
			return `{"id":"e-1","slug":"` + slug + `","path":"/` + slug + `","status":"draft"}`, nil
		}
		return inner(fn, args)
	}
	_, code, body := pgCreate(t, "First", "Spring One")
	if code != http.StatusUnprocessableEntity || body["error"] != urlPatternMsg {
		t.Fatalf("%d %v", code, body)
	}
	for _, tbl := range []string{"cg_galleries", "cg_sets"} {
		if n := count(t, e, "SELECT count(*) FROM "+tbl); n != 0 {
			t.Errorf("%s: %d rows", tbl, n)
		}
	}
}

// TestPGFilesSyncOnCreateAndUpdate checks create fills cg_files in order and update replaces the rows.
func TestPGFilesSyncOnCreateAndUpdate(t *testing.T) {
	e := openPG(t)
	pgGalleryHost(e, map[string]int{"big": 250, "other": 3})
	id, code, body := pgCreate(t, "Sync", "Big")
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, body)
	}
	check := func(want int64) {
		t.Helper()
		if n := count(t, e, `SELECT count(*) FROM cg_files WHERE gallery_id = $1`, id); n != want {
			t.Fatalf("files = %d, want %d", n, want)
		}
		if n := count(t, e, `SELECT count(*) FROM (SELECT pos - row_number() OVER (PARTITION BY set_id ORDER BY pos) AS d FROM cg_files WHERE gallery_id = $1) x WHERE d <> -1`, id); n != 0 {
			t.Fatalf("pos not contiguous from 0: %d", n)
		}
	}
	check(250)
	if n := count(t, e, `SELECT count(*) FROM cg_galleries WHERE id = $1 AND entry_url LIKE 'https://%'`, id); n != 1 {
		t.Errorf("entry_url not stored")
	}
	code, body = postUpdate(t, strconv.FormatInt(id, 10), asOwner, createBody(map[string]any{"title": "Sync", "sets": []string{"Other"}, "cover_media_id": ""}))
	if code != http.StatusOK {
		t.Fatalf("update: %d %v", code, body)
	}
	check(3)
}
