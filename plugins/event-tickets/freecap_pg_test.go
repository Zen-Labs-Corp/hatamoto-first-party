package main

import "testing"

var freeSlotType = typeSpec{"free", 0, 1, false}

// Real Postgres: free bookings of different times carry no pay code, and the
// unique index on orders.pay_code must not refuse the second one (S-1).
func TestPGSecondFreeBookingIsHeld(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, freeSlotType)
	other := f.newSlot(t, 8, 3)
	for i, slot := range []int64{f.slotID, other, f.slotID} {
		in := f.cart(slot, "free"+string(rune('a'+i)), "none", item{"free", 1})
		in.PayCode = ""
		res, err := holdSlot(in)
		if err != nil || res.OrderID == nil {
			t.Fatalf("free booking %d: %+v %v", i+1, res, err)
		}
	}
	if n := atoi(t, d.sql(t, `SELECT count(*) FROM orders WHERE pay_code IS NULL;`)); n != 3 {
		t.Errorf("orders without a pay code = %d, want 3", n)
	}
	if n := atoi(t, d.sql(t, `SELECT count(*) FROM orders WHERE pay_code = '';`)); n != 0 {
		t.Errorf("orders with an empty pay code = %d, want 0", n)
	}
}

// Real Postgres: migration 010 turns the one old empty pay code into NULL.
func TestPGMigration010FixesEmptyPayCode(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "009")
	d.sql(t, `INSERT INTO events (entity_id, name) VALUES ('e-old', 'Old');
INSERT INTO orders (event_id, name, email, status, currency, lines, subtotal_cents, total_cents, pay_code)
VALUES ('e-old', 'Old', 'old@example.org', 'paid', 'EUR', '[]', 0, 0, '');`)
	d.applyMigrations(t, "")
	if n := atoi(t, d.sql(t, `SELECT count(*) FROM orders WHERE pay_code = '';`)); n != 0 {
		t.Errorf("empty pay codes after 010 = %d", n)
	}
	if n := atoi(t, d.sql(t, `SELECT count(*) FROM orders;`)); n != 1 {
		t.Errorf("orders = %d, the migration must keep the row", n)
	}
}

// Real Postgres: one form token, one connection and one network may each book
// only so often in a window; a refused booking is not counted and a full
// counter refuses the rest.
func TestPGFreeBookingCap(t *testing.T) {
	d := needPG(t)
	slotFixture(t, d, 8, freeSlotType)
	g := guardedPost{Key: []byte("0123456789abcdef0123456789abcdef"), Addr: "a1", Net: "n1"}
	for i := 0; i < freePerToken; i++ {
		ok, err := claimFree(freeLimits(g, "tok"))
		if err != nil || !ok {
			t.Fatalf("booking %d refused: %v %v", i+1, ok, err)
		}
	}
	if ok, err := claimFree(freeLimits(g, "tok")); err != nil || ok {
		t.Fatalf("booking %d with one token: ok=%v err=%v", freePerToken+1, ok, err)
	}
	// a new token of the same connection works until the connection is full
	for i := freePerToken; i < freePerAddr; i++ {
		ok, err := claimFree(freeLimits(g, "tok"+itoa(int64(i))))
		if err != nil || !ok {
			t.Fatalf("booking %d refused: %v %v", i+1, ok, err)
		}
	}
	if ok, _ := claimFree(freeLimits(g, "fresh")); ok {
		t.Error("the connection is over its cap")
	}
	// the refused try left the token counter at zero use: the same token on another connection books
	g2 := guardedPost{Key: g.Key, Addr: "a2", Net: "n1"}
	if ok, err := claimFree(freeLimits(g2, "fresh")); err != nil || !ok {
		t.Errorf("another connection refused: %v %v", ok, err)
	}
	// a giving-back lowers the count by one
	unclaimFree(freeLimits(g2, "fresh"))
	if n := atoi(t, d.sql(t, `SELECT n FROM free_clients WHERE kind = 'token' ORDER BY n DESC LIMIT 1;`)); n != freePerToken {
		t.Errorf("highest token count = %d", n)
	}
	// a window that is over starts again
	d.sql(t, `UPDATE free_clients SET window_start = now() - interval '2 hours';`)
	if ok, err := claimFree(freeLimits(g, "tok")); err != nil || !ok {
		t.Errorf("new window refused: %v %v", ok, err)
	}
	dropOldFree()
	d.sql(t, `UPDATE free_clients SET window_start = now() - interval '2 hours' WHERE kind = 'net';`)
	dropOldFree()
	if n := atoi(t, d.sql(t, `SELECT count(*) FROM free_clients WHERE kind = 'net';`)); n != 0 {
		t.Errorf("old counters left: %d", n)
	}
}

func TestBookableAddress(t *testing.T) {
	good := []string{"a@example.org", "first.last+tag@mail.example.co.uk", "x@sub-domain.example.com"}
	bad := []string{"a@b", "a@localhost", "user@example", "a@[127.0.0.1]", "ユーザー@例え.jp", "a@-x.com", "a@x-.com", "a@x..com", "a@example.c", "a@1.2", "a b@example.org", "", "a@example.org."}
	for _, s := range good {
		if !bookableAddress(s) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range bad {
		if bookableAddress(s) {
			t.Errorf("%q accepted", s)
		}
	}
}
