package main

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// pickSome adds files m0..m(n-1) to the list of p.
func pickSome(t *testing.T, p picker, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if res, err := pickFile(p, fmt.Sprintf("m%d", i), true); err != nil || !res.Changed {
			t.Fatalf("pick m%d: %+v %v", i, res, err)
		}
	}
}

// TestPGSendOnce checks two sends at once record one send, shut the picks, and the list is read back with its notes.
func TestPGSendOnce(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "sendonce01", "client@example.com", 5, 4)
	a := pickerFor(t, "sendonce01", sessionFor(t, gid, "client@example.com"))
	b := pickerFor(t, "sendonce01", sessionFor(t, gid, "client@example.com"))
	pickSome(t, a, 3)
	notePostTo(t, "sendonce01", "file=m1&note=Warmer", sessionFor(t, gid, "client@example.com"))
	var sent atomic.Int64
	var wg sync.WaitGroup
	var lists [2]*sentList
	for i, p := range []picker{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := sendPicks(p, "These are ours")
			if err != nil {
				t.Error(err)
			}
			if l != nil {
				sent.Add(1)
				lists[i] = l
			}
		}()
	}
	wg.Wait()
	if sent.Load() != 1 {
		t.Fatalf("%d sends went through, want 1", sent.Load())
	}
	if n := count(t, e, `SELECT count(*) FROM cg_sends WHERE gallery_id = $1 AND pick_count = 3 AND message = 'These are ours'`, gid); n != 1 {
		t.Errorf("send rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_galleries WHERE id = $1 AND NOT picks_open`, gid); n != 1 {
		t.Error("picks are still open")
	}
	l := lists[0]
	if l == nil {
		l = lists[1]
	}
	if l.Count != 3 || len(l.Rows) != 3 || l.Rows[0].Name != "F0.jpg" || l.Rows[1].Note != "Warmer" || l.Rows[1].Set != "main" ||
		len(l.Notes) != 1 || l.Notes[0].Name != "F1.jpg" || l.Title != "Test" || l.SentAt == "" ||
		l.VisitorEmail == nil || *l.VisitorEmail != "client@example.com" {
		t.Errorf("list = %+v", l)
	}
}

// TestPGSendThenPickRefused checks picks, removals and notes store nothing after the send until the picks are reopened.
func TestPGSendThenPickRefused(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "sendshut01", "client@example.com", 5, 4)
	c := sessionFor(t, gid, "client@example.com")
	p := pickerFor(t, "sendshut01", c)
	pickSome(t, p, 2)
	if l, err := sendPicks(p, ""); err != nil || l == nil {
		t.Fatalf("send: %v %v", l, err)
	}
	if res, _ := pickFile(p, "m3", true); res.Changed || !res.Shut {
		t.Errorf("pick after send: %+v", res)
	}
	if res, _ := pickFile(p, "m0", false); res.Changed || !res.Shut {
		t.Errorf("removal after send: %+v", res)
	}
	notePostTo(t, "sendshut01", "file=m0&note=late", c)
	if n := count(t, e, `SELECT count(*) FROM cg_picks WHERE gallery_id = $1`, gid); n != 2 {
		t.Errorf("picks = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_notes`); n != 0 {
		t.Errorf("notes = %d, want 0", n)
	}
	if l, _ := sendPicks(p, "again"); l != nil {
		t.Error("a second send went through")
	}
	seed(t, e, `UPDATE cg_galleries SET picks_open = true WHERE id = $1`, gid)
	if res, _ := pickFile(p, "m3", true); !res.Changed {
		t.Errorf("pick after reopen: %+v", res)
	}
}

// TestPGSendRacesPicks checks hearts at the moment of a send either land in the sent list or are refused, so the stored size equals the counted one.
func TestPGSendRacesPicks(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "sendrace01", "client@example.com", 100, 60)
	p := pickerFor(t, "sendrace01", sessionFor(t, gid, "client@example.com"))
	pickSome(t, p, 1)
	var wg sync.WaitGroup
	for i := 1; i < 60; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := pickFile(p, fmt.Sprintf("m%d", i), true); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if l, err := sendPicks(p, ""); err != nil || l == nil {
			t.Errorf("send: %v %v", l, err)
		}
	}()
	wg.Wait()
	stored := count(t, e, `SELECT count(*) FROM cg_picks WHERE gallery_id = $1`, gid)
	if n := count(t, e, `SELECT pick_count FROM cg_sends WHERE gallery_id = $1`, gid); n != stored {
		t.Errorf("sent size = %d, stored picks = %d", n, stored)
	}
	if n := count(t, e, `SELECT pick_count FROM cg_visitors WHERE id = $1`, p.Visitor); n != stored {
		t.Errorf("counter = %d, stored picks = %d", n, stored)
	}
}

// TestPGSendWho checks a guest list cannot send, an empty list cannot send, and the first device of a password gallery closes picks for the others.
func TestPGSendWho(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "sendwho001", "client@example.com", 5, 4)
	guest := pickerFor(t, "sendwho001", sessionFor(t, gid, "guest@example.com"))
	client := pickerFor(t, "sendwho001", sessionFor(t, gid, "client@example.com"))
	pickSome(t, guest, 2)
	if l, err := sendPicks(guest, ""); err != nil || l != nil {
		t.Errorf("guest send: %v %v", l, err)
	}
	if l, err := sendPicks(client, ""); err != nil || l != nil {
		t.Errorf("empty list send: %v %v", l, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_sends`); n != 0 {
		t.Errorf("sends = %d, want 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_galleries WHERE id = $1 AND picks_open`, gid); n != 1 {
		t.Error("a refused send shut the picks")
	}

	// Password gallery: every device has its own list; the first send shuts the picks for the rest.
	pw := seedLockGallery(t, e, "sendwho002")
	seedFiles(t, e, pw, "main", 0, 4)
	phone := pickerFor(t, "sendwho002", sessionFor(t, pw, ""))
	laptop := pickerFor(t, "sendwho002", sessionFor(t, pw, ""))
	if phone.Visitor == laptop.Visitor {
		t.Fatal("two devices share a list")
	}
	pickSome(t, phone, 2)
	pickSome(t, laptop, 1)
	if l, err := sendPicks(phone, ""); err != nil || l == nil || l.Count != 2 {
		t.Fatalf("phone send: %+v %v", l, err)
	}
	if res, _ := pickFile(laptop, "m3", true); res.Changed || !res.Shut {
		t.Errorf("laptop pick after the phone sent: %+v", res)
	}
	if l, _ := sendPicks(laptop, ""); l != nil {
		t.Error("the laptop sent after the phone")
	}
}

// TestPGSendMessageCap checks the stored message limit holds and the route refuses 2001 characters before any write.
func TestPGSendMessageCap(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "sendcap001", "client@example.com", 5, 2)
	c := sessionFor(t, gid, "client@example.com")
	pickSome(t, pickerFor(t, "sendcap001", c), 1)
	res := publicPost(t, "/send/{code}", map[string]string{"code": "sendcap001"}, "message="+strings.Repeat("a", 2001), map[string]string{"s": c}, "")
	if res.Status != 303 {
		t.Fatalf("status %d", res.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_sends`); n != 0 {
		t.Error("a 2001-character message was sent")
	}
	publicPost(t, "/send/{code}", map[string]string{"code": "sendcap001"}, "message="+strings.Repeat("a", 2000), map[string]string{"s": c}, "")
	if n := count(t, e, `SELECT count(*) FROM cg_sends WHERE length(message) = 2000`); n != 1 {
		t.Error("a 2000-character message was not sent")
	}
}

// TestPGSendSkipsRemovedFiles checks a picked file that left the gallery is not counted in the send, even before the save prunes it.
func TestPGSendSkipsRemovedFiles(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "sendgone01", "client@example.com", 5, 4)
	p := pickerFor(t, "sendgone01", sessionFor(t, gid, "client@example.com"))
	pickSome(t, p, 3)
	seed(t, e, `DELETE FROM cg_files WHERE gallery_id = $1 AND media_id = 'm1'`, gid)
	l, err := sendPicks(p, "")
	if err != nil || l == nil {
		t.Fatalf("send: %+v %v", l, err)
	}
	if l.Count != 2 || len(l.Rows) != 2 {
		t.Errorf("count %d rows %d, want 2 and 2", l.Count, len(l.Rows))
	}
}

// TestPGSavePrunesRemovedPicks checks the gallery save drops the picks of removed files and fixes pick_count, so the limit frees up.
func TestPGSavePrunesRemovedPicks(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "prune00001", "client@example.com", 3, 4)
	p := pickerFor(t, "prune00001", sessionFor(t, gid, "client@example.com"))
	pickSome(t, p, 3)
	seed(t, e, `DELETE FROM cg_files WHERE gallery_id = $1 AND media_id IN ('m0', 'm1')`, gid)
	if err := dbExec(sqlPicksPrune, gid); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_picks WHERE gallery_id = $1`, gid); n != 1 {
		t.Errorf("picks left = %d, want 1", n)
	}
	if n := count(t, e, `SELECT pick_count FROM cg_visitors WHERE id = $1`, p.Visitor); n != 1 {
		t.Errorf("pick_count = %d, want 1", n)
	}
	if res, err := pickFile(p, "m3", true); err != nil || !res.Changed {
		t.Errorf("pick after prune: %+v %v", res, err)
	}
}
