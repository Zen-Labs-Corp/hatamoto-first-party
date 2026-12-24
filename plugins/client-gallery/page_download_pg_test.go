package main

import (
	"reflect"
	"testing"
	"time"
)

// TestPGPartsIDs checks the parts query answers ids only for a bundle the visitor logged in the last 24 hours, with the same size and what.
func TestPGPartsIDs(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "partsids01", "client@example.com", 5, 4)
	p := pickerFor(t, "partsids01", sessionFor(t, gid, "client@example.com"))
	if _, err := pickFile(p, "m2", true); err != nil {
		t.Fatal(err)
	}
	since := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)
	ids := func(what, size string) []string {
		var out []string
		if err := dbJSON(sqlPartsIDs, &out, gid, p.Visitor, what, "", size, since); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := ids("all", "large"); got != nil {
		t.Errorf("without a log row: %v", got)
	}
	seed(t, e, `INSERT INTO cg_downloads (gallery_id, visitor_id, bundle, what, size) VALUES ($1, $2, true, 'all', 'large')`, gid, p.Visitor)
	if got := ids("all", "large"); !reflect.DeepEqual(got, []string{"m0", "m1", "m2", "m3"}) {
		t.Errorf("all: %v", got)
	}
	if got := ids("all", "original"); got != nil {
		t.Errorf("other size: %v", got)
	}
	if got := ids("favourites", "large"); got != nil {
		t.Errorf("other what: %v", got)
	}
	seed(t, e, `INSERT INTO cg_downloads (gallery_id, visitor_id, bundle, what, size, at) VALUES ($1, $2, true, 'favourites', 'large', now() - interval '25 hours')`, gid, p.Visitor)
	if got := ids("favourites", "large"); got != nil {
		t.Errorf("old log row: %v", got)
	}
	seed(t, e, `INSERT INTO cg_downloads (gallery_id, visitor_id, bundle, what, size) VALUES ($1, $2, true, 'favourites', 'large')`, gid, p.Visitor)
	if got := ids("favourites", "large"); !reflect.DeepEqual(got, []string{"m2"}) {
		t.Errorf("favourites: %v", got)
	}
}
