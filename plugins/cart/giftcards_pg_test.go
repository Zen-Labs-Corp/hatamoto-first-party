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

// giftPaid reserves an order of two 50.00 gift cards (dated 2027-01-11 08:00
// UTC) and a physical unit, and returns its id.
func giftPaid(t *testing.T, e *pgEnvT, product string) int64 {
	t.Helper()
	seedStock(t, e, product, "v", 10)
	seedStock(t, e, product+"x", "v", 10)
	g := giftLine(product, "v", 2)
	g.GiftSendAt = "2027-01-11T08:00:00Z"
	id, err := reserveOrder(orderFor(t, g, line(product+"x", "v", 1)))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPGPaymentActivatesGiftCards(t *testing.T) {
	e := openPG(t)
	id := giftPaid(t, e, "pg")
	other := giftPaid(t, e, "po")
	p := paidFor(id)
	p.ExpiryMonths = 12
	if got, err := sellOrder(p); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE order_id = $1 AND balance = initial AND expires_at = '2028-01-01T12:00:00Z'`, id); n != 2 {
		t.Errorf("active cards = %d, want 2 expiring at paid + 12 months", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves m JOIN gift_cards g ON g.id = m.card_id WHERE g.order_id = $1 AND m.reason = 'sale' AND m.delta = 5000 AND m.order_id = $1`, id); n != 2 {
		t.Errorf("sale moves = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = 'gift_card_sent' AND next_at = '2027-01-11T08:00:00Z'`, id); n != 2 {
		t.Errorf("gift_card_sent rows at the send time = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = 'gift_card_receipt'`, id); n != 1 {
		t.Errorf("gift_card_receipt rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE order_id = $1 AND balance = 0`, other); n != 2 {
		t.Errorf("another order's cards changed: %d inactive, want 2", n)
	}

	// A replay changes nothing.
	if got, err := sellOrder(p); err != nil || got != outcomeNoop {
		t.Fatalf("replay = %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves`); n != 2 {
		t.Errorf("moves after a replay = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE kind LIKE 'gift_card_%'`); n != 3 {
		t.Errorf("gift mails after a replay = %d, want 3", n)
	}
}

// A card with no wait is sent now, and a validity of 0 never expires.
func TestPGPaymentGiftCardSendNowNeverExpires(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "pg", "v", 10)
	g := giftLine("pg", "v", 1)
	id, err := reserveOrder(orderFor(t, g))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sellOrder(paidFor(id)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE order_id = $1 AND balance = 5000 AND expires_at IS NULL`, id); n != 1 {
		t.Errorf("card without expiry = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = 'gift_card_sent' AND next_at = $2::timestamptz`, id, now().UTC().Format(time.RFC3339)); n != 1 {
		t.Errorf("gift_card_sent due now = %d, want 1", n)
	}
}

// A payment for units that are gone activates the cards too.
// The validity is added in the session time zone, so a summer expiry may sit
// an hour away from the same clock time in UTC.
func TestPGPaidShortActivatesGiftCards(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "pg", "v", 2)
	o := orderFor(t, giftLine("pg", "v", 2))
	o.HoldUntil = now().Add(-time.Minute)
	id, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := expireHolds(10); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE stock SET on_hand = 0`)
	p := paidFor(id)
	p.ExpiryMonths = 6
	if ok, err := markPaidShort(p); err != nil || !ok {
		t.Fatalf("markPaidShort = %v %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE order_id = $1 AND balance = initial AND expires_at BETWEEN '2027-07-01T10:00:00Z' AND '2027-07-01T14:00:00Z'`, id); n != 2 {
		t.Errorf("active cards = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind IN ('gift_card_sent', 'gift_card_receipt')`, id); n != 3 {
		t.Errorf("gift mails = %d, want 3", n)
	}
	if ok, err := markPaidShort(p); err != nil || ok {
		t.Fatalf("replay = %v %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves`); n != 2 {
		t.Errorf("moves after a replay = %d, want 2", n)
	}
}
