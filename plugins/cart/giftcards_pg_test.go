package main

import (
	"errors"
	"strconv"
	"strings"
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

// A late payment for an order whose card part cannot be taken again books
// paid_short and leaves the gift cards the order sold inactive and unmailed.
func TestPGPaidShortWithLostCardPartKeepsSoldCardsInactive(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "pg", "v", 5)
	seedStock(t, e, "px", "v", 5)
	seedStaffCard(t, e, "0000000000000001", 5000, "GBP", "")
	card := cardID(t, e, "0000000000000001")
	o := orderFor(t, giftLine("pg", "v", 1), line("px", "v", 1))
	o.GiftcardID, o.GiftcardTotal = &card, 5000
	o.HoldUntil = now().Add(-time.Minute)
	id, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := expireHolds(10); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE gift_cards SET balance = 0 WHERE id = $1`, card)
	if got, err := sellOrder(paidFor(id)); !errors.Is(err, errShort) {
		t.Fatalf("late sell = %q %v, want errShort", got, err)
	}
	if ok, err := markPaidShort(paidFor(id)); err != nil || !ok {
		t.Fatalf("markPaidShort = %v %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE order_id = $1 AND balance = 0`, id); n != 1 {
		t.Errorf("inactive sold cards = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves WHERE reason = 'sale'`); n != 0 {
		t.Errorf("sale moves = %d, want 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind LIKE 'gift_card_%'`, id); n != 0 {
		t.Errorf("gift mails = %d, want 0", n)
	}
}

// seedStaffCard inserts a staff issued card with a minted code; extra sets
// the columns the case changes (a SQL fragment after the code hash).
func seedStaffCard(t *testing.T, e *pgEnvT, code string, balance int64, currency, extra string) {
	t.Helper()
	seed(t, e, `INSERT INTO gift_cards (code_hash, last4, initial, balance, currency, actor, send_at, created_at)
		VALUES ($1, $2, 5000, $3, $4, 'owner', '2027-01-01T00:00:00Z', '2027-01-01T00:00:00Z')`,
		giftHash(code), giftLast4(code), balance, currency)
	if extra != "" {
		seed(t, e, `UPDATE gift_cards SET `+extra+` WHERE code_hash = $1`, giftHash(code))
	}
}

func TestPGFindLiveCard(t *testing.T) {
	e := openPG(t)
	seedStaffCard(t, e, "0000000000000001", 3750, "GBP", "")
	seedStaffCard(t, e, "0000000000000002", 3750, "GBP", "expires_at = '2027-01-01T11:59:59Z'")
	seedStaffCard(t, e, "0000000000000003", 3750, "GBP", "disabled_at = '2027-01-01T00:00:00Z'")
	seedStaffCard(t, e, "0000000000000004", 0, "GBP", "")
	seedStaffCard(t, e, "0000000000000005", 3750, "EUR", "")
	seedStaffCard(t, e, "0000000000000006", 3750, "GBP", "expires_at = '2027-01-01T12:00:01Z'")
	c, err := findLiveCard(giftHash("0000000000000001"), "GBP")
	if err != nil || c == nil || c.Balance != 3750 || c.Last4 != "0001" || c.ExpiresAt != nil {
		t.Fatalf("live card = %+v, %v", c, err)
	}
	if c, err := findLiveCard(giftHash("0000000000000006"), "GBP"); err != nil || c == nil || c.ExpiresAt == nil {
		t.Errorf("a card that expires later is live: %+v, %v", c, err)
	}
	for _, code := range []string{"0000000000000002", "0000000000000003", "0000000000000004", "0000000000000005", "0000000000000099"} {
		if c, err := findLiveCard(giftHash(code), "GBP"); err != nil || c != nil {
			t.Errorf("%s: card = %+v, %v, want none", code, c, err)
		}
	}
}

func TestPGGiftGuardBlocksAfterFiveFailures(t *testing.T) {
	e := openPG(t)
	for i := range maxGiftFailsCart {
		if blocked, err := giftBlocked("cart:" + liveID); err != nil || blocked {
			t.Fatalf("blocked before failure %d: %v, %v", i+1, blocked, err)
		}
		if c, err := checkCard("0000-0000-0000-0099", liveID, "GBP"); c != nil || err != nil {
			t.Fatalf("card = %v, %v", c, err)
		}
	}
	if blocked, err := giftBlocked("cart:" + liveID); err != nil || !blocked {
		t.Fatalf("blocked = %v, %v after 5 failures", blocked, err)
	}
	seedStaffCard(t, e, "0000000000000001", 3750, "GBP", "")
	if c, err := checkCard("0000-0000-0000-0001", liveID, "GBP"); c != nil || err != nil {
		t.Errorf("a blocked cart found a card: %v, %v", c, err)
	}
	if n := count(t, e, `SELECT n FROM gift_card_fails WHERE scope = 'cart:' || $1`, liveID); n != maxGiftFailsCart {
		t.Errorf("cart count = %d, a blocked request must not be counted", n)
	}
	if n := count(t, e, `SELECT n FROM gift_card_fails WHERE scope = 'all'`); n != maxGiftFailsCart {
		t.Errorf("site count = %d", n)
	}
	other := strings.Repeat("a", 32)
	if c, err := checkCard("0000-0000-0000-0001", other, "GBP"); err != nil || c == nil {
		t.Errorf("another cart is not blocked: %v, %v", c, err)
	}
}

// The failure past the site threshold queues one alarm for the hour and does
// not block anybody; the next hour can alarm again.
func TestPGGiftGuardAlarmOncePerHour(t *testing.T) {
	e := openPG(t)
	orig := now
	t.Cleanup(func() { now = orig })
	alarms := func() int64 {
		return count(t, e, `SELECT count(*) FROM mail_queue WHERE kind = 'owner_gift_card_alarm' AND order_id = 0`)
	}
	for i := 1; i <= maxGiftFailsAll+3; i++ {
		if err := giftFail(""); err != nil {
			t.Fatal(err)
		}
		if want := int64(0); i <= maxGiftFailsAll && alarms() != want {
			t.Fatalf("alarm queued at failure %d", i)
		}
		if i == maxGiftFailsAll+1 && alarms() != 1 {
			t.Fatalf("alarms = %d at the 201st failure, want 1", alarms())
		}
	}
	if alarms() != 1 {
		t.Errorf("alarms = %d, want one per hour", alarms())
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE dedupe = 'owner_gift_card_alarm:0:' || $1::text`, strconv.FormatInt(giftHour().Unix(), 10)); n != 1 {
		t.Errorf("dedupe key does not carry the hour")
	}
	now = func() time.Time { return orig().Add(time.Hour) }
	for range maxGiftFailsAll + 1 {
		if err := giftFail(""); err != nil {
			t.Fatal(err)
		}
	}
	if alarms() != 2 {
		t.Errorf("alarms = %d after the next hour, want 2", alarms())
	}
	if c, err := checkCard("0000-0000-0000-0099", strings.Repeat("b", 32), "GBP"); c != nil || err != nil {
		t.Errorf("a site over the threshold still answers: %v, %v", c, err)
	}
}

func TestPGPruneGiftFails(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO gift_card_fails (scope, hour, n) VALUES ('old', '2027-01-01T09:00:00Z', 1), ('new', '2027-01-01T11:00:00Z', 1)`)
	if err := pruneGiftFails(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_fails WHERE scope = 'old'`); n != 0 {
		t.Error("a 3 hour old counter is kept")
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_fails WHERE scope = 'new'`); n != 1 {
		t.Error("a 1 hour old counter is gone")
	}
}

func TestPGApplyAndClearCartCard(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO carts (id, created_at, updated_at) VALUES ($1, $2::timestamptz, $2::timestamptz)`, liveID, stamp(now()))
	seedStaffCard(t, e, "0000000000000001", 3750, "GBP", "")
	c, err := findLiveCard(giftHash("0000000000000001"), "GBP")
	if err != nil || c == nil {
		t.Fatal(c, err)
	}
	if err := dbExec(sqlSetCartCard, liveID, c.ID, stamp(now())); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM carts WHERE id = $1 AND giftcard_id = $2`, liveID, c.ID); n != 1 {
		t.Fatal("the card is not stored on the cart")
	}
	card, applied, err := loadCartCard(liveID, "GBP")
	if err != nil || !applied || card == nil || card.Balance != 3750 {
		t.Fatalf("card = %+v applied = %v err = %v", card, applied, err)
	}
	if _, applied, _ := loadCartCard(liveID, "EUR"); !applied {
		t.Error("a card in another currency still counts as applied")
	}
	if card, _, _ := loadCartCard(liveID, "EUR"); card != nil {
		t.Error("a card in another currency is live")
	}
	seed(t, e, `UPDATE gift_cards SET disabled_at = $1::timestamptz`, stamp(now()))
	if card, applied, err := loadCartCard(liveID, "GBP"); err != nil || !applied || card != nil {
		t.Errorf("a disabled card: %+v %v %v, want applied but not live", card, applied, err)
	}
	if err := clearCartCard(liveID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM carts WHERE id = $1 AND giftcard_id IS NULL`, liveID); n != 1 {
		t.Error("the card is still on the cart")
	}
	if _, applied, err := loadCartCard(strings.Repeat("c", 32), "GBP"); err != nil || applied {
		t.Errorf("no cart: applied = %v, %v", applied, err)
	}
}

// An overdraft aborts the whole statement: no order, no stock, no move.
func TestPGHoldRefusesAnOverdraft(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 5)
	seedStaffCard(t, e, "0000000000000001", 1000, "GBP", "")
	id := cardID(t, e, "0000000000000001")
	if _, err := reserveOrder(cardOrder(t, "p1", id, 1001)); !errors.Is(err, errGiftUsed) {
		t.Fatalf("err = %v, want errGiftUsed", err)
	}
	if n := count(t, e, `SELECT count(*) FROM orders`); n != 0 {
		t.Errorf("orders = %d", n)
	}
	if r := reservedOf(t, e, "p1", ""); r != 0 {
		t.Errorf("reserved = %d", r)
	}
	if n := count(t, e, `SELECT balance FROM gift_cards WHERE id = $1`, id); n != 1000 {
		t.Errorf("balance = %d, want 1000", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves`); n != 0 {
		t.Errorf("moves = %d", n)
	}
	// A part of the whole balance is fine, and a hold without a card is unchanged.
	if _, err := reserveOrder(cardOrder(t, "p1", id, 1000)); err != nil {
		t.Fatal(err)
	}
	if _, err := reserveOrder(orderFor(t, line("p1", "", 1))); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE giftcard_id IS NULL AND giftcard_total = 0`); n != 1 {
		t.Errorf("orders without a card = %d, want 1", n)
	}
}

// A refused discount never touches the card, and a refused card never uses the
// discount.
func TestPGHoldCardAndDiscountRefuseTogether(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 5)
	seedStaffCard(t, e, "0000000000000001", 5000, "GBP", "")
	id := cardID(t, e, "0000000000000001")
	seed(t, e, `INSERT INTO discounts (code, type, value, max_uses, uses, created_at, updated_at) VALUES ('USED', 'percent', 1000, 1, 1, now(), now())`)
	seed(t, e, `INSERT INTO discounts (code, type, value, max_uses, created_at, updated_at) VALUES ('FRESH', 'percent', 1000, 5, now(), now())`)
	used, fresh := count(t, e, `SELECT id FROM discounts WHERE code = 'USED'`), count(t, e, `SELECT id FROM discounts WHERE code = 'FRESH'`)

	o := cardOrder(t, "p1", id, 2000)
	o.DiscountID, o.DiscountCode, o.DiscountTotal = &used, "USED", 100
	if _, err := reserveOrder(o); !errors.Is(err, errDiscountUsed) {
		t.Fatalf("err = %v, want errDiscountUsed", err)
	}
	if n := count(t, e, `SELECT balance FROM gift_cards WHERE id = $1`, id); n != 5000 {
		t.Errorf("a refused discount took %d from the card", 5000-n)
	}

	o = cardOrder(t, "p1", id, 6000)
	o.DiscountID, o.DiscountCode, o.DiscountTotal = &fresh, "FRESH", 100
	if _, err := reserveOrder(o); !errors.Is(err, errGiftUsed) {
		t.Fatalf("err = %v, want errGiftUsed", err)
	}
	if n := count(t, e, `SELECT uses FROM discounts WHERE id = $1`, fresh); n != 0 {
		t.Errorf("a refused card used the discount %d times", n)
	}

	o = cardOrder(t, "p1", id, 2000)
	o.DiscountID, o.DiscountCode, o.DiscountTotal = &fresh, "FRESH", 100
	if _, err := reserveOrder(o); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT balance FROM gift_cards WHERE id = $1`, id); n != 3000 {
		t.Errorf("balance = %d, want 3000", n)
	}
	if n := count(t, e, `SELECT uses FROM discounts WHERE id = $1`, fresh); n != 1 {
		t.Errorf("uses = %d, want 1", n)
	}
}

// Every release path gives the card part back once.
func TestPGEveryReleaseGivesTheCardPartBackOnce(t *testing.T) {
	releases := map[string]func(orderID int64, cart string) error{
		"releaseHold": func(id int64, _ string) error { _, err := releaseHold(id, ""); return err },
		"cancelHeld":  func(id int64, _ string) error { _, err := cancelHeld(id, ""); return err },
		"releaseCart": func(_ int64, cart string) error { _, err := releaseCartPending(cart); return err },
		"expireHolds": func(int64, string) error { _, err := expireHolds(10); return err },
	}
	for name, release := range releases {
		t.Run(name, func(t *testing.T) {
			e := openPG(t)
			seedStock(t, e, "p1", "", 5)
			seedStaffCard(t, e, "0000000000000001", 5000, "GBP", "")
			id := cardID(t, e, "0000000000000001")
			o := cardOrder(t, "p1", id, 2000)
			o.HoldUntil = now().Add(-time.Minute) // due for expireHolds, harmless for the others
			orderID, err := reserveOrder(o)
			if err != nil {
				t.Fatal(err)
			}
			if n := count(t, e, `SELECT balance FROM gift_cards WHERE id = $1`, id); n != 3000 {
				t.Fatalf("balance after the hold = %d, want 3000", n)
			}
			for i := range 2 {
				if err := release(orderID, o.CartID); err != nil {
					t.Fatal(err)
				}
				if n := count(t, e, `SELECT balance FROM gift_cards WHERE id = $1`, id); n != 5000 {
					t.Errorf("run %d: balance = %d, want 5000", i+1, n)
				}
			}
			if n := count(t, e, `SELECT count(*) FROM gift_card_moves WHERE card_id = $1 AND order_id = $2 AND reason = 'release' AND delta = 2000`, id, orderID); n != 1 {
				t.Errorf("release moves = %d, want 1", n)
			}
			if n := count(t, e, `SELECT count(*) FROM gift_card_moves WHERE card_id = $1 AND reason = 'spend'`, id); n != 1 {
				t.Errorf("spend moves = %d, want 1", n)
			}
		})
	}
}

// Two lapsed orders on one card in one expire batch give back both parts.
func TestPGExpireBatchWithTwoOrdersOnOneCard(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 5)
	seedStaffCard(t, e, "0000000000000001", 5000, "GBP", "")
	id := cardID(t, e, "0000000000000001")
	for _, part := range []int64{2000, 1500} {
		o := cardOrder(t, "p1", id, part)
		o.HoldUntil = now().Add(-time.Minute)
		if _, err := reserveOrder(o); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, `SELECT balance FROM gift_cards WHERE id = $1`, id); n != 1500 {
		t.Fatalf("balance = %d, want 1500", n)
	}
	if res, err := expireHolds(10); err != nil || res.Count != 2 {
		t.Fatalf("expire = %+v %v", res, err)
	}
	if n := count(t, e, `SELECT balance FROM gift_cards WHERE id = $1`, id); n != 5000 {
		t.Errorf("balance = %d, want 5000", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves WHERE reason = 'release'`); n != 2 {
		t.Errorf("release moves = %d, want one per order", n)
	}
}

// lapsedCardOrder reserves a lapsed order of one unit of p1 with a card part
// of 2000 on a card of 5000, expires it (the part goes back) and returns the
// order and card ids.
func lapsedCardOrder(t *testing.T, e *pgEnvT) (orderID, card int64) {
	t.Helper()
	seedStock(t, e, "p1", "", 5)
	seedStaffCard(t, e, "0000000000000001", 5000, "GBP", "")
	card = cardID(t, e, "0000000000000001")
	o := cardOrder(t, "p1", card, 2000)
	o.HoldUntil = now().Add(-time.Minute)
	orderID, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := expireHolds(10); err != nil || res.Count != 1 {
		t.Fatalf("expire = %+v %v", res, err)
	}
	return orderID, card
}

func balanceOf(t *testing.T, e *pgEnvT, card int64) int64 {
	t.Helper()
	return count(t, e, `SELECT balance FROM gift_cards WHERE id = $1`, card)
}

func TestPGRestartTakesTheCardAgain(t *testing.T) {
	e := openPG(t)
	id, card := lapsedCardOrder(t, e)
	if n := balanceOf(t, e, card); n != 5000 {
		t.Fatalf("balance after the lapse = %d, want 5000", n)
	}
	if err := reHold(id, now().Add(time.Hour), ""); err != nil {
		t.Fatal(err)
	}
	if n := balanceOf(t, e, card); n != 3000 {
		t.Errorf("balance after the restart = %d, want 3000", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves WHERE order_id = $1 AND reason = 'spend' AND delta = -2000`, id); n != 2 {
		t.Errorf("spend moves = %d, want the hold and the restart", n)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND hold_state = 'held'`, id); n != 1 {
		t.Error("the order is not held again")
	}
	// A release gives the second part back too.
	if _, err := releaseHold(id, ""); err != nil {
		t.Fatal(err)
	}
	if n := balanceOf(t, e, card); n != 5000 {
		t.Errorf("balance after the second release = %d, want 5000", n)
	}
}

func TestPGRestartRefusedWhenTheCardIsSpent(t *testing.T) {
	e := openPG(t)
	id, card := lapsedCardOrder(t, e)
	seed(t, e, `UPDATE gift_cards SET balance = 1000 WHERE id = $1`, card)
	moves := count(t, e, `SELECT count(*) FROM gift_card_moves`)
	if err := reHold(id, now().Add(time.Hour), ""); !errors.Is(err, errGiftUsed) {
		t.Fatalf("err = %v, want errGiftUsed", err)
	}
	if n := balanceOf(t, e, card); n != 1000 {
		t.Errorf("balance = %d, want 1000", n)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND hold_state = 'released' AND status = 'expired'`, id); n != 1 {
		t.Error("the order changed")
	}
	if r := reservedOf(t, e, "p1", ""); r != 0 {
		t.Errorf("reserved = %d, want nothing held", r)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves`); n != moves {
		t.Errorf("moves = %d, want %d", n, moves)
	}
}

func TestPGFindCardByID(t *testing.T) {
	e := openPG(t)
	seedStaffCard(t, e, "0000000000000001", 5000, "GBP", "")
	seedStaffCard(t, e, "0000000000000002", 0, "GBP", "")
	seedStaffCard(t, e, "0000000000000003", 5000, "GBP", "disabled_at = '2027-01-01T00:00:00Z'")
	seedStaffCard(t, e, "0000000000000004", 5000, "GBP", "expires_at = '2027-01-01T11:00:00Z'")
	seedStaffCard(t, e, "0000000000000005", 5000, "EUR", "")
	for code, want := range map[string]bool{"0000000000000001": true, "0000000000000002": true, "0000000000000003": false, "0000000000000004": false, "0000000000000005": false} {
		c, err := findCardByID(cardID(t, e, code), "GBP")
		if err != nil || (c != nil) != want {
			t.Errorf("%s: card = %+v, %v, want spendable %v", code, c, err, want)
		}
	}
}

// A late payment takes the card part again; with the balance gone the order
// becomes paid_short and the card is untouched.
func TestPGLatePaymentTakesTheCardOrGoesShort(t *testing.T) {
	e := openPG(t)
	id, card := lapsedCardOrder(t, e)
	if got, err := sellOrder(paidFor(id)); err != nil || got != outcomeLateSold {
		t.Fatalf("late sale = %q %v", got, err)
	}
	if n := balanceOf(t, e, card); n != 3000 {
		t.Errorf("balance = %d, want 3000", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves WHERE order_id = $1 AND reason = 'spend'`, id); n != 2 {
		t.Errorf("spend moves = %d, want 2", n)
	}
	if got, err := sellOrder(paidFor(id)); err != nil || got != outcomeNoop {
		t.Errorf("replay = %q %v", got, err)
	}
	if n := balanceOf(t, e, card); n != 3000 {
		t.Errorf("balance after the replay = %d, want 3000", n)
	}

	// A second order whose card is spent elsewhere before the payment arrives.
	o := cardOrder(t, "p1", card, 2500)
	o.HoldUntil = now().Add(-time.Minute)
	short, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := expireHolds(10); err != nil || res.Count != 1 {
		t.Fatalf("expire = %+v %v", res, err)
	}
	seed(t, e, `UPDATE gift_cards SET balance = 100 WHERE id = $1`, card)
	moves := count(t, e, `SELECT count(*) FROM gift_card_moves`)
	if _, err := sellOrder(paidFor(short)); !errors.Is(err, errShort) {
		t.Fatalf("late sale with the card gone = %v, want errShort", err)
	}
	if ok, err := markPaidShort(paidFor(short)); err != nil || !ok {
		t.Fatalf("markPaidShort = %v %v", ok, err)
	}
	if n := balanceOf(t, e, card); n != 100 {
		t.Errorf("balance = %d, want 100: paid_short takes nothing from the card", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves`); n != moves {
		t.Errorf("moves = %d, want %d", n, moves)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'paid_short'`, short); n != 1 {
		t.Error("the order is not paid_short")
	}
}

// A payment inside the hold takes nothing more from the card.
func TestPGPaymentInsideTheHoldLeavesTheCard(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 5)
	seedStaffCard(t, e, "0000000000000001", 5000, "GBP", "")
	card := cardID(t, e, "0000000000000001")
	id, err := reserveOrder(cardOrder(t, "p1", card, 2000))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := sellOrder(paidFor(id)); err != nil || got != outcomeSold {
		t.Fatalf("sale = %q %v", got, err)
	}
	if n := balanceOf(t, e, card); n != 3000 {
		t.Errorf("balance = %d, want 3000", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves WHERE reason = 'spend'`); n != 1 {
		t.Errorf("spend moves = %d, want 1", n)
	}
}

// A sold card is sent with a fresh code, once, and the code is in no table.
func TestPGGiftCardSentOnceAndNeverStored(t *testing.T) {
	e := openPG(t)
	id := giftPaid(t, e, "pg")
	if got, err := sellOrder(paidFor(id)); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	seed(t, e, `UPDATE mail_queue SET next_at = '2000-01-01T00:00:00Z'`)
	var sent []outMail
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == "mail.send" {
			m := args.(map[string]any)
			sent = append(sent, outMail{To: m["to"].([]string)[0], Text: m["text"].(string)})
			return nil
		}
		return orig(fn, args, out)
	}
	defer func() { callHost = orig }()
	for range 3 {
		if err := drainMail(func() bool { return false }, 10); err != nil {
			t.Fatal(err)
		}
	}
	var codes []string
	for _, m := range sent {
		if c := groupedCode.FindString(m.Text); c != "" {
			if m.To != "friend@example.org" {
				t.Errorf("gift mail to %q", m.To)
			}
			codes = append(codes, c)
		}
	}
	if len(codes) != 2 || codes[0] == codes[1] {
		t.Fatalf("codes sent = %v, want two different ones", codes)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE order_id = $1 AND sent_at IS NOT NULL AND last4 <> ''`, id); n != 2 {
		t.Errorf("sent cards = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE kind = 'gift_card_sent'`); n != 0 {
		t.Errorf("gift_card_sent rows left = %d", n)
	}
	for _, c := range codes {
		norm, _ := normaliseGiftCode(c)
		if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE code_hash = $1`, giftHash(norm)); n != 1 {
			t.Errorf("hash of a sent code matches %d cards", n)
		}
		for _, table := range []string{"mail_queue", "order_events", "gift_cards", "gift_card_moves", "orders", "order_lines"} {
			if n := count(t, e, `SELECT count(*) FROM `+table+` t WHERE t::text LIKE '%' || $1 || '%' OR t::text LIKE '%' || $2 || '%'`, c, norm); n != 0 {
				t.Errorf("the code of a sent card is in %s", table)
			}
		}
	}
}

// cardPaid holds and pays an order whose card part is part of a card holding
// 5000, with the given Stripe amount, and returns the order and the card.
func cardPaid(t *testing.T, e *pgEnvT, code string, part, stripe int64) (orderID, card int64) {
	t.Helper()
	seedStock(t, e, "p1", "", 20)
	seedStaffCard(t, e, code, 5000, "GBP", "")
	card = cardID(t, e, code)
	orderID, err := reserveOrder(cardOrder(t, "p1", card, part))
	if err != nil {
		t.Fatal(err)
	}
	p := paidFor(orderID)
	p.Amount = stripe
	if got, err := sellOrder(p); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	return orderID, card
}

func hasStatus(t *testing.T, e *pgEnvT, id int64, status string) bool {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = $2`, id, status) == 1
}

// A refund of an order paid partly by card goes to Stripe first and the rest
// back to the gift card; the order is refunded only when both are back.
func TestPGRefundSplitsBetweenStripeAndCard(t *testing.T) {
	e := openPG(t)
	id, card := cardPaid(t, e, "0000000000000001", 5000, 1250)
	if n := balanceOf(t, e, card); n != 0 {
		t.Fatalf("balance after the hold = %d, want 0", n)
	}
	res, err := settle(id, 0, 1250, nil, false, mailOrderRefunded, "re_1", "u1", 1750, 0, nil, false)
	if err != nil || !res.Done || res.CardRefunded != 1750 {
		t.Fatalf("first refund = %+v %v", res, err)
	}
	if !hasStatus(t, e, id, "paid") {
		t.Errorf("status is not paid")
	}
	if n := balanceOf(t, e, card); n != 1750 {
		t.Errorf("balance = %d, want 1750", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves WHERE card_id = $1 AND order_id = $2 AND reason = 'refund' AND delta = 1750`, card, id); n != 1 {
		t.Errorf("refund moves = %d, want 1", n)
	}
	// A stale card figure and an amount above what the card holds are refused.
	if res, _ := settle(id, 1250, 0, nil, false, mailOrderRefunded, "", "u1", 100, 0, nil, false); res.Done {
		t.Error("a stale returned-before figure was accepted")
	}
	if res, _ := settle(id, 1250, 0, nil, false, mailOrderRefunded, "", "u1", 3251, 1750, nil, false); res.Done {
		t.Error("a refund above what the card holds was accepted")
	}
	if n := balanceOf(t, e, card); n != 1750 {
		t.Errorf("balance after the refusals = %d, want 1750", n)
	}
	res, err = settle(id, 1250, 0, nil, false, mailOrderRefunded, "", "u1", 3250, 1750, nil, false)
	if err != nil || !res.Done || res.CardRefunded != 3250 {
		t.Fatalf("second refund = %+v %v", res, err)
	}
	if !hasStatus(t, e, id, "refunded") {
		t.Errorf("status is not refunded")
	}
	if n := balanceOf(t, e, card); n != 5000 {
		t.Errorf("balance = %d, want 5000", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = 'order_refunded'`, id); n != 2 {
		t.Errorf("refund mails = %d, want 2", n)
	}
}

// An order paid in full by card is refunded to the card alone.
func TestPGRefundOfAFullCoverGoesToTheCard(t *testing.T) {
	e := openPG(t)
	id, card := cardPaid(t, e, "0000000000000001", 5000, 0)
	res, err := settle(id, 0, 0, nil, false, mailOrderRefunded, "", "u1", 5000, 0, nil, false)
	if err != nil || !res.Done || res.CardRefunded != 5000 {
		t.Fatalf("refund = %+v %v", res, err)
	}
	if !hasStatus(t, e, id, "refunded") {
		t.Errorf("status is not refunded")
	}
	if n := balanceOf(t, e, card); n != 5000 {
		t.Errorf("balance = %d, want 5000", n)
	}
}

// A cancel gives the card part back with the Stripe part.
func TestPGCancelGivesTheCardPartBack(t *testing.T) {
	e := openPG(t)
	id, card := cardPaid(t, e, "0000000000000001", 2000, 1000)
	if res, _ := settle(id, 0, 1000, nil, true, mailOrderCancelled, "re_1", "u1", 0, 0, nil, true); res.Done {
		t.Fatal("a cancel that leaves the card part was accepted")
	}
	res, err := settle(id, 0, 1000, nil, true, mailOrderCancelled, "re_1", "u1", 2000, 0, nil, true)
	if err != nil || !res.Done {
		t.Fatalf("cancel = %+v %v", res, err)
	}
	if !hasStatus(t, e, id, "cancelled") {
		t.Errorf("status is not cancelled")
	}
	if n := balanceOf(t, e, card); n != 5000 {
		t.Errorf("balance = %d, want 5000", n)
	}
}

// A sold card is taken back while untouched; a used one refuses the whole
// statement and nothing changes.
func TestPGRefundTakesSoldCardsBack(t *testing.T) {
	e := openPG(t)
	id := giftPaid(t, e, "pg")
	if got, err := sellOrder(paidFor(id)); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	first := count(t, e, `SELECT min(id) FROM gift_cards WHERE order_id = $1`, id)
	second := count(t, e, `SELECT max(id) FROM gift_cards WHERE order_id = $1`, id)
	seed(t, e, `UPDATE gift_cards SET balance = 4000 WHERE id = $1`, second)
	seed(t, e, `INSERT INTO gift_card_moves (card_id, order_id, delta, reason, at) VALUES ($1, 99, -1000, 'spend', now())`, second)
	if res, _ := settle(id, 0, 100, nil, false, mailOrderRefunded, "re_1", "u1", 0, 0, []int64{first, second}, false); res.Done {
		t.Fatal("a refund that takes back a used card was accepted")
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND refunded_amount = 0`, id); n != 1 {
		t.Error("the refused statement changed the order")
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE order_id = $1 AND disabled_at IS NOT NULL`, id); n != 0 {
		t.Errorf("disabled cards = %d, want 0", n)
	}
	res, err := settle(id, 0, 100, nil, false, mailOrderRefunded, "re_1", "u1", 0, 0, []int64{first}, false)
	if err != nil || !res.Done || res.CardsDisabled != 1 {
		t.Fatalf("take back = %+v %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE id = $1 AND disabled_at IS NOT NULL`, first); n != 1 {
		t.Error("the untouched card was not disabled")
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE id = $1 AND disabled_at IS NOT NULL`, second); n != 0 {
		t.Error("the used card was disabled")
	}
}
