package main

import (
	"testing"
	"time"
)

// TestPGSessionUpsert checks the same token keeps one row, an email makes one visitor row, and the row keeps the password version.
func TestPGSessionUpsert(t *testing.T) {
	e := openPG(t)
	id := seedLockGallery(t, e, "sesupsrt01")
	seed(t, e, `UPDATE cg_galleries SET password_version = 3 WHERE id = $1`, id)
	tok, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	exp := time.Now().Add(time.Hour)
	for i := 0; i < 2; i++ {
		if err := saveSession(tok, id, "", exp); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cg_sessions WHERE gallery_id = $1 AND token_hash = $2 AND visitor_id IS NULL AND password_version = 3`, id, tokenHash(tok)); n != 1 {
		t.Fatalf("session rows = %d, want 1", n)
	}
	for i := 0; i < 2; i++ {
		if err := saveSession(tok, id, "a@example.com", exp); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cg_visitors WHERE gallery_id = $1 AND email = 'a@example.com'`, id); n != 1 {
		t.Errorf("visitor rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_sessions s JOIN cg_visitors v ON v.id = s.visitor_id WHERE s.gallery_id = $1`, id); n != 1 {
		t.Errorf("sessions tied to the visitor = %d, want 1", n)
	}
	// A password change bumps the version; the stored session keeps the old one, so a reader can refuse it.
	seed(t, e, `UPDATE cg_galleries SET password_version = 4 WHERE id = $1`, id)
	if n := count(t, e, `SELECT count(*) FROM cg_sessions s JOIN cg_galleries g ON g.id = s.gallery_id AND g.password_version = s.password_version WHERE s.gallery_id = $1`, id); n != 0 {
		t.Errorf("old session still matches the new version: %d", n)
	}
}

// TestSessionToken checks a well-formed cookie is reused and anything else is replaced.
func TestSessionToken(t *testing.T) {
	good := tokenHash("x") // 64 hex
	if got, err := sessionToken(good); err != nil || got != good {
		t.Errorf("good cookie: %q %v", got, err)
	}
	for _, bad := range []string{"", "short", good + "0", "G" + good[1:]} {
		got, err := sessionToken(bad)
		if err != nil || got == bad || !tokenShape.MatchString(got) {
			t.Errorf("bad cookie %q -> %q %v", bad, got, err)
		}
	}
}

// TestSessionExpiry checks 30 days, or the end of the closing day when sooner.
func TestSessionExpiry(t *testing.T) {
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC) }
	if got := sessionExpiry(nil); !got.Equal(now().Add(30 * 24 * time.Hour)) {
		t.Errorf("no closing date: %v", got)
	}
	soon, far, bad := "2026-05-03", "2027-01-01", "nope"
	if got := sessionExpiry(&soon); !got.Equal(time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("soon: %v", got)
	}
	if got := sessionExpiry(&far); !got.Equal(now().Add(30 * 24 * time.Hour)) {
		t.Errorf("far: %v", got)
	}
	if got := sessionExpiry(&bad); !got.Equal(now().Add(30 * 24 * time.Hour)) {
		t.Errorf("bad: %v", got)
	}
}

// pageRow runs sqlPageGallery for a code and cookie token and decodes the row.
func pageRow(t *testing.T, code, cookie, preview string) *pageGallery {
	t.Helper()
	var g *pageGallery
	if err := dbJSON(sqlPageGallery, &g, code, today(), hashIfToken(cookie), hashIfToken(preview)); err != nil {
		t.Fatal(err)
	}
	return g
}

// TestPGPageQueries checks the page queries on real Postgres: a door session counts until the password version changes (ISC-5), a preview row shows its seconds left, and the file and tile queries page by position.
func TestPGPageQueries(t *testing.T) {
	e := openPG(t)
	for _, q := range []string{sqlPageGallery, sqlFileAt, sqlTilePage} {
		assertGuardWords(t, q)
	}
	id := seedLockGallery(t, e, "pagequery1")
	seed(t, e, `INSERT INTO cg_sets (gallery_id, folder, folder_key, set_key, label, position) VALUES ($1, '/a', 'k-a', 'a', 'A', 0)`, id)
	setID := count(t, e, `SELECT id FROM cg_sets WHERE gallery_id = $1`, id)
	seed(t, e, `INSERT INTO cg_files (gallery_id, set_id, pos, media_id, filename) SELECT $1, $2, g, 'm' || g, 'f' || g || '.jpg' FROM generate_series(0, 249) g`, id, setID)

	tok, _ := newToken()
	if g := pageRow(t, "pagequery1", tok, ""); g == nil || g.Session || g.PreviewLeft != nil || g.Count != 250 || len(g.Sets) != 1 {
		t.Fatalf("no session: %+v", g)
	}
	if err := saveSession(tok, id, "", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if g := pageRow(t, "pagequery1", tok, ""); !g.Session {
		t.Fatal("live session not seen")
	}
	seed(t, e, `UPDATE cg_galleries SET password_version = password_version + 1 WHERE id = $1`, id)
	if g := pageRow(t, "pagequery1", tok, ""); g.Session {
		t.Fatal("old cookie still opens after a password change")
	}
	if g := pageRow(t, "nosuchcode", tok, ""); g != nil {
		t.Fatalf("unknown code: %+v", g)
	}

	ptok, _ := newToken()
	seed(t, e, `INSERT INTO cg_sessions (token_hash, gallery_id, preview, password_version, expires_at) SELECT $1, id, true, password_version, now() + interval '15 minutes' FROM cg_galleries WHERE id = $2`, tokenHash(ptok), id)
	if g := pageRow(t, "pagequery1", "", ptok); g.PreviewLeft == nil || *g.PreviewLeft < 800 || *g.PreviewLeft > 900 {
		t.Fatalf("preview: %+v", g)
	}
	if g := pageRow(t, "pagequery1", ptok, ""); !g.Session {
		t.Fatal("preview cookie is not a live session")
	}

	var f *fileAt
	if err := dbJSON(sqlFileAt, &f, setID, "m130"); err != nil || f == nil || f.Pos != 130 || f.Total != 250 || f.Prev == nil || *f.Prev != "m129" || *f.Next != "m131" {
		t.Fatalf("file: %+v %v", f, err)
	}
	if err := dbJSON(sqlFileAt, &f, setID, "nope"); err != nil || f != nil {
		t.Fatalf("unknown file: %+v %v", f, err)
	}
	var page tilePage
	if err := dbJSON(sqlTilePage, &page, setID, 240); err != nil || page.Total != 250 || len(page.Files) != 10 || page.Files[0].ID != "m240" {
		t.Fatalf("tiles: %+v %v", page, err)
	}
	if err := dbJSON(sqlTilePage, &page, setID, 0); err != nil || len(page.Files) != 120 {
		t.Fatalf("tiles: %d %v", len(page.Files), err)
	}
}
