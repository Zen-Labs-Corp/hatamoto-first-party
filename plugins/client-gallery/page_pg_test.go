package main

import "testing"

// TestPGPagePickProps runs the page queries against real Postgres: the session's
// visitor, the picked flags, the note and the latest send come back as props.
func TestPGPagePickProps(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "pagepick01", "client@example.com", 3, 4)
	tok := sessionFor(t, gid, "client@example.com")
	guest := sessionFor(t, gid, "guest@example.com")
	p := pickerFor(t, "pagepick01", tok)
	if _, err := pickFile(p, "m1", true); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO cg_notes (gallery_id, visitor_id, media_id, body) VALUES ($1, $2, 'm1', 'warmer')`, gid, p.Visitor)
	seed(t, e, `INSERT INTO cg_sends (gallery_id, visitor_id, pick_count, message) VALUES ($1, $2, 1, 'hi')`, gid, p.Visitor)

	read := func(cookie string) *pageGallery {
		var g *pageGallery
		if err := dbJSON(sqlPageGallery, &g, "pagepick01", today(), hashIfToken(cookie), ""); err != nil || g == nil {
			t.Fatalf("page gallery: %v", err)
		}
		return g
	}
	g := read(tok)
	if !g.Session || !g.ClientList || !g.PicksOpen || g.PickLimit != 3 || g.Me == nil || g.Me.Visitor != p.Visitor || g.Me.Count != 1 || !g.Me.Counts ||
		g.Sent == nil || g.Sent.Count != 1 || g.Sent.Visitor != p.Visitor || g.Preview {
		t.Fatalf("client page: %+v me %+v sent %+v", g, g.Me, g.Sent)
	}
	if o := read(guest); o.Me == nil || o.Me.Counts || o.Sent == nil || o.Sent.Visitor == o.Me.Visitor {
		t.Errorf("guest page: me %+v sent %+v", o.Me, o.Sent)
	}
	if n := read("").Me; n != nil {
		t.Errorf("no cookie has a visitor: %+v", n)
	}
	var tiles tilePage
	if err := dbJSON(sqlTilePage, &tiles, count(t, e, `SELECT id FROM cg_sets WHERE gallery_id = $1`, gid), 0, p.Visitor); err != nil {
		t.Fatal(err)
	}
	flags := ""
	for _, f := range tiles.Files {
		if f.Picked {
			flags += f.ID + " "
		}
	}
	if flags != "m1 " {
		t.Errorf("picked tiles %q", flags)
	}
	var f *fileAt
	if err := dbJSON(sqlFileAt, &f, count(t, e, `SELECT id FROM cg_sets WHERE gallery_id = $1`, gid), "m1", p.Visitor); err != nil || f == nil || !f.Picked || f.Note != "warmer" {
		t.Errorf("file %+v: %v", f, err)
	}
	if err := dbJSON(sqlFileAt, &f, count(t, e, `SELECT id FROM cg_sets WHERE gallery_id = $1`, gid), "m1", 0); err != nil || f == nil || f.Picked || f.Note != "" {
		t.Errorf("no visitor: %+v: %v", f, err)
	}
	var list pickedTiles
	if err := dbJSON(sqlPickedTiles, &list, gid, p.Visitor); err != nil || len(list.Files) != 1 || list.Files[0].ID != "m1" || list.Files[0].Set != "main" || list.Files[0].Name != "F1.jpg" {
		t.Errorf("picked tiles %+v: %v", list, err)
	}
}
