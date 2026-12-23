package main

import (
	"testing"
	"time"
)

// These tests need a real Postgres (CART_TEST_DATABASE_URL, see pghost_test.go)
// and skip without one.

const (
	fileA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	fileB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

// seedDigital adds a digital variant of product p holding the given files.
func seedDigital(t *testing.T, e *pgEnvT, product, key string, files string) {
	t.Helper()
	seed(t, e, `INSERT INTO variants (product_id, key, option1, kind, files) VALUES ($1, $2, $2, 'digital', $3::jsonb)`, product, key, files)
	seedStock(t, e, product, key, 10)
}

// digitalOrder reserves an order for one unit of each given line.
func digitalOrder(t *testing.T, lines ...holdLine) (int64, newOrder) {
	t.Helper()
	o := orderFor(t, lines...)
	id, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	return id, o
}

func paidFor(id int64) paidIn {
	return paidIn{OrderID: id, Intent: "pi_1", Amount: 1000, Email: "a@example.org", DownloadLimit: 5, DownloadDays: 30}
}

func TestPGDownloadsMintOnSale(t *testing.T) {
	e := openPG(t)
	seedDigital(t, e, "pd", "v", `["`+fileA+`","`+fileB+`"]`)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 10)
	id, o := digitalOrder(t, line("pd", "v", 1), line("pp", "v", 1))

	if got, err := sellOrder(paidFor(id)); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM downloads WHERE order_id = $1 AND pos = 1 AND max_uses = 5 AND used = 0`, id); n != 2 {
		t.Errorf("rows for the digital line = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM downloads WHERE order_id = $1`, id); n != 2 {
		t.Errorf("rows in all = %d, want 2 (the physical line mints none)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM downloads d JOIN orders o ON o.id = d.order_id WHERE o.id = $1 AND d.until = o.paid_at + interval '30 days'`, id); n != 2 {
		t.Errorf("rows with until = paid + 30 days = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = 'download_ready'`, id); n != 1 {
		t.Errorf("download_ready queued %d times, want 1", n)
	}

	// Go and SQL derive the same token.
	for _, f := range []string{fileA, fileB} {
		if n := count(t, e, `SELECT count(*) FROM downloads WHERE order_id = $1 AND media_id = $2 AND token_hash = $3`, id, f, dlHash(dlToken(o.Token, 1, f))); n != 1 {
			t.Errorf("token_hash of %s differs between Go and SQL", f)
		}
	}

	// A replay books nothing.
	if got, err := sellOrder(paidFor(id)); err != nil || got != outcomeNoop {
		t.Fatalf("replay = %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM downloads WHERE order_id = $1`, id); n != 2 {
		t.Errorf("rows after a replay = %d, want 2", n)
	}
}

func TestPGDownloadsPhysicalOrderQueuesNoDownloadMail(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 10)
	id, _ := digitalOrder(t, line("pp", "v", 1))
	if _, err := sellOrder(paidFor(id)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM downloads`); n != 0 {
		t.Errorf("downloads = %d, want 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE kind = 'download_ready'`); n != 0 {
		t.Errorf("download_ready queued %d times, want 0", n)
	}
}

func TestPGDownloadsMintOnPaidShort(t *testing.T) {
	e := openPG(t)
	seedDigital(t, e, "pd", "v", `["`+fileA+`"]`)
	o := orderFor(t, line("pd", "v", 1))
	o.HoldUntil = now().Add(-time.Minute)
	id, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := expireHolds(10); err != nil {
		t.Fatal(err)
	}
	if ok, err := markPaidShort(paidFor(id)); err != nil || !ok {
		t.Fatalf("markPaidShort = %v %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM downloads WHERE order_id = $1 AND token_hash = $2`, id, dlHash(dlToken(o.Token, 1, fileA))); n != 1 {
		t.Errorf("rows = %d, want 1 with the derived hash", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = 'download_ready'`, id); n != 1 {
		t.Errorf("download_ready queued %d times, want 1", n)
	}
}

func TestPGDownloadsOrderDocLists(t *testing.T) {
	e := openPG(t)
	seedDigital(t, e, "pd", "v", `["`+fileA+`"]`)
	id, o := digitalOrder(t, line("pd", "v", 1))
	if _, err := sellOrder(paidFor(id)); err != nil {
		t.Fatal(err)
	}
	var v orderView
	if err := dbJSON(sqlOrderByToken, &v, o.Token); err != nil {
		t.Fatal(err)
	}
	if len(v.Downloads) != 1 || v.Downloads[0].MediaID != fileA || v.Downloads[0].MaxUses != 5 || !v.digitalLine(1) {
		t.Errorf("downloads = %+v", v.Downloads)
	}
}

// openDownloads is a paid order with one digital line of one file.
func openDownloads(t *testing.T, e *pgEnvT) int64 {
	t.Helper()
	seedDigital(t, e, "pd", "v", `["`+fileA+`"]`)
	id, _ := digitalOrder(t, line("pd", "v", 1))
	if _, err := sellOrder(paidFor(id)); err != nil {
		t.Fatal(err)
	}
	return id
}

// closed counts the downloads of an order whose window has ended by the fake clock.
func closed(t *testing.T, e *pgEnvT, id int64) int64 {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM downloads WHERE order_id = $1 AND until <= $2::timestamptz`, id, stamp(now()))
}

func TestPGDownloadsRevokedByRefundAndCancel(t *testing.T) {
	e := openPG(t)

	// A partial refund keeps the downloads open.
	partial := openDownloads(t, e)
	if res, err := settle(partial, 0, 300, nil, false, mailOrderRefunded, "", "u1"); err != nil || !res.Done {
		t.Fatalf("partial refund = %+v %v", res, err)
	}
	if n := closed(t, e, partial); n != 0 {
		t.Errorf("partial refund closed %d downloads", n)
	}

	// The refund that makes up the full amount closes them.
	if res, err := settle(partial, 300, 700, nil, false, mailOrderRefunded, "", "u1"); err != nil || !res.Done {
		t.Fatalf("full refund = %+v %v", res, err)
	}
	if n := closed(t, e, partial); n != 1 {
		t.Errorf("a refunded order has %d closed downloads, want 1", n)
	}

	// A cancel closes them too.
	cancelled := openDownloads2(t, e)
	if res, err := settle(cancelled, 0, 1000, nil, true, mailOrderCancelled, "", "u1"); err != nil || !res.Done {
		t.Fatalf("cancel = %+v %v", res, err)
	}
	if n := closed(t, e, cancelled); n != 1 {
		t.Errorf("a cancelled order has %d closed downloads, want 1", n)
	}
}

// openDownloads2 is a second paid order for the same digital variant.
func openDownloads2(t *testing.T, e *pgEnvT) int64 {
	t.Helper()
	id, _ := digitalOrder(t, line("pd", "v", 1))
	if _, err := sellOrder(paidFor(id)); err != nil {
		t.Fatal(err)
	}
	return id
}
