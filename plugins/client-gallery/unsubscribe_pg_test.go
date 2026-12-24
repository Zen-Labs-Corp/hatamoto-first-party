package main

import (
	"testing"
	"time"
)

// TestPGUnsubscribe checks (A5) a post with one token stops only that visitor, a repeat keeps the first time,
// a GET changes nothing, and the reminder recipients then leave out only that visitor.
func TestPGUnsubscribe(t *testing.T) {
	e := openPG(t)
	remindClock(t)(time.May, 2)
	gid := seedRemindGallery(t, e, "unsub00001", "2026-05-09", "client@example.com")
	t1, t2 := unsubToken, "cd"+unsubToken[2:]
	seed(t, e, `INSERT INTO cg_visitors (gallery_id, email, unsub_token_hash) VALUES ($1, 'a@example.com', $2), ($1, 'b@example.com', $3)`,
		gid, tokenHash(t1), tokenHash(t2))
	recipients := func() int {
		var to []reminderRecipient
		if err := dbJSON(sqlReminderRecipients, &to, gid, 7, "2026-05-09"); err != nil {
			t.Fatal(err)
		}
		return len(to)
	}
	if n := recipients(); n != 3 {
		t.Fatalf("%d recipients before, want 3", n)
	}
	if res := unsubGet(t, t1); res.Status != 303 {
		t.Fatalf("GET = %d", res.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_visitors WHERE unsubscribed_at IS NOT NULL`); n != 0 {
		t.Fatal("GET unsubscribed someone")
	}
	if res := unsubPost(t, t1, "List-Unsubscribe=One-Click"); res.Status != 200 {
		t.Fatalf("POST = %d", res.Status)
	}
	first := count(t, e, `SELECT extract(epoch FROM unsubscribed_at)::bigint FROM cg_visitors WHERE email = 'a@example.com'`)
	if n := count(t, e, `SELECT count(*) FROM cg_visitors WHERE unsubscribed_at IS NOT NULL AND email <> 'a@example.com'`); n != 0 {
		t.Error("another visitor was unsubscribed")
	}
	seed(t, e, `UPDATE cg_visitors SET unsubscribed_at = unsubscribed_at - interval '1 hour' WHERE email = 'a@example.com'`)
	if res := unsubPost(t, t1, "confirm=1"); res.Status != 303 {
		t.Fatalf("second POST = %d", res.Status)
	}
	if n := count(t, e, `SELECT extract(epoch FROM unsubscribed_at)::bigint FROM cg_visitors WHERE email = 'a@example.com'`); n != first-3600 {
		t.Error("a second post moved the unsubscribe time")
	}
	if n := recipients(); n != 2 {
		t.Errorf("%d recipients after, want 2 (client and the other visitor)", n)
	}
	if res := unsubPost(t, "ef"+unsubToken[2:], "x=1"); res.Status != 404 {
		t.Errorf("unknown token = %d", res.Status)
	}
}
