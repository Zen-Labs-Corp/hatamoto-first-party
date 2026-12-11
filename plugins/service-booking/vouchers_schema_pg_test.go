package main

import (
	"strings"
	"testing"
)

const schemaVoucher = `INSERT INTO sbk_vouchers (code, secret, currency, amount_cents, balance_cents, send_on, expires_on)
	VALUES ('GV-ABCD-EFGH', repeat('a', 32), 'EUR', 5000, 5000, '2027-01-04', '2032-01-04')`

func TestPGVoucherSchema(t *testing.T) {
	e := openPG(t)
	seed(t, e, schemaVoucher)

	refused := func(name, sql, constraint string) {
		t.Helper()
		err := dbExec(sql)
		if err == nil || !strings.Contains(err.Error(), constraint) {
			t.Errorf("%s: err = %v, want a %s violation", name, err, constraint)
		}
	}
	refused("sale with a negative delta",
		`INSERT INTO sbk_voucher_ledger (voucher_id, delta_cents, reason, by_role) SELECT id, -1, 'sale', 'system' FROM sbk_vouchers`,
		"sbk_voucher_ledger_reason")
	refused("redeem with a positive delta",
		`INSERT INTO sbk_voucher_ledger (voucher_id, delta_cents, reason, by_role) SELECT id, 5, 'redeem', 'system' FROM sbk_vouchers`,
		"sbk_voucher_ledger_reason")
	refused("negative balance",
		`UPDATE sbk_vouchers SET balance_cents = -1`, "sbk_vouchers_balance_nonneg")
	refused("duplicate code",
		strings.Replace(schemaVoucher, "repeat('a', 32)", "repeat('b', 32)", 1), "sbk_vouchers_code_key")

	// A booking credits a voucher back once.
	seed(t, e, `INSERT INTO sbk_bookings (ref, status, starts_at, ends_at, source) VALUES ('SB-GVTEST1', 'held', now(), now() + interval '1 hour', 'online')`)
	const refund = `INSERT INTO sbk_voucher_ledger (voucher_id, booking_id, delta_cents, reason, by_role)
		SELECT v.id, b.id, 20, 'refund', 'client' FROM sbk_vouchers v, sbk_bookings b`
	if err := dbExec(refund); err != nil {
		t.Fatal(err)
	}
	refused("second refund for one booking", refund, "sbk_voucher_ledger_refund_once")

	// Deleting a voucher keeps its payment row and nulls the link.
	seed(t, e, `INSERT INTO sbk_payments (voucher_id, kind, amount_cents, currency, status)
		SELECT id, 'voucher', 5000, 'EUR', 'paid' FROM sbk_vouchers`)
	seed(t, e, `DELETE FROM sbk_vouchers`)
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE voucher_id IS NULL AND kind = 'voucher'`); n != 1 {
		t.Errorf("payment rows with a null voucher after the delete = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger`); n != 0 {
		t.Errorf("ledger rows after the voucher delete = %d, want 0 (cascade)", n)
	}
}
