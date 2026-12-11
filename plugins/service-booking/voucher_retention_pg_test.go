package main

import (
	"strings"
	"testing"
)

func pruneOnce(t *testing.T) {
	t.Helper()
	if err := pruneVouchers(func() bool { return false }); err != nil {
		t.Fatal(err)
	}
}

func seedPendingVoucher(t *testing.T, e *pgEnvT, code, created string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO sbk_vouchers (code, secret, status, currency, amount_cents, send_on, expires_on, created_at)
		VALUES ($1, md5($1), 'pending', 'EUR', 5000, '2027-01-05', '2032-01-01', $2::timestamptz)`, code, created)
	return count(t, e, `SELECT id FROM sbk_vouchers WHERE code = $1`, code)
}

func TestPGPruneExpiresActiveVouchers(t *testing.T) {
	e := openPG(t)
	old := seedVoucher(t, e, "GV-EXP0-0001", "EUR", 5000, "active", "2026-12-31")
	today := seedVoucher(t, e, "GV-EXP0-0002", "EUR", 5000, "active", "2027-01-01")
	spent := seedVoucher(t, e, "GV-EXP0-0003", "EUR", 5000, "active", "2026-12-31")
	seed(t, e, `UPDATE sbk_vouchers SET balance_cents = 0 WHERE id = $1`, spent)
	pruneOnce(t)
	if bal := voucherBalance(t, e, old); bal != 0 {
		t.Errorf("balance = %d, want 0", bal)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE voucher_id = $1 AND reason = 'expire' AND delta_cents = -5000 AND booking_id IS NULL AND by_role = 'system'`, old); n != 1 {
		t.Error("no expire row")
	}
	assertLedgerAddsUp(t, e, old)
	if voucherBalance(t, e, today) != 5000 || count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE voucher_id = $1`, today) != 1 {
		t.Error("a voucher valid through today was expired")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE voucher_id = $1 AND reason = 'expire'`, spent); n != 0 {
		t.Error("an empty voucher got an expire row")
	}
	before := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger`)
	pruneOnce(t)
	if after := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger`); after != before {
		t.Errorf("a second run wrote %d ledger rows", after-before)
	}
}

func TestPGPruneVoidsStalePendingVouchers(t *testing.T) {
	e := openPG(t)
	stale := seedPendingVoucher(t, e, "GV-PND0-0001", "2026-12-29T10:00:00Z")
	fresh := seedPendingVoucher(t, e, "GV-PND0-0002", "2027-01-01T11:00:00Z")
	pruneOnce(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1 AND status = 'void'`, stale); n != 1 {
		t.Error("a pending voucher two days old is not void")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1 AND status = 'pending'`, fresh); n != 1 {
		t.Error("a fresh pending voucher was voided")
	}
}

func TestPGPruneDeletesAbandonedVouchers(t *testing.T) {
	e := openPG(t)
	old := seedPendingVoucher(t, e, "GV-ABN0-0001", "2026-11-20T10:00:00Z")
	recent := seedPendingVoucher(t, e, "GV-ABN0-0002", "2026-12-20T10:00:00Z")
	paid := seedVoucher(t, e, "GV-ABN0-0003", "EUR", 5000, "active", "2031-01-01")
	seed(t, e, `UPDATE sbk_vouchers SET created_at = '2026-11-20T10:00:00Z', activated_at = '2026-11-20T10:05:00Z' WHERE id = $1`, paid)
	pruneOnce(t) // the first run voids the old pending one
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1`, old); n != 0 {
		t.Error("a never-paid voucher over 30 days old keeps its personal data")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1`, recent); n != 1 {
		t.Error("a never-paid voucher under 30 days old was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1`, paid); n != 1 {
		t.Error("an activated voucher was deleted")
	}
}

func TestPGPruneDeletesOldFailCounters(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO sbk_voucher_fails (bucket, failures) VALUES ('2026-12-29T10:00:00Z', 3), ('2027-01-01T11:45:00Z', 2)`)
	pruneOnce(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_fails WHERE bucket = '2026-12-29T10:00:00Z'`); n != 0 {
		t.Error("a counter from two days ago is still there")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_fails WHERE bucket = '2027-01-01T11:45:00Z'`); n != 1 {
		t.Error("a recent counter was deleted")
	}
}

func TestPGPruneDeletesVouchersPastRetention(t *testing.T) {
	e := holdSalon(t)
	booking := heldBooking(t, e, []string{"cut"}, "1", holdSlot, 1)
	gone := seedVoucher(t, e, "GV-RET0-0001", "EUR", 5000, "active", "2019-12-01")
	kept := seedVoucher(t, e, "GV-RET0-0002", "EUR", 5000, "active", "2022-12-01")
	seed(t, e, `UPDATE sbk_bookings SET voucher_id = $2 WHERE id = $1`, booking, gone)
	seed(t, e, `INSERT INTO sbk_payments (voucher_id, kind, method, amount_cents, currency, status) VALUES ($1, 'desk', 'cash', 5000, 'EUR', 'paid')`, gone)
	seed(t, e, `INSERT INTO sbk_audit (actor_role, action, voucher_id) VALUES ('owner', 'voucher_sell', $1)`, gone)
	pruneOnce(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1`, gone); n != 0 {
		t.Error("a voucher 7 years past its last day is still there")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE voucher_id = $1`, gone); n != 0 {
		t.Error("its ledger is still there")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE kind = 'desk' AND voucher_id IS NULL`); n != 1 {
		t.Error("the payment row lost its row or kept the voucher")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND voucher_id IS NULL`, booking); n != 1 {
		t.Error("the booking kept the voucher")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE action = 'voucher_sell' AND voucher_id = $1`, gone); n != 1 {
		t.Error("the audit row did not keep its number")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1`, kept); n != 1 {
		t.Error("a voucher inside the retention was deleted")
	}
	assertLedgerAddsUp(t, e, kept)
	pruneOnce(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers`); n != 1 {
		t.Errorf("a second run left %d vouchers, want 1", n)
	}
}

func TestPGPruneRetentionFollowsTheSetting(t *testing.T) {
	e := openPG(t)
	e.settings = `{"retention_voucher_years":1}`
	id := seedVoucher(t, e, "GV-RET0-0003", "EUR", 5000, "active", "2025-12-01")
	pruneOnce(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1`, id); n != 0 {
		t.Error("the setting of one year did not delete a voucher expired 13 months ago")
	}
}

func TestVoucherPruneSQLObeysTheGuard(t *testing.T) {
	for _, q := range []string{expireVouchersSQL, voidStaleSQL, deleteOldFailsSQL, deleteAbandonedVouchersSQL, deleteOldVouchersSQL} {
		assertGuardWords(t, q)
		if strings.Contains(q, ";") || strings.Contains(q, "--") || strings.Contains(strings.ToLower(q), "current_date") {
			t.Errorf("bad statement: %.60s", q)
		}
		if !strings.Contains(q, "SKIP LOCKED") || !strings.Contains(q, "LIMIT 500") {
			t.Errorf("not a locked batch: %.60s", q)
		}
	}
}
