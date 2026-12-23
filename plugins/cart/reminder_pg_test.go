package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// These tests need a real Postgres (CART_TEST_DATABASE_URL, see pghost_test.go)
// and skip without one.

// seedReminder gives the order's cart a reminder row.
func seedReminder(t *testing.T, e *pgEnvT, cart string, unsubscribed bool) {
	t.Helper()
	seed(t, e, `INSERT INTO carts (id, created_at, updated_at) VALUES ($1, now(), now())`, cart)
	seed(t, e, `INSERT INTO reminders (cart_id, email, consent_at, sent_at, unsubscribed_at) VALUES ($1, 'a@example.test', now(), now(), CASE WHEN $2::boolean THEN now() END)`, cart, unsubscribed)
}

func TestPGPaymentDeletesTheCartReminder(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 10)
	id, o := digitalOrder(t, line("pp", "v", 1))
	seedReminder(t, e, o.CartID, false)
	if got, err := sellOrder(paidFor(id)); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM reminders`); n != 0 {
		t.Errorf("reminders after the sale = %d, want 0", n)
	}
}

func TestPGPaidShortDeletesTheCartReminder(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 10)
	id, o := digitalOrder(t, line("pp", "v", 1))
	seedReminder(t, e, o.CartID, false)
	seed(t, e, `UPDATE orders SET status = 'expired', hold_state = 'released' WHERE id = $1`, id)
	if changed, err := markPaidShort(paidFor(id)); err != nil || !changed {
		t.Fatalf("paid short = %v %v", changed, err)
	}
	if n := count(t, e, `SELECT count(*) FROM reminders`); n != 0 {
		t.Errorf("reminders after paid_short = %d, want 0", n)
	}
}

// An unsubscribe outlives the payment, so the address is still skipped.
func TestPGPaymentKeepsAnUnsubscribe(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 10)
	id, o := digitalOrder(t, line("pp", "v", 1))
	seedReminder(t, e, o.CartID, true)
	if _, err := sellOrder(paidFor(id)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM reminders WHERE unsubscribed_at IS NOT NULL`); n != 1 {
		t.Errorf("unsubscribed rows = %d, want 1", n)
	}
}

// A ticked checkout stores the consent time and an unticked one stores none.
func TestPGReserveStoresTheRemindConsent(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 10)
	for _, ticked := range []bool{false, true} {
		o := orderFor(t, line("pp", "v", 1))
		o.RemindConsent = ticked
		id, err := reserveOrder(o)
		if err != nil {
			t.Fatal(err)
		}
		if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND (remind_consent_at IS NOT NULL) = $2`, id, ticked); n != 1 {
			t.Errorf("ticked %v: consent stored the wrong way", ticked)
		}
	}
}

// expiredOrder holds a ticked checkout of one line whose hold ended two hours
// before the pinned clock, with a cart that still has its line.
func expiredOrder(t *testing.T, e *pgEnvT, email string) (int64, newOrder) {
	t.Helper()
	id, o := digitalOrder(t, line("pp", "v", 1))
	seed(t, e, `INSERT INTO carts (id, created_at, updated_at) VALUES ($1, now(), now())`, o.CartID)
	seed(t, e, `INSERT INTO cart_lines (cart_id, product_id, variant_key, qty, price_seen, added_at) VALUES ($1, 'pp', 'v', 1, 1000, now())`, o.CartID)
	seed(t, e, `UPDATE orders SET status = 'expired', hold_state = 'released', hold_until = $2::timestamptz - interval '2 hours',
		remind_consent_at = now(), checkout_email = $3, created_at = $2::timestamptz - interval '3 hours' WHERE id = $1`, id, stamp(now()), email)
	return id, o
}

func reminderSetup(t *testing.T) *pgEnvT {
	t.Helper()
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 50)
	return e
}

func queued(t *testing.T, e *pgEnvT, minutes int) int64 {
	t.Helper()
	if err := queueReminders(flow{RemindAfterMinutes: minutes}); err != nil {
		t.Fatal(err)
	}
	return count(t, e, `SELECT count(*) FROM reminders`)
}

func TestPGReminderQueuesAnExpiredTickedOrder(t *testing.T) {
	e := reminderSetup(t)
	id, o := expiredOrder(t, e, "Sam@Example.test")
	if n := queued(t, e, 60); n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM reminders WHERE cart_id = $1 AND email = 'Sam@Example.test' AND sent_at IS NULL AND token_hash IS NULL`, o.CartID); n != 1 {
		t.Error("row is not the unsent reminder of the cart")
	}
	// One row per cart, ever: a second run and a second order of the cart add none.
	queued(t, e, 60)
	if n := count(t, e, `SELECT count(*) FROM reminders`); n != 1 {
		t.Errorf("rows after a second run = %d", n)
	}
	// The claim marks it and answers the items; a second claim finds nothing.
	var c *claimedReminder
	if err := dbJSON(sqlClaimReminder, &c, stamp(now()), 60, tokenHash("tok")); err != nil || c == nil {
		t.Fatalf("claim = %v %v", c, err)
	}
	if c.OrderID != id || c.Email != "Sam@Example.test" || len(c.Items) != 1 || c.Items[0].Name != "pp" || c.Items[0].Qty != 1 {
		t.Errorf("claimed = %+v", c)
	}
	var again *claimedReminder
	if err := dbJSON(sqlClaimReminder, &again, stamp(now()), 60, tokenHash("tok2")); err != nil || again != nil {
		t.Errorf("second claim = %v %v", again, err)
	}
	if n := count(t, e, `SELECT count(*) FROM reminders WHERE token_hash = $1 AND sent_at IS NOT NULL`, tokenHash("tok")); n != 1 {
		t.Error("the claim did not mark the row")
	}
	// An unclaim puts it back.
	if err := dbExec(sqlUnclaimReminder, c.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM reminders WHERE sent_at IS NULL AND token_hash IS NULL`); n != 1 {
		t.Error("the unclaim did not reset the row")
	}
}

func TestPGReminderNeverQueuesWhatDoesNotQualify(t *testing.T) {
	for name, tc := range map[string]struct{ setup, query string }{
		"no tick":          {`UPDATE orders SET remind_consent_at = NULL`, ``},
		"before the delay": {`UPDATE orders SET hold_until = $1::timestamptz - interval '30 minutes'`, ``},
		"past 7 days":      {`UPDATE orders SET hold_until = $1::timestamptz - interval '8 days'`, ``},
		"paid":             {`UPDATE orders SET status = 'paid', hold_state = 'sold', paid_at = $1::timestamptz`, ``},
		"cancelled":        {`UPDATE orders SET status = 'cancelled'`, ``},
		"re-held":          {`UPDATE orders SET status = 'pending', hold_state = 'held'`, ``},
		"anonymised":       {`UPDATE orders SET checkout_email = '', anonymised_at = now()`, ``},
		"cart emptied":     {`DELETE FROM cart_lines`, ``},
		"newer order":      {`INSERT INTO orders (token, cart_id, status, hold_state, hold_until, method, country, currency, items_total, shipping_total, total, tax_included, confirms, created_at, updated_at) SELECT md5(random()::text), cart_id, 'pending', 'held', $1::timestamptz, 'delivery', 'GB', 'GBP', 0, 0, 0, 0, '[]', now(), now() FROM orders LIMIT 1`, ``},
		"paid since":       {`INSERT INTO orders (token, cart_id, status, hold_state, hold_until, method, country, currency, items_total, shipping_total, total, tax_included, confirms, created_at, updated_at, email, paid_at) SELECT md5(random()::text), 'other', 'paid', 'sold', now(), 'delivery', 'GB', 'GBP', 0, 0, 0, 0, '[]', now(), now(), 'SAM@example.test', $1::timestamptz FROM orders LIMIT 1`, ``},
		"unsubscribed":     {`INSERT INTO carts (id, created_at, updated_at) VALUES ('ffffffffffffffffffffffffffffffff', now(), now()); INSERT INTO reminders (cart_id, email, consent_at, sent_at, unsubscribed_at) VALUES ('ffffffffffffffffffffffffffffffff', 'sam@EXAMPLE.test', now(), now(), now())`, ``},
	} {
		t.Run(name, func(t *testing.T) {
			e := reminderSetup(t)
			expiredOrder(t, e, "sam@example.test")
			for _, stmt := range strings.Split(tc.setup, "; ") {
				if strings.Contains(stmt, "$1") {
					seed(t, e, stmt, stamp(now()))
				} else {
					seed(t, e, stmt)
				}
			}
			before := count(t, e, `SELECT count(*) FROM reminders`)
			if n := queued(t, e, 60); n != before {
				t.Errorf("%s: %d rows queued", name, n-before)
			}
		})
	}
}

// A row that stops qualifying before its mail goes is dropped, never claimed.
func TestPGReminderDropsAStaleRow(t *testing.T) {
	e := reminderSetup(t)
	id, _ := expiredOrder(t, e, "sam@example.test")
	if queued(t, e, 60) != 1 {
		t.Fatal("not queued")
	}
	seed(t, e, `UPDATE orders SET status = 'pending', hold_state = 'held' WHERE id = $1`, id) // the buyer came back
	var c *claimedReminder
	if err := dbJSON(sqlClaimReminder, &c, stamp(now()), 60, tokenHash("x")); err != nil || c != nil {
		t.Errorf("claimed a stale row: %v %v", c, err)
	}
	if n := queued(t, e, 60); n != 0 {
		t.Errorf("stale rows left = %d", n)
	}
	// Expiring again queues it afresh: nothing was ever sent for this cart.
	seed(t, e, `UPDATE orders SET status = 'expired', hold_state = 'released' WHERE id = $1`, id)
	if n := queued(t, e, 60); n != 1 {
		t.Errorf("rows after the second expiry = %d, want 1", n)
	}
}

// A reminder that was sent is never queued again, even when the cart expires again.
func TestPGReminderIsOnePerCart(t *testing.T) {
	e := reminderSetup(t)
	id, _ := expiredOrder(t, e, "sam@example.test")
	queued(t, e, 60)
	var c *claimedReminder
	if err := dbJSON(sqlClaimReminder, &c, stamp(now()), 60, tokenHash("x")); err != nil || c == nil {
		t.Fatal(c, err)
	}
	seed(t, e, `UPDATE orders SET status = 'pending', hold_state = 'held' WHERE id = $1`, id)
	queued(t, e, 60)
	seed(t, e, `UPDATE orders SET status = 'expired', hold_state = 'released' WHERE id = $1`, id)
	queued(t, e, 60)
	if n := count(t, e, `SELECT count(*) FROM reminders WHERE sent_at IS NOT NULL`); n != 1 {
		t.Errorf("sent rows = %d", n)
	}
	var again *claimedReminder
	if err := dbJSON(sqlClaimReminder, &again, stamp(now()), 60, tokenHash("y")); err != nil || again != nil {
		t.Errorf("second reminder for one cart: %v %v", again, err)
	}
}

// Through the cron: the mail goes to the ticked buyer once, and a later run sends none.
func TestPGRecoverMailSendsOneReminder(t *testing.T) {
	e := reminderSetup(t)
	e.settings = `{"remind_after_minutes":60}`
	e.entities = func(map[string]any) (string, error) { return `{"url":"https://shop.example.test/checkout"}`, nil }
	expiredOrder(t, e, "sam@example.test")
	var sent []map[string]any
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == "mail.send" {
			sent = append(sent, args.(map[string]any))
			return nil
		}
		return orig(fn, args, out)
	}
	t.Cleanup(func() { callHost = orig })
	recoverMail(never)
	recoverMail(never)
	if len(sent) != 1 {
		t.Fatalf("%d mails, want 1", len(sent))
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE kind = 'mail' AND text = 'checkout_reminder'`); n != 1 {
		t.Errorf("timeline events = %d", n)
	}
}

// The route stamps a reminder or an alert by token, once, and no other row.
func TestPGUnsubscribeStampsOnlyTheTokenRow(t *testing.T) {
	e := reminderSetup(t)
	expiredOrder(t, e, "sam@example.test")
	queued(t, e, 60)
	seed(t, e, `UPDATE reminders SET sent_at = now(), token_hash = $1`, tokenHash(unsubToken))
	seed(t, e, `INSERT INTO stock_alerts (product_id, variant_key, email, email_hash, token_hash, created_at) VALUES ('pp', 'v', 'a@example.test', $1, $2, now()), ('pp', 'w', 'b@example.test', $3, $4, now())`,
		tokenHash("a"), tokenHash("alert-token"), tokenHash("b"), tokenHash("other"))

	unsubRequest(t, sdk.HTTPRequest{Query: map[string][]string{"t": {unsubToken}}})
	if n := count(t, e, `SELECT count(*) FROM reminders WHERE unsubscribed_at IS NOT NULL`); n != 1 {
		t.Errorf("reminders stamped = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_alerts WHERE unsubscribed_at IS NOT NULL`); n != 0 {
		t.Errorf("alerts stamped by a reminder token = %d", n)
	}
	orig := now
	now = func() time.Time { return orig().Add(time.Hour) }
	t.Cleanup(func() { now = orig })
	unsubRequest(t, sdk.HTTPRequest{Query: map[string][]string{"t": {unsubToken}}}) // idempotent
	if n := count(t, e, `SELECT count(*) FROM reminders WHERE unsubscribed_at = $1::timestamptz`, stamp(orig())); n != 1 {
		t.Error("a second unsubscribe moved the stamp")
	}
	if err := dbExec(sqlUnsubscribe, tokenHash("alert-token"), stamp(now())); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_alerts WHERE unsubscribed_at IS NOT NULL AND product_id = 'pp' AND variant_key = 'v'`); n != 1 {
		t.Errorf("alert stamped = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_alerts WHERE unsubscribed_at IS NULL`); n != 1 {
		t.Errorf("other alerts = %d", n)
	}
}

func TestPGRestoreCartConditions(t *testing.T) {
	restore := func(token string) *string {
		var id *string
		if err := dbJSON(sqlRestoreCart, &id, tokenHash(token), stamp(now())); err != nil {
			t.Fatal(err)
		}
		return id
	}
	e := reminderSetup(t)
	id, o := expiredOrder(t, e, "sam@example.test")
	queued(t, e, 60)
	seed(t, e, `UPDATE orders SET created_at = $1::timestamptz - interval '20 days'`, stamp(now()))
	seed(t, e, `UPDATE reminders SET token_hash = $1, sent_at = $2::timestamptz - interval '1 day'`, tokenHash("tok"), stamp(now()))
	if got := restore("tok"); got == nil || *got != o.CartID {
		t.Fatalf("restore = %v, want %s", got, o.CartID)
	}
	if got := restore("tok"); got == nil {
		t.Error("opening the link twice used it up")
	}
	if got := restore("other"); got != nil {
		t.Errorf("an unknown token restored %v", *got)
	}
	// Past 7 days of the send.
	seed(t, e, `UPDATE reminders SET sent_at = $1::timestamptz - interval '8 days'`, stamp(now()))
	if got := restore("tok"); got != nil {
		t.Error("an expired link restored")
	}
	// A checkout that started after the send ends the link.
	seed(t, e, `UPDATE reminders SET sent_at = $1::timestamptz - interval '1 day'`, stamp(now()))
	seed(t, e, `UPDATE orders SET created_at = $2::timestamptz WHERE id = $1`, id, stamp(now()))
	if got := restore("tok"); got != nil {
		t.Error("a link restored after a checkout started")
	}
	seed(t, e, `UPDATE orders SET created_at = $2::timestamptz - interval '3 days' WHERE id = $1`, id, stamp(now()))
	if got := restore("tok"); got == nil {
		t.Fatal("not restorable again")
	}
	// An unsent row has no token: the null hash never matches.
	seed(t, e, `UPDATE reminders SET sent_at = NULL, token_hash = NULL`)
	if got := restore("tok"); got != nil {
		t.Error("an unsent row restored")
	}
	// A pruned cart takes its row along.
	seed(t, e, `UPDATE reminders SET sent_at = $1::timestamptz, token_hash = $2`, stamp(now()), tokenHash("tok"))
	seed(t, e, `DELETE FROM carts`)
	if got := restore("tok"); got != nil {
		t.Error("a pruned cart restored")
	}
}

func TestPGAlertSignupRules(t *testing.T) {
	e := reminderSetup(t)
	add := func(email string, limit int) {
		t.Helper()
		if err := dbExec(sqlAlertSignup, "pp", "v", email, emailHash(email), stamp(now()), limit); err != nil {
			t.Fatal(err)
		}
	}
	add("a@example.test", 500)
	add("A@Example.test", 500) // the same address: one row
	if n := count(t, e, `SELECT count(*) FROM stock_alerts WHERE consent_at IS NULL AND confirm_sent_at IS NULL AND sent_at IS NULL`); n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
	// The pending bound: two rows wait, so a limit of 2 stores nothing more.
	add("b@example.test", 500)
	add("c@example.test", 2)
	if n := count(t, e, `SELECT count(*) FROM stock_alerts`); n != 2 {
		t.Errorf("rows past the limit = %d, want 2", n)
	}
	// A row whose confirm mail went out is not pending any more.
	seed(t, e, `UPDATE stock_alerts SET confirm_sent_at = now() WHERE email = 'a@example.test'`)
	add("c@example.test", 2)
	if n := count(t, e, `SELECT count(*) FROM stock_alerts`); n != 3 {
		t.Errorf("rows after one left the pending queue = %d, want 3", n)
	}
	// An address that unsubscribed stores nothing, for any product.
	seed(t, e, `UPDATE stock_alerts SET unsubscribed_at = now() WHERE email = 'b@example.test'`)
	if err := dbExec(sqlAlertSignup, "other", "", "B@example.test", emailHash("b@example.test"), stamp(now()), 500); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_alerts WHERE product_id = 'other'`); n != 0 {
		t.Error("an unsubscribed address was stored again")
	}
}

func TestPGConfirmClaimsNewestFirstAndConfirmOnlyOnPost(t *testing.T) {
	e := reminderSetup(t)
	for i, at := range []string{"3 hours", "2 hours", "1 hour"} {
		seed(t, e, `INSERT INTO stock_alerts (product_id, variant_key, email, email_hash, created_at) VALUES ('pp', 'v', $1, $2, $3::timestamptz - $4::interval)`,
			string(rune('a'+i))+"@example.test", tokenHash(string(rune('a'+i))), stamp(now()), at)
	}
	seed(t, e, `INSERT INTO stock_alerts (product_id, variant_key, email, email_hash, created_at) VALUES ('pp', 'v', 'old@example.test', $1, $2::timestamptz - interval '2 days')`, tokenHash("old"), stamp(now()))
	var a *claimedAlert
	if err := dbJSON(sqlClaimConfirm, &a, stamp(now()), tokenHash("tok1")); err != nil || a == nil || a.Email != "c@example.test" {
		t.Fatalf("first claim = %+v %v, want the newest (c)", a, err)
	}
	if err := dbJSON(sqlClaimConfirm, &a, stamp(now()), tokenHash("tok2")); err != nil || a == nil || a.Email != "b@example.test" {
		t.Fatalf("second claim = %+v %v, want b", a, err)
	}
	// Opening the confirm link (the page) writes nothing; only the POST confirms.
	out := runFilter(t, sdk.PageContext{Path: pathAlert, Query: map[string]string{"t": "0123456789abcdef0123456789abcdef"}})
	if n := count(t, e, `SELECT count(*) FROM stock_alerts WHERE consent_at IS NOT NULL`); n != 0 || len(out.Blocks) != 1 {
		t.Error("the page confirmed")
	}
	// The token is the hash of the mail's token: the POST confirms c once.
	tok := "11111111111111111111111111111111"
	seed(t, e, `UPDATE stock_alerts SET token_hash = $1 WHERE email = 'c@example.test'`, tokenHash(tok))
	for range 2 {
		res := alertConfirm(map[string][]string{"t": {tok}})
		if res.Status != 303 {
			t.Fatal(res)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM stock_alerts WHERE consent_at IS NOT NULL AND email = 'c@example.test'`); n != 1 {
		t.Errorf("confirmed rows = %d", n)
	}
	// A row whose confirm mail never went out cannot be confirmed.
	seed(t, e, `UPDATE stock_alerts SET confirm_sent_at = NULL, consent_at = NULL WHERE email = 'c@example.test'`)
	alertConfirm(map[string][]string{"t": {tok}})
	if n := count(t, e, `SELECT count(*) FROM stock_alerts WHERE consent_at IS NOT NULL`); n != 0 {
		t.Error("an unmailed alert was confirmed")
	}
}
