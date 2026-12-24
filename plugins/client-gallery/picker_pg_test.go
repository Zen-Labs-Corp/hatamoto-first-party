package main

import (
	"sync"
	"testing"
	"time"
)

// seedSession stores a live session of gallery id for token, with an email visitor when email is not empty.
func seedSession(t *testing.T, id int64, token, email string) {
	t.Helper()
	if err := saveSession(token, id, email, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

// TestPGPickerBindsVisitor checks a password session gets one link visitor, kept on the next post.
func TestPGPickerBindsVisitor(t *testing.T) {
	e := openPG(t)
	id := seedLockGallery(t, e, "pickbind01")
	tok, _ := newToken()
	seedSession(t, id, tok, "")
	p, refusal := resolvePicker(pickerReq(tok), "pickbind01")
	if refusal != "" || p.Visitor == 0 {
		t.Fatalf("%+v %q", p, refusal)
	}
	again, refusal := resolvePicker(pickerReq(tok), "pickbind01")
	if refusal != "" || again.Visitor != p.Visitor {
		t.Fatalf("second post: %+v %q, want visitor %d", again, refusal, p.Visitor)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_visitors WHERE gallery_id = $1 AND email IS NULL`, id); n != 1 {
		t.Errorf("link visitors = %d, want 1", n)
	}
}

// TestPGPickerEmailSessionsShareVisitor checks two sessions of one email resolve to one visitor.
func TestPGPickerEmailSessionsShareVisitor(t *testing.T) {
	e := openPG(t)
	id := seedLockGallery(t, e, "pickmail01")
	a, _ := newToken()
	b, _ := newToken()
	seedSession(t, id, a, "client@example.com")
	seedSession(t, id, b, "client@example.com")
	pa, ra := resolvePicker(pickerReq(a), "pickmail01")
	pb, rb := resolvePicker(pickerReq(b), "pickmail01")
	if ra != "" || rb != "" || pa.Visitor == 0 || pa.Visitor != pb.Visitor {
		t.Fatalf("visitors %d (%q) and %d (%q)", pa.Visitor, ra, pb.Visitor, rb)
	}
}

// TestPGPickerBindRace checks concurrent first posts of one session all end on the same bound visitor.
func TestPGPickerBindRace(t *testing.T) {
	e := openPG(t)
	id := seedLockGallery(t, e, "pickrace01")
	tok, _ := newToken()
	seedSession(t, id, tok, "")
	var wg sync.WaitGroup
	got := make([]int64, 8)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, refusal := resolvePicker(pickerReq(tok), "pickrace01")
			if refusal != "" {
				t.Errorf("refusal %q", refusal)
			}
			got[i] = p.Visitor
		}()
	}
	wg.Wait()
	for _, v := range got {
		if v == 0 || v != got[0] {
			t.Fatalf("visitors = %v, want all equal", got)
		}
	}
	if n := count(t, e, `SELECT count(DISTINCT visitor_id) FROM cg_sessions WHERE gallery_id = $1 AND visitor_id IS NOT NULL`, id); n != 1 {
		t.Errorf("bound visitors = %d, want 1", n)
	}
}

// TestPGPickerGalleryScope checks a session of one gallery is not a session of another.
func TestPGPickerGalleryScope(t *testing.T) {
	e := openPG(t)
	a := seedLockGallery(t, e, "pickscopea")
	seedLockGallery(t, e, "pickscopeb")
	tok, _ := newToken()
	seedSession(t, a, tok, "")
	if _, refusal := resolvePicker(pickerReq(tok), "pickscopeb"); refusal != refuseDoor {
		t.Errorf("session of gallery A on gallery B: refusal %q, want %q", refusal, refuseDoor)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_visitors`); n != 0 {
		t.Errorf("visitors = %d, want 0", n)
	}
}

// TestPGPickerLinkOpensSession checks a link gallery mints a session and a visitor without a cookie, and a preview session is refused.
func TestPGPickerLinkOpensSession(t *testing.T) {
	e := openPG(t)
	id := seedLockGallery(t, e, "picklink01")
	seed(t, e, `UPDATE cg_galleries SET access = 'link' WHERE id = $1`, id)
	p, refusal := resolvePicker(pickerReq(""), "picklink01")
	if refusal != "" || p.Cookie == nil || p.Visitor == 0 {
		t.Fatalf("%+v %q", p, refusal)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_sessions WHERE gallery_id = $1 AND token_hash = $2 AND visitor_id = $3`, id, tokenHash(p.Cookie.Value), p.Visitor); n != 1 {
		t.Errorf("session rows = %d, want 1", n)
	}
	pv, _ := newToken()
	seedSession(t, id, pv, "")
	seed(t, e, `UPDATE cg_sessions SET preview = true WHERE token_hash = $1`, tokenHash(pv))
	if _, refusal := resolvePicker(pickerReq(pv), "picklink01"); refusal != refusePreview {
		t.Errorf("preview refusal %q", refusal)
	}
}
