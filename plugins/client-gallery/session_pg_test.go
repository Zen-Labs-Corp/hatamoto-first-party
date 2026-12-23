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
