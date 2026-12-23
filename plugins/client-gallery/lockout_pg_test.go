package main

import (
	"regexp"
	"sync"
	"sync/atomic"
	"testing"

	"hatamoto.dev/sdk"
)

// seedLockGallery inserts a bare gallery row and returns its id.
func seedLockGallery(t *testing.T, e *pgEnvT, code string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO cg_galleries (code, title, access) VALUES ($1, 'Test', 'password')`, code)
	return count(t, e, `SELECT id FROM cg_galleries WHERE code = $1`, code)
}

// TestPGReserveParallel checks 50 parallel attempts let exactly 10 through, and the stored scope has the fixed shape.
func TestPGReserveParallel(t *testing.T) {
	e := openPG(t)
	id := seedLockGallery(t, e, "lockpar001")
	var ok atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			good, err := reserveAttempt(id, "password", "")
			if err != nil {
				t.Error(err)
			}
			if good {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 10 {
		t.Fatalf("%d attempts let through, want 10", ok.Load())
	}
	if n := count(t, e, `SELECT fails FROM cg_door_fails WHERE gallery_id = $1 AND scope = 'gallery' AND kind = 'password'`, id); n != 50 {
		t.Errorf("fails = %d, want 50", n)
	}
}

// TestPGReserveVisitorWindow checks a visitor gets 5 attempts, is then refused without using up the gallery's slots, and the scope holds no raw key.
func TestPGReserveVisitorWindow(t *testing.T) {
	e := openPG(t)
	id := seedLockGallery(t, e, "lockvis001")
	scope := visitorScope("raw-addr-key")
	if scope == "raw-addr-key" || !regexp.MustCompile(`^k:[0-9a-f]{32}$`).MatchString(scope) {
		t.Fatalf("scope = %q", scope)
	}
	for i := 1; i <= 8; i++ {
		good, err := reserveAttempt(id, "password", scope)
		if err != nil {
			t.Fatal(err)
		}
		if good != (i <= 5) {
			t.Errorf("attempt %d: ok = %v", i, good)
		}
	}
	// Refused attempts did not count against the gallery: other clients still have 5 of 10.
	if n := count(t, e, `SELECT fails FROM cg_door_fails WHERE gallery_id = $1 AND scope = 'gallery'`, id); n != 5 {
		t.Errorf("gallery fails = %d, want 5", n)
	}
	for i := 1; i <= 5; i++ {
		if good, err := reserveAttempt(id, "password", visitorScope("other-key")); err != nil || !good {
			t.Fatalf("other visitor attempt %d: ok=%v err=%v", i, good, err)
		}
	}
	if good, _ := reserveAttempt(id, "password", ""); good {
		t.Error("11th gallery attempt let through")
	}
	if n := count(t, e, `SELECT count(*) FROM cg_door_fails WHERE gallery_id = $1 AND scope <> 'gallery' AND scope !~ '^k:[0-9a-f]{32}$'`, id); n != 0 {
		t.Errorf("%d rows with a scope of the wrong shape", n)
	}
}

// TestPGReserveSumsKinds checks pin and password attempts share one gallery count.
func TestPGReserveSumsKinds(t *testing.T) {
	e := openPG(t)
	id := seedLockGallery(t, e, "locksum001")
	for i := 0; i < 6; i++ {
		if good, err := reserveAttempt(id, "pin", ""); err != nil || !good {
			t.Fatalf("pin %d: ok=%v err=%v", i, good, err)
		}
	}
	var oks int
	for i := 0; i < 6; i++ {
		if good, _ := reserveAttempt(id, "password", ""); good {
			oks++
		}
	}
	if oks != 4 {
		t.Errorf("%d password attempts after 6 pin attempts, want 4", oks)
	}
}

// TestPGReserveWindowAndRefund checks an old window restarts and a refund gives one slot back.
func TestPGReserveWindowAndRefund(t *testing.T) {
	e := openPG(t)
	id := seedLockGallery(t, e, "lockwin001")
	scope := visitorScope("k")
	seed(t, e, `INSERT INTO cg_door_fails (gallery_id, scope, kind, fails, window_start) VALUES ($1, 'gallery', 'password', 10, now() - interval '16 minutes'), ($1, $2, 'password', 5, now() - interval '16 minutes')`, id, scope)
	if good, err := reserveAttempt(id, "password", scope); err != nil || !good {
		t.Fatalf("after the window: ok=%v err=%v", good, err)
	}
	if n := count(t, e, `SELECT fails FROM cg_door_fails WHERE gallery_id = $1 AND scope = 'gallery'`, id); n != 1 {
		t.Errorf("fails = %d, want 1", n)
	}
	if err := refundAttempt(id, "password", scope); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT sum(fails) FROM cg_door_fails WHERE gallery_id = $1`, id); n != 0 {
		t.Errorf("fails after refund = %d, want 0", n)
	}
	if err := refundAttempt(id, "password", scope); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT min(fails) FROM cg_door_fails WHERE gallery_id = $1`, id); n != 0 {
		t.Errorf("refund went below 0: %d", n)
	}
}

// TestPGDoorRouteRace checks 50 parallel wrong posts to the door route run argon2 at most 10 times, and a right password inside the window answers view=wait.
func TestPGDoorRouteRace(t *testing.T) {
	e := openPG(t)
	id := seedLockGallery(t, e, "lockrte001")
	hash, err := hashSecret("right horse")
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE cg_galleries SET password_hash = $2 WHERE id = $1`, id, hash)
	var runs atomic.Int64
	orig := checkSecret
	t.Cleanup(func() { checkSecret = orig })
	checkSecret = func(stored, secret string) bool { runs.Add(1); return verifySecret(stored, secret) }
	post := func(body string) string {
		res, err := serve(sdk.HTTPRequest{Method: "POST", Pattern: "/door/{code}", PathValues: map[string]string{"code": "lockrte001"},
			Body: body, Headers: map[string]string{"content-type": "application/x-www-form-urlencoded"}})
		if err != nil {
			t.Error(err)
		}
		return res.Headers["Location"]
	}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); post("password=wrong") }()
	}
	wg.Wait()
	if runs.Load() > 10 {
		t.Errorf("argon2 ran %d times, want at most 10", runs.Load())
	}
	if loc := post("password=right+horse"); loc != "/g/lockrte001?view=wait" {
		t.Errorf("right password inside the window: %q", loc)
	}
}
