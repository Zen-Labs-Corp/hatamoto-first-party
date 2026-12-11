package main

import (
	"sync"
	"sync/atomic"
	"testing"
)

// seedVoucher inserts an active voucher with its sale row; returns its id.
func seedVoucher(t *testing.T, e *pgEnvT, code, currency string, amount int64, status, expires string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO sbk_vouchers (code, secret, status, currency, amount_cents, balance_cents, send_on, expires_on)
		VALUES ($1, md5($1), $2, $3, $4, $4, '2027-01-01', $5::date)`, code, status, currency, amount, expires)
	seed(t, e, `INSERT INTO sbk_voucher_ledger (voucher_id, delta_cents, reason, by_role)
		SELECT id, $2, 'sale', 'system' FROM sbk_vouchers WHERE code = $1`, code, amount)
	return count(t, e, `SELECT id FROM sbk_vouchers WHERE code = $1`, code)
}

func voucherBalance(t *testing.T, e *pgEnvT, id int64) int64 {
	t.Helper()
	return count(t, e, `SELECT balance_cents FROM sbk_vouchers WHERE id = $1`, id)
}

// TestPGVoucherRace20 (A4): 20 spends of the whole balance at once. One wins;
// the ledger adds up to the balance, which is 0.
func TestPGVoucherRace20(t *testing.T) {
	e := openPG(t)
	id := seedVoucher(t, e, "GV-RACE-0001", "EUR", 5000, "active", "2099-01-01")
	var wins atomic.Int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			out, err := redeemVoucher(redeemIn{VoucherID: id, Cents: 5000, Role: "editor"})
			if err != nil {
				t.Errorf("spend %d: %v", i, err)
				return
			}
			if out.Spent {
				wins.Add(1)
			} else if out.Why != "short" || out.Balance != 0 {
				t.Errorf("spend %d lost with %+v, want short and balance 0", i, out)
			}
		}()
	}
	close(start)
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("%d spends won, want exactly 1", wins.Load())
	}
	if bal := voucherBalance(t, e, id); bal != 0 {
		t.Errorf("balance = %d, want 0", bal)
	}
	if sum := count(t, e, `SELECT COALESCE(sum(delta_cents), 0) FROM sbk_voucher_ledger WHERE voucher_id = $1`, id); sum != 0 {
		t.Errorf("ledger sum = %d, want 0", sum)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE voucher_id = $1 AND reason = 'redeem'`, id); n != 1 {
		t.Errorf("redeem rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE voucher_id = $1 AND action = 'voucher_redeem'`, id); n != 1 {
		t.Errorf("audit rows = %d, want 1", n)
	}
}

func TestPGVoucherRefusals(t *testing.T) {
	e := openPG(t)
	active := seedVoucher(t, e, "GV-ACTV-0001", "EUR", 5000, "active", "2099-01-01")
	expired := seedVoucher(t, e, "GV-EXPD-0001", "EUR", 5000, "active", "2020-01-01")
	void := seedVoucher(t, e, "GV-VD00-0001", "EUR", 5000, "void", "2099-01-01")
	usd := seedVoucher(t, e, "GV-DDDD-0001", "USD", 5000, "active", "2099-01-01")

	refused := []struct {
		name  string
		id    int64
		cents int64
		why   string
	}{
		{"expired", expired, 100, "expired"},
		{"void", void, 100, "void"},
		{"short", active, 5001, "short"},
		{"other currency", usd, 100, "currency"},
		{"unknown id", 999999, 100, "unknown"},
	}
	for _, c := range refused {
		out, err := redeemVoucher(redeemIn{VoucherID: c.id, Cents: c.cents, Role: "owner"})
		if err != nil || out.Spent || out.Why != c.why {
			t.Errorf("%s: %+v, %v, want refused with %q", c.name, out, err, c.why)
		}
	}
	for _, id := range []int64{expired, void, usd} {
		if bal := voucherBalance(t, e, id); bal != 5000 {
			t.Errorf("a refused spend changed voucher %d to %d", id, bal)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE reason = 'redeem'`); n != 0 {
		t.Errorf("%d redeem rows after only refusals", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit`); n != 0 {
		t.Errorf("%d audit rows after only refusals", n)
	}

	// The last day counts: expires_on is inclusive.
	seed(t, e, `UPDATE sbk_vouchers SET expires_on = $2::date WHERE id = $1`, active, now().UTC().Format(dateLayout))
	if out, err := redeemVoucher(redeemIn{VoucherID: active, Cents: 1000, Role: "editor"}); err != nil || !out.Spent || out.Balance != 4000 {
		t.Errorf("spend on the last day = %+v, %v", out, err)
	}
}

// By code: typed any way, with a booking id, a client spend is not audited.
func TestPGVoucherRedeemByCode(t *testing.T) {
	e := openPG(t)
	id := seedVoucher(t, e, "GV-9D3F-W7HA", "EUR", 5000, "active", "2099-01-01")
	seed(t, e, `INSERT INTO sbk_bookings (id, ref, status, starts_at, ends_at, source) VALUES (7, 'SB-GVCODE1', 'confirmed', now(), now() + interval '1 hour', 'online')`)

	out, err := redeemVoucher(redeemIn{Code: "gv 9d3f w7ha", Cents: 2000, Role: "editor"})
	if err != nil || !out.Spent || out.Balance != 3000 || out.ExpiresOn != "2099-01-01" {
		t.Fatalf("redeem by typed code = %+v, %v", out, err)
	}
	out, err = redeemVoucher(redeemIn{VoucherID: id, Cents: 1000, BookingID: 7, Role: "client"})
	if err != nil || !out.Spent || out.Balance != 2000 {
		t.Fatalf("client spend = %+v, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE booking_id = 7 AND delta_cents = -1000`); n != 1 {
		t.Errorf("ledger rows for the booking = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE voucher_id = $1`, id); n != 1 {
		t.Errorf("audit rows = %d, want 1 (the editor's; the client's is the booking's)", n)
	}
	if out, _ := redeemVoucher(redeemIn{Code: "GV-ZZZZ-ZZZZ", Cents: 1, Role: "owner"}); out.Spent || out.Why != "unknown" {
		t.Errorf("unknown code = %+v", out)
	}
	if bal := voucherBalance(t, e, id); bal != 2000 {
		t.Errorf("balance = %d, want 2000", bal)
	}
}

// Vouchers sold before a prefix was set stay redeemable by the typed code.
func TestPGVoucherRedeemByCodeSoldBeforeThePrefix(t *testing.T) {
	e := openPG(t)
	e.settings = `{"voucher_prefix":"GV"}`
	id := seedVoucher(t, e, "ABCD-2345", "EUR", 5000, "active", "2099-01-01")
	for _, typed := range []string{"abcd2345", "abcd-2345"} {
		if out, err := redeemVoucher(redeemIn{Code: typed, Cents: 1000, Role: "owner"}); err != nil || !out.Spent {
			t.Fatalf("redeem %q = %+v, %v", typed, out, err)
		}
	}
	if bal := voucherBalance(t, e, id); bal != 3000 {
		t.Errorf("balance = %d, want 3000", bal)
	}
	if out, _ := redeemVoucher(redeemIn{Code: "ZZZZ-9999", Cents: 1, Role: "owner"}); out.Spent || out.Why != "unknown" {
		t.Errorf("wrong code = %+v", out)
	}
}
