package main

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// seedOldOrder inserts a paid order created at the given interval ago, with
// every personal column filled, one line and one withdrawal with a reason.
func seedOldOrder(t *testing.T, e *pgEnvT, token, age string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO orders (token, cart_id, status, hold_state, method, country, region, currency, items_total, shipping_total, total,
    hold_until, payment_intent, email, name, phone, ship_name, ship_line1, ship_line2, ship_city, ship_state, ship_postal_code, ship_country,
    note, tracking_url, stripe_session_url, created_at, updated_at, paid_at)
  VALUES ($1, $1, 'collected', 'sold', 'delivery', 'DE', 'BY', 'EUR', 2000, 500, 2500, now(),
    'pi_keep', 'sam@example.org', 'Sam Hill', '+49 1', 'Sam Hill', '1 Elm Road', 'Flat 2', 'Munich', 'BY', '80331', 'DE',
    'leave at the door', 'https://track.example/1', 'https://pay.example/s/1', now() - $2::interval, now() - $2::interval, now() - $2::interval)`, token, age)
	id := count(t, e, `SELECT id FROM orders WHERE token = $1`, token)
	seed(t, e, `INSERT INTO order_lines (order_id, pos, product_id, name, unit_amount, qty, tracked) VALUES ($1, 1, 'p1', 'Tea towel', 1000, 2, true)`, id)
	seed(t, e, `INSERT INTO withdrawals (order_id, requested_at, lines, reason) VALUES ($1, now(), '[{"pos":1,"qty":2}]', 'too small')`, id)
	seed(t, e, `INSERT INTO fulfilments (order_id, lines, tracking_url, shipped_at, actor) VALUES ($1, '[{"pos":1,"qty":2}]', 'https://track.example/p1', now(), 'u1')`, id)
	seed(t, e, `UPDATE orders SET tags = '["Sam Hill","vip"]'::jsonb WHERE id = $1`, id)
	seed(t, e, `INSERT INTO order_events (order_id, at, actor, kind, text) VALUES ($1, now(), 'u1', 'note', 'Sam asked for a call'), ($1, now(), 'u1', 'status', 'shipped')`, id)
	return id
}

// assertAnonymised checks an order the retention run or an erase has handled:
// the personal columns, the withdrawal reason, the parcel link and the note
// text are cleared, and what the books need stays.
func assertAnonymised(t *testing.T, e *pgEnvT, id int64) {
	t.Helper()
	cleared := `SELECT count(*) FROM orders WHERE id = $1 AND anonymised_at IS NOT NULL AND email = '' AND name = '' AND phone = '' AND ship_name = ''
    AND ship_line1 = '' AND ship_line2 = '' AND ship_city = '' AND ship_state = '' AND ship_postal_code = '' AND region = '' AND note = ''
    AND tracking_url = '' AND stripe_session_url = '' AND ship_country = 'DE' AND payment_intent = 'pi_keep' AND total = 2500`
	if n := count(t, e, cleared, id); n != 1 {
		t.Errorf("order %d still holds personal data, is not stamped or lost what stays", id)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND tags = '[]'::jsonb`, id); n != 1 {
		t.Errorf("order %d: the tags stay", id)
	}
	if n := count(t, e, `SELECT count(*) FROM withdrawals WHERE order_id = $1 AND reason = ''`, id); n != 1 {
		t.Errorf("order %d: the withdrawal reason stays", id)
	}
	if n := count(t, e, `SELECT count(*) FROM fulfilments WHERE order_id = $1 AND tracking_url = '' AND lines = '[{"pos":1,"qty":2}]'::jsonb`, id); n != 1 {
		t.Errorf("order %d: the parcel link stays or its lines changed", id)
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'note' AND text = ''`, id); n != 1 {
		t.Errorf("order %d: the note text stays", id)
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'status' AND text = 'shipped'`, id); n != 1 {
		t.Errorf("order %d: a status event changed", id)
	}
}

func TestPGRetainOrders(t *testing.T) {
	e := openPG(t)
	e.settings = `{"retention_years":6}`
	old := seedOldOrder(t, e, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "7 years")
	recent := seedOldOrder(t, e, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "1 year")

	if err := retainOrders(never); err != nil {
		t.Fatal(err)
	}
	cleared := `SELECT count(*) FROM orders WHERE id = $1 AND anonymised_at IS NOT NULL AND email = '' AND name = '' AND phone = '' AND ship_name = ''
    AND ship_line1 = '' AND ship_line2 = '' AND ship_city = '' AND ship_state = '' AND ship_postal_code = '' AND region = '' AND note = ''
    AND tracking_url = '' AND stripe_session_url = ''`
	if n := count(t, e, cleared, old); n != 1 {
		t.Error("the old order still holds personal data or is not stamped")
	}
	kept := `SELECT count(*) FROM orders WHERE id = $1 AND ship_country = 'DE' AND country = 'DE' AND items_total = 2000 AND shipping_total = 500 AND total = 2500
    AND payment_intent = 'pi_keep' AND status = 'collected' AND paid_at IS NOT NULL AND created_at < now() - interval '6 years'`
	if n := count(t, e, kept, old); n != 1 {
		t.Error("amounts, countries, dates or the payment intent changed")
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE order_id = $1 AND name = 'Tea towel' AND unit_amount = 1000 AND qty = 2`, old); n != 1 {
		t.Error("the line changed")
	}
	if n := count(t, e, `SELECT count(*) FROM withdrawals WHERE order_id = $1 AND reason = '' AND lines = '[{"pos":1,"qty":2}]'::jsonb`, old); n != 1 {
		t.Error("the withdrawal reason stays or its lines changed")
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND anonymised_at IS NULL AND email = 'sam@example.org' AND note = 'leave at the door'`, recent); n != 1 {
		t.Error("the recent order was touched")
	}
	if n := count(t, e, `SELECT count(*) FROM fulfilments WHERE order_id = $1 AND tracking_url <> ''`, recent) +
		count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND text = 'Sam asked for a call'`, recent); n != 2 {
		t.Error("the recent order's parcel link or note was touched")
	}
	if n := count(t, e, `SELECT count(*) FROM withdrawals WHERE order_id = $1 AND reason = 'too small'`, recent); n != 1 {
		t.Error("the recent withdrawal was touched")
	}

	// A second run changes nothing: no row is selected and the stamp stays.
	stamped := count(t, e, `SELECT extract(epoch FROM anonymised_at)::bigint FROM orders WHERE id = $1`, old)
	var res struct {
		Count int `json:"count"`
	}
	if err := dbJSON(sqlRetainOrders, &res, stamp(now().AddDate(-6, 0, 0)), stamp(now().Add(time.Hour))); err != nil || res.Count != 0 {
		t.Fatalf("second run = %+v, %v", res, err)
	}
	if n := count(t, e, `SELECT extract(epoch FROM anonymised_at)::bigint FROM orders WHERE id = $1`, old); n != stamped {
		t.Error("a second run changed the stamp")
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE anonymised_at IS NOT NULL`); n != 1 {
		t.Errorf("anonymised orders = %d, want 1", n)
	}
}

// Retention clears the parcel links and the text of staff notes with the rest.
func TestPGRetentionClearsNotesAndParcels(t *testing.T) {
	e := openPG(t)
	e.settings = `{"retention_years":6}`
	old := seedOldOrder(t, e, "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", "7 years")
	if err := retainOrders(never); err != nil {
		t.Fatal(err)
	}
	assertAnonymised(t, e, old)
}

// The 009 backfill gives every order with a refunded amount one admin refund
// row without a Stripe id. The harness has already applied 009 to an empty
// table, so the test seeds a refunded order and runs the file's INSERT again.
func TestPGOrdersV2Backfill(t *testing.T) {
	e := openPG(t)
	id := seedOldOrder(t, e, "cccccccccccccccccccccccccccccccc", "1 year")
	seedOldOrder(t, e, "dddddddddddddddddddddddddddddddd", "1 year")
	seed(t, e, `UPDATE orders SET refunded_amount = 500, paid_amount = 2500 WHERE id = $1`, id)
	raw, err := os.ReadFile("migrations/009_orders_v2.sql")
	if err != nil {
		t.Fatal(err)
	}
	stmt := regexp.MustCompile(`INSERT INTO refunds[^;]*;`).FindString(string(raw))
	if stmt == "" {
		t.Fatal("009 has no refunds backfill")
	}
	seed(t, e, stmt)
	if n := count(t, e, `SELECT count(*) FROM refunds`); n != 1 {
		t.Fatalf("refunds rows = %d, want 1 (only the refunded order)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM refunds WHERE order_id = $1 AND amount = 500 AND source = 'admin' AND stripe_refund_id IS NULL AND lines = '[]'::jsonb`, id); n != 1 {
		t.Error("the backfilled refund row has the wrong shape")
	}
}

// seedDiscountUse gives an order the email typed at checkout and a use of a
// once-per-email discount with the buyer's email hash.
func seedDiscountUse(t *testing.T, e *pgEnvT, orderID int64, code string) {
	t.Helper()
	seed(t, e, `INSERT INTO discounts (code, type, value, once_per_email, uses, created_at, updated_at) VALUES ($1, 'percent', 1000, true, 1, now(), now())`, code)
	did := count(t, e, `SELECT id FROM discounts WHERE code = $1`, code)
	seed(t, e, `INSERT INTO discount_uses (order_id, discount_id, email_hash) VALUES ($1, $2, $3)`, orderID, did, emailHash("sam@example.org"))
	seed(t, e, `UPDATE orders SET checkout_email = 'sam@example.org', discount_id = $2, discount_code = $3, discount_total = 200 WHERE id = $1`, orderID, did, code)
}

// Retention and an erase clear the checkout email and the use's email hash;
// the use row stays so the discount keeps counting, and so does the order's
// discount.
func TestPGAnonymiseClearsCheckoutEmailAndUseHash(t *testing.T) {
	e := openPG(t)
	e.settings = `{"retention_years":6}`
	byRetention := seedOldOrder(t, e, "33333333333333333333333333333333", "7 years")
	byErase := seedOldOrder(t, e, "44444444444444444444444444444444", "1 year")
	other := seedOldOrder(t, e, "55555555555555555555555555555555", "1 year")
	seed(t, e, `UPDATE orders SET email = 'kim@example.org' WHERE id = $1`, other)
	seedDiscountUse(t, e, byRetention, "AAA10")
	seedDiscountUse(t, e, byErase, "BBB10")
	seedDiscountUse(t, e, other, "CCC10")
	seed(t, e, `UPDATE orders SET checkout_email = 'kim@example.org' WHERE id = $1`, other)

	if err := retainOrders(never); err != nil {
		t.Fatal(err)
	}
	var res struct {
		Count int `json:"count"`
	}
	if err := dbJSON(sqlEraseOrders, &res, "sam@example.org", stamp(now())); err != nil || res.Count != 1 {
		t.Fatalf("erase = %+v %v", res, err)
	}
	for _, id := range []int64{byRetention, byErase} {
		if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND checkout_email = '' AND discount_total = 200 AND discount_code <> ''`, id); n != 1 {
			t.Errorf("order %d: checkout email stays or the discount was lost", id)
		}
		if n := count(t, e, `SELECT count(*) FROM discount_uses WHERE order_id = $1 AND email_hash IS NULL`, id); n != 1 {
			t.Errorf("order %d: the use row is gone or keeps the email hash", id)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM discounts WHERE uses = 1 AND once_per_email`); n != 3 {
		t.Errorf("%d discounts keep their count, want 3", n)
	}
	if n := count(t, e, `SELECT count(*) FROM orders o JOIN discount_uses u ON u.order_id = o.id WHERE o.id = $1 AND o.checkout_email = 'kim@example.org' AND u.email_hash IS NOT NULL`, other); n != 1 {
		t.Error("another person's order was touched")
	}
}

// seedGiftCard inserts a card with a recipient and a message, sold by an order
// (orderID > 0) or issued by staff, created at the given interval ago.
func seedGiftCard(t *testing.T, e *pgEnvT, orderID int64, to, age string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO gift_cards (initial, balance, currency, order_id, pos, actor, recipient_email, message, send_at, created_at)
  VALUES (5000, 5000, 'GBP', NULLIF($1::bigint, 0), CASE WHEN $1::bigint > 0 THEN 1 END, CASE WHEN $1::bigint > 0 THEN '' ELSE 'u1' END, $2, 'Enjoy', now(), now() - $3::interval)`, orderID, to, age)
	return count(t, e, `SELECT max(id) FROM gift_cards`)
}

func cardCleared(t *testing.T, e *pgEnvT, id int64) bool {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM gift_cards WHERE id = $1 AND recipient_email = '' AND message = '' AND balance = 5000 AND initial = 5000`, id) == 1
}

// Retention clears the recipient of the cards of an old order and of the cards
// staff issued past the cut-off; rows and balances stay, recent ones are left.
func TestPGRetainClearsGiftCardRecipients(t *testing.T) {
	e := openPG(t)
	e.settings = `{"retention_years":6}`
	old := seedOldOrder(t, e, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "7 years")
	recent := seedOldOrder(t, e, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "1 year")
	byOld := seedGiftCard(t, e, old, "friend@example.org", "7 years")
	byRecent := seedGiftCard(t, e, recent, "friend@example.org", "1 year")
	staffOld := seedGiftCard(t, e, 0, "friend@example.org", "7 years")
	staffRecent := seedGiftCard(t, e, 0, "friend@example.org", "1 year")

	if err := retainOrders(never); err != nil {
		t.Fatal(err)
	}
	if !cardCleared(t, e, byOld) || !cardCleared(t, e, staffOld) {
		t.Error("an old card still holds its recipient or lost its balance")
	}
	if cardCleared(t, e, byRecent) || cardCleared(t, e, staffRecent) {
		t.Error("a recent card was cleared")
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards`); n != 4 {
		t.Errorf("cards = %d, want 4: rows stay", n)
	}
}

// An erase by address clears every card sent to it, whatever case, and no one else's.
func TestPGEraseClearsGiftCardRecipients(t *testing.T) {
	e := openPG(t)
	staff := seedGiftCard(t, e, 0, "Friend@Example.org", "1 day")
	other := seedGiftCard(t, e, 0, "kim@example.org", "1 day")
	var res struct {
		Count int `json:"count"`
	}
	if err := dbJSON(sqlEraseCards, &res, "friend@example.org"); err != nil || res.Count != 1 {
		t.Fatalf("erase cards = %+v %v", res, err)
	}
	if !cardCleared(t, e, staff) || cardCleared(t, e, other) {
		t.Error("the wrong cards were cleared")
	}
}

func TestPGPruneRecoveryRows(t *testing.T) {
	e := reminderSetup(t)
	for _, c := range []string{"a", "b", "c", "d", "e", "f"} {
		seed(t, e, `INSERT INTO carts (id, created_at, updated_at) VALUES ($1, now(), now())`, strings.Repeat(c, 32))
	}
	ago := func(d string) string { return `$1::timestamptz - interval '` + d + `'` }
	seed(t, e, `INSERT INTO reminders (cart_id, email, consent_at, sent_at, unsubscribed_at) VALUES
	  ('`+strings.Repeat("a", 32)+`', 'old-sent@example.test', `+ago("14 months")+`, `+ago("13 months")+`, NULL),
	  ('`+strings.Repeat("b", 32)+`', 'new-sent@example.test', `+ago("2 months")+`, `+ago("1 month")+`, NULL),
	  ('`+strings.Repeat("c", 32)+`', 'old-unsub@example.test', `+ago("14 months")+`, `+ago("14 months")+`, `+ago("13 months")+`),
	  ('`+strings.Repeat("d", 32)+`', 'resent-unsub@example.test', `+ago("14 months")+`, `+ago("14 months")+`, `+ago("2 months")+`),
	  ('`+strings.Repeat("e", 32)+`', 'stale-unsent@example.test', `+ago("8 days")+`, NULL, NULL),
	  ('`+strings.Repeat("f", 32)+`', 'fresh-unsent@example.test', `+ago("2 days")+`, NULL, NULL)`, stamp(now()))
	row := func(email, hash string, consent, confirmSent, sent, unsub, created string) {
		seed(t, e, `INSERT INTO stock_alerts (product_id, variant_key, email, email_hash, consent_at, confirm_sent_at, sent_at, unsubscribed_at, created_at)
		  VALUES ('pp', 'v', $1, $2, NULLIF($3,'')::timestamptz, NULLIF($4,'')::timestamptz, NULLIF($5,'')::timestamptz, NULLIF($6,'')::timestamptz, $7::timestamptz)`,
			email, emailHash(hash), consent, confirmSent, sent, unsub, created)
	}
	at := func(d string) string { return stamp(now().Add(-parseAgo(d))) }
	row("old-done@example.test", "1", at("14mo"), at("14mo"), at("13mo"), "", at("14mo")) // confirmed, sent 13 months ago
	row("new-done@example.test", "2", at("3d"), at("3d"), at("1d"), "", at("3d"))         // confirmed, sent a day ago
	row("waiting@example.test", "3", at("3d"), at("3d"), "", "", at("3d"))                // confirmed, waits for stock
	row("unconfirmed-old@example.test", "4", "", at("8d"), "", "", at("8d"))              // never confirmed, 8 days
	row("unconfirmed-new@example.test", "5", "", at("2d"), "", "", at("2d"))              // never confirmed, 2 days
	row("pending-old@example.test", "6", "", "", "", "", at("2d"))                        // never mailed, 2 days
	row("pending-new@example.test", "7", "", "", "", "", at("2h"))                        // never mailed, 2 hours
	if err := pruneRecovery(); err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, q := range []string{`SELECT count(*) FROM reminders WHERE email IN ('new-sent@example.test', 'resent-unsub@example.test', 'fresh-unsent@example.test')`,
		`SELECT count(*) FROM stock_alerts WHERE email IN ('new-done@example.test', 'waiting@example.test', 'unconfirmed-new@example.test', 'pending-new@example.test')`} {
		left = append(left, strconv.FormatInt(count(t, e, q), 10))
	}
	if left[0] != "3" || left[1] != "4" {
		t.Errorf("kept rows = %v, want the 3 reminders and 4 alerts that are not due", left)
	}
	if n := count(t, e, `SELECT count(*) FROM reminders`); n != 3 {
		t.Errorf("reminders left = %d, want 3", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_alerts`); n != 4 {
		t.Errorf("alerts left = %d, want 4", n)
	}
}

// parseAgo reads "14mo", "8d", "2h" for the table above.
func parseAgo(s string) time.Duration {
	switch {
	case strings.HasSuffix(s, "mo"):
		n, _ := strconv.Atoi(strings.TrimSuffix(s, "mo"))
		return time.Duration(n) * 30 * 24 * time.Hour
	case strings.HasSuffix(s, "d"):
		n, _ := strconv.Atoi(strings.TrimSuffix(s, "d"))
		return time.Duration(n) * 24 * time.Hour
	}
	n, _ := strconv.Atoi(strings.TrimSuffix(s, "h"))
	return time.Duration(n) * time.Hour
}

// The anonymiser and the customer erase delete (not anonymise) the reminder and alert rows.
func TestPGRetentionAndEraseDeleteRecoveryRows(t *testing.T) {
	e := reminderSetup(t)
	id, o := expiredOrder(t, e, "sam@example.test")
	queued(t, e, 60)
	seed(t, e, `INSERT INTO stock_alerts (product_id, variant_key, email, email_hash, created_at) VALUES ('pp', 'v', 'Sam@Example.test', $1, now()), ('pp', 'v', 'kim@example.test', $2, now())`,
		emailHash("sam@example.test"), emailHash("kim@example.test"))
	seed(t, e, `INSERT INTO carts (id, created_at, updated_at) VALUES ('`+strings.Repeat("9", 32)+`', now(), now())`)
	seed(t, e, `INSERT INTO reminders (cart_id, email, consent_at) VALUES ('`+strings.Repeat("9", 32)+`', 'kim@example.test', now())`)

	// Retention: the order is anonymised, its cart's reminder is gone, the other stays.
	seed(t, e, `UPDATE orders SET created_at = $2::timestamptz - interval '20 years' WHERE id = $1`, id, stamp(now()))
	var res struct{ Count int }
	if err := dbJSON(sqlRetainOrders, &res, stamp(now().AddDate(-6, 0, 0)), stamp(now())); err != nil || res.Count != 1 {
		t.Fatalf("retain = %+v %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM reminders WHERE cart_id = $1`, o.CartID); n != 0 {
		t.Error("the reminder of an anonymised order stayed")
	}
	if n := count(t, e, `SELECT count(*) FROM reminders`); n != 1 {
		t.Errorf("reminders = %d, want the other cart's", n)
	}
	// Erase: every row of that address, any case, in both tables.
	if err := dbExec(sqlEraseRecovery, "KIM@example.test"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM reminders`); n != 0 {
		t.Errorf("reminders after erase = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_alerts`); n != 1 {
		t.Errorf("alerts after erase = %d, want sam's only", n)
	}
	assertGuardWords(t, sqlEraseRecovery)
}

// Retention clears the subject of an old order and drops the member's Stripe
// customer mapping only when no live order of that member is left.
func TestPGRetentionSubjectAndStripeCustomer(t *testing.T) {
	e := openPG(t)
	e.settings = `{"retention_years":6}`
	old := seedOldOrder(t, e, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "7 years")
	recent := seedOldOrder(t, e, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "1 year")
	lone := seedOldOrder(t, e, "cccccccccccccccccccccccccccccccc", "7 years")
	seed(t, e, `UPDATE orders SET subject = 'sub-kept' WHERE id IN ($1, $2)`, old, recent)
	seed(t, e, `UPDATE orders SET subject = 'sub-gone' WHERE id = $1`, lone)
	seed(t, e, `INSERT INTO stripe_customers (subject, live, customer_id, created_at) VALUES
('sub-kept', false, 'cus_A', now()), ('sub-gone', false, 'cus_B', now())`)
	if err := retainOrders(never); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stripe_customers WHERE subject = 'sub-kept'`); n != 1 {
		t.Errorf("the mapping of a member with a live order was deleted: %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stripe_customers WHERE subject = 'sub-gone'`); n != 0 {
		t.Errorf("the mapping of a member without a live order stayed: %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id IN ($1, $2) AND subject = ''`, old, lone); n != 2 {
		t.Errorf("anonymised orders with a subject: %d", 2-n)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND subject = 'sub-kept'`, recent); n != 1 {
		t.Error("a live order lost its subject")
	}
	// Run again: nothing changes.
	if err := retainOrders(never); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stripe_customers`); n != 1 {
		t.Errorf("second run left %d mappings, want 1", n)
	}
}
