package main

import (
	"reflect"
	"testing"
	"time"
)

// seedDownloadVisitor adds a link visitor to the gallery and returns its id.
func seedDownloadVisitor(t *testing.T, e *pgEnvT, gid int64) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO cg_visitors (gallery_id) VALUES ($1)`, gid)
	return count(t, e, `SELECT max(id) FROM cg_visitors WHERE gallery_id = $1`, gid)
}

// TestPGBundleClaim checks the daily limit: five claims pass, the sixth is refused, single files never
// claim, a claim older than the window does not count, and the wait is the time the oldest one leaves.
func TestPGBundleClaim(t *testing.T) {
	e := openPG(t)
	gid := seedLockGallery(t, e, "dlclaim001")
	vid := seedDownloadVisitor(t, e, gid)
	other := seedDownloadVisitor(t, e, gid)
	at := time.Now().UTC()
	cut := at.Add(-24 * time.Hour).Format(time.RFC3339)
	claim := func(visitor int64) bool {
		var c *struct {
			ID int64 `json:"id"`
		}
		if err := dbJSON(sqlBundleClaim, &c, gid, visitor, "all", "", "large", cut, 5); err != nil {
			t.Fatal(err)
		}
		return c != nil
	}
	for i := 0; i < 3; i++ {
		seed(t, e, sqlDownloadSingle, gid, vid, "m1", "large") // singles are logged and never counted
	}
	seed(t, e, `INSERT INTO cg_downloads (gallery_id, visitor_id, bundle, size, at) VALUES ($1, $2, true, 'large', now() - interval '25 hours')`, gid, vid)
	for i := 1; i <= 5; i++ {
		if !claim(vid) {
			t.Fatalf("claim %d refused", i)
		}
	}
	if claim(vid) {
		t.Error("sixth claim passed")
	}
	if !claim(other) {
		t.Error("another visitor was refused")
	}
	if n := count(t, e, `SELECT count(*) FROM cg_downloads WHERE visitor_id = $1 AND bundle AND what = 'all' AND set_key IS NULL AND bytes = 0`, vid); n != 5 {
		t.Errorf("claimed rows = %d, want 5", n)
	}
	// Make the oldest counted row 23 hours old: it leaves the window in one hour.
	seed(t, e, `UPDATE cg_downloads SET at = now() - interval '23 hours' WHERE id = (SELECT min(id) FROM cg_downloads WHERE visitor_id = $1 AND bundle AND at > now() - interval '1 hour')`, vid)
	var secs int64
	if err := dbJSON(sqlBundleWait, &secs, vid, cut, time.Now().UTC().Format(time.RFC3339), 5); err != nil {
		t.Fatal(err)
	}
	if secs < 3500 || secs > 3601 {
		t.Errorf("wait = %d s, want about 3600", secs)
	}
	if err := dbExec(sqlBundleBytes, 1, 99); err != nil {
		t.Fatal(err)
	}
	if err := dbExec(sqlBundleUnclaim, 1); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_downloads WHERE id = 1`); n != 0 {
		t.Error("unclaim left the row")
	}
}

// TestPGBundleIDs checks the id order (set position, then file order), the favourites filter and the set filter.
func TestPGBundleIDs(t *testing.T) {
	e := openPG(t)
	gid := seedLockGallery(t, e, "dlids00001")
	seedFiles(t, e, gid, "first", 0, 3)
	seedFiles(t, e, gid, "second", 10, 12)
	vid := seedDownloadVisitor(t, e, gid)
	other := seedDownloadVisitor(t, e, gid)
	seed(t, e, `INSERT INTO cg_picks (gallery_id, visitor_id, media_id) VALUES ($1, $2, 'm11'), ($1, $2, 'm1'), ($1, $3, 'm0')`, gid, vid, other)
	ids := func(what, key string, visitor int64) []string {
		var got []string
		if err := dbJSON(sqlBundleIDs, &got, gid, what, visitor, key); err != nil {
			t.Fatal(err)
		}
		return got
	}
	cases := []struct {
		what, key string
		visitor   int64
		want      []string
	}{
		{"all", "", vid, []string{"m0", "m1", "m2", "m10", "m11"}},
		{"favourites", "", vid, []string{"m1", "m11"}},
		{"favourites", "", other, []string{"m0"}},
		{"set", "second", vid, []string{"m10", "m11"}},
		{"set", "nope", vid, []string{}},
		{"file", "", vid, []string{}},
	}
	for _, c := range cases {
		if got := ids(c.what, c.key, c.visitor); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %q: ids = %v, want %v", c.what, c.key, got, c.want)
		}
	}
}
