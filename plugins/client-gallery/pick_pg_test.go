package main

import (
	"fmt"
	"hatamoto.dev/sdk"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// seedPickGallery inserts an email-door gallery with the given client email and
// limit and one set "main" of n files m0..m(n-1), named F0.jpg... It returns
// the gallery id.
func seedPickGallery(t *testing.T, e *pgEnvT, code, clientEmail string, limit, n int) int64 {
	t.Helper()
	id := seedLockGallery(t, e, code)
	seed(t, e, `UPDATE cg_galleries SET access = 'email', client_email = $2, pick_limit = $3 WHERE id = $1`, id, clientEmail, limit)
	seedFiles(t, e, id, "main", 0, n)
	return id
}

// seedFiles adds the set key (once) with files m<from>..m<to-1>.
func seedFiles(t *testing.T, e *pgEnvT, gid int64, key string, from, to int) {
	t.Helper()
	seed(t, e, `INSERT INTO cg_sets (gallery_id, folder, folder_key, set_key, label, position)
  SELECT $1, $2, $3, $2, $2, COALESCE((SELECT max(position) + 1 FROM cg_sets WHERE gallery_id = $1), 0)
  WHERE NOT EXISTS (SELECT 1 FROM cg_sets WHERE gallery_id = $1 AND set_key = $2)`, gid, key, fmt.Sprintf("%d-%s", gid, key))
	seed(t, e, `INSERT INTO cg_files (gallery_id, set_id, pos, media_id, filename)
  SELECT $1, s.id, i, 'm' || i, 'F' || i || '.jpg' FROM cg_sets s, generate_series($3::int, $4::int - 1) i
  WHERE s.gallery_id = $1 AND s.set_key = $2`, gid, key, from, to)
}

// sessionFor opens a session of gallery id for the email and returns its cookie.
func sessionFor(t *testing.T, id int64, email string) string {
	t.Helper()
	tok, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	seedSession(t, id, tok, email)
	return tok
}

// pickerFor resolves the picker of a cookie, failing the test on a refusal.
func pickerFor(t *testing.T, code, cookie string) picker {
	t.Helper()
	p, refusal := resolvePicker(pickerReq(cookie), code)
	if refusal != "" {
		t.Fatalf("picker for %s: %q", code, refusal)
	}
	return p
}

// TestPGPickLimitRace is the limit proof: two sessions of the client's list post 30 distinct files each at limit 50, concurrently.
func TestPGPickLimitRace(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "pickrace50", "client@example.com", 50, 60)
	a := pickerFor(t, "pickrace50", sessionFor(t, gid, "client@example.com"))
	b := pickerFor(t, "pickrace50", sessionFor(t, gid, "client@example.com"))
	if a.Visitor != b.Visitor {
		t.Fatalf("sessions of one email have visitors %d and %d", a.Visitor, b.Visitor)
	}
	var full, changed atomic.Int64
	var wg sync.WaitGroup
	for s, p := range []picker{a, b} {
		for i := 0; i < 30; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res, err := pickFile(p, fmt.Sprintf("m%d", s*30+i), true)
				if err != nil {
					t.Error(err)
					return
				}
				if res.Full {
					full.Add(1)
					if res.Count != 50 {
						t.Errorf("full answer count = %d, want 50", res.Count)
					}
				}
				if res.Changed {
					changed.Add(1)
				}
			}()
		}
	}
	wg.Wait()
	if n := count(t, e, `SELECT count(*) FROM cg_picks WHERE gallery_id = $1`, gid); n != 50 {
		t.Errorf("stored picks = %d, want 50", n)
	}
	if n := count(t, e, `SELECT pick_count FROM cg_visitors WHERE id = $1`, a.Visitor); n != 50 {
		t.Errorf("pick_count = %d, want 50", n)
	}
	if full.Load() != 10 || changed.Load() != 50 {
		t.Errorf("full = %d, changed = %d; want 10 and 50", full.Load(), changed.Load())
	}
}

// TestPGPickRouteRace runs the same race through the route, two cookies at once.
func TestPGPickRouteRace(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "pickroute1", "client@example.com", 10, 30)
	cookies := []string{sessionFor(t, gid, "client@example.com"), sessionFor(t, gid, "client@example.com")}
	var wg sync.WaitGroup
	for s, c := range cookies {
		for i := 0; i < 15; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res := pickPostTo(t, "pickroute1", fmt.Sprintf("file=m%d&on=1&at=grid", s*15+i), c)
				if res.Status != 303 {
					t.Errorf("status %d", res.Status)
				}
			}()
		}
	}
	wg.Wait()
	if n := count(t, e, `SELECT count(*) FROM cg_picks WHERE gallery_id = $1`, gid); n != 10 {
		t.Errorf("stored picks = %d, want 10", n)
	}
}

// pickPostTo posts a pick form for gallery code.
func pickPostTo(t *testing.T, code, body, cookie string) sdk.HTTPResponse {
	t.Helper()
	return publicPost(t, "/pick/{code}", map[string]string{"code": code}, body, map[string]string{"s": cookie}, "")
}

// TestPGPickSameFileNoDrift checks many posts of one file from two sessions store one row and count one.
func TestPGPickSameFileNoDrift(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "pickdrift1", "client@example.com", 50, 5)
	ps := []picker{
		pickerFor(t, "pickdrift1", sessionFor(t, gid, "client@example.com")),
		pickerFor(t, "pickdrift1", sessionFor(t, gid, "client@example.com")),
	}
	var changed atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := pickFile(ps[i%2], "m1", true)
			if err != nil {
				t.Error(err)
			}
			if res.Changed {
				changed.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := count(t, e, `SELECT count(*) FROM cg_picks WHERE gallery_id = $1`, gid); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT pick_count FROM cg_visitors WHERE id = $1`, ps[0].Visitor); n != 1 || changed.Load() != 1 {
		t.Errorf("pick_count = %d, changed = %d; want 1 and 1", n, changed.Load())
	}
}

// TestPGPickForeignFile checks a file of another gallery stores nothing and counts nothing.
func TestPGPickForeignFile(t *testing.T) {
	e := openPG(t)
	a := seedPickGallery(t, e, "pickforei1", "client@example.com", 50, 3)
	b := seedPickGallery(t, e, "pickforei2", "client@example.com", 50, 3)
	seed(t, e, `UPDATE cg_files SET media_id = 'only-b' WHERE gallery_id = $1 AND media_id = 'm2'`, b)
	pa := pickerFor(t, "pickforei1", sessionFor(t, a, "client@example.com"))
	res, err := pickFile(pa, "only-b", true)
	if err != nil || res.Changed {
		t.Fatalf("foreign file: %+v %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_picks`); n != 0 {
		t.Errorf("picks = %d, want 0", n)
	}
	// The cookie of gallery A on gallery B's code is no session there.
	cookie := sessionFor(t, a, "client@example.com")
	if _, refusal := resolvePicker(pickerReq(cookie), "pickforei2"); refusal != refuseDoor {
		t.Errorf("cross-gallery cookie: %q, want %q", refusal, refuseDoor)
	}
	res2 := pickPostTo(t, "pickforei2", "file=m1&on=1", cookie)
	if res2.Status != 303 {
		t.Errorf("status %d", res2.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_picks`); n != 0 {
		t.Errorf("picks after cross-gallery post = %d, want 0", n)
	}
}

// TestPGUnpickOwnListOnly checks a removal touches only the poster's list and counter.
func TestPGUnpickOwnListOnly(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "pickunpick", "client@example.com", 50, 5)
	owner := pickerFor(t, "pickunpick", sessionFor(t, gid, "client@example.com"))
	guest := pickerFor(t, "pickunpick", sessionFor(t, gid, "guest@example.com"))
	for _, p := range []picker{owner, guest} {
		if res, err := pickFile(p, "m1", true); err != nil || !res.Changed {
			t.Fatalf("pick: %+v %v", res, err)
		}
	}
	res, err := pickFile(guest, "m1", false)
	if err != nil || !res.Changed || res.Count != 0 {
		t.Fatalf("guest removal: %+v %v", res, err)
	}
	if res, _ := pickFile(guest, "m1", false); res.Changed {
		t.Error("a repeated removal moved the counter")
	}
	if n := count(t, e, `SELECT count(*) FROM cg_picks WHERE visitor_id = $1 AND media_id = 'm1'`, owner.Visitor); n != 1 {
		t.Errorf("owner's pick rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT pick_count FROM cg_visitors WHERE id = $1`, owner.Visitor); n != 1 {
		t.Errorf("owner's pick_count = %d, want 1", n)
	}
	// A visitor id that is not the poster's gives nothing: a removal never names another list.
	forged := picker{Gallery: gid + 1000, Visitor: owner.Visitor}
	if res, _ := pickFile(forged, "m1", false); res.Changed {
		t.Error("a removal in another gallery changed a list")
	}
}

// TestPGPickGuestHasNoLimit checks the guest list in a client-list gallery is not capped, and the client list is.
func TestPGPickGuestHasNoLimit(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "pickguest1", "client@example.com", 2, 6)
	guest := pickerFor(t, "pickguest1", sessionFor(t, gid, "guest@example.com"))
	client := pickerFor(t, "pickguest1", sessionFor(t, gid, "client@example.com"))
	for i := 0; i < 5; i++ {
		if res, err := pickFile(guest, fmt.Sprintf("m%d", i), true); err != nil || !res.Changed || res.Full {
			t.Fatalf("guest pick %d: %+v %v", i, res, err)
		}
	}
	var last pickResult
	for i := 0; i < 3; i++ {
		last, _ = pickFile(client, fmt.Sprintf("m%d", i), true)
	}
	if !last.Full || last.Count != 2 {
		t.Errorf("client third pick: %+v, want full at 2", last)
	}
}

// TestPGPickNoLimitAndLinkLists checks limit 0 never refuses, and in a gallery without a client email every list counts.
func TestPGPickNoLimitAndLinkLists(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "picknolim1", "", 0, 8)
	p := pickerFor(t, "picknolim1", sessionFor(t, gid, "a@example.com"))
	for i := 0; i < 8; i++ {
		if res, err := pickFile(p, fmt.Sprintf("m%d", i), true); err != nil || res.Full || !res.Changed {
			t.Fatalf("pick %d: %+v %v", i, res, err)
		}
	}
	seed(t, e, `UPDATE cg_galleries SET pick_limit = 3 WHERE id = $1`, gid)
	seed(t, e, `DELETE FROM cg_picks WHERE gallery_id = $1`, gid)
	seed(t, e, `UPDATE cg_visitors SET pick_count = 0 WHERE gallery_id = $1`, gid)
	other := pickerFor(t, "picknolim1", sessionFor(t, gid, "b@example.com"))
	for _, who := range []picker{p, other} {
		var last pickResult
		for i := 0; i < 4; i++ {
			last, _ = pickFile(who, fmt.Sprintf("m%d", i), true)
		}
		if !last.Full || last.Count != 3 {
			t.Errorf("visitor %d: 4th pick %+v, want full at 3", who.Visitor, last)
		}
	}
}

// TestPGPickShutGallery checks no pick lands in a closed gallery or after the picks were shut.
func TestPGPickShutGallery(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "pickshut01", "client@example.com", 50, 3)
	p := pickerFor(t, "pickshut01", sessionFor(t, gid, "client@example.com"))
	seed(t, e, `UPDATE cg_galleries SET picks_open = false WHERE id = $1`, gid)
	if res, err := pickFile(p, "m1", true); err != nil || res.Changed || !res.Shut {
		t.Errorf("after send: %+v %v", res, err)
	}
	seed(t, e, `UPDATE cg_galleries SET picks_open = true, closes_on = current_date - 1 WHERE id = $1`, gid)
	if res, err := pickFile(p, "m1", true); err != nil || res.Changed || !res.Shut {
		t.Errorf("past closing day: %+v %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_picks`); n != 0 {
		t.Errorf("picks = %d, want 0", n)
	}
	if !strings.Contains(sqlPick, "FOR SHARE") {
		t.Error("the pick statement must lock the gallery row")
	}
}
