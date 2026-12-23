package main

import (
	"testing"
	"time"
)

// These tests need a real Postgres (CART_TEST_DATABASE_URL, see pghost_test.go)
// and skip without one.

// giftLine is a gift card line of qty units of 50.00.
func giftLine(product, variant string, qty int) holdLine {
	l := line(product, variant, qty)
	l.Unit, l.Gift, l.GiftTo, l.GiftMsg = 5000, true, "friend@example.org", "Enjoy"
	return l
}

func TestPGHoldWritesInactiveGiftCards(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "pg", "v", 10)
	seedStock(t, e, "pp", "v", 10)
	dated := giftLine("pg", "v", 2)
	dated.GiftSendAt = "2027-01-11T08:00:00Z"
	plain := giftLine("pg", "v", 1)
	plain.GiftTo, plain.GiftMsg = "", ""
	o := orderFor(t, dated, plain, line("pp", "v", 1))
	id, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE order_id = $1`, id); n != 3 {
		t.Fatalf("cards = %d, want 3 (the physical line has none)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE order_id = $1 AND pos = 1 AND initial = 5000 AND balance = 0 AND code_hash IS NULL AND last4 = ''
		AND currency = 'GBP' AND recipient_email = 'friend@example.org' AND message = 'Enjoy' AND send_at = '2027-01-11T08:00:00Z' AND sent_at IS NULL AND expires_at IS NULL`, id); n != 2 {
		t.Errorf("dated cards = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE order_id = $1 AND pos = 2 AND recipient_email = '' AND message = '' AND send_at = $2::timestamptz`, id, now().UTC().Format(time.RFC3339)); n != 1 {
		t.Errorf("undated card = %d, want 1 sent at the hold time", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves`); n != 0 {
		t.Errorf("moves = %d, want 0", n)
	}
}

// A hold that is refused leaves no card behind.
func TestPGShortHoldWritesNoGiftCards(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "pg", "v", 1)
	if _, err := reserveOrder(orderFor(t, giftLine("pg", "v", 2))); err == nil {
		t.Fatal("want errShort")
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards`); n != 0 {
		t.Errorf("cards = %d, want 0", n)
	}
}

// The recipient of a cart line is stored, overwritten on a repeat add and kept
// by a quantity change.
func TestPGCartLineKeepsRecipient(t *testing.T) {
	e := openPG(t)
	id := liveID
	if err := saveLine(id, "pg", "v", 1, 5000, nil, &giftLineInput{To: "a@example.org", Msg: "hi", On: "2027-02-01"}); err != nil {
		t.Fatal(err)
	}
	if err := saveLine(id, "pg", "v", 2, 5000, nil, nil); err != nil {
		t.Fatal(err)
	}
	lines, err := loadLines(id)
	want := cartLine{ProductID: "pg", VariantKey: "v", Qty: 2, PriceSeen: 5000, GiftTo: "a@example.org", GiftMsg: "hi", GiftOn: "2027-02-01"}
	if err != nil || len(lines) != 1 || lines[0] != want {
		t.Fatalf("lines = %+v, %v", lines, err)
	}
	if err := saveLine(id, "pg", "v", 3, 5000, nil, &giftLineInput{To: "b@example.org"}); err != nil {
		t.Fatal(err)
	}
	lines, err = loadLines(id)
	want = cartLine{ProductID: "pg", VariantKey: "v", Qty: 3, PriceSeen: 5000, GiftTo: "b@example.org"}
	if err != nil || len(lines) != 1 || lines[0] != want {
		t.Fatalf("after overwrite = %+v, %v", lines, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cart_lines WHERE gc_send_on IS NULL`); n != 1 {
		t.Errorf("an empty date must store NULL, got %d rows", n)
	}
}
